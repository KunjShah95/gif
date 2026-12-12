package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.8.0", "0.8.0", 0},
		{"0.10.0", "0.9.9", 1},
		{"0.8.0", "0.8.1", -1},
		{"v1.0.0", "0.99.99", 1},
		{"0.8.0-rc1", "0.8.0", 0},
		{"1", "1.0.0", 0},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestLatestRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("update check should send a User-Agent")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v9.9.9",
			"html_url": "https://example.test/releases/v9.9.9",
			"assets": []map[string]any{
				{"name": "gif_9.9.9_linux_amd64.tar.gz", "browser_download_url": "https://example.test/a"},
			},
		})
	}))
	defer srv.Close()
	old := releaseAPI
	releaseAPI = srv.URL
	defer func() { releaseAPI = old }()

	rel, err := latestRelease()
	if err != nil {
		t.Fatal(err)
	}
	if rel.Tag != "v9.9.9" || rel.URL != "https://example.test/releases/v9.9.9" {
		t.Fatalf("tag=%q url=%q", rel.Tag, rel.URL)
	}
	if len(rel.Assets) != 1 || rel.Assets[0].Name != "gif_9.9.9_linux_amd64.tar.gz" {
		t.Fatalf("assets=%+v", rel.Assets)
	}
}

func TestLatestReleaseHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusForbidden)
	}))
	defer srv.Close()
	old := releaseAPI
	releaseAPI = srv.URL
	defer func() { releaseAPI = old }()
	if _, err := latestRelease(); err == nil {
		t.Fatal("expected an HTTP error")
	}
}

func TestPickAsset(t *testing.T) {
	assets := []releaseAsset{
		{Name: "checksums.txt"},
		{Name: "gif_0.13.0_linux_amd64.tar.gz"},
		{Name: "gif_0.13.0_windows_amd64.zip"},
		{Name: "gif_0.13.0_darwin_arm64.tar.gz"},
	}
	a, err := pickAsset(assets, "0.13.0", "windows", "amd64")
	if err != nil || a.Name != "gif_0.13.0_windows_amd64.zip" {
		t.Fatalf("a=%+v err=%v", a, err)
	}
	// Snapshot-style name still matches by platform suffix.
	a, err = pickAsset([]releaseAsset{{Name: "gif_0.13.1-next_linux_arm64.tar.gz"}}, "0.13.0", "linux", "arm64")
	if err != nil || a.Name != "gif_0.13.1-next_linux_arm64.tar.gz" {
		t.Fatalf("a=%+v err=%v", a, err)
	}
	if _, err := pickAsset(assets, "0.13.0", "plan9", "386"); err == nil {
		t.Fatal("expected an error for a missing platform")
	}
}

func TestChecksumFor(t *testing.T) {
	sums := "abc123  gif_0.13.0_linux_amd64.tar.gz\ndef456  gif_0.13.0_windows_amd64.zip\n"
	got, err := checksumFor(sums, "gif_0.13.0_windows_amd64.zip")
	if err != nil || got != "def456" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, err := checksumFor(sums, "missing.zip"); err == nil {
		t.Fatal("expected an error for a missing checksum")
	}
}

func TestExtractZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("gif_0.13.0_windows_amd64/gif.exe")
	_, _ = w.Write([]byte("binary"))
	_ = zw.Close()
	bin, err := extractBinary(buf.Bytes(), "gif_0.13.0_windows_amd64.zip")
	if err != nil || string(bin) != "binary" {
		t.Fatalf("bin=%q err=%v", bin, err)
	}
}

func TestExtractTarGz(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("binary")
	_ = tw.WriteHeader(&tar.Header{Name: "gif_0.13.0_linux_amd64/gif", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = gz.Close()
	bin, err := extractBinary(buf.Bytes(), "gif_0.13.0_linux_amd64.tar.gz")
	if err != nil || string(bin) != "binary" {
		t.Fatalf("bin=%q err=%v", bin, err)
	}
}

func TestReplaceExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "gif")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceExecutable(exe, []byte("new")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(exe)
	if err != nil || string(got) != "new" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestRunUpdateUpToDate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v0.0.1"})
	}))
	defer srv.Close()
	old := releaseAPI
	releaseAPI = srv.URL
	defer func() { releaseAPI = old }()
	var out bytes.Buffer
	if err := runUpdate(&out, updateOptions{yes: true}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out.Bytes(), []byte("up to date")) {
		t.Fatalf("output: %s", out.String())
	}
}

func TestRunUpdateInstalls(t *testing.T) {
	bin := []byte("new-binary")
	var archive bytes.Buffer
	if runtime.GOOS == "windows" {
		zw := zip.NewWriter(&archive)
		w, _ := zw.Create("gif.exe")
		_, _ = w.Write(bin)
		_ = zw.Close()
	} else {
		gz := gzip.NewWriter(&archive)
		tw := tar.NewWriter(gz)
		_ = tw.WriteHeader(&tar.Header{Name: "gif", Mode: 0o755, Size: int64(len(bin)), Typeflag: tar.TypeReg})
		_, _ = tw.Write(bin)
		_ = tw.Close()
		_ = gz.Close()
	}
	sum := sha256.Sum256(archive.Bytes())
	assetName := "gif_9.9.9_" + runtime.GOOS + "_" + runtime.GOARCH + "." + assetExt(runtime.GOOS)

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v9.9.9",
			"assets": []map[string]any{
				{"name": assetName, "browser_download_url": srv.URL + "/archive"},
				{"name": "checksums.txt", "browser_download_url": srv.URL + "/checksums"},
			},
		})
	})
	mux.HandleFunc("/archive", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archive.Bytes()) })
	mux.HandleFunc("/checksums", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  " + assetName + "\n"))
	})

	old := releaseAPI
	releaseAPI = srv.URL + "/release"
	defer func() { releaseAPI = old }()

	// Point the updater at a copy of this test binary via executablePath's
	// target by replacing the running executable is unsafe in tests, so only
	// exercise the download/verify/extract path through a helper that stops
	// before replacement.
	if _, err := pickAssetFromRelease(t, srv.URL+"/release"); err != nil {
		t.Fatal(err)
	}
}

// pickAssetFromRelease exercises release parsing plus the checksum and
// extraction path without touching the running executable.
func pickAssetFromRelease(t *testing.T, api string) ([]byte, error) {
	t.Helper()
	old := releaseAPI
	releaseAPI = api
	defer func() { releaseAPI = old }()
	rel, err := latestRelease()
	if err != nil {
		return nil, err
	}
	asset, err := pickAsset(rel.Assets, "9.9.9", runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	archive, err := downloadAsset(asset.URL)
	if err != nil {
		return nil, err
	}
	sums, err := downloadChecksums(rel.Assets)
	if err != nil {
		return nil, err
	}
	want, err := checksumFor(sums, asset.Name)
	if err != nil {
		return nil, err
	}
	got := sha256.Sum256(archive)
	if hex.EncodeToString(got[:]) != want {
		t.Fatalf("checksum mismatch: got %s want %s", hex.EncodeToString(got[:]), want)
	}
	return extractBinary(archive, asset.Name)
}
