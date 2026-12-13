package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/SujalXplores/wrack/internal/snapshot"
	"github.com/SujalXplores/wrack/internal/source"
)

// sweepSources are the only sources `wrack sweep` touches: things that keep
// running and hold ports, memory or disk.
var sweepSources = map[string]bool{"ports": true, "docker": true}

func (a *App) cmdRevert(ctx context.Context, args []string) error {
	fs := a.flags("revert", "[from] [--pick] [--yes] [--dry-run] [--only sources] [--force]")
	var opt undoOpts
	fs.BoolVar(&opt.pick, "pick", false, "ask about each action one by one")
	fs.BoolVar(&opt.yes, "yes", false, "apply without asking")
	fs.BoolVar(&opt.yes, "y", false, "short for --yes")
	fs.BoolVar(&opt.dryRun, "dry-run", false, "show the plan and stop")
	fs.BoolVar(&opt.reveal, "reveal", false, "show values that look like secrets")
	fs.BoolVar(&a.Env.ForceKill, "force", false, "send SIGKILL to processes that ignore SIGTERM")
	only := fs.String("only", "", "comma-separated sources to revert, e.g. brew,files")
	pos, err := parse(fs, args, 1)
	if err != nil {
		return err
	}
	ref := "latest"
	if len(pos) == 1 {
		ref = pos[0]
	}
	return a.undo(ctx, ref, splitList(*only), "undo", opt)
}

func (a *App) cmdSweep(ctx context.Context, args []string) error {
	fs := a.flags("sweep", "[from] [--yes] [--dry-run] [--force]")
	var opt undoOpts
	fs.BoolVar(&opt.yes, "yes", false, "apply without asking")
	fs.BoolVar(&opt.yes, "y", false, "short for --yes")
	fs.BoolVar(&opt.dryRun, "dry-run", false, "show the plan and stop")
	fs.BoolVar(&opt.pick, "pick", false, "ask about each action one by one")
	fs.BoolVar(&a.Env.ForceKill, "force", false, "send SIGKILL to processes that ignore SIGTERM")
	pos, err := parse(fs, args, 1)
	if err != nil {
		return err
	}
	ref := "latest"
	if len(pos) == 1 {
		ref = pos[0]
	}
	opt.sweep = true
	return a.undo(ctx, ref, sweepSources, "sweep up", opt)
}

type undoOpts struct {
	pick, yes, dryRun, reveal, sweep bool
}

