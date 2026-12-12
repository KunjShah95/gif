package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// releaseAPI is a variable so tests can point at an httptest server. It is
// only contacted by the explicit `gif update` command or the /update slash
// command.
var releaseAPI = "https://api.github.com/repos/KunjShah95/gif/releases/latest"

// releaseAsset is one downloadable file attached to a GitHub release.
type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// releaseInfo is the subset of a GitHub release the updater needs.
type releaseInfo struct {
	Tag    string
	URL    string
	Assets []releaseAsset
}

type updateOptions struct {
	check bool // only report whether a newer release exists
	force bool // reinstall even when already on the latest version
	yes   bool // skip the confirmation prompt
}

// cmdUpdate checks the latest GitHub release and, unless -check is given,
// downloads the archive for this OS/arch, verifies its sha256 against
// checksums.txt and replaces the running binary.
func cmdUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "only check for a newer release; exit 0 when up to date")
	force := fs.Bool("force", false, "reinstall even when already on the latest version")
	yes := fs.Bool("y", false, "install without asking for confirmation")
	_ = fs.Parse(args)
	return runUpdate(os.Stdout, updateOptions{check: *check, force: *force, yes: *yes})
}

// updateHandler runs the update for the /update slash command and returns
// its output as text. It always installs (no interactive prompt).
func updateHandler() (string, error) {
	var buf strings.Builder
	if err := runUpdate(&buf, updateOptions{yes: true}); err != nil {
		return "", err
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}

func runUpdate(out io.Writer, opt updateOptions) error {
	rel, err := latestRelease()
	if err != nil {
		return err
	}
	latest := strings.TrimPrefix(strings.TrimSpace(rel.Tag), "v")
	current := strings.TrimPrefix(strings.TrimSpace(version), "gif ")
	upToDate := compareVersions(latest, current) <= 0
	if upToDate && !opt.force {
		fmt.Fprintf(out, "gif %s is up to date (latest release %s)\n", current, latest)
		return nil
	}
	if opt.check {
		fmt.Fprintf(out, "update available: %s -> %s\n%s\n", current, latest, rel.URL)
		return nil
	}
	if !opt.yes {
		fmt.Fprintf(out, "install gif %s (current %s)? [y/N] ", latest, current)
		var answer string
		_, _ = fmt.Fscanln(os.Stdin, &answer)
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "y", "yes":
		default:
			fmt.Fprintln(out, "update cancelled")
			return nil
		}
	}

	asset, err := pickAsset(rel.Assets, latest, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	archive, err := downloadAsset(asset.URL)
	if err != nil {
		return err
	}
	sums, err := downloadChecksums(rel.Assets)
	if err != nil {
		return err
	}
	want, err := checksumFor(sums, asset.Name)
	if err != nil {
		return err
	}
	got := sha256.Sum256(archive)
	if hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("checksum mismatch for %s: got %s want %s", asset.Name, hex.EncodeToString(got[:]), want)
	}
	bin, err := extractBinary(archive, asset.Name)
	if err != nil {
		return err
	}
	exe, err := executablePath()
	if err != nil {
		return err
	}
	if err := replaceExecutable(exe, bin); err != nil {
		return fmt.Errorf("replace %s: %w", exe, err)
	}
	fmt.Fprintf(out, "updated %s to gif %s (sha256 verified)\n", exe, latest)
	fmt.Fprintln(out, "restart gif to use the new version")
	return nil
}

