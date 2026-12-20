package source

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

// JSPackages covers global installs from npm and pnpm, which share a JSON
// shape closely enough to parse the same way.
type JSPackages struct {
	Tool string
}

func (j JSPackages) Name() string { return j.Tool }

func (j JSPackages) Available(env *Env) error { return needBinary(env, j.Tool) }

func (j JSPackages) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	out, err := env.run(ctx, j.Tool, "ls", "-g", "--depth=0", "--json")
	// npm exits non-zero for extraneous or missing packages but still prints
	// a usable tree, so only fail when there is nothing to parse.
	if len(bytes.TrimSpace(out)) == 0 {
		if err != nil {
			return nil, err
		}
		return nil, nil
	}
	return parseJSPackages(out)
}

type jsTree struct {
	Dependencies map[string]struct {
		Version string `json:"version"`
	} `json:"dependencies"`
}

func parseJSPackages(out []byte) ([]snapshot.Item, error) {
	var trees []jsTree
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &trees); err != nil {
			return nil, err
		}
	} else {
		var t jsTree
		if err := json.Unmarshal(trimmed, &t); err != nil {
			return nil, err
		}
		trees = []jsTree{t}
	}
	var items []snapshot.Item
	for _, t := range trees {
		for name, d := range t.Dependencies {
			items = append(items, snapshot.Item{Key: name, Value: d.Version})
		}
	}
	sortItems(items)
	return items, nil
}

func (JSPackages) Describe(_ *Env, it snapshot.Item) string { return pkgLabel(it, "@") }

func (j JSPackages) Undo(env *Env, c snapshot.Change) *Action {
	remove, add := []string{"uninstall", "-g"}, []string{"install", "-g"}
	if j.Tool == "pnpm" {
		remove, add = []string{"remove", "-g"}, []string{"add", "-g"}
	}
	return packageUndo(env, j.Tool, c,
		func(name string) []string { return append(remove, name) },
		func(name, version string) []string { return append(add, name+"@"+version) },
	)
}

// Bun has no JSON mode for `bun pm ls` (checked on 1.4.5: --json is rejected
// for ls), so its tree output is parsed like UniGetUI and other tools do.
type Bun struct{}

func (Bun) Name() string { return "bun" }

func (Bun) Available(env *Env) error { return needBinary(env, "bun") }

func (Bun) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	out, err := env.run(ctx, "bun", "pm", "ls", "-g")
	if err != nil {
		return nil, err
	}
	return parseBun(out), nil
}

func parseBun(out []byte) []snapshot.Item {
	var items []snapshot.Item
	for _, l := range lines(out) {
		trimmed := strings.TrimSpace(l)
		if !strings.HasPrefix(trimmed, "├") && !strings.HasPrefix(trimmed, "└") {
			continue
		}
		i := strings.Index(trimmed, "──")
		if i < 0 {
			continue
		}
		entry := strings.TrimSpace(trimmed[i+len("──"):])
		// Last @ splits name and version, so scoped names (@scope/name@1.0.0) work.
		at := strings.LastIndex(entry, "@")
		if at <= 0 || at == len(entry)-1 {
			continue
		}
		items = append(items, snapshot.Item{Key: entry[:at], Value: entry[at+1:]})
	}
	sortItems(items)
	return items
}

func (Bun) Describe(_ *Env, it snapshot.Item) string { return pkgLabel(it, "@") }

func (Bun) Undo(env *Env, c snapshot.Change) *Action {
	return packageUndo(env, "bun", c,
		func(name string) []string { return []string{"remove", "-g", name} },
		func(name, version string) []string { return []string{"add", "-g", name + "@" + version} },
	)
}

type Pipx struct{}

func (Pipx) Name() string { return "pipx" }

func (Pipx) Available(env *Env) error { return needBinary(env, "pipx") }

func (Pipx) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	out, err := env.run(ctx, "pipx", "list", "--json")
	if err != nil {
		return nil, err
	}
	return parsePipx(out)
}

