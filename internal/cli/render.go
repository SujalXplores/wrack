package cli

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SujalXplores/wrack/internal/mask"
	"github.com/SujalXplores/wrack/internal/snapshot"
	"github.com/SujalXplores/wrack/internal/source"
)

type palette struct{ on bool }

func (p palette) wrap(code, s string) string {
	if !p.on {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (p palette) green(s string) string  { return p.wrap("32", s) }
func (p palette) red(s string) string    { return p.wrap("31", s) }
func (p palette) yellow(s string) string { return p.wrap("33", s) }
func (p palette) bold(s string) string   { return p.wrap("1", s) }
func (p palette) dim(s string) string    { return p.wrap("2", s) }

type renderOpts struct {
	reveal bool
	all    bool
	color  bool
}

func (a *App) text(s string, o renderOpts) string {
	if o.reveal {
		return s
	}
	return mask.Text(s)
}

func (a *App) describe(c snapshot.Change, o renderOpts) string {
	src := a.sourceByName()[c.Source]
	var s string
	switch {
	case src == nil:
		s = c.Key
	case c.Kind == snapshot.Changed:
		s = source.DescribeChange(src, a.Env, c)
	default:
		s = src.Describe(a.Env, c.Current())
	}
	return a.text(s, o)
}

func symbol(p palette, k snapshot.Kind) string {
	switch k {
	case snapshot.Added:
		return p.green("+")
	case snapshot.Removed:
		return p.red("-")
	default:
		return p.yellow("~")
	}
}

// reportOrder only affects presentation, not the diff consumed by revert.
func reportOrder(changes []snapshot.Change) []snapshot.Change {
	ordered := slices.Clone(changes)
	slices.SortStableFunc(ordered, func(a, b snapshot.Change) int {
		if bySource := strings.Compare(a.Source, b.Source); bySource != 0 {
			return bySource
		}
		if a.Source != "ports" {
			return 0
		}
		aPort, aOK := reportPort(a.Key)
		bPort, bOK := reportPort(b.Key)
		if aOK != bOK {
			if aOK {
				return -1
			}
			return 1
		}
		if aOK && aPort != bPort {
			return cmp.Compare(aPort, bPort)
		}
		return strings.Compare(a.Key, b.Key)
	})
	return ordered
}

func reportPort(key string) (uint64, bool) {
	port, ok := strings.CutPrefix(key, "tcp/")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return n, err == nil
}

// renderChanges prints changes grouped by source in the order sources are
// registered. Shell file lines are grouped under their file, and Homebrew
// dependencies are folded into a count unless --all is set.
func (a *App) renderChanges(w io.Writer, changes []snapshot.Change, o renderOpts) {
	p := palette{o.color}
	bySource := map[string][]snapshot.Change{}
	for _, c := range changes {
		bySource[c.Source] = append(bySource[c.Source], c)
	}
	order := make([]string, 0, len(a.Sources))
	for _, s := range a.Sources {
		order = append(order, s.Name())
	}
	for name := range bySource {
		if a.sourceByName()[name] == nil {
			order = append(order, name)
		}
	}
	for _, name := range order {
		cs := bySource[name]
		if len(cs) == 0 {
			continue
		}
		fmt.Fprintln(w, p.bold(name))
		switch name {
		case "files":
			a.renderFiles(w, cs, o, p)
		default:
			deps := map[snapshot.Kind]int{}
			for _, c := range cs {
				if name == "brew" && !o.all && c.Current().Attr("dep") == "true" {
					deps[c.Kind]++
					continue
				}
				line := fmt.Sprintf("  %s %s", symbol(p, c.Kind), a.describe(c, o))
				if name == "ports" && c.Kind == snapshot.Added && c.After.Attr("detached") == "true" {
					line = strings.TrimSuffix(line, "  detached") + "  " + p.yellow("detached")
				}
				fmt.Fprintln(w, line)
			}
			for _, k := range []snapshot.Kind{snapshot.Added, snapshot.Removed, snapshot.Changed} {
				if n := deps[k]; n > 0 {
					what := plural(n, "dependency", "dependencies")
					if k == snapshot.Changed {
						what += " upgraded"
					}
					fmt.Fprintf(w, "  %s %s\n", symbol(p, k), p.dim(what+" (--all to list)"))
				}
			}
		}
	}
}

func (a *App) renderFiles(w io.Writer, cs []snapshot.Change, o renderOpts, p palette) {
	var paths []string
	byPath := map[string][]snapshot.Change{}
	for _, c := range cs {
		path := c.Current().Attr("path")
		if _, seen := byPath[path]; !seen {
			paths = append(paths, path)
		}
		byPath[path] = append(byPath[path], c)
	}
	for _, path := range paths {
		fmt.Fprintf(w, "  %s\n", a.Env.Tilde(path))
		for _, c := range byPath[path] {
			fmt.Fprintf(w, "    %s %s\n", symbol(p, c.Kind), a.describe(c, o))
		}
	}
}

func (a *App) renderSkipped(w io.Writer, skipped []snapshot.Skipped, o renderOpts) {
	if len(skipped) == 0 {
		return
	}
	p := palette{o.color}
	fmt.Fprintln(w)
	for _, s := range skipped {
		reason, _, _ := strings.Cut(s.Reason, "; ")
		fmt.Fprintln(w, p.dim(fmt.Sprintf("not compared: %s (%s)", s.Source, reason)))
	}
}

func counts(changes []snapshot.Change) string {
	var add, rem, chg int
	for _, c := range changes {
		switch c.Kind {
		case snapshot.Added:
			add++
		case snapshot.Removed:
			rem++
		default:
			chg++
		}
	}
	var parts []string
	if add > 0 {
		parts = append(parts, fmt.Sprintf("%d added", add))
	}
	if rem > 0 {
		parts = append(parts, fmt.Sprintf("%d removed", rem))
	}
	if chg > 0 {
		parts = append(parts, fmt.Sprintf("%d changed", chg))
	}
	return strings.Join(parts, ", ")
}

func (a *App) refName(s *snapshot.Snapshot) string {
	if s.ID == "" {
		return "now"
	}
	name := s.ID
	if s.Label != "" {
		name = fmt.Sprintf("%q", s.Label)
	}
	return name + " (" + ago(a.Now(), s.CreatedAt) + ")"
}

func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d.Minutes()), "minute", "minutes") + " ago"
	case d < 24*time.Hour:
		return plural(int(d.Hours()), "hour", "hours") + " ago"
	case d < 7*24*time.Hour:
		return plural(int(d.Hours()/24), "day", "days") + " ago"
	default:
		return t.Local().Format("Jan 2 15:04")
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
