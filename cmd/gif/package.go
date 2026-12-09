package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/pack"
	"github.com/KunjShah95/gif/internal/store"
)

// packageMCP returns MCP servers contributed by installed packages: user
// scope always, workspace scope only when the workspace is trusted (they
// spawn processes).
func packageMCP(root, home string, trusted bool) []config.MCPServer {
	var out []config.MCPServer
	conv := func(ss []pack.MCPServer) {
		for _, s := range ss {
			out = append(out, config.MCPServer{Name: s.Name, Command: s.Command, Args: s.Args, URL: s.URL})
		}
	}
	if home != "" {
		conv(pack.Resolve(home).MCPServers)
	}
	if trusted {
		conv(pack.Resolve(root).MCPServers)
	}
	return out
}

func loadIndex(loc string) (pack.Index, error) {
	var data []byte
	var err error
	if strings.HasPrefix(loc, "https://") {
		c := &http.Client{Timeout: 20 * time.Second}
		resp, gerr := c.Get(loc)
		if gerr != nil {
			return pack.Index{}, gerr
		}
		defer resp.Body.Close()
		data, err = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	} else {
		data, err = os.ReadFile(loc)
	}
	if err != nil {
		return pack.Index{}, err
	}
	return pack.ParseIndex(data)
}

// fetchSource returns a directory holding the package: a local directory as
// is, or a fresh shallow clone of an https git URL (nothing is executed).
func fetchSource(src string) (dir string, cleanup func(), err error) {
	if !strings.HasPrefix(src, "https://") {
		return src, func() {}, nil
	}
	tmp, terr := os.MkdirTemp("", "gif-pkg-*")
	if terr != nil {
		return "", func() {}, terr
	}
	cleanup = func() { _ = os.RemoveAll(tmp) }
	if out, cerr := exec.Command("git", "clone", "--depth", "1", src, tmp).CombinedOutput(); cerr != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("git clone %s: %v: %s", src, cerr, strings.TrimSpace(string(out)))
	}
	_ = os.RemoveAll(filepath.Join(tmp, ".git"))
	return tmp, cleanup, nil
}

func loadTrustedKeys(path string) ([]ed25519.PublicKey, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return pack.ParseKeys(string(data))
}

// installFromCatalog resolves NAME[@constraint], fetches, VERIFIES (digest
// always, signature when -trusted-keys is given) and installs.
func installFromCatalog(spec, catalogLoc, keysPath, base, scope string) (pack.Installed, error) {
	name, constraint, _ := strings.Cut(spec, "@")
	ix, err := loadIndex(catalogLoc)
	if err != nil {
		return pack.Installed{}, err
	}
	keys, err := loadTrustedKeys(keysPath)
	if err != nil {
		return pack.Installed{}, err
	}
	entry, err := ix.Select(name, constraint)
	if err != nil {
		return pack.Installed{}, err
	}
	dir, cleanup, err := fetchSource(entry.Source)
	if err != nil {
		return pack.Installed{}, err
	}
	defer cleanup()
	if err := pack.Verify(dir, entry, keys); err != nil {
		return pack.Installed{}, err
	}
	rec, err := pack.Install(dir, base, scope)
	if err != nil {
		return pack.Installed{}, err
	}
	if err := pack.Annotate(base, rec.Name, catalogLoc, constraint, entry.SHA256); err != nil {
		return rec, err
	}
	return rec, nil
}

