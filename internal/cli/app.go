// Package cli implements the wrack command line.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/SujalXplores/wrack/internal/snapshot"
	"github.com/SujalXplores/wrack/internal/source"
)

type App struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Env         *source.Env
	Sources     []source.Source
	Version     string
	Hostname    string
	Now         func() time.Time
	Interactive bool
	ColorOut    bool
	ColorErr    bool
}

const usage = `wrack shows what an agent left behind on your machine, and puts it back.

Usage:
  wrack run [-l label] -- <command> [args...]  snapshot, run the command, report what changed
  wrack snap [-l label]                        record machine state now
  wrack report [from] [to]                     show what changed (default: latest snapshot → now)
  wrack revert [from]                          undo what changed since a snapshot
  wrack sweep [from]                           stop listeners and containers started since a snapshot
  wrack list                                   list snapshots
  wrack prune [--keep N]                       delete old snapshots (keeps 20 by default)
  wrack sources                                show what wrack can record on this machine
  wrack completion bash|zsh|fish               print a shell completion script
  wrack version                                print the version

A snapshot ref is "latest" (the default), a label, an ID or ID prefix, or "now".
Run "wrack <command> -h" for a command's flags.
`

var errUsage = errors.New("usage")

func (a *App) Main(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.Stderr, usage)
		return 2
	}
	cmds := map[string]func(context.Context, []string) error{
		"run":        a.cmdRun,
		"snap":       a.cmdSnap,
		"report":     a.cmdReport,
		"diff":       a.cmdReport,
		"revert":     a.cmdRevert,
		"sweep":      a.cmdSweep,
		"list":       a.cmdList,
		"ls":         a.cmdList,
		"prune":      a.cmdPrune,
		"sources":    a.cmdSources,
		"completion": a.cmdCompletion,
	}
	name := args[0]
	switch name {
	case "-h", "--help", "help":
		fmt.Fprint(a.Stdout, usage)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintln(a.Stdout, "wrack", a.Version)
		return 0
	}
	cmd, ok := cmds[name]
	if !ok {
		fmt.Fprintf(a.Stderr, "wrack: unknown command %q\n\n%s", name, usage)
		return 2
	}
	err := cmd(ctx, args[1:])
	var exit exitCode
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return int(exit)
	case errors.Is(err, errUsage), errors.Is(err, flag.ErrHelp):
		return 2
	default:
		fmt.Fprintln(a.Stderr, "wrack:", err)
		return 1
	}
}

// exitCode ends a command with a specific status and no error message.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

func (a *App) flags(name, synopsis string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(a.Stderr, "Usage: wrack %s %s\n", name, synopsis)
		hasFlags := false
		fs.VisitAll(func(*flag.Flag) { hasFlags = true })
		if hasFlags {
			fmt.Fprintln(a.Stderr, "\nFlags:")
			fs.PrintDefaults()
		}
	}
	return fs
}

// parse lets flags appear before or after positional arguments, which the
// standard flag package does not allow on its own.
func parse(fs *flag.FlagSet, args []string, maxPositional int) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
	if len(pos) > maxPositional {
		fs.Usage()
		return nil, errUsage
	}
	return pos, nil
}

func (a *App) store() *snapshot.Store { return a.Env.Store }

func (a *App) sourceByName() map[string]source.Source {
	m := map[string]source.Source{}
	for _, s := range a.Sources {
		m[s.Name()] = s
	}
	return m
}

func splitList(s string) map[string]bool {
	if s == "" {
		return nil
	}
	m := map[string]bool{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			m[p] = true
		}
	}
	return m
}

func IsTerminal(f *os.File) bool { return isatty(f) }

func ColorWanted(f *os.File) bool {
	return IsTerminal(f) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}
