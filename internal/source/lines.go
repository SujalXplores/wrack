package source

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

// Line-level items let wrack remove exactly the lines an agent appended
// without touching edits you made in the same file. Each key carries an
// occurrence number so a duplicated line is still its own item.

func lineItems(prefix, text string) []snapshot.Item {
	seen := map[string]int{}
	var items []snapshot.Item
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimRight(l, " \t\r")
		if strings.TrimSpace(l) == "" {
			continue
		}
		seen[l]++
		items = append(items, snapshot.Item{
			Key:   fmt.Sprintf("%s#%d|%s", prefix, seen[l], l),
			Value: l,
			Attrs: map[string]string{"line": strconv.Itoa(i + 1)},
		})
	}
	return items
}

// removeLine drops the last occurrence of line, which is the one added most
// recently when the same text appears more than once.
func removeLine(text, line string) (string, bool) {
	parts := strings.Split(text, "\n")
	for i := len(parts) - 1; i >= 0; i-- {
		if strings.TrimRight(parts[i], " \t\r") == line {
			return strings.Join(append(parts[:i], parts[i+1:]...), "\n"), true
		}
	}
	return text, false
}

// insertLine puts a line back near where it used to be.
func insertLine(text, line string, at int) string {
	if text == "" {
		return line + "\n"
	}
	parts := strings.Split(text, "\n")
	trailing := parts[len(parts)-1] == ""
	if trailing {
		parts = parts[:len(parts)-1]
	}
	idx := at - 1
	if idx < 0 || idx > len(parts) {
		idx = len(parts)
	}
	parts = append(parts[:idx], append([]string{line}, parts[idx:]...)...)
	out := strings.Join(parts, "\n")
	if trailing {
		out += "\n"
	}
	return out
}

func lineUndo(c snapshot.Change, read func() (string, error), write func(string) error) func(context.Context) error {
	return func(context.Context) error {
		text, err := read()
		if err != nil {
			return err
		}
		switch c.Kind {
		case snapshot.Added:
			out, ok := removeLine(text, c.After.Value)
			if !ok {
				return errors.New("line is already gone")
			}
			return write(out)
		case snapshot.Removed:
			line, _ := strconv.Atoi(c.Before.Attr("line"))
			return write(insertLine(text, c.Before.Value, line))
		}
		return nil
	}
}

type Files struct{}

func (Files) Name() string { return "files" }

func (Files) Available(*Env) error { return nil }

// Paths lists the files agents most often append to: shell startup files,
// tool configs that redirect traffic, and the hosts file.
func (Files) Paths(env *Env) []string {
	rel := []string{
		".zshrc", ".zprofile", ".zshenv", ".zlogin",
		".bashrc", ".bash_profile", ".profile",
		".config/fish/config.fish",
		".ssh/config", ".npmrc",
	}
	var out []string
	for _, r := range rel {
		out = append(out, filepath.Join(env.Home, r))
	}
	return append(out, "/etc/hosts")
}

const maxLineFile = 1 << 20

func (f Files) Collect(_ context.Context, env *Env) ([]snapshot.Item, error) {
	var items []snapshot.Item
	for _, p := range f.Paths(env) {
		info, err := os.Stat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxLineFile {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, it := range lineItems(p, string(data)) {
			it.Attrs["path"] = p
			items = append(items, it)
		}
	}
	return items, nil
}

func (Files) Describe(_ *Env, it snapshot.Item) string { return it.Value }

func (Files) Undo(env *Env, c snapshot.Change) *Action {
	path := c.Current().Attr("path")
	verb := "remove from "
	if c.Kind == snapshot.Removed {
		verb = "restore in "
	}
	summary := verb + env.Tilde(path) + ": " + short(c.Current().Value)
	if !writable(path) {
		return manual("files", c, summary, fmt.Sprintf("%s is not writable by you; edit it with sudo", path))
	}
	return &Action{
		Source:  "files",
		Change:  &c,
		Phase:   PhaseFiles,
		Summary: summary,
		Command: "edit " + env.Tilde(path) + " (backup kept)",
		Apply: lineUndo(c,
			func() (string, error) {
				b, err := os.ReadFile(path)
				return string(b), err
			},
			func(s string) error {
				info, err := os.Stat(path)
				if err != nil {
					return err
				}
				if env.Store != nil {
					if _, err := env.Store.Backup(path); err != nil {
						return fmt.Errorf("backup failed, not editing: %w", err)
					}
				}
				return os.WriteFile(path, []byte(s), info.Mode().Perm())
			}),
	}
}

func writable(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

type Crontab struct{}

func (Crontab) Name() string { return "crontab" }

func (Crontab) Available(env *Env) error { return needBinary(env, "crontab") }

func (Crontab) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	text, err := readCrontab(ctx, env)
	if err != nil {
		return nil, err
	}
	return lineItems("crontab", text), nil
}

func readCrontab(ctx context.Context, env *Env) (string, error) {
	out, err := env.run(ctx, "crontab", "-l")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no crontab") {
			return "", nil
		}
		return "", err
	}
	return string(out), nil
}

func (Crontab) Describe(_ *Env, it snapshot.Item) string { return it.Value }

func (Crontab) Undo(env *Env, c snapshot.Change) *Action {
	summary := "remove crontab entry: " + short(c.Current().Value)
	if c.Kind == snapshot.Removed {
		summary = "restore crontab entry: " + short(c.Current().Value)
	}
	return &Action{
		Source:  "crontab",
		Change:  &c,
		Phase:   PhaseFiles,
		Summary: summary,
		Command: "crontab -l | edit | crontab -",
		Apply: func(ctx context.Context) error {
			return lineUndo(c,
				func() (string, error) { return readCrontab(ctx, env) },
				func(s string) error {
					if strings.TrimSpace(s) != "" && !strings.HasSuffix(s, "\n") {
						s += "\n"
					}
					_, err := env.Runner.Run(ctx, []byte(s), "crontab", "-")
					return err
				})(ctx)
		},
	}
}

func short(s string) string {
	const max = 60
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}