func parsePipx(out []byte) ([]snapshot.Item, error) {
	var doc struct {
		Venvs map[string]struct {
			Metadata struct {
				MainPackage struct {
					Package        string `json:"package"`
					PackageVersion string `json:"package_version"`
				} `json:"main_package"`
			} `json:"metadata"`
		} `json:"venvs"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, err
	}
	var items []snapshot.Item
	for name, v := range doc.Venvs {
		items = append(items, snapshot.Item{Key: name, Value: v.Metadata.MainPackage.PackageVersion})
	}
	sortItems(items)
	return items, nil
}

func (Pipx) Describe(_ *Env, it snapshot.Item) string { return pkgLabel(it, " ") }

func (Pipx) Undo(env *Env, c snapshot.Change) *Action {
	return packageUndo(env, "pipx", c,
		func(name string) []string { return []string{"uninstall", name} },
		func(name, version string) []string { return []string{"install", "--force", name + "==" + version} },
	)
}

type UVTools struct{}

func (UVTools) Name() string { return "uv" }

func (UVTools) Available(env *Env) error { return needBinary(env, "uv") }

func (UVTools) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	out, err := env.run(ctx, "uv", "tool", "list")
	if err != nil {
		return nil, err
	}
	return parseUVTools(out), nil
}

func parseUVTools(out []byte) []snapshot.Item {
	var items []snapshot.Item
	for _, l := range lines(out) {
		if strings.HasPrefix(l, "-") || strings.HasPrefix(l, " ") {
			continue
		}
		f := strings.Fields(l)
		if len(f) < 2 || !strings.HasPrefix(f[1], "v") {
			continue
		}
		items = append(items, snapshot.Item{Key: f[0], Value: strings.TrimPrefix(f[1], "v")})
	}
	return items
}

func (UVTools) Describe(_ *Env, it snapshot.Item) string { return pkgLabel(it, " ") }

func (UVTools) Undo(env *Env, c snapshot.Change) *Action {
	return packageUndo(env, "uv", c,
		func(name string) []string { return []string{"tool", "uninstall", name} },
		func(name, version string) []string {
			return []string{"tool", "install", "--force", name + "==" + version}
		},
	)
}

type Cargo struct{}

func (Cargo) Name() string { return "cargo" }

func (Cargo) Available(env *Env) error { return needBinary(env, "cargo") }

func (Cargo) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	out, err := env.run(ctx, "cargo", "install", "--list")
	if err != nil {
		return nil, err
	}
	return parseCargo(out), nil
}

func parseCargo(out []byte) []snapshot.Item {
	var items []snapshot.Item
	for _, l := range lines(out) {
		if strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t") {
			continue
		}
		f := strings.Fields(strings.TrimSuffix(l, ":"))
		if len(f) < 2 {
			continue
		}
		items = append(items, snapshot.Item{Key: f[0], Value: strings.TrimSuffix(strings.TrimPrefix(f[1], "v"), ":")})
	}
	return items
}

func (Cargo) Describe(_ *Env, it snapshot.Item) string { return pkgLabel(it, " ") }

func (Cargo) Undo(env *Env, c snapshot.Change) *Action {
	return packageUndo(env, "cargo", c,
		func(name string) []string { return []string{"uninstall", name} },
		func(name, version string) []string {
			return []string{"install", name, "--version", version, "--locked"}
		},
	)
}

func packageUndo(env *Env, tool string, c snapshot.Change, remove func(string) []string, add func(name, version string) []string) *Action {
	switch c.Kind {
	case snapshot.Added:
		return command(env, tool, c, PhasePackages, "uninstall "+c.Key, tool, remove(c.Key)...)
	case snapshot.Removed:
		return command(env, tool, c, PhasePackages, "reinstall "+c.Key+" "+c.Before.Value, tool, add(c.Key, c.Before.Value)...)
	default:
		return command(env, tool, c, PhasePackages, fmt.Sprintf("put %s back to %s (now %s)", c.Key, c.Before.Value, c.After.Value), tool, add(c.Key, c.Before.Value)...)
	}
}

func pkgLabel(it snapshot.Item, sep string) string {
	if it.Value == "" {
		return it.Key
	}
	return it.Key + sep + it.Value
}

func sortItems(items []snapshot.Item) {
	sort.Slice(items, func(a, b int) bool { return items[a].Key < items[b].Key })
}
