package source

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

type reply struct {
	out string
	err error
}

type fakeRunner struct {
	mu      sync.Mutex
	replies map[string]reply
	bins    map[string]bool
	calls   []string
	stdin   map[string]string
}

func newFake() *fakeRunner {
	return &fakeRunner{replies: map[string]reply{}, bins: map[string]bool{}, stdin: map[string]string{}}
}

func (f *fakeRunner) on(cmd, out string) *fakeRunner {
	f.replies[cmd] = reply{out: out}
	f.bins[strings.Fields(cmd)[0]] = true
	return f
}

func (f *fakeRunner) fail(cmd, msg string) *fakeRunner {
	f.replies[cmd] = reply{err: errors.New(msg)}
	f.bins[strings.Fields(cmd)[0]] = true
	return f
}

func (f *fakeRunner) Run(_ context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
	cmd := strings.Join(append([]string{name}, args...), " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, cmd)
	if stdin != nil {
		f.stdin[cmd] = string(stdin)
	}
	r, ok := f.replies[cmd]
	if !ok {
		return nil, nil
	}
	return []byte(r.out), r.err
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.bins[name] {
		return "/usr/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (f *fakeRunner) called(cmd string) bool {
	for _, c := range f.calls {
		if c == cmd {
			return true
		}
	}
	return false
}

func testEnv(t *testing.T, r Runner, goos string) *Env {
	t.Helper()
	st, err := snapshot.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &Env{Runner: r, Store: st, Home: t.TempDir(), GOOS: goos, UID: 501, Getenv: func(string) string { return "" }}
}

func added(src, key string, it snapshot.Item) snapshot.Change {
	it.Source, it.Key = src, key
	return snapshot.Change{Kind: snapshot.Added, Source: src, Key: key, After: &it}
}

func removed(src, key string, it snapshot.Item) snapshot.Change {
	it.Source, it.Key = src, key
	return snapshot.Change{Kind: snapshot.Removed, Source: src, Key: key, Before: &it}
}

func diffOf(t *testing.T, src string, before, after []snapshot.Item) []snapshot.Change {
	t.Helper()
	a, b := &snapshot.Snapshot{}, &snapshot.Snapshot{}
	a.Add(src, before, nil)
	b.Add(src, after, nil)
	ch, _ := snapshot.Diff(a, b)
	return ch
}
