// Package heal implements checkpoint snapshot/restore (self-healing L3, B8)
// and tree copying for evals.
//
// Two snapshot formats are supported. In a git work tree whose root is the
// workspace, the checkpoint is a git tree object (fast, deduplicated by
// git's own object store, no extra copies of unchanged files); anywhere else
// it falls back to a full-tree copy. Restore handles both transparently.
package heal

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// excludeDirs are never snapshotted, restored into, or deleted from by the
// copy-based checkpoint (the git-backed path doesn't use this). Dependency
// trees and tool caches are huge and regenerable; excluding them on both
// sides keeps snapshots small and rollback from touching them.
var excludeDirs = map[string]bool{
	".git": true, ".gif": true, "node_modules": true, "vendor": true,
	".venv": true, "venv": true, "__pycache__": true, ".pytest_cache": true,
	".tox": true, ".mypy_cache": true, ".next": true, ".gradle": true,
}

// gitTreeMarker stores the tree hash for a git-based checkpoint.
const gitTreeMarker = "GIT_TREE"

// CopyTree copies src to dst (dst created), skipping excluded dirs.
func CopyTree(src, dst string, skipTop map[string]bool) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if excludeDirs[parts[0]] || (len(parts) == 1 && skipTop != nil && skipTop[parts[0]]) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		return copyFile(path, target)
	})
}

// Snapshot records the whole workspace in dest (a checkpoint directory).
// In a git work tree it writes a tree object marker; otherwise it copies.
func Snapshot(ws, dest string) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	if err := snapshotGit(ws, dest); err == nil {
		return nil
	}
	// Fallback: full copy, and make sure no stale marker survives.
	_ = os.Remove(filepath.Join(dest, gitTreeMarker))
	return CopyTree(ws, dest, nil)
}

// Restore makes ws match the snapshot at src: files absent from the snapshot
// are deleted (never inside excluded dirs such as .git/.gif), then snapshot
// files are restored. This is rollback-to-last-good (L3).
func Restore(ws, src string) error {
	if data, err := os.ReadFile(filepath.Join(src, gitTreeMarker)); err == nil {
		return restoreGit(ws, strings.TrimSpace(string(data)))
	}
	return restoreCopy(ws, src)
}

func restoreCopy(ws, src string) error {
	inSnap := map[string]bool{}
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if rel != "." {
			inSnap[rel] = true
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("restore: reading snapshot: %w", err)
	}
	_ = filepath.Walk(ws, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(ws, path)
		if rel == "." {
			return nil
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if info.IsDir() && excludeDirs[parts[0]] {
			return filepath.SkipDir
		}
		if !info.IsDir() && !inSnap[rel] && !excludeDirs[parts[0]] {
			_ = os.Remove(path)
		}
		return nil
	})
	return CopyTree(src, ws, nil)
}

// --- git-backed checkpoints ---

