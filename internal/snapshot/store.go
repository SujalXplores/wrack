package snapshot

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var ErrNoSnapshots = errors.New("no snapshots yet, run `wrack snap` first")

type Store struct {
	Dir string
}

// DefaultDir follows the XDG base directory spec, with WRACK_HOME as an
// override for tests and unusual setups.
func DefaultDir() (string, error) {
	if d := os.Getenv("WRACK_HOME"); d != "" {
		return d, nil
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "wrack"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "wrack"), nil
}

func Open(dir string) (*Store, error) {
	for _, sub := range []string{"snapshots", "blobs", "trash", "backups"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return nil, err
		}
	}
	return &Store{Dir: dir}, nil
}

func NewID(t time.Time) string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return t.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func (s *Store) Save(snap *Snapshot) error {
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(s.Dir, "snapshots", snap.ID+".json"), data)
}

func (s *Store) Load(id string) (*Snapshot, error) {
	data, err := os.ReadFile(filepath.Join(s.Dir, "snapshots", id+".json"))
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("snapshot %s is corrupt: %w", id, err)
	}
	return &snap, nil
}

type Entry struct {
	ID        string
	Label     string
	CreatedAt time.Time
	Items     int
}

func (s *Store) List() ([]Entry, error) {
	files, err := filepath.Glob(filepath.Join(s.Dir, "snapshots", "*.json"))
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(files))
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".json")
		snap, err := s.Load(id)
		if err != nil {
			continue
		}
		out = append(out, Entry{ID: snap.ID, Label: snap.Label, CreatedAt: snap.CreatedAt, Items: len(snap.Items)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

// Resolve turns a user reference into a snapshot ID. It accepts "latest", a
// full ID, a label (newest wins) or a unique ID prefix.
func (s *Store) Resolve(ref string) (string, error) {
	entries, err := s.List()
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "", ErrNoSnapshots
	}
	if ref == "" || ref == "latest" {
		return entries[len(entries)-1].ID, nil
	}
	for _, e := range entries {
		if e.ID == ref {
			return e.ID, nil
		}
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Label == ref {
			return entries[i].ID, nil
		}
	}
	var matches []string
	for _, e := range entries {
		if strings.HasPrefix(e.ID, ref) {
			matches = append(matches, e.ID)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return "", fmt.Errorf("no snapshot matches %q (see `wrack list`)", ref)
	default:
		return "", fmt.Errorf("%q matches %d snapshots, use more characters", ref, len(matches))
	}
}

// Prune keeps the newest `keep` snapshots and deletes blobs nothing refers to.
func (s *Store) Prune(keep int) (removed int, err error) {
	entries, err := s.List()
	if err != nil {
		return 0, err
	}
	if keep < 0 {
		keep = 0
	}
	if len(entries) > keep {
		for _, e := range entries[:len(entries)-keep] {
			if err := os.Remove(filepath.Join(s.Dir, "snapshots", e.ID+".json")); err != nil {
				return removed, err
			}
			removed++
		}
	}
	return removed, s.gcBlobs()
}

func (s *Store) gcBlobs() error {
	entries, err := s.List()
	if err != nil {
		return err
	}
	live := map[string]bool{}
	for _, e := range entries {
		snap, err := s.Load(e.ID)
		if err != nil {
			continue
		}
		for _, it := range snap.Items {
			if b := it.Attr("blob"); b != "" {
				live[b] = true
			}
		}
	}
	blobs, err := os.ReadDir(filepath.Join(s.Dir, "blobs"))
	if err != nil {
		return err
	}
	for _, b := range blobs {
		if !live[b.Name()] {
			_ = os.Remove(filepath.Join(s.Dir, "blobs", b.Name()))
		}
	}
	return nil
}

func (s *Store) PutBlob(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])
	path := filepath.Join(s.Dir, "blobs", id)
	if _, err := os.Stat(path); err == nil {
		return id, nil
	}
	return id, writeFileAtomic(path, data)
}

func (s *Store) Blob(id string) ([]byte, error) {
	if strings.ContainsAny(id, `/\.`) {
		return nil, fmt.Errorf("invalid blob id %q", id)
	}
	return os.ReadFile(filepath.Join(s.Dir, "blobs", id))
}

// Stash moves a file into wrack's trash instead of deleting it, so every
// revert can itself be undone by hand.
func (s *Store) Stash(path string) (string, error) {
	dest := filepath.Join(s.Dir, "trash", time.Now().UTC().Format("20060102-150405"), strings.TrimPrefix(filepath.Clean(path), string(filepath.Separator)))
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return "", err
	}
	if err := os.Rename(path, dest); err == nil {
		return dest, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, info.Mode().Perm()); err != nil {
		return "", err
	}
	return dest, os.Remove(path)
}

func (s *Store) Backup(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(s.Dir, "backups", time.Now().UTC().Format("20060102-150405"), strings.TrimPrefix(filepath.Clean(path), string(filepath.Separator)))
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return "", err
	}
	return dest, os.WriteFile(dest, data, 0o600)
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
