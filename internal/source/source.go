// Package source holds the collectors that record one slice of machine state
// each, and the knowledge of how to put that slice back.
package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

type Runner interface {
	Run(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error)
	LookPath(name string) (string, error)
}

type Env struct {
	Runner Runner
	Store  *snapshot.Store
	Home   string
	GOOS   string
	UID    int
	Getenv func(string) string
	// ForceKill lets stopping a process fall back to SIGKILL.
	ForceKill bool
}

func (e *Env) has(bin string) bool {
	_, err := e.Runner.LookPath(bin)
	return err == nil
}

func (e *Env) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return e.Runner.Run(ctx, nil, name, args...)
}

func (e *Env) Tilde(p string) string {
	if e.Home != "" && (p == e.Home || strings.HasPrefix(p, e.Home+string(filepath.Separator))) {
		return "~" + strings.TrimPrefix(p, e.Home)
	}
	return p
}

type Source interface {
	Name() string
	Available(env *Env) error
	Collect(ctx context.Context, env *Env) ([]snapshot.Item, error)
	Describe(env *Env, it snapshot.Item) string
	// Undo returns nil when a change needs no action of its own, for example
	// a dependency that a Finisher handles in bulk.
	Undo(env *Env, c snapshot.Change) *Action
}

// Finisher adds actions that only make sense once all per-change actions are
// planned.
type Finisher interface {
	Finish(env *Env, changes []snapshot.Change) []Action
}

type Phase int

const (
	PhaseStop Phase = iota + 1
	PhaseServices
	PhaseTaps
	PhasePackages
	PhaseCleanup
	PhaseFiles
)

type Action struct {
	Source  string
	Change  *snapshot.Change
	Phase   Phase
	Summary string
	Command string
	Manual  string
	Apply   func(ctx context.Context) error
}

func (a Action) Automatic() bool { return a.Manual == "" && a.Apply != nil }

func manual(src string, c snapshot.Change, summary, why string) *Action {
	return &Action{Source: src, Change: &c, Summary: summary, Manual: why}
}

func command(env *Env, src string, c snapshot.Change, phase Phase, summary string, name string, args ...string) *Action {
	return &Action{
		Source:  src,
		Change:  &c,
		Phase:   phase,
		Summary: summary,
		Command: shellJoin(append([]string{name}, args...)),
		Apply: func(ctx context.Context) error {
			_, err := env.Runner.Run(ctx, nil, name, args...)
			return err
		},
	}
}

func shellJoin(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n'\"$`\\|&;<>()*?[]{}~#!") {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		} else {
			out[i] = a
		}
	}
	return strings.Join(out, " ")
}

type ExecRunner struct{}

// quietEnv stops tools from doing slow or noisy extra work while wrack reads
// their state.
var quietEnv = []string{
	"HOMEBREW_NO_AUTO_UPDATE=1",
	"HOMEBREW_NO_ENV_HINTS=1",
	"HOMEBREW_NO_INSTALL_CLEANUP=1",
	"NO_COLOR=1",
	"NPM_CONFIG_UPDATE_NOTIFIER=false",
	"PIPX_DEFAULT_PYTHON_WARNING=0",
}

func (ExecRunner) Run(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), quietEnv...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = msg[:i]
		}
		if msg == "" {
			return stdout.Bytes(), fmt.Errorf("%s: %w", name, err)
		}
		return stdout.Bytes(), fmt.Errorf("%s: %s", name, msg)
	}
	return stdout.Bytes(), nil
}

func (ExecRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

var errMissing = errors.New("not installed")

// ErrUnavailable marks a collection that could not run for an expected
// reason, such as the Docker daemon being stopped. It is reported like a
// missing tool rather than a failure.
var ErrUnavailable = errors.New("unavailable")

func unavailable(reason string) error { return fmt.Errorf("%w: %s", ErrUnavailable, reason) }

func needBinary(env *Env, bins ...string) error {
	for _, b := range bins {
		if !env.has(b) {
			return fmt.Errorf("%s %w", b, errMissing)
		}
	}
	return nil
}

func needOS(env *Env, goos string) error {
	if env.GOOS != goos {
		return fmt.Errorf("only on %s", goos)
	}
	return nil
}

// All returns every source in the order reports list them.
func All() []Source {
	return []Source{
		Brew{},
		JSPackages{Tool: "npm"},
		JSPackages{Tool: "pnpm"},
		Bun{},
		Pipx{},
		UVTools{},
		Cargo{},
		Bins{},
		Launchd{},
		Systemd{},
		Crontab{},
		Files{},
		GitConfig{},
		Ports{},
		Docker{},
	}
}

func lines(b []byte) []string {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