func git(ws string, extraEnv []string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", ws}, args...)...)
	cmd.Env = append(os.Environ(), extraEnv...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// gitWorkTreeRoot reports whether ws is exactly the root of a git work tree.
// A workspace nested inside another repo falls back to copying, because tree
// paths are relative to the repository root, not to ws.
func gitWorkTreeRoot(ws string) bool {
	out, err := git(ws, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	top, err1 := filepath.Abs(out)
	abs, err2 := filepath.Abs(ws)
	if err1 != nil || err2 != nil {
		return false
	}
	// Compare symlink-resolved paths (/var -> /private/var on macOS).
	if e, err := filepath.EvalSymlinks(top); err == nil {
		top = e
	}
	if e, err := filepath.EvalSymlinks(abs); err == nil {
		abs = e
	}
	return filepath.Clean(top) == filepath.Clean(abs)
}

// treeEntry is one record of `git ls-tree -r`.
type treeEntry struct {
	Mode string
	Type string
	Path string // OS-native path, unquoted
}

// listTree lists every entry of tree. It uses -z so git never C-quotes paths
// (non-ASCII, spaces, quotes): those quoted names would not match real files.
func listTree(ws, tree string) ([]treeEntry, error) {
	cmd := exec.Command("git", "-C", ws, "ls-tree", "-r", "-z", tree)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git ls-tree %s: %v: %s", tree, err, strings.TrimSpace(errb.String()))
	}
	var entries []treeEntry
	for _, rec := range bytes.Split(out.Bytes(), []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		// <mode> SP <type> SP <object> TAB <path>
		tab := bytes.IndexByte(rec, '\t')
		if tab < 0 {
			continue
		}
		meta := strings.Fields(string(rec[:tab]))
		if len(meta) < 2 {
			continue
		}
		entries = append(entries, treeEntry{Mode: meta[0], Type: meta[1], Path: filepath.FromSlash(string(rec[tab+1:]))})
	}
	return entries, nil
}

// pinCheckpointRef makes a checkpoint tree reachable from a ref so a later
// `git gc` cannot prune the objects a run may still restore.
func pinCheckpointRef(ws, tree string) error {
	env := []string{
		"GIT_AUTHOR_NAME=gif", "GIT_AUTHOR_EMAIL=gif@localhost",
		"GIT_COMMITTER_NAME=gif", "GIT_COMMITTER_EMAIL=gif@localhost",
	}
	commit, err := git(ws, env, "commit-tree", tree, "-m", "gif checkpoint "+tree)
	if err != nil {
		return err
	}
	_, err = git(ws, nil, "update-ref", "refs/gif/checkpoints/"+tree, commit)
	return err
}

func snapshotGit(ws, dest string) error {
	if !gitWorkTreeRoot(ws) {
		return fmt.Errorf("not a git work tree root")
	}
	idx := filepath.Join(dest, "index.tmp")
	defer os.Remove(idx)
	env := []string{"GIT_INDEX_FILE=" + filepath.ToSlash(idx)}
	// -f includes ignored files (matching the copy format) but the pathspecs
	// keep the excluded dirs out. .gif holds this very checkpoint.
	if _, err := git(ws, env, "add", "-A", "-f", "--", ".",
		":(exclude).git", ":(exclude).gif", ":(exclude)node_modules", ":(exclude)vendor"); err != nil {
		return err
	}
	tree, err := git(ws, env, "write-tree")
	if err != nil {
		return err
	}
	if tree == "" {
		return fmt.Errorf("git write-tree returned no tree")
	}
	entries, err := listTree(ws, tree)
	if err != nil {
		return err
	}
	for _, e := range entries {
		// A nested repository is stored as a gitlink; restoring would delete
		// its files. Fall back to the copy format, which preserves them.
		if e.Mode == "160000" || e.Type == "commit" {
			return fmt.Errorf("workspace contains a nested git repository at %s; using a full-copy checkpoint", e.Path)
		}
	}
	if err := pinCheckpointRef(ws, tree); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dest, gitTreeMarker), []byte(tree+"\n"), 0o644)
}

// containsDotGit reports whether dir holds a .git entry (nested repository or
// submodule). Restore must never delete inside those.
func containsDotGit(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// restoreGit makes ws match the tree: paths that are not in the snapshot, and
// paths whose type changed (file vs directory), are removed first, then the
// tree is checked out with a throwaway index. The user's real git index is
// never touched.
func restoreGit(ws, tree string) error {
	if !gitWorkTreeRoot(ws) {
		return fmt.Errorf("restore: checkpoint %s is a git tree but %s is not a git work tree root", tree, ws)
	}
	entries, err := listTree(ws, tree)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, e := range entries {
		keep[e.Path] = true
	}
	// Cleanup before checkout: checkout-index cannot write a file where a
	// directory exists (or the reverse), so type conflicts must go first.
	_ = filepath.Walk(ws, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(ws, path)
		if rel == "." {
			return nil
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if info.IsDir() {
			if excludeDirs[parts[0]] || containsDotGit(path) {
				return filepath.SkipDir
			}
			if keep[rel] { // the snapshot has a file here, not a directory
				_ = os.RemoveAll(path)
				return filepath.SkipDir
			}
			return nil
		}
		if !keep[rel] {
			_ = os.Remove(path)
		}
		return nil
	})
	f, err := os.CreateTemp("", "gif-restore-*.index")
	if err != nil {
		return err
	}
	idx := f.Name()
	_ = f.Close()
	_ = os.Remove(idx)
	defer os.Remove(idx)
	env := []string{"GIT_INDEX_FILE=" + filepath.ToSlash(idx)}
	if _, err := git(ws, env, "read-tree", tree); err != nil {
		return err
	}
	_, err = git(ws, env, "checkout-index", "-a", "-f")
	return err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// Checkpoints lists the checkpoint sequence numbers recorded for a run.
func Checkpoints(ws, runID string) []int {
	ents, _ := os.ReadDir(filepath.Join(ws, ".gif", "runs", runID, "checkpoints"))
	var out []int
	for _, e := range ents {
		var n int
		if e.IsDir() {
			if _, err := fmt.Sscanf(e.Name(), "%d", &n); err == nil {
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out
}

// RestoreRun rolls ws back to checkpoint seq of the run (shared by
// `gif restore` and the TUI's /restore).
func RestoreRun(ws, runID string, seq int) error {
	src := filepath.Join(ws, ".gif", "runs", runID, "checkpoints", fmt.Sprintf("%03d", seq))
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("checkpoint not found: run %s seq %d", runID, seq)
	}
	return Restore(ws, src)
}