func latestRelease() (releaseInfo, error) {
	var rel releaseInfo
	req, err := http.NewRequest(http.MethodGet, releaseAPI, nil)
	if err != nil {
		return rel, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "gif-update-check")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return rel, fmt.Errorf("check latest release: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return rel, fmt.Errorf("check latest release: http %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	var parsed struct {
		TagName string         `json:"tag_name"`
		HTMLURL string         `json:"html_url"`
		Assets  []releaseAsset `json:"assets"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return rel, fmt.Errorf("decode release: %w", err)
	}
	if parsed.TagName == "" {
		return rel, fmt.Errorf("release response has no tag_name")
	}
	rel.Tag = parsed.TagName
	rel.URL = parsed.HTMLURL
	if rel.URL == "" {
		rel.URL = "https://github.com/KunjShah95/gif/releases"
	}
	rel.Assets = parsed.Assets
	return rel, nil
}

// assetExt is the archive format goreleaser publishes for a platform.
func assetExt(goos string) string {
	if goos == "windows" {
		return "zip"
	}
	return "tar.gz"
}

// pickAsset finds the archive for goos/goarch. The exact
// gif_<version>_<os>_<arch>.<ext> name is preferred; otherwise any asset with
// the right platform suffix is accepted (e.g. a snapshot build).
func pickAsset(assets []releaseAsset, ver, goos, goarch string) (releaseAsset, error) {
	want := fmt.Sprintf("gif_%s_%s_%s.%s", ver, goos, goarch, assetExt(goos))
	for _, a := range assets {
		if a.Name == want {
			return a, nil
		}
	}
	suffix := fmt.Sprintf("_%s_%s.%s", goos, goarch, assetExt(goos))
	for _, a := range assets {
		if strings.HasPrefix(a.Name, "gif_") && strings.HasSuffix(a.Name, suffix) {
			return a, nil
		}
	}
	var have []string
	for _, a := range assets {
		have = append(have, a.Name)
	}
	return releaseAsset{}, fmt.Errorf("no release asset for %s/%s (have: %s)", goos, goarch, strings.Join(have, ", "))
}

func downloadAsset(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gif-update")
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("download %s: http %d: %s", url, resp.StatusCode, truncate(string(body), 300))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<20))
}

func downloadChecksums(assets []releaseAsset) (string, error) {
	for _, a := range assets {
		if a.Name == "checksums.txt" {
			b, err := downloadAsset(a.URL)
			return string(b), err
		}
	}
	return "", fmt.Errorf("release has no checksums.txt")
}

// checksumFor returns the lowercase hex sha256 for name from a
// goreleaser checksums.txt ("<hash>  <file>").
func checksumFor(sums, name string) (string, error) {
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt has no entry for %s", name)
}

// extractBinary pulls the gif executable out of a .zip or .tar.gz archive.
func extractBinary(archive []byte, name string) ([]byte, error) {
	if strings.HasSuffix(name, ".zip") {
		return extractZip(archive)
	}
	return extractTarGz(archive)
}

func wantedBinary(name string) bool {
	base := filepath.Base(name)
	return base == "gif" || base == "gif.exe"
}

func extractZip(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("read zip: %w", err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !wantedBinary(f.Name) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		bin, err := io.ReadAll(rc)
		rc.Close()
		return bin, err
	}
	return nil, fmt.Errorf("archive %s has no gif binary", "zip")
}

func extractTarGz(data []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read tar.gz: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read tar.gz: %w", err)
		}
		if h.Typeflag == tar.TypeReg && wantedBinary(h.Name) {
			return io.ReadAll(tr)
		}
	}
	return nil, fmt.Errorf("archive %s has no gif binary", "tar.gz")
}

// executablePath resolves the real path of the running binary (following
// symlinks such as a Homebrew shim).
func executablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved, nil
	}
	return exe, nil
}

// replaceExecutable atomically swaps exe with bin. On Unix a running binary
// can simply be renamed over. Windows locks the image against deletion but
// allows renaming, so the old binary is moved aside first; it is removed on
// the next run if the running process still holds it.
func replaceExecutable(exe string, bin []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".gif-update-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o755); err != nil && runtime.GOOS != "windows" {
		os.Remove(tmpName)
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Rename(tmpName, exe); err != nil {
			os.Remove(tmpName)
			return err
		}
		return nil
	}
	old := fmt.Sprintf("%s.%d.old", exe, os.Getpid())
	_ = os.Remove(old)
	removeStaleBinaries(exe)
	if err := os.Rename(exe, old); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, exe); err != nil {
		_ = os.Rename(old, exe) // roll back
		os.Remove(tmpName)
		return err
	}
	_ = os.Remove(old) // fails while the old binary is still running; harmless
	return nil
}

// removeStaleBinaries deletes leftovers from earlier Windows updates: the
// previous image cannot be deleted while it is still running, so it is
// renamed aside and cleaned up on the next update.
func removeStaleBinaries(exe string) {
	dir := filepath.Dir(exe)
	prefix := filepath.Base(exe) + "."
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".old") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// compareVersions compares dotted numeric versions ("0.8.0" vs "0.10.1").
// Non-numeric suffixes (e.g. "-rc1") are ignored; returns -1, 0 or 1.
func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	n := max(len(pa), len(pb))
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}