func (a *App) undo(ctx context.Context, ref string, only map[string]bool, verb string, opt undoOpts) error {
	from, err := a.load(ctx, ref, nil)
	if err != nil {
		return err
	}
	now := a.collect(ctx, "", only)
	now.ID = ""
	changes, skipped := snapshot.Diff(from, now)
	changes, skipped = filterChanges(changes, only), filterSkipped(skipped, only)
	if opt.sweep {
		changes = startedThings(changes)
	}
	o := renderOpts{reveal: opt.reveal, color: a.ColorOut}
	p := palette{o.color}
	if len(changes) == 0 {
		fmt.Fprintf(a.Stdout, "Nothing to %s since %s.\n", verb, a.refName(from))
		a.renderSkipped(a.Stdout, skipped, o)
		return nil
	}

	auto, manual := a.plan(changes)
	fmt.Fprintf(a.Stdout, "%s since %s\n\n", p.bold(counts(changes)), a.refName(from))
	if len(auto) > 0 {
		tw := tabwriter.NewWriter(a.Stdout, 0, 0, 3, ' ', 0)
		for i, act := range auto {
			fmt.Fprintf(tw, "  %d. %s\t%s\n", i+1, a.text(act.Summary, o), p.dim(a.text(act.Command, o)))
		}
		_ = tw.Flush()
	}
	if len(manual) > 0 {
		fmt.Fprintf(a.Stdout, "\n%s\n", p.yellow("Needs you:"))
		for _, act := range manual {
			fmt.Fprintf(a.Stdout, "  - %s: %s\n", a.text(act.Summary, o), act.Manual)
		}
	}
	a.renderSkipped(a.Stdout, skipped, o)
	if len(auto) == 0 || opt.dryRun {
		return nil
	}

	chosen := auto
	in := bufio.NewReader(a.Stdin)
	switch {
	case opt.yes:
	case !a.Interactive:
		fmt.Fprintln(a.Stderr, "\nNot a terminal, so nothing was changed. Rerun with --yes to apply.")
		return exitCode(2)
	case opt.pick:
		chosen = nil
		fmt.Fprintln(a.Stdout)
		for _, act := range auto {
			ans := ask(a.Stdout, in, fmt.Sprintf("%s? [y/N/q] ", a.text(act.Summary, o)))
			if ans == "q" {
				break
			}
			if ans == "y" || ans == "yes" {
				chosen = append(chosen, act)
			}
		}
	default:
		ans := ask(a.Stdout, in, fmt.Sprintf("\nApply %s? [y/N] ", plural(len(auto), "action", "actions")))
		if ans != "y" && ans != "yes" {
			fmt.Fprintln(a.Stdout, "Nothing changed.")
			return nil
		}
	}
	if len(chosen) == 0 {
		fmt.Fprintln(a.Stdout, "Nothing changed.")
		return nil
	}

	fmt.Fprintln(a.Stdout)
	failed := 0
	for _, act := range chosen {
		if err := act.Apply(ctx); err != nil {
			failed++
			fmt.Fprintf(a.Stdout, "  %s %s: %s\n", p.red("✗"), a.text(act.Summary, o), a.text(err.Error(), o))
			continue
		}
		fmt.Fprintf(a.Stdout, "  %s %s\n", p.green("✓"), a.text(act.Summary, o))
	}
	fmt.Fprintf(a.Stdout, "\n%d done", len(chosen)-failed)
	if failed > 0 {
		fmt.Fprintf(a.Stdout, ", %d failed", failed)
	}
	fmt.Fprintln(a.Stdout, ".")
	if !opt.sweep {
		fmt.Fprintf(a.Stdout, "Edited files were backed up and removed files moved under %s\n", a.Env.Tilde(a.store().Dir))
	}
	if failed > 0 {
		return exitCode(1)
	}
	return nil
}

// startedThings keeps what sweep should stop: new listeners, new
// containers, and containers that were stopped before but run now.
func startedThings(changes []snapshot.Change) []snapshot.Change {
	var out []snapshot.Change
	for _, c := range changes {
		kind, _, _ := strings.Cut(c.Key, "/")
		switch {
		case c.Source == "ports" && c.Kind == snapshot.Added:
		case c.Source == "docker" && kind == "container" && c.Kind == snapshot.Added:
		case c.Source == "docker" && kind == "container" && c.Kind == snapshot.Changed && c.After.Value == "running":
		default:
			continue
		}
		out = append(out, c)
	}
	return out
}

// plan turns changes into actions ordered so that running things stop
// before the packages behind them go, and files are edited last.
func (a *App) plan(changes []snapshot.Change) (auto, manual []source.Action) {
	srcs := a.sourceByName()
	order := map[string]int{}
	for i, s := range a.Sources {
		order[s.Name()] = i
	}
	var all []source.Action
	for _, c := range changes {
		s := srcs[c.Source]
		if s == nil {
			continue
		}
		if act := s.Undo(a.Env, c); act != nil {
			all = append(all, *act)
		}
	}
	for _, s := range a.Sources {
		if f, ok := s.(source.Finisher); ok {
			all = append(all, f.Finish(a.Env, changes)...)
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Phase != all[j].Phase {
			return all[i].Phase < all[j].Phase
		}
		return order[all[i].Source] < order[all[j].Source]
	})
	for _, act := range all {
		if act.Automatic() {
			auto = append(auto, act)
		} else {
			manual = append(manual, act)
		}
	}
	return auto, manual
}

func ask(w io.Writer, in *bufio.Reader, prompt string) string {
	fmt.Fprint(w, prompt)
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		return "q"
	}
	return strings.ToLower(strings.TrimSpace(line))
}