// updatePackages upgrades catalog-installed packages to the newest version
// satisfying their recorded constraint. A failed verify/install leaves the
// old version in place.
func updatePackages(only, keysPath, base, scope string) error {
	keys, err := loadTrustedKeys(keysPath)
	if err != nil {
		return err
	}
	updated := 0
	for _, p := range pack.List(base) {
		if p.Catalog == "" || (only != "" && p.Name != only) {
			continue
		}
		ix, ierr := loadIndex(p.Catalog)
		if ierr != nil {
			fmt.Printf("%-20s skipped: %v\n", p.Name, ierr)
			continue
		}
		entry, serr := ix.Select(p.Name, p.Constraint)
		if serr != nil {
			fmt.Printf("%-20s skipped: %v\n", p.Name, serr)
			continue
		}
		cur, _ := pack.ParseVersion(p.Version)
		nv, _ := pack.ParseVersion(entry.Version)
		if nv.Cmp(cur) <= 0 {
			fmt.Printf("%-20s up to date (%s)\n", p.Name, p.Version)
			continue
		}
		dir, cleanup, ferr := fetchSource(entry.Source)
		if ferr != nil {
			fmt.Printf("%-20s update FAILED: %v\n", p.Name, ferr)
			continue
		}
		if verr := pack.Verify(dir, entry, keys); verr != nil {
			cleanup()
			fmt.Printf("%-20s update REFUSED: %v\n", p.Name, verr)
			continue
		}
		backup, _ := os.MkdirTemp("", "gif-pkg-backup-*")
		oldDir := filepath.Join(pack.Root(base), p.Name)
		_ = pack.CopyTree(oldDir, filepath.Join(backup, p.Name))
		_ = pack.Remove(base, p.Name)
		if _, ierr := pack.Install(dir, base, scope); ierr != nil {
			// roll back to the previous version
			if _, rerr := pack.Install(filepath.Join(backup, p.Name), base, scope); rerr != nil {
				fmt.Printf("%-20s update FAILED (%v) and rollback failed: %v (backup in %s)\n", p.Name, ierr, rerr, backup)
			} else {
				_ = pack.Annotate(base, p.Name, p.Catalog, p.Constraint, p.Digest)
				fmt.Printf("%-20s update FAILED (%v); kept %s\n", p.Name, ierr, p.Version)
				_ = os.RemoveAll(backup)
			}
			cleanup()
			continue
		}
		_ = pack.Annotate(base, p.Name, p.Catalog, p.Constraint, entry.SHA256)
		cleanup()
		_ = os.RemoveAll(backup)
		fmt.Printf("%-20s %s -> %s\n", p.Name, p.Version, entry.Version)
		updated++
	}
	if updated == 0 {
		fmt.Println("nothing updated")
	}
	return nil
}

