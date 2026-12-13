package source

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

type GitConfig struct{}

func (GitConfig) Name() string { return "gitconfig" }

func (GitConfig) Available(env *Env) error { return needBinary(env, "git") }

func (GitConfig) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	out, err := env.run(ctx, "git", "config", "--global", "--list")
	if err != nil {
		if !globalGitConfigExists(env) {
			return nil, nil
		}
		return nil, err
	}
	return parseGitConfig(out), nil
}

func globalGitConfigExists(env *Env) bool {
	for _, p := range []string{filepath.Join(env.Home, ".gitconfig"), filepath.Join(env.Home, ".config", "git", "config")} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// parseGitConfig keys repeated names as name, name#2, name#3 so that a
// single-valued setting that changes shows up as a change, not a swap.
func parseGitConfig(out []byte) []snapshot.Item {
	seen := map[string]int{}
	var items []snapshot.Item
	for _, l := range lines(out) {
		name, value, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		seen[name]++
		key := name
		if seen[name] > 1 {
			key = fmt.Sprintf("%s#%d", name, seen[name])
		}
		items = append(items, snapshot.Item{Key: key, Value: value, Attrs: map[string]string{"name": name}})
	}
	return items
}

func (GitConfig) Describe(_ *Env, it snapshot.Item) string {
	return it.Attr("name") + " = " + it.Value
}

func (GitConfig) Undo(env *Env, c snapshot.Change) *Action {
	name := c.Current().Attr("name")
	switch c.Kind {
	case snapshot.Added:
		return command(env, "gitconfig", c, PhaseFiles, "unset "+name,
			"git", "config", "--global", "--fixed-value", "--unset-all", name, c.After.Value)
	case snapshot.Removed:
		return command(env, "gitconfig", c, PhaseFiles, "restore "+name,
			"git", "config", "--global", "--add", name, c.Before.Value)
	default:
		return command(env, "gitconfig", c, PhaseFiles, "set "+name+" back",
			"git", "config", "--global", "--fixed-value", "--replace-all", name, c.Before.Value, c.After.Value)
	}
}
