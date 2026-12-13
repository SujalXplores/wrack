package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/SujalXplores/wrack/internal/snapshot"
	"github.com/SujalXplores/wrack/internal/source"
)

const sourceTimeout = 2 * time.Minute

func (a *App) collect(ctx context.Context, label string, only map[string]bool) *snapshot.Snapshot {
	now := a.Now()
	snap := &snapshot.Snapshot{
		ID:        snapshot.NewID(now),
		Label:     label,
		CreatedAt: now,
		Host:      a.Hostname,
		OS:        a.Env.GOOS,
		Version:   a.Version,
		Sources:   map[string]snapshot.SourceStatus{},
	}
	type result struct {
		name    string
		items   []snapshot.Item
		err     error
		missing string
	}
	results := make([]result, len(a.Sources))
	var wg sync.WaitGroup
	for i, s := range a.Sources {
		if only != nil && !only[s.Name()] {
			continue
		}
		wg.Add(1)
		go func(i int, s source.Source) {
			defer wg.Done()
			r := result{name: s.Name()}
			defer func() {
				if p := recover(); p != nil {
					r.err = fmt.Errorf("collector crashed: %v", p)
				}
				results[i] = r
			}()
			if err := s.Available(a.Env); err != nil {
				r.missing = err.Error()
				return
			}
			cctx, cancel := context.WithTimeout(ctx, sourceTimeout)
			defer cancel()
			r.items, r.err = s.Collect(cctx, a.Env)
		}(i, s)
	}
	wg.Wait()
	for _, r := range results {
		switch {
		case r.name == "":
		case r.missing != "":
			snap.AddMissing(r.name, r.missing)
		case errors.Is(r.err, source.ErrUnavailable):
			snap.AddMissing(r.name, strings.TrimPrefix(r.err.Error(), source.ErrUnavailable.Error()+": "))
		default:
			snap.Add(r.name, r.items, r.err)
		}
	}
	snap.Sort()
	return snap
}

// load resolves a ref to a snapshot. "now" records live state without
// saving it.
func (a *App) load(ctx context.Context, ref string, only map[string]bool) (*snapshot.Snapshot, error) {
	if ref == "now" {
		live := a.collect(ctx, "", only)
		live.ID = ""
		return live, nil
	}
	id, err := a.store().Resolve(ref)
	if err != nil {
		return nil, err
	}
	return a.store().Load(id)
}

func filterChanges(changes []snapshot.Change, only map[string]bool) []snapshot.Change {
	if only == nil {
		return changes
	}
	var out []snapshot.Change
	for _, c := range changes {
		if only[c.Source] {
			out = append(out, c)
		}
	}
	return out
}

func filterSkipped(skipped []snapshot.Skipped, only map[string]bool) []snapshot.Skipped {
	if only == nil {
		return skipped
	}
	var out []snapshot.Skipped
	for _, s := range skipped {
		if only[s.Source] {
			out = append(out, s)
		}
	}
	return out
}
