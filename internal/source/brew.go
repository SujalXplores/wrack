package source

import (
	"context"
	"fmt"
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

type Brew struct{}

func (Brew) Name() string { return "brew" }

func (Brew) Available(env *Env) error { return needBinary(env, "brew") }

func (Brew) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	out, err := env.run(ctx, "brew", "list", "--formula", "--versions")
	if err != nil {
		return nil, err
	}
	deps := map[string]bool{}
	if d, err := env.run(ctx, "brew", "list", "--formula", "--installed-as-dependency"); err == nil {
		for _, l := range lines(d) {
			deps[strings.TrimSpace(l)] = true
		}
	}
	items := parseBrewVersions(out, "formula", deps)

	if env.GOOS == "darwin" {
		casks, err := env.run(ctx, "brew", "list", "--cask", "--versions")
		if err != nil {
			return nil, err
		}
		items = append(items, parseBrewVersions(casks, "cask", nil)...)
	}

	taps, err := env.run(ctx, "brew", "tap")
	if err != nil {
		return nil, err
	}
	for _, t := range lines(taps) {
		items = append(items, snapshot.Item{Key: "tap/" + strings.TrimSpace(t)})
	}
	return items, nil
}

func parseBrewVersions(out []byte, kind string, deps map[string]bool) []snapshot.Item {
	var items []snapshot.Item
	for _, l := range lines(out) {
		f := strings.Fields(l)
		it := snapshot.Item{Key: kind + "/" + f[0], Value: strings.Join(f[1:], " ")}
		if deps[f[0]] {
			it.Attrs = map[string]string{"dep": "true"}
		}
		items = append(items, it)
	}
	return items
}

func brewKind(key string) (kind, name string) {
	kind, name, _ = strings.Cut(key, "/")
	return kind, name
}

func (Brew) Describe(_ *Env, it snapshot.Item) string {
	kind, name := brewKind(it.Key)
	s := strings.TrimSpace(name + " " + it.Value)
	switch {
	case kind == "cask":
		s += "  (cask)"
	case kind == "tap":
		s += "  (tap)"
	case it.Attr("dep") == "true":
		s += "  (dependency)"
	}
	return s
}

func (Brew) Undo(env *Env, c snapshot.Change) *Action {
	kind, name := brewKind(c.Key)
	flag := "--" + kind
	switch c.Kind {
	case snapshot.Added:
		switch {
		case kind == "tap":
			return command(env, "brew", c, PhaseCleanup, "untap "+name, "brew", "untap", name)
		case c.After.Attr("dep") == "true":
			return nil
		default:
			return command(env, "brew", c, PhasePackages, "uninstall "+name, "brew", "uninstall", flag, name)
		}
	case snapshot.Removed:
		switch {
		case kind == "tap":
			return command(env, "brew", c, PhaseTaps, "re-add tap "+name, "brew", "tap", name)
		case c.Before.Attr("dep") == "true":
			return nil
		default:
			return command(env, "brew", c, PhasePackages, "reinstall "+name, "brew", "install", flag, name)
		}
	default:
		if c.After.Attr("dep") == "true" {
			return nil
		}
		return manual("brew", c, fmt.Sprintf("%s changed %s → %s", name, c.Before.Value, c.After.Value),
			"Homebrew can't install an older version on request. Use `brew pin` to stop further upgrades.")
	}
}

// Finish removes dependency formulae that arrived in this window, but only
// those nothing installed still needs. It loops because removing one
// dependency can free the next.
func (Brew) Finish(env *Env, changes []snapshot.Change) []Action {
	var deps []string
	for _, c := range changes {
		kind, name := brewKind(c.Key)
		if c.Source == "brew" && c.Kind == snapshot.Added && kind == "formula" && c.After.Attr("dep") == "true" {
			deps = append(deps, name)
		}
	}
	if len(deps) == 0 {
		return nil
	}
	return []Action{{
		Source:  "brew",
		Phase:   PhaseCleanup,
		Summary: fmt.Sprintf("remove %s if unused", plural(len(deps), "dependency", "dependencies")),
		Command: "brew uninstall --formula <each unused dependency>",
		Apply: func(ctx context.Context) error {
			left := deps
			for progress := true; progress && len(left) > 0; {
				progress = false
				var still []string
				for _, d := range left {
					users, err := env.run(ctx, "brew", "uses", "--installed", d)
					if err != nil || len(lines(users)) > 0 {
						still = append(still, d)
						continue
					}
					if _, err := env.run(ctx, "brew", "uninstall", "--formula", d); err != nil {
						still = append(still, d)
						continue
					}
					progress = true
				}
				left = still
			}
			if len(left) > 0 {
				return fmt.Errorf("kept %s: still needed by other formulae", strings.Join(left, ", "))
			}
			return nil
		},
	}}
}
