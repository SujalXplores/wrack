package snapshot

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func snap(sources map[string]SourceStatus, items ...Item) *Snapshot {
	return &Snapshot{Sources: sources, Items: items}
}

func ok(names ...string) map[string]SourceStatus {
	m := map[string]SourceStatus{}
	for _, n := range names {
		m[n] = SourceStatus{OK: true}
	}
	return m
}

func TestDiffKinds(t *testing.T) {
	from := snap(ok("brew"),
		Item{Source: "brew", Key: "formula/jq", Value: "1.7"},
		Item{Source: "brew", Key: "formula/wget", Value: "1.24"},
	)
	to := snap(ok("brew"),
		Item{Source: "brew", Key: "formula/jq", Value: "1.8"},
		Item{Source: "brew", Key: "formula/redis", Value: "7.4"},
	)
	changes, skipped := Diff(from, to)
	if len(skipped) != 0 {
		t.Fatalf("unexpected skipped: %v", skipped)
	}
	want := []struct {
		kind Kind
		key  string
	}{{Changed, "formula/jq"}, {Added, "formula/redis"}, {Removed, "formula/wget"}}
	if len(changes) != len(want) {
		t.Fatalf("got %d changes, want %d: %+v", len(changes), len(want), changes)
	}
	for i, w := range want {
		if changes[i].Kind != w.kind || changes[i].Key != w.key {
			t.Errorf("change %d = %s %s, want %s %s", i, changes[i].Kind, changes[i].Key, w.kind, w.key)
		}
	}
	if changes[0].Before.Value != "1.7" || changes[0].After.Value != "1.8" {
		t.Errorf("changed values not carried: %+v", changes[0])
	}
}

func TestDiffSkipsSourcesThatFailed(t *testing.T) {
	from := snap(map[string]SourceStatus{"docker": {Error: "daemon not running"}, "npm": {OK: true}},
		Item{Source: "npm", Key: "typescript", Value: "5.6.0"},
	)
	to := snap(ok("docker", "npm"),
		Item{Source: "docker", Key: "container/pg", Value: "postgres:17"},
		Item{Source: "npm", Key: "typescript", Value: "5.6.0"},
	)
	changes, skipped := Diff(from, to)
	if len(changes) != 0 {
		t.Fatalf("a failed source must not produce changes, got %+v", changes)
	}
	if len(skipped) != 1 || skipped[0].Source != "docker" || skipped[0].Reason != "daemon not running" {
		t.Fatalf("skipped = %+v", skipped)
	}
}

func TestDiffAttrsDoNotLeakBetweenChanges(t *testing.T) {
	from := snap(ok("ports"))
	to := snap(ok("ports"), Item{Source: "ports", Key: "tcp/3000", Value: "node", Attrs: map[string]string{"pid": "1"}})
	changes, _ := Diff(from, to)
	changes[0].After.Attrs["pid"] = "2"
	if to.Items[0].Attrs["pid"] != "1" {
		t.Fatal("diff must copy attrs, not alias them")
	}
}

func TestStoreRoundTripAndResolve(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Resolve("latest"); !errors.Is(err, ErrNoSnapshots) {
		t.Fatalf("empty store: got %v", err)
	}
	base := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	for i, label := range []string{"claude", "", "claude"} {
		s := &Snapshot{ID: NewID(base.Add(time.Duration(i) * time.Minute)), Label: label, CreatedAt: base.Add(time.Duration(i) * time.Minute)}
		s.Add("npm", []Item{{Key: "x", Value: "1"}}, nil)
		if err := st.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := st.List()
	if err != nil || len(entries) != 3 {
		t.Fatalf("list = %v, %v", entries, err)
	}
	latest, _ := st.Resolve("latest")
	if latest != entries[2].ID {
		t.Errorf("latest = %s", latest)
	}
	byLabel, _ := st.Resolve("claude")
	if byLabel != entries[2].ID {
		t.Errorf("label should resolve to newest match, got %s", byLabel)
	}
	byPrefix, err := st.Resolve(entries[1].ID[:15])
	if err != nil || byPrefix != entries[1].ID {
		t.Errorf("prefix resolve = %q, %v", byPrefix, err)
	}
	if _, err := st.Resolve("20261213"); err == nil {
		t.Error("ambiguous prefix should fail")
	}
	loaded, err := st.Load(entries[0].ID)
	if err != nil || loaded.Items[0].Source != "npm" {
		t.Fatalf("load = %+v, %v", loaded, err)
	}
	info, _ := os.Stat(filepath.Join(st.Dir, "snapshots", entries[0].ID+".json"))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("snapshot mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestPruneCollectsUnreferencedBlobs(t *testing.T) {
	st, _ := Open(t.TempDir())
	used, _ := st.PutBlob([]byte("kept"))
	orphan, _ := st.PutBlob([]byte("dropped"))
	s := &Snapshot{ID: "a", CreatedAt: time.Now()}
	s.Add("launchd", []Item{{Key: "x.plist", Attrs: map[string]string{"blob": used}}}, nil)
	_ = st.Save(s)
	if _, err := st.Prune(5); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Blob(used); err != nil {
		t.Errorf("referenced blob removed: %v", err)
	}
	if _, err := st.Blob(orphan); err == nil {
		t.Error("orphan blob kept")
	}
	if _, err := st.Blob("../etc/passwd"); err == nil {
		t.Error("blob ids must not escape the store")
	}
}

func TestStashMovesFileIntoTrash(t *testing.T) {
	st, _ := Open(t.TempDir())
	f := filepath.Join(t.TempDir(), "agent.plist")
	_ = os.WriteFile(f, []byte("x"), 0o644)
	dest, err := st.Stash(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Error("original still present")
	}
	if b, _ := os.ReadFile(dest); string(b) != "x" {
		t.Error("stashed content lost")
	}
}

func TestDiffIgnoresSourcesMissingOnBothSides(t *testing.T) {
	from, to := &Snapshot{}, &Snapshot{}
	from.AddMissing("launchd", "only on darwin")
	to.AddMissing("launchd", "only on darwin")
	from.AddMissing("brew", "brew not installed")
	to.Add("brew", []Item{{Key: "formula/jq"}}, nil)
	_, skipped := Diff(from, to)
	if len(skipped) != 1 || skipped[0].Source != "brew" {
		t.Fatalf("skipped = %+v", skipped)
	}
}
