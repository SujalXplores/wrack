package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SujalXplores/wrack/internal/snapshot"
	"github.com/SujalXplores/wrack/internal/source"
)

// memSource is a source backed by a map, so tests can play the agent by
// editing it between commands and check that undo puts it back.
type memSource struct {
	name    string
	mu      sync.Mutex
	items   map[string]string
	missing bool
	fail    error
}

func (m *memSource) Name() string { return m.name }

func (m *memSource) Available(*source.Env) error {
	if m.missing {
		return errors.New("not installed")
	}
	return nil
}

func (m *memSource) Collect(context.Context, *source.Env) ([]snapshot.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	var out []snapshot.Item
	for k, v := range m.items {
		out = append(out, snapshot.Item{Key: k, Value: v})
	}
	return out, nil
}

func (m *memSource) Describe(_ *source.Env, it snapshot.Item) string {
	return strings.TrimSpace(it.Key + " " + it.Value)
}

func (m *memSource) Undo(_ *source.Env, c snapshot.Change) *source.Action {
	return &source.Action{
		Source:  m.name,
		Change:  &c,
		Phase:   source.PhasePackages,
		Summary: "undo " + c.Key,
		Command: "fake undo " + c.Key,
		Apply: func(context.Context) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			if c.Kind == snapshot.Added {
				delete(m.items, c.Key)
			} else {
				m.items[c.Key] = c.Before.Value
			}
			return nil
		},
	}
}

func (m *memSource) set(k, v string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[k] = v
}

type harness struct {
	app    *App
	out    *bytes.Buffer
	errOut *bytes.Buffer
	pkgs   *memSource
	rc     *memSource
	ports  *memSource
	clock  time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	st, err := snapshot.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{
		out:    &bytes.Buffer{},
		errOut: &bytes.Buffer{},
		pkgs:   &memSource{name: "npm", items: map[string]string{"typescript": "5.6.0"}},
		rc:     &memSource{name: "files", items: map[string]string{}},
		ports:  &memSource{name: "ports", items: map[string]string{}},
		clock:  time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC),
	}
	h.app = &App{
		Stdin:   strings.NewReader(""),
		Stdout:  h.out,
		Stderr:  h.errOut,
		Env:     &source.Env{Runner: source.ExecRunner{}, Store: st, Home: "/home/me", GOOS: "linux", Getenv: func(string) string { return "" }},
		Sources: []source.Source{h.pkgs, h.rc, h.ports, &memSource{name: "launchd", missing: true}},
		Version: "test",
		Now: func() time.Time {
			h.clock = h.clock.Add(time.Second)
			return h.clock
		},
	}
	return h
}

func (h *harness) run(t *testing.T, args ...string) int {
	t.Helper()
	h.out.Reset()
	h.errOut.Reset()
	return h.app.Main(context.Background(), args)
}

func TestSnapReportRevertRoundTrip(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "snap", "-l", "claude"); code != 0 {
		t.Fatalf("snap exit %d: %s", code, h.errOut)
	}
	h.pkgs.set("vercel", "41.2.0")
	h.pkgs.set("typescript", "5.7.2")
	h.rc.set("export OPENAI_API_KEY=sk-proj-abcdefghijklmnopqrstuvwx", "")

	if code := h.run(t, "report"); code != 0 {
		t.Fatalf("report exit %d: %s", code, h.errOut)
	}
	out := h.out.String()
	for _, want := range []string{"2 added, 1 changed", `"claude"`, "+ vercel 41.2.0", "~ typescript 5.7.2  (was 5.6.0)", "sk-p****", "Undo with: wrack revert"} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "abcdefghijkl") {
		t.Errorf("secret leaked into report:\n%s", out)
	}
	if strings.Contains(out, "launchd") {
		t.Errorf("sources missing on both sides should stay quiet:\n%s", out)
	}

	if code := h.run(t, "report", "claude", "--exit-code"); code != 3 {
		t.Errorf("--exit-code with changes = %d, want 3", code)
	}

	if code := h.run(t, "revert"); code != 2 {
		t.Errorf("revert without a terminal should refuse, got %d", code)
	}
	if !strings.Contains(h.errOut.String(), "--yes") {
		t.Errorf("refusal should point at --yes: %s", h.errOut)
	}

	if code := h.run(t, "revert", "claude", "--yes"); code != 0 {
		t.Fatalf("revert exit %d: %s%s", code, h.out, h.errOut)
	}
	if !strings.Contains(h.out.String(), "3 done") {
		t.Errorf("revert output:\n%s", h.out)
	}
	h.run(t, "report", "claude")
	if !strings.Contains(h.out.String(), "Nothing changed") {
		t.Errorf("after revert:\n%s", h.out)
	}
}

