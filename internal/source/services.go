package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

// Unit files are stored as blobs so a removed or edited one can be put back
// byte for byte. The item value combines state and content hash, so either
// a load/unload or an edit counts as a change.

type Launchd struct{}

func (Launchd) Name() string { return "launchd" }

func (Launchd) Available(env *Env) error {
	if err := needOS(env, "darwin"); err != nil {
		return err
	}
	return needBinary(env, "launchctl")
}

func (Launchd) dir(env *Env) string { return filepath.Join(env.Home, "Library", "LaunchAgents") }

func (l Launchd) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	loaded := map[string]bool{}
	out, err := env.run(ctx, "launchctl", "list")
	if err != nil {
		return nil, err
	}
	for _, line := range lines(out) {
		f := strings.Fields(line)
		if len(f) == 3 {
			loaded[f[2]] = true
		}
	}
	files, _ := filepath.Glob(filepath.Join(l.dir(env), "*.plist"))
	var items []snapshot.Item
	for _, p := range files {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		label := strings.TrimSuffix(filepath.Base(p), ".plist")
		if b, err := env.run(ctx, "plutil", "-extract", "Label", "raw", "-o", "-", p); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			label = strings.TrimSpace(string(b))
		}
		state := "unloaded"
		if loaded[label] {
			state = "loaded"
		}
		blob, err := putBlob(env, data)
		if err != nil {
			return nil, err
		}
		items = append(items, snapshot.Item{
			Key:   p,
			Value: state + ":" + blob[:12],
			Attrs: map[string]string{"label": label, "state": state, "blob": blob},
		})
	}
	return items, nil
}

func (Launchd) Describe(_ *Env, it snapshot.Item) string {
	return it.Attr("label") + "  (" + it.Attr("state") + ")"
}

func (l Launchd) Undo(env *Env, c snapshot.Change) *Action {
	domain := "gui/" + strconv.Itoa(env.UID)
	path := c.Key
	label := c.Current().Attr("label")
	switch c.Kind {
	case snapshot.Added:
		if svc, ok := strings.CutPrefix(label, "homebrew.mxcl."); ok && env.has("brew") {
			return command(env, "launchd", c, PhaseServices, "stop brew service "+svc, "brew", "services", "stop", svc)
		}
		return &Action{
			Source: "launchd", Change: &c, Phase: PhaseServices,
			Summary: "unload " + label + " and move its plist to wrack's trash",
			Command: shellJoin([]string{"launchctl", "bootout", domain, env.Tilde(path)}),
			Apply: func(ctx context.Context) error {
				_, _ = env.Runner.Run(ctx, nil, "launchctl", "bootout", domain, path)
				_, err := env.Store.Stash(path)
				return err
			},
		}
	case snapshot.Removed:
		return &Action{
			Source: "launchd", Change: &c, Phase: PhaseServices,
			Summary: "restore " + label,
			Command: shellJoin([]string{"launchctl", "bootstrap", domain, env.Tilde(path)}),
			Apply: func(ctx context.Context) error {
				if err := restoreBlob(env, c.Before.Attr("blob"), path, 0o644); err != nil {
					return err
				}
				if c.Before.Attr("state") == "loaded" {
					_, err := env.Runner.Run(ctx, nil, "launchctl", "bootstrap", domain, path)
					return err
				}
				return nil
			},
		}
	default:
		return &Action{
			Source: "launchd", Change: &c, Phase: PhaseServices,
			Summary: fmt.Sprintf("put %s back as it was (%s)", label, c.Before.Attr("state")),
			Command: "restore plist, then launchctl bootout/bootstrap",
			Apply: func(ctx context.Context) error {
				if c.Before.Attr("blob") != c.After.Attr("blob") {
					if err := restoreBlob(env, c.Before.Attr("blob"), path, 0o644); err != nil {
						return err
					}
				}
				_, _ = env.Runner.Run(ctx, nil, "launchctl", "bootout", domain, path)
				if c.Before.Attr("state") == "loaded" {
					_, err := env.Runner.Run(ctx, nil, "launchctl", "bootstrap", domain, path)
					return err
				}
				return nil
			},
		}
	}
}

type Systemd struct{}

func (Systemd) Name() string { return "systemd" }

func (Systemd) Available(env *Env) error {
	if err := needOS(env, "linux"); err != nil {
		return err
	}
	return needBinary(env, "systemctl")
}

func (Systemd) dir(env *Env) string { return filepath.Join(env.Home, ".config", "systemd", "user") }

var unitSuffixes = []string{".service", ".timer", ".socket", ".path"}

