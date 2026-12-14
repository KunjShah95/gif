package learn

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/KunjShah95/gif/internal/heal"
)

// archiveEntry is one saved state in the open-ended search archive.
type archiveEntry struct {
	ID       int       `json:"id"`
	Parent   int       `json:"parent"`
	Round    int       `json:"round"`
	Score    Score     `json:"score"`
	Failures []Failure `json:"failures,omitempty"`
	Children int       `json:"children"`
}

// stateArchive keeps every promising state discovered in this session so the
// improver can branch from an older "stepping stone" instead of only
// hill-climbing (the Darwin Gödel Machine lesson: a temporarily weaker branch
// can be the ancestor of a later breakthrough). States live under
// <ws>/.gif/improve/archive/<id>/state; the archive is session-scoped, so it
// can never silently revert edits made outside this run.
type stateArchive struct {
	dir   string
	items []archiveEntry
	best  int // index into items
}

func newArchive(ws string) (*stateArchive, error) {
	dir := filepath.Join(improveDir(ws), "archive")
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &stateArchive{dir: dir, best: -1}, nil
}

func (a *stateArchive) stateDir(id int) string {
	return filepath.Join(a.dir, fmt.Sprintf("%03d", id), "state")
}

func (a *stateArchive) metaPath(id int) string {
	return filepath.Join(a.dir, fmt.Sprintf("%03d", id), "entry.json")
}

// seed records the workspace as it is now.
func (a *stateArchive) seed(ws string, sc Score, fails []Failure) error {
	a.items = append(a.items, archiveEntry{ID: 0, Parent: -1, Score: sc, Failures: fails})
	a.best = 0
	return a.save(ws, 0)
}

// add records the workspace as a child of parent and returns its id.
func (a *stateArchive) add(ws string, parent, round int, sc Score, fails []Failure) (int, error) {
	id := len(a.items)
	a.items = append(a.items, archiveEntry{ID: id, Parent: parent, Round: round, Score: sc, Failures: fails})
	a.items[parent].Children++
	if err := a.save(ws, id); err != nil {
		return id, err
	}
	if data, err := json.MarshalIndent(a.items[parent], "", "  "); err == nil {
		_ = os.WriteFile(a.metaPath(parent), data, 0o644)
	}
	if sc.Better(a.items[a.best].Score) {
		a.best = id
	}
	return id, nil
}

func (a *stateArchive) save(ws string, id int) error {
	if err := saveState(ws, a.stateDir(id)); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(a.items[id], "", "  ")
	return os.WriteFile(a.metaPath(id), data, 0o644)
}

func (a *stateArchive) load(ws string, id int) error { return loadState(ws, a.stateDir(id)) }

// nextParent returns the state to branch from on an exploration round:
// entries take turns so no lineage is starved. Non-exploration rounds use the
// global best instead.
func nextParent(a *stateArchive, explores int) int {
	if a == nil || len(a.items) == 0 {
		return -1
	}
	return a.items[explores%len(a.items)].ID
}

// saveState copies the improver-owned state (skills + tracked files) into dir.
func saveState(ws, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if src := filepath.Join(ws, ".gif", "skills"); dirExists(src) {
		if err := heal.CopyTree(src, filepath.Join(dir, "skills"), nil); err != nil {
			return err
		}
	}
	for i, f := range trackedFiles(ws) {
		data, err := os.ReadFile(f)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file-%d", i)), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// loadState replaces the improver-owned state with the one saved in dir.
func loadState(ws, dir string) error {
	_ = os.RemoveAll(filepath.Join(ws, ".gif", "skills"))
	if dirExists(filepath.Join(dir, "skills")) {
		if err := heal.CopyTree(filepath.Join(dir, "skills"), filepath.Join(ws, ".gif", "skills"), nil); err != nil {
			return err
		}
	}
	for i, f := range trackedFiles(ws) {
		data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("file-%d", i)))
		switch {
		case os.IsNotExist(err):
			_ = os.Remove(f)
			continue
		case err != nil:
			return err
		}
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(f, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