func TestRevertPickAsksPerAction(t *testing.T) {
	h := newHarness(t)
	h.run(t, "snap")
	h.pkgs.set("a", "1")
	h.pkgs.set("b", "1")
	h.app.Interactive = true
	h.app.Stdin = strings.NewReader("y\nn\n")
	if code := h.run(t, "revert", "--pick"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errOut)
	}
	if _, ok := h.pkgs.items["a"]; ok {
		t.Error("a was approved but not undone")
	}
	if _, ok := h.pkgs.items["b"]; !ok {
		t.Error("b was declined but undone anyway")
	}
}

func TestRevertDeclinedChangesNothing(t *testing.T) {
	h := newHarness(t)
	h.run(t, "snap")
	h.pkgs.set("a", "1")
	h.app.Interactive = true
	h.app.Stdin = strings.NewReader("n\n")
	h.run(t, "revert")
	if _, ok := h.pkgs.items["a"]; !ok {
		t.Error("declined revert changed state")
	}
}

func TestReportJSON(t *testing.T) {
	h := newHarness(t)
	h.run(t, "snap")
	h.rc.set("export GITHUB_TOKEN=ghp_aaaaaaaaaaaaaaaaaaaaaaaaaaaa", "")
	if code := h.run(t, "report", "--json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errOut)
	}
	var rep jsonReport
	if err := json.Unmarshal(h.out.Bytes(), &rep); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, h.out)
	}
	if !rep.To.Live || len(rep.Changes) != 1 || rep.Changes[0].Change != snapshot.Added {
		t.Fatalf("report = %+v", rep)
	}
	if strings.Contains(h.out.String(), "aaaaaaaaaaaa") {
		t.Error("JSON must mask secrets too")
	}
	h.run(t, "report", "--json", "--reveal")
	if !strings.Contains(h.out.String(), "aaaaaaaaaaaa") {
		t.Error("--reveal should show the raw value")
	}
}

func TestFailedSourceIsNotComparedAndSaysWhy(t *testing.T) {
	h := newHarness(t)
	h.run(t, "snap")
	h.ports.fail = errors.New("lsof: permission denied")
	h.run(t, "report")
	if !strings.Contains(h.out.String(), "not compared: ports (lsof: permission denied)") {
		t.Errorf("output:\n%s", h.out)
	}
}

func TestSweepOnlyTouchesRunningThings(t *testing.T) {
	h := newHarness(t)
	h.run(t, "snap")
	h.pkgs.set("vercel", "41.2.0")
	h.ports.set("tcp/3000", "node")
	if code := h.run(t, "sweep", "-y"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errOut)
	}
	if _, ok := h.ports.items["tcp/3000"]; ok {
		t.Error("listener not swept")
	}
	if _, ok := h.pkgs.items["vercel"]; !ok {
		t.Error("sweep must not uninstall packages")
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	h := newHarness(t)
	h.run(t, "snap")
	h.pkgs.set("vercel", "41.2.0")
	if code := h.run(t, "revert", "--dry-run"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(h.out.String(), "fake undo vercel") {
		t.Errorf("plan not shown:\n%s", h.out)
	}
	if _, ok := h.pkgs.items["vercel"]; !ok {
		t.Error("dry run applied changes")
	}
}

func TestRunWrapsCommandAndKeepsItsExitCode(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	h := newHarness(t)
	code := h.run(t, "run", "-l", "agent", "--", "sh", "-c", "exit 4")
	if code != 4 {
		t.Fatalf("exit = %d, want 4; stderr:\n%s", code, h.errOut)
	}
	entries, _ := h.app.store().List()
	if len(entries) != 2 || entries[0].Label != "agent" || entries[1].Label != "agent-after" {
		t.Fatalf("snapshots = %+v", entries)
	}
	if !strings.Contains(h.errOut.String(), "Nothing changed") {
		t.Errorf("stderr:\n%s", h.errOut)
	}
}

func TestUsageErrors(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "bogus"); code != 2 {
		t.Errorf("unknown command = %d", code)
	}
	if code := h.run(t, "report", "a", "b", "c"); code != 2 {
		t.Errorf("too many args = %d", code)
	}
	if code := h.run(t, "report"); code != 1 || !strings.Contains(h.errOut.String(), "wrack snap") {
		t.Errorf("report with no snapshots = %d: %s", code, h.errOut)
	}
	if code := h.run(t, "report", "now"); code != 1 {
		t.Errorf("report from now = %d", code)
	}
	if code := h.run(t, "run"); code != 2 {
		t.Errorf("run without a command = %d", code)
	}
	if code := h.run(t, "version"); code != 0 || strings.TrimSpace(h.out.String()) != "wrack test" {
		t.Errorf("version = %d %q", code, h.out)
	}
}

