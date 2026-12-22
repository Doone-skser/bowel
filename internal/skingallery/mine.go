package skingallery

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The user's own packs: made on this computer, by hand or by an agent, and
// kept in Mine as copies, so that they are there after a restart whatever
// becomes of the folder they were written in. They have the gallery's
// checks, but nobody's review and no signature.

// ErrTaken is a pack of the user's own under an id something else has.
var ErrTaken = errors.New("another skin has this id")

// ErrMine is a gallery entry under the id of a pack of the user's own,
// which a download must not write over.
var ErrMine = errors.New("one of your own skins has this id")

// CheckOwn checks the pack in dir as one of the user's own: everything
// Check does, but for the folder's name, and that its id is free.
func (s *Store) CheckOwn(dir string) (Meta, error) {
	m, err := readMeta(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return m, Findings{{"skin.json", "missing"}}
		}
		return m, Findings{{"skin.json", "not JSON: " + err.Error()}}
	}
	m, found := Check(dir, m.ID, s.Schema, s.Engine)
	if len(found) > 0 {
		return m, found
	}
	if !ValidID(m.ID) {
		return m, fmt.Errorf("%q is not a skin id", m.ID)
	}
	if s.isBuiltin(m.ID) || fileExists(filepath.Join(s.Dir, m.ID, "skin.json")) {
		return m, fmt.Errorf("%s: %w", m.ID, ErrTaken)
	}
	return m, nil
}

// Save checks the pack in dir and keeps a copy of it among the user's own,
// in place of an earlier one of its id, and registers it. A folder of that
// id loaded for development stops being watched: the copy is drawn now.
func (s *Store) Save(dir string) (Pack, error) {
	if s.Mine == "" {
		return Pack{}, errors.New("no folder for the user's own skins")
	}
	if err := os.MkdirAll(s.Mine, 0o755); err != nil {
		return Pack{}, err
	}
	m, err := s.CheckOwn(dir)
	if err != nil {
		return Pack{}, err
	}
	stage, err := os.MkdirTemp(s.Mine, ".save-"+m.ID+"-")
	if err != nil {
		return Pack{}, err
	}
	defer os.RemoveAll(stage)
	pack := filepath.Join(stage, m.ID)
	if err := CopyPack(dir, pack); err != nil {
		return Pack{}, err
	}
	// The copy is what is kept, so it is what must pass: the folder may be
	// saved to while it is read.
	if m, err = s.CheckOwn(pack); err != nil {
		return Pack{}, err
	}
	if m.ID != filepath.Base(pack) {
		return Pack{}, fmt.Errorf("id: changed to %q while it was read", m.ID)
	}
	if err := s.put(s.Mine, pack, m.ID); err != nil {
		return Pack{}, err
	}
	s.mu.Lock()
	if d := s.dev[m.ID]; d != nil {
		d.stop()
		delete(s.dev, m.ID)
	}
	s.mu.Unlock()
	return Pack{Meta: m, Dir: filepath.Join(s.Mine, m.ID), Mine: true}, nil
}

// CopyPack copies the files of the pack in dir to dst, which must not be
// there. Dot files are left out, as Check overlooks them; a link is refused.
func CopyPack(dir, dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("%s: %w", dst, fs.ErrExist)
	}
	var total int64
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s: a pack holds plain files", rel)
		}
		if total += info.Size(); total > MaxPack {
			return fmt.Errorf("the pack is over %d KB", MaxPack>>10)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}

// IsMine says whether id is one of the user's own packs.
func (s *Store) IsMine(id string) bool {
	return s.Mine != "" && ValidID(id) && fileExists(filepath.Join(s.Mine, id, "skin.json"))
}

// packsIn are the packs in the folder root, a folder each. One that isn't a
// pack is left out.
func packsIn(root string, mine bool) []Pack {
	var out []Pack
	ents, _ := os.ReadDir(root)
	for _, d := range ents {
		if !d.IsDir() || !ValidID(d.Name()) {
			continue
		}
		dir := filepath.Join(root, d.Name())
		m, err := readMeta(dir)
		if err != nil || m.ID != d.Name() {
			continue
		}
		out = append(out, Pack{Meta: m, Dir: dir, Mine: mine})
	}
	return out
}
