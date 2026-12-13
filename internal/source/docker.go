package source

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

type Docker struct{}

func (Docker) Name() string { return "docker" }

func (Docker) Available(env *Env) error { return needBinary(env, "docker") }

func (Docker) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	containers, err := env.run(ctx, "docker", "ps", "-a", "--format", "{{json .}}")
	if err != nil {
		if daemonDown(err) {
			return nil, unavailable("Docker daemon is not running")
		}
		return nil, err
	}
	volumes, err := env.run(ctx, "docker", "volume", "ls", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	images, err := env.run(ctx, "docker", "image", "ls", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	return parseDocker(containers, volumes, images), nil
}

func daemonDown(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"cannot connect to the docker daemon", "failed to connect to the docker api", "is the docker daemon running", "docker.sock"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

func parseDocker(containers, volumes, images []byte) []snapshot.Item {
	var items []snapshot.Item
	for _, l := range lines(containers) {
		var c struct{ ID, Names, Image, State string }
		if json.Unmarshal([]byte(l), &c) != nil {
			continue
		}
		items = append(items, snapshot.Item{
			Key:   "container/" + c.Names,
			Value: c.State,
			Attrs: map[string]string{"image": c.Image, "id": c.ID},
		})
	}
	for _, l := range lines(volumes) {
		var v struct{ Name string }
		if json.Unmarshal([]byte(l), &v) != nil || v.Name == "" {
			continue
		}
		items = append(items, snapshot.Item{Key: "volume/" + v.Name})
	}
	for _, l := range lines(images) {
		var im struct{ Repository, Tag, ID, Size string }
		if json.Unmarshal([]byte(l), &im) != nil {
			continue
		}
		ref := im.Repository + ":" + im.Tag
		if im.Repository == "<none>" || im.Tag == "<none>" {
			ref = im.ID
		}
		items = append(items, snapshot.Item{
			Key:   "image/" + ref,
			Value: im.ID,
			Attrs: map[string]string{"size": im.Size},
		})
	}
	return items
}

func (Docker) Describe(_ *Env, it snapshot.Item) string {
	kind, name, _ := strings.Cut(it.Key, "/")
	switch kind {
	case "container":
		return name + "  " + it.Attr("image") + " (" + it.Value + ")"
	case "image":
		return name + "  " + it.Attr("size") + " (image)"
	default:
		return name + "  (volume)"
	}
}

func (Docker) Undo(env *Env, c snapshot.Change) *Action {
	kind, name, _ := strings.Cut(c.Key, "/")
	switch c.Kind {
	case snapshot.Added:
		switch kind {
		case "container":
			return command(env, "docker", c, PhaseStop, "remove container "+name, "docker", "rm", "-f", name)
		case "volume":
			return command(env, "docker", c, PhaseCleanup, "remove volume "+name, "docker", "volume", "rm", name)
		default:
			return command(env, "docker", c, PhaseCleanup, "remove image "+name, "docker", "image", "rm", name)
		}
	case snapshot.Changed:
		if kind == "container" {
			if c.Before.Value == "running" && c.After.Value != "running" {
				return command(env, "docker", c, PhaseStop, "start container "+name+" again", "docker", "start", name)
			}
			if c.Before.Value != "running" && c.After.Value == "running" {
				return command(env, "docker", c, PhaseStop, "stop container "+name, "docker", "stop", name)
			}
		}
		return manual("docker", c, kind+" "+name+" changed", "wrack can't roll a Docker "+kind+" back to an earlier version")
	default:
		return manual("docker", c, kind+" "+name+" was removed", "wrack can't recreate Docker objects; recreate it from your compose file or image")
	}
}
