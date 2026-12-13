package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/SujalXplores/wrack/internal/cli"
	"github.com/SujalXplores/wrack/internal/snapshot"
	"github.com/SujalXplores/wrack/internal/source"
)

var version = "dev"

func main() {
	os.Exit(run())
}

func run() int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "wrack: can't find your home directory:", err)
		return 1
	}
	dir, err := snapshot.DefaultDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "wrack:", err)
		return 1
	}
	store, err := snapshot.Open(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wrack: can't open", dir+":", err)
		return 1
	}
	host, _ := os.Hostname()
	app := &cli.App{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Env: &source.Env{
			Runner: source.ExecRunner{},
			Store:  store,
			Home:   home,
			GOOS:   runtime.GOOS,
			UID:    os.Getuid(),
			Getenv: os.Getenv,
		},
		Sources:     source.All(),
		Version:     buildVersion(),
		Hostname:    host,
		Now:         time.Now,
		Interactive: cli.IsTerminal(os.Stdin),
		ColorOut:    cli.ColorWanted(os.Stdout),
		ColorErr:    cli.ColorWanted(os.Stderr),
	}
	return app.Main(context.Background(), os.Args[1:])
}

// buildVersion prefers the release tag set at link time and falls back to
// the module version recorded by `go install`.
func buildVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}
