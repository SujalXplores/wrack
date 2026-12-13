// Package snapshot defines what wrack records about a machine and how two
// recordings are compared.
package snapshot

import (
	"maps"
	"sort"
	"time"
)

type Item struct {
	Source string            `json:"source"`
	Key    string            `json:"key"`
	Value  string            `json:"value,omitempty"`
	Attrs  map[string]string `json:"attrs,omitempty"`
}

func (i Item) Attr(name string) string {
	if i.Attrs == nil {
		return ""
	}
	return i.Attrs[name]
}

type SourceStatus struct {
	OK      bool   `json:"ok"`
	Missing bool   `json:"missing,omitempty"`
	Error   string `json:"error,omitempty"`
	Items   int    `json:"items"`
}

type Snapshot struct {
	ID        string                  `json:"id"`
	Label     string                  `json:"label,omitempty"`
	CreatedAt time.Time               `json:"created_at"`
	Host      string                  `json:"host"`
	OS        string                  `json:"os"`
	Version   string                  `json:"wrack_version"`
	Sources   map[string]SourceStatus `json:"sources"`
	Items     []Item                  `json:"items"`
}

func (s *Snapshot) Add(source string, items []Item, err error) {
	if s.Sources == nil {
		s.Sources = map[string]SourceStatus{}
	}
	if err != nil {
		s.Sources[source] = SourceStatus{Error: err.Error()}
		return
	}
	for i := range items {
		items[i].Source = source
	}
	s.Sources[source] = SourceStatus{OK: true, Items: len(items)}
	s.Items = append(s.Items, items...)
}

// AddMissing records a source that does not apply to this machine, such as
// launchd on Linux or brew when it is not installed.
func (s *Snapshot) AddMissing(source, reason string) {
	if s.Sources == nil {
		s.Sources = map[string]SourceStatus{}
	}
	s.Sources[source] = SourceStatus{Missing: true, Error: reason}
}

func (s *Snapshot) Sort() {
	sort.SliceStable(s.Items, func(a, b int) bool {
		if s.Items[a].Source != s.Items[b].Source {
			return s.Items[a].Source < s.Items[b].Source
		}
		return s.Items[a].Key < s.Items[b].Key
	})
}

type Kind string

const (
	Added   Kind = "added"
	Removed Kind = "removed"
	Changed Kind = "changed"
)

type Change struct {
	Kind   Kind   `json:"change"`
	Source string `json:"source"`
	Key    string `json:"key"`
	Before *Item  `json:"before,omitempty"`
	After  *Item  `json:"after,omitempty"`
}

// Current is the item as it exists now: After for added and changed, Before
// for removed.
func (c Change) Current() Item {
	if c.After != nil {
		return *c.After
	}
	return *c.Before
}

type Skipped struct {
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// Diff compares two snapshots. A source is only compared when it was
// collected successfully in both; otherwise a failed collection would show up
// as everything being added or removed.
func Diff(from, to *Snapshot) ([]Change, []Skipped) {
	var skipped []Skipped
	usable := map[string]bool{}
	names := map[string]bool{}
	for n := range from.Sources {
		names[n] = true
	}
	for n := range to.Sources {
		names[n] = true
	}
	for _, n := range sortedKeys(names) {
		a, inA := from.Sources[n]
		b, inB := to.Sources[n]
		switch {
		case a.Missing && b.Missing:
		case !inA:
			skipped = append(skipped, Skipped{n, "not in the earlier snapshot"})
		case !inB:
			skipped = append(skipped, Skipped{n, "not in the later snapshot"})
		case a.Missing:
			skipped = append(skipped, Skipped{n, "unavailable in the earlier snapshot: " + a.Error})
		case b.Missing:
			skipped = append(skipped, Skipped{n, "unavailable now: " + b.Error})
		case !a.OK:
			skipped = append(skipped, Skipped{n, a.Error})
		case !b.OK:
			skipped = append(skipped, Skipped{n, b.Error})
		default:
			usable[n] = true
		}
	}

	before := index(from, usable)
	after := index(to, usable)
	var changes []Change
	for id, b := range after {
		a, ok := before[id]
		switch {
		case !ok:
			changes = append(changes, Change{Kind: Added, Source: b.Source, Key: b.Key, After: ptr(b)})
		case a.Value != b.Value:
			changes = append(changes, Change{Kind: Changed, Source: b.Source, Key: b.Key, Before: ptr(a), After: ptr(b)})
		}
	}
	for id, a := range before {
		if _, ok := after[id]; !ok {
			changes = append(changes, Change{Kind: Removed, Source: a.Source, Key: a.Key, Before: ptr(a)})
		}
	}
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].Source != changes[j].Source {
			return changes[i].Source < changes[j].Source
		}
		return changes[i].Key < changes[j].Key
	})
	return changes, skipped
}

func index(s *Snapshot, usable map[string]bool) map[string]Item {
	m := make(map[string]Item, len(s.Items))
	for _, it := range s.Items {
		if usable[it.Source] {
			m[it.Source+"\x00"+it.Key] = it
		}
	}
	return m
}

func ptr(i Item) *Item {
	c := i
	c.Attrs = maps.Clone(i.Attrs)
	return &c
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