// cmdPackage: validate | install | list | remove | cost | catalog.
func cmdPackage(args []string) error {
	fs := flag.NewFlagSet("package", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	user := fs.Bool("user", false, "user scope (~/.gif) instead of the workspace")
	catalog := fs.String("catalog", "", "catalog index (JSON file or https URL) for catalog / install NAME[@constraint] / update")
	keysF := fs.String("trusted-keys", "", "file of base64 ed25519 public keys; when set, catalog packages must carry a valid signature")
	keyF := fs.String("key", "", "sign: private key file (from keygen)")
	delta := fs.Float64("delta", 800, "assumed tokens saved per use, for the break-even report")
	apply := fs.Bool("apply", false, "prune: actually move the proposed items to .gif/trash (default is a dry-run plan)")
	gate := fs.String("gate", "", "prune -apply: eval tasks dir; pruning is rolled back if the suite's pass count drops")
	realG := fs.Bool("real", false, "gate with a real model instead of scripted cards (uses GIF_PROVIDER/model env)")
	pname := fs.String("name", "", "promote: package name")
	pver := fs.String("version", "0.1.0", "promote: package version")
	pdesc := fs.String("desc", "", "promote: package description")
	pout := fs.String("out", "packages-out", "promote: output directory")
	_ = fs.Parse(args)
	rest := fs.Args()
	if len(rest) == 0 {
		return fmt.Errorf("usage: gif package validate DIR | install DIR|NAME | list | remove NAME | cost | catalog  [-user] [-catalog FILE|URL]")
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	base, scope := root, "workspace"
	if *user {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return herr
		}
		base, scope = home, "user"
	}
	switch rest[0] {
	case "validate":
		if len(rest) < 2 {
			return fmt.Errorf("usage: gif package validate DIR")
		}
		m, errs := pack.LoadManifest(rest[1])
		if len(errs) > 0 {
			for _, e := range errs {
				fmt.Println("  ✗", e)
			}
			return fmt.Errorf("%d problem(s)", len(errs))
		}
		fmt.Printf("ok: %s %s (%d skills, %d commands, %d mcp servers)\n", m.Name, m.Version, len(m.Skills), len(m.Commands), len(m.MCPServers))
	case "install":
		if len(rest) < 2 {
			return fmt.Errorf("usage: gif package install DIR | NAME[@constraint] -catalog INDEX")
		}
		var rec pack.Installed
		var ierr error
		if _, serr := os.Stat(rest[1]); serr != nil && *catalog != "" {
			rec, ierr = installFromCatalog(rest[1], *catalog, *keysF, base, scope)
		} else {
			dir, cleanup, ferr := fetchSource(rest[1])
			if ferr != nil {
				return ferr
			}
			defer cleanup()
			if strings.HasPrefix(rest[1], "https://") {
				return fmt.Errorf("installing straight from a URL is unverified; publish it in a catalog with a sha256 and use NAME -catalog")
			}
			rec, ierr = pack.Install(dir, base, scope)
		}
		if ierr != nil {
			return ierr
		}
		fmt.Printf("installed %s %s (%s scope): %d skills, %d commands, hooks=%v, %d mcp servers\n",
			rec.Name, rec.Version, scope, len(rec.SkillNames), len(rec.Commands), rec.Hooks != "", len(rec.MCPServers))
		if scope == "workspace" && (rec.Hooks != "" || len(rec.MCPServers) > 0) {
			fmt.Println("note: workspace hooks and MCP servers run commands, so they only activate with -trust-config")
		}
	case "update":
		only := ""
		if len(rest) > 1 {
			only = rest[1]
		}
		return updatePackages(only, *keysF, base, scope)
	case "digest":
		if len(rest) < 2 {
			return fmt.Errorf("usage: gif package digest DIR")
		}
		d, derr := pack.Digest(rest[1])
		if derr != nil {
			return derr
		}
		fmt.Println(d)
	case "keygen":
		pub, priv, kerr := ed25519.GenerateKey(nil)
		if kerr != nil {
			return kerr
		}
		fmt.Println("private (keep secret):", base64.StdEncoding.EncodeToString(priv))
		fmt.Println("public  (publish, put in -trusted-keys files):", base64.StdEncoding.EncodeToString(pub))
	case "sign":
		if len(rest) < 2 || *keyF == "" {
			return fmt.Errorf("usage: gif package sign -key PRIVATE_KEY_FILE DIR   (prints the catalog entry fields)")
		}
		raw, kerr := os.ReadFile(*keyF)
		if kerr != nil {
			return kerr
		}
		priv, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if derr != nil || len(priv) != ed25519.PrivateKeySize {
			return fmt.Errorf("bad private key file")
		}
		m, errs := pack.LoadManifest(rest[1])
		if len(errs) > 0 {
			return fmt.Errorf("invalid package: %s", strings.Join(errs, "; "))
		}
		d, derr2 := pack.Digest(rest[1])
		if derr2 != nil {
			return derr2
		}
		sig := ed25519.Sign(ed25519.PrivateKey(priv), pack.SignedText(m.Name, m.Version, d))
		out, _ := json.MarshalIndent(map[string]string{"name": m.Name, "version": m.Version, "description": m.Description,
			"sha256": d, "sig": base64.StdEncoding.EncodeToString(sig)}, "", "  ")
		fmt.Println(string(out))
	case "list", "ls":
		ps := pack.List(base)
		if len(ps) == 0 {
			fmt.Println("no packages installed (" + scope + " scope)")
		}
		for _, p := range ps {
			fmt.Printf("%-20s %-8s %s\n", p.Name, p.Version, p.Description)
		}
	case "remove", "rm", "uninstall":
		if len(rest) < 2 {
			return fmt.Errorf("usage: gif package remove NAME")
		}
		if err := pack.Remove(base, rest[1]); err != nil {
			return err
		}
		fmt.Println("removed", rest[1])
	case "cost":
		fmt.Println(pack.RenderCost(pack.Cost(base), packageTurns(root), *delta))
	case "prune":
		return packagePrune(root, base, *delta, *apply, *gate, *realG)
	case "promote":
		cands := pack.PlanPromote(base)
		if len(rest) == 1 {
			if len(cands) == 0 {
				fmt.Println("no learned skill qualifies yet (needs ≥3 uses and ≥80% success)")
			}
			for _, c := range cands {
				fmt.Printf("%-24s %d uses  %.0f%% success\n", c.Skill, c.Uses, c.SuccessRate*100)
			}
			fmt.Println("promote with: gif package promote -name NAME -desc \"...\" SKILL [SKILL...]")
			return nil
		}
		if *pname == "" || strings.TrimSpace(*pdesc) == "" {
			return fmt.Errorf("-name and -desc are required")
		}
		dir, perr := pack.Promote(base, *pout, *pname, *pver, *pdesc, rest[1:])
		if perr != nil {
			return perr
		}
		fmt.Println("scaffolded", dir, "(validated). Install elsewhere with: gif package install", dir)
	case "catalog", "search":
		if *catalog == "" {
			return fmt.Errorf("-catalog FILE|URL is required")
		}
		ix, err := loadIndex(*catalog)
		if err != nil {
			return err
		}
		q := ""
		if len(rest) > 1 {
			q = strings.ToLower(strings.Join(rest[1:], " "))
		}
		for _, e := range ix.Packages {
			if q == "" || strings.Contains(strings.ToLower(e.Name+" "+e.Description), q) {
				signed := ""
				if e.Sig != "" {
					signed = "  [signed]"
				}
				fmt.Printf("%-20s %-8s %s%s\n", e.Name, e.Version, e.Description, signed)
			}
		}
	default:
		return fmt.Errorf("unknown package command %q", rest[0])
	}
	return nil
}

func packageTurns(root string) int {
	turns := 0
	if st, err := store.Open(root); err == nil {
		runs, _ := st.ListRuns()
		for _, r := range runs {
			turns += r.Turns
		}
	}
	return turns
}

// packagePrune prints the prune plan (dry-run) or applies it reversibly,
// optionally gated by an eval suite: the pass count after pruning must not
// drop below the count before, otherwise everything is restored.
func packagePrune(root, base string, delta float64, apply bool, gateDir string, real bool) error {
	items, note := pack.PlanPrune(base, packageTurns(root), delta)
	if note != "" {
		fmt.Println(note)
		return nil
	}
	if len(items) == 0 {
		fmt.Println("nothing to prune: every skill/package is used at or above its break-even rate")
		return nil
	}
	fmt.Printf("prune plan (Δ=%.0f tokens/use):\n", delta)
	saved := 0
	for _, it := range items {
		saved += it.Holding
		fmt.Printf("  - %-8s %-24s holds %d tok/turn · %s\n", it.Kind, it.Name, it.Holding, it.Reason)
	}
	fmt.Printf("would free %d tokens of always-on context per turn\n", saved)
	if !apply {
		fmt.Println("dry-run only: re-run with -apply (add -gate DIR to roll back if the eval suite regresses)")
		return nil
	}
	suite := func() (int, error) {
		if gateDir == "" {
			return 0, nil
		}
		entries, err := os.ReadDir(gateDir)
		if err != nil {
			return 0, err
		}
		origin, _ := absRoot(".")
		st, serr := store.Open(origin)
		if serr != nil {
			return 0, serr
		}
		opts := evalOptions{realEval: real, ablate: map[string]bool{}, originRoot: origin, st: st}
		if real {
			c, cerr := buildClient("", "", false, "", "")
			if cerr != nil {
				return 0, cerr
			}
			opts.client = c
		}
		n := 0
		for _, e := range entries {
			if e.IsDir() && evalOneFull(e.Name(), filepath.Join(gateDir, e.Name()), opts).Pass {
				n++
			}
		}
		return n, nil
	}
	before, err := suite()
	if err != nil {
		return err
	}
	trash, err := pack.ApplyPrune(base, items)
	if err != nil {
		return err
	}
	after, err := suite()
	if err != nil {
		_ = pack.RestoreTrash(base, trash)
		return err
	}
	if after < before {
		if rerr := pack.RestoreTrash(base, trash); rerr != nil {
			return fmt.Errorf("gate failed (%d -> %d passing) and restore failed: %w (items are in %s)", before, after, rerr, trash)
		}
		fmt.Printf("gate FAILED: suite %d -> %d passing; pruning rolled back\n", before, after)
		return nil
	}
	fmt.Printf("pruned %d item(s) (trash: %s)", len(items), trash)
	if gateDir != "" {
		fmt.Printf("; suite %d -> %d passing", before, after)
	}
	fmt.Println()
	return nil
}