func TestFlagsAfterPositionals(t *testing.T) {
	h := newHarness(t)
	h.run(t, "snap", "-l", "x")
	if code := h.run(t, "report", "x", "--json"); code != 0 || !json.Valid(h.out.Bytes()) {
		t.Errorf("flags after a positional should parse: %d\n%s", code, h.out)
	}
}

func TestListAndPrune(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < 3; i++ {
		h.run(t, "snap")
	}
	h.run(t, "list")
	if lines := strings.Count(h.out.String(), "\n"); lines != 4 {
		t.Errorf("list:\n%s", h.out)
	}
	h.run(t, "prune", "--keep", "1")
	if !strings.Contains(h.out.String(), "Removed 2 snapshots") {
		t.Errorf("prune: %s", h.out)
	}
}

func TestBrewDependenciesFoldIntoACount(t *testing.T) {
	h := newHarness(t)
	h.app.Sources = []source.Source{source.Brew{}}
	dep := map[string]string{"dep": "true"}
	changes := []snapshot.Change{
		{Kind: snapshot.Added, Source: "brew", Key: "formula/redis", After: &snapshot.Item{Key: "formula/redis", Value: "7.4.2"}},
		{Kind: snapshot.Added, Source: "brew", Key: "formula/openssl@3", After: &snapshot.Item{Key: "formula/openssl@3", Value: "3.4.0", Attrs: dep}},
		{Kind: snapshot.Added, Source: "brew", Key: "formula/ca-certificates", After: &snapshot.Item{Key: "formula/ca-certificates", Value: "2024", Attrs: dep}},
	}
	var buf bytes.Buffer
	h.app.renderChanges(&buf, changes, renderOpts{})
	got := buf.String()
	if !strings.Contains(got, "+ redis 7.4.2") || !strings.Contains(got, "+ 2 dependencies (--all to list)") || strings.Contains(got, "openssl") {
		t.Errorf("folded:\n%s", got)
	}
	buf.Reset()
	h.app.renderChanges(&buf, changes, renderOpts{all: true})
	if !strings.Contains(buf.String(), "openssl@3 3.4.0  (dependency)") {
		t.Errorf("--all:\n%s", buf.String())
	}
}

func TestRunWithMissingCommandTakesNoSnapshot(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "run", "--", "definitely-not-a-real-command-wrack"); code != 1 {
		t.Fatalf("exit = %d", code)
	}
	if entries, _ := h.app.store().List(); len(entries) != 0 {
		t.Errorf("snapshots taken for a command that can't start: %d", len(entries))
	}
}

func TestCompletionScriptsKnowEveryFlag(t *testing.T) {
	h := newHarness(t)
	flagLine := regexp.MustCompile(`(?m)^\s+-([a-z][a-z-]+)`)
	for cmd, listed := range commandFlags {
		h.run(t, cmd, "-h")
		want := map[string]bool{}
		for _, f := range listed {
			want[f] = true
		}
		for _, m := range flagLine.FindAllStringSubmatch(h.errOut.String(), -1) {
			if !want["--"+m[1]] {
				t.Errorf("%s: flag --%s missing from completions", cmd, m[1])
			}
		}
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		if code := h.run(t, "completion", shell); code != 0 || !strings.Contains(h.out.String(), "wrack") {
			t.Errorf("completion %s = %d", shell, code)
		}
		if bin, err := exec.LookPath(shell); err == nil && shell != "fish" {
			cmd := exec.Command(bin, "-n")
			cmd.Stdin = strings.NewReader(h.out.String())
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s script has a syntax error: %v\n%s", shell, err, out)
			}
		}
	}
	if code := h.run(t, "completion", "powershell"); code != 1 {
		t.Errorf("unknown shell = %d", code)
	}
}
