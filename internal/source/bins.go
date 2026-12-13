package source

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

// Bins watches the per-user bin directories that curl-to-shell installers and
// `go install` drop binaries into.
type Bins struct{}

func (Bins) Name() string { return "bin" }

func (Bins) Available(*Env) error { return nil }

func (Bins) Dirs(env *Env) []string {
	dirs := []string{filepath.Join(env.Home, ".local", "bin"), filepath.Join(env.Home, "bin")}
	switch {
	case env.Getenv("GOBIN") != "":
		dirs = append(dirs, env.Getenv("GOBIN"))
	case env.Getenv("GOPATH") != "":
		dirs = append(dirs, filepath.Join(strings.Split(env.Getenv("GOPATH"), string(os.PathListSeparator))[0], "bin"))
	default:
		dirs = append(dirs, filepath.Join(env.Home, "go", "bin"))
	}
	return dirs
}

// managedElsewhere matches links that uv and pipx create. Those tools already
// report the install, so listing the shim again would double count it.
var managedElsewhere = []string{"/uv/tools/", "/pipx/venvs/", "/pipx/shared/"}

func (b Bins) Collect(_ context.Context, env *Env) ([]snapshot.Item, error) {
	var items []snapshot.Item
	seen := map[string]bool{}
	for _, dir := range b.Dirs(env) {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			it := snapshot.Item{Key: path}
			if e.Type()&os.ModeSymlink != 0 {
				target, err := os.Readlink(path)
				if err == nil {
					if skip(target) {
						continue
					}
					it.Attrs = map[string]string{"target": target}
				}
			}
			items = append(items, it)
		}
	}
	return items, nil
}

func skip(target string) bool {
	for _, m := range managedElsewhere {
		if strings.Contains(target, m) {
			return true
		}
	}
	return false
}

func (Bins) Describe(env *Env, it snapshot.Item) string {
	if t := it.Attr("target"); t != "" {
		return env.Tilde(it.Key) + " → " + env.Tilde(t)
	}
	return env.Tilde(it.Key)
}

func (Bins) Undo(env *Env, c snapshot.Change) *Action {
	if c.Kind != snapshot.Added {
		return manual("bin", c, "restore "+env.Tilde(c.Key), "wrack does not keep copies of binaries; reinstall it the way you installed it")
	}
	return &Action{
		Source:  "bin",
		Change:  &c,
		Phase:   PhasePackages,
		Summary: "move " + env.Tilde(c.Key) + " to wrack's trash",
		Command: "mv " + env.Tilde(c.Key) + " <wrack trash>",
		Apply: func(context.Context) error {
			if env.Store == nil {
				return fmt.Errorf("no store")
			}
			_, err := env.Store.Stash(c.Key)
			return err
		},
	}
}
