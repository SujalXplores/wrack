package source

import (
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

// ChangeDescriber lets a source explain a change better than "new (was old)".
type ChangeDescriber interface {
	DescribeChange(env *Env, c snapshot.Change) string
}

func DescribeChange(s Source, env *Env, c snapshot.Change) string {
	if d, ok := s.(ChangeDescriber); ok {
		return d.DescribeChange(env, c)
	}
	return s.Describe(env, *c.After) + "  (was " + c.Before.Value + ")"
}

func (Launchd) DescribeChange(_ *Env, c snapshot.Change) string {
	return c.After.Attr("label") + "  " + stateChange(c, "state")
}

func (Systemd) DescribeChange(_ *Env, c snapshot.Change) string {
	return c.Key + "  " + stateChange(c, "active", "enabled")
}

func stateChange(c snapshot.Change, attrs ...string) string {
	var parts []string
	for _, a := range attrs {
		if b, n := c.Before.Attr(a), c.After.Attr(a); b != n {
			parts = append(parts, b+" → "+n)
		}
	}
	if c.Before.Attr("blob") != c.After.Attr("blob") {
		parts = append(parts, "file edited")
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func (Docker) DescribeChange(_ *Env, c snapshot.Change) string {
	_, name, _ := strings.Cut(c.Key, "/")
	return name + "  (" + c.Before.Value + " → " + c.After.Value + ")"
}

func (Ports) DescribeChange(_ *Env, c snapshot.Change) string {
	return ":" + strings.TrimPrefix(c.Key, "tcp/") + " " + c.After.Value + "  (was " + c.Before.Value + ")"
}