func (s Systemd) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	entries, err := os.ReadDir(s.dir(env))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var units []string
	for _, e := range entries {
		if e.Type().IsRegular() && hasAnySuffix(e.Name(), unitSuffixes) {
			units = append(units, e.Name())
		}
	}
	if len(units) == 0 {
		return nil, nil
	}
	active := unitStates(ctx, env, "is-active", units)
	enabled := unitStates(ctx, env, "is-enabled", units)
	var items []snapshot.Item
	for i, u := range units {
		data, err := os.ReadFile(filepath.Join(s.dir(env), u))
		if err != nil {
			continue
		}
		blob, err := putBlob(env, data)
		if err != nil {
			return nil, err
		}
		items = append(items, snapshot.Item{
			Key:   u,
			Value: active[i] + "/" + enabled[i] + ":" + blob[:12],
			Attrs: map[string]string{"active": active[i], "enabled": enabled[i], "blob": blob},
		})
	}
	return items, nil
}

// unitStates asks systemctl about all units in one call. It exits non-zero
// whenever any unit is inactive, so the output matters, not the error.
func unitStates(ctx context.Context, env *Env, verb string, units []string) []string {
	out, _ := env.run(ctx, "systemctl", append([]string{"--user", verb}, units...)...)
	got := lines(out)
	states := make([]string, len(units))
	for i := range units {
		states[i] = "unknown"
		if i < len(got) {
			states[i] = strings.TrimSpace(got[i])
		}
	}
	return states
}

func (Systemd) Describe(_ *Env, it snapshot.Item) string {
	return it.Key + "  (" + it.Attr("active") + ", " + it.Attr("enabled") + ")"
}

func (s Systemd) Undo(env *Env, c snapshot.Change) *Action {
	unit := c.Key
	path := filepath.Join(s.dir(env), unit)
	ctl := func(ctx context.Context, args ...string) error {
		_, err := env.Runner.Run(ctx, nil, "systemctl", append([]string{"--user"}, args...)...)
		return err
	}
	switch c.Kind {
	case snapshot.Added:
		return &Action{
			Source: "systemd", Change: &c, Phase: PhaseServices,
			Summary: "stop and disable " + unit + ", move it to wrack's trash",
			Command: "systemctl --user disable --now " + unit,
			Apply: func(ctx context.Context) error {
				_ = ctl(ctx, "disable", "--now", unit)
				if _, err := env.Store.Stash(path); err != nil {
					return err
				}
				return ctl(ctx, "daemon-reload")
			},
		}
	case snapshot.Removed:
		return &Action{
			Source: "systemd", Change: &c, Phase: PhaseServices,
			Summary: "restore " + unit,
			Command: "restore unit file, systemctl --user daemon-reload",
			Apply: func(ctx context.Context) error {
				if err := restoreBlob(env, c.Before.Attr("blob"), path, 0o644); err != nil {
					return err
				}
				if err := ctl(ctx, "daemon-reload"); err != nil {
					return err
				}
				return restoreUnitState(ctx, ctl, unit, c.Before)
			},
		}
	default:
		return &Action{
			Source: "systemd", Change: &c, Phase: PhaseServices,
			Summary: "put " + unit + " back as it was",
			Command: "restore unit file, daemon-reload, reapply enabled/active",
			Apply: func(ctx context.Context) error {
				if c.Before.Attr("blob") != c.After.Attr("blob") {
					if err := restoreBlob(env, c.Before.Attr("blob"), path, 0o644); err != nil {
						return err
					}
					if err := ctl(ctx, "daemon-reload"); err != nil {
						return err
					}
				}
				return restoreUnitState(ctx, ctl, unit, c.Before)
			},
		}
	}
}

func restoreUnitState(ctx context.Context, ctl func(context.Context, ...string) error, unit string, before *snapshot.Item) error {
	if before.Attr("enabled") == "enabled" {
		if err := ctl(ctx, "enable", unit); err != nil {
			return err
		}
	} else {
		_ = ctl(ctx, "disable", unit)
	}
	if before.Attr("active") == "active" {
		return ctl(ctx, "restart", unit)
	}
	return ctl(ctx, "stop", unit)
}

func putBlob(env *Env, data []byte) (string, error) {
	if env.Store == nil {
		return "", errors.New("no store for unit file contents")
	}
	return env.Store.PutBlob(data)
}

func restoreBlob(env *Env, blob, path string, mode os.FileMode) error {
	data, err := env.Store.Blob(blob)
	if err != nil {
		return fmt.Errorf("saved copy is gone (pruned?): %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, x := range suffixes {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}
