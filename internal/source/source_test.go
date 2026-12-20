package source

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

func keys(items []snapshot.Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Key+"="+it.Value)
	}
	return out
}

func TestBrewCollectMarksDependencies(t *testing.T) {
	f := newFake().
		on("brew list --formula --versions", "jq 1.7.1\nopenssl@3 3.4.0 3.3.2\nredis 7.4.2\n").
		on("brew list --formula --installed-as-dependency", "openssl@3\n").
		on("brew list --cask --versions", "ghostty 1.1.0\n").
		on("brew tap", "homebrew/services\n")
	items, err := Brew{}.Collect(context.Background(), testEnv(t, f, "darwin"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"formula/jq=1.7.1", "formula/openssl@3=3.4.0 3.3.2", "formula/redis=7.4.2", "cask/ghostty=1.1.0", "tap/homebrew/services="}
	if got := keys(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if items[1].Attr("dep") != "true" || items[0].Attr("dep") != "" {
		t.Errorf("dependency flags wrong: %+v", items[:2])
	}
}

func TestBrewSkipsCasksOnLinux(t *testing.T) {
	f := newFake().on("brew list --formula --versions", "jq 1.7.1\n").on("brew tap", "")
	if _, err := (Brew{}).Collect(context.Background(), testEnv(t, f, "linux")); err != nil {
		t.Fatal(err)
	}
	if f.called("brew list --cask --versions") {
		t.Error("casks are macOS only")
	}
}

func TestBrewUndo(t *testing.T) {
	env := testEnv(t, newFake(), "darwin")
	cases := []struct {
		change snapshot.Change
		cmd    string
	}{
		{added("brew", "formula/redis", snapshot.Item{Value: "7.4"}), "brew uninstall --formula redis"},
		{added("brew", "cask/ghostty", snapshot.Item{}), "brew uninstall --cask ghostty"},
		{added("brew", "tap/acme/tools", snapshot.Item{}), "brew untap acme/tools"},
		{removed("brew", "formula/wget", snapshot.Item{Value: "1.24"}), "brew install --formula wget"},
	}
	for _, c := range cases {
		a := Brew{}.Undo(env, c.change)
		if a == nil || a.Command != c.cmd {
			t.Errorf("%s: got %+v, want %q", c.change.Key, a, c.cmd)
		}
	}
	dep := added("brew", "formula/openssl@3", snapshot.Item{Attrs: map[string]string{"dep": "true"}})
	if a := (Brew{}).Undo(env, dep); a != nil {
		t.Errorf("dependencies are handled by Finish, got %+v", a)
	}
}

func TestBrewFinishOnlyRemovesUnusedDependencies(t *testing.T) {
	f := newFake().
		on("brew uses --installed ca-certificates", "openssl@3\n").
		on("brew uses --installed openssl@3", "").
		on("brew uses --installed libyaml", "ruby\n")
	env := testEnv(t, f, "darwin")
	changes := []snapshot.Change{
		added("brew", "formula/openssl@3", snapshot.Item{Attrs: map[string]string{"dep": "true"}}),
		added("brew", "formula/ca-certificates", snapshot.Item{Attrs: map[string]string{"dep": "true"}}),
		added("brew", "formula/libyaml", snapshot.Item{Attrs: map[string]string{"dep": "true"}}),
	}
	acts := Brew{}.Finish(env, changes)
	if len(acts) != 1 {
		t.Fatalf("want one cleanup action, got %d", len(acts))
	}
	f.on("brew uninstall --formula openssl@3", "")
	err := acts[0].Apply(context.Background())
	if !f.called("brew uninstall --formula openssl@3") {
		t.Error("unused dependency not removed")
	}
	if f.called("brew uninstall --formula libyaml") {
		t.Error("removed a dependency that is still in use")
	}
	if err == nil || !strings.Contains(err.Error(), "libyaml") {
		t.Errorf("should report what was kept, got %v", err)
	}
}

func TestJSPackagesParseNpmAndPnpm(t *testing.T) {
	npm := `{"name":"lib","dependencies":{"vercel":{"version":"41.2.0"},"corepack":{"version":"0.30.0"}}}`
	pnpm := `[{"path":"/x","dependencies":{"turbo":{"version":"2.3.3"}}}]`
	got, err := parseJSPackages([]byte(npm))
	if err != nil || !reflect.DeepEqual(keys(got), []string{"corepack=0.30.0", "vercel=41.2.0"}) {
		t.Fatalf("npm: %v %v", keys(got), err)
	}
	got, err = parseJSPackages([]byte(pnpm))
	if err != nil || !reflect.DeepEqual(keys(got), []string{"turbo=2.3.3"}) {
		t.Fatalf("pnpm: %v %v", keys(got), err)
	}
}

func TestNpmToleratesNonZeroExitWithOutput(t *testing.T) {
	f := newFake()
	f.bins["npm"] = true
	f.replies["npm ls -g --depth=0 --json"] = reply{out: `{"dependencies":{"x":{"version":"1.0.0"}}}`, err: os.ErrInvalid}
	items, err := JSPackages{Tool: "npm"}.Collect(context.Background(), testEnv(t, f, "linux"))
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%v err=%v", items, err)
	}
}

func TestPackageUndoCommands(t *testing.T) {
	env := testEnv(t, newFake(), "linux")
	check := func(a *Action, want string) {
		t.Helper()
		if a == nil || a.Command != want {
			t.Errorf("got %+v, want %q", a, want)
		}
	}
	check(JSPackages{Tool: "npm"}.Undo(env, added("npm", "vercel", snapshot.Item{Value: "41.2.0"})), "npm uninstall -g vercel")
	check(JSPackages{Tool: "pnpm"}.Undo(env, removed("pnpm", "turbo", snapshot.Item{Value: "2.3.3"})), "pnpm add -g turbo@2.3.3")
	ch := diffOf(t, "npm", []snapshot.Item{{Key: "tsx", Value: "4.0.0"}}, []snapshot.Item{{Key: "tsx", Value: "4.19.2"}})
	check(JSPackages{Tool: "npm"}.Undo(env, ch[0]), "npm install -g tsx@4.0.0")
	check(Pipx{}.Undo(env, added("pipx", "black", snapshot.Item{})), "pipx uninstall black")
	check(UVTools{}.Undo(env, removed("uv", "ruff", snapshot.Item{Value: "0.8.0"})), "uv tool install --force ruff==0.8.0")
	check(Cargo{}.Undo(env, removed("cargo", "ripgrep", snapshot.Item{Value: "14.1.0"})), "cargo install ripgrep --version 14.1.0 --locked")
}

func TestBunParseRealOutputAndUndo(t *testing.T) {
	// Real output from Bun 1.4.5, in a temp HOME after:
	// bun add -g is-number@7.0.0, bun add -g picocolors@1.1.1 and
	// bun add -g @types/is-number@7.0.3. Bun 1.4.5 rejects --json for
	// `bun pm ls`, so the tree output is the read state.
	out := "/tmp/bunhome1/.bun/install/global node_modules (3 installed)\n" +
		"├── @types/is-number@7.0.3\n" +
		"├── is-number@7.0.0\n" +
		"└── picocolors@1.1.1\n"
	want := []string{"@types/is-number=7.0.3", "is-number=7.0.0", "picocolors=1.1.1"}
	if got := keys(parseBun([]byte(out))); !reflect.DeepEqual(got, want) {
		t.Fatalf("parseBun: got %v, want %v", got, want)
	}
	// Real empty output from Bun 1.4.5 before any global install.
	empty := "/home/user/.bun/install/global node_modules (0 installed)\n"
	if got := parseBun([]byte(empty)); len(got) != 0 {
		t.Fatalf("empty: got %v, want no items", got)
	}

	f := newFake().on("bun pm ls -g", out)
	env := testEnv(t, f, "linux")
	items, err := Bun{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("collect: got %v, want %v", got, want)
	}
	if got := (Bun{}).Describe(env, items[1]); got != "is-number@7.0.0" {
		t.Errorf("describe: got %q", got)
	}
	check := func(a *Action, want string) {
		t.Helper()
		if a == nil || a.Command != want {
			t.Errorf("got %+v, want %q", a, want)
		}
	}
	check(Bun{}.Undo(env, added("bun", "is-number", snapshot.Item{Value: "7.0.0"})), "bun remove -g is-number")
	check(Bun{}.Undo(env, removed("bun", "@types/is-number", snapshot.Item{Value: "7.0.3"})), "bun add -g @types/is-number@7.0.3")
	ch := diffOf(t, "bun", []snapshot.Item{{Key: "picocolors", Value: "1.1.1"}}, []snapshot.Item{{Key: "picocolors", Value: "1.0.0"}})
	check(Bun{}.Undo(env, ch[0]), "bun add -g picocolors@1.1.1")
}

func TestParsePipxUVCargo(t *testing.T) {
	pipx := `{"pipx_spec_version":"0.1","venvs":{"black":{"metadata":{"main_package":{"package":"black","package_version":"24.10.0"}}}}}`
	got, err := parsePipx([]byte(pipx))
	if err != nil || !reflect.DeepEqual(keys(got), []string{"black=24.10.0"}) {
		t.Errorf("pipx: %v %v", keys(got), err)
	}
	uv := "black v24.10.0\n- black\n- blackd\nruff v0.8.0\n- ruff\n"
	if got := keys(parseUVTools([]byte(uv))); !reflect.DeepEqual(got, []string{"black=24.10.0", "ruff=0.8.0"}) {
		t.Errorf("uv: %v", got)
	}
	if got := parseUVTools([]byte("No tools installed\n")); len(got) != 0 {
		t.Errorf("uv empty: %v", got)
	}
	cargo := "bat v0.24.0:\n    bat\ncargo-watch v8.5.3 (/home/u/src/cargo-watch):\n    cargo-watch\n"
	if got := keys(parseCargo([]byte(cargo))); !reflect.DeepEqual(got, []string{"bat=0.24.0", "cargo-watch=8.5.3"}) {
		t.Errorf("cargo: %v", got)
	}
}

func TestLineItemsNumberDuplicates(t *testing.T) {
	items := lineItems("rc", "export A=1\n\nexport A=1\n# note\n")
	if len(items) != 3 {
		t.Fatalf("got %d items", len(items))
	}
	if items[0].Key == items[1].Key {
		t.Error("duplicate lines need distinct keys")
	}
	if items[1].Attr("line") != "3" {
		t.Errorf("line number = %s", items[1].Attr("line"))
	}
}

func TestRemoveAndInsertLine(t *testing.T) {
	text := "a\nexport X=1\nb\nexport X=1\n"
	out, ok := removeLine(text, "export X=1")
	if !ok || out != "a\nexport X=1\nb\n" {
		t.Errorf("remove last occurrence: %q", out)
	}
	if _, ok := removeLine("a\n", "missing"); ok {
		t.Error("missing line reported as removed")
	}
	if got := insertLine("a\nc\n", "b", 2); got != "a\nb\nc\n" {
		t.Errorf("insert = %q", got)
	}
	if got := insertLine("a\n", "z", 99); got != "a\nz\n" {
		t.Errorf("insert past end = %q", got)
	}
	if got := insertLine("", "z", 1); got != "z\n" {
		t.Errorf("insert into empty = %q", got)
	}
}

func TestFilesRevertRemovesOnlyAgentLines(t *testing.T) {
	env := testEnv(t, newFake(), "darwin")
	rc := filepath.Join(env.Home, ".zshrc")
	_ = os.WriteFile(rc, []byte("export PATH=$HOME/bin:$PATH\n"), 0o640)
	before, _ := Files{}.Collect(context.Background(), env)
	_ = os.WriteFile(rc, []byte("export PATH=$HOME/bin:$PATH\nalias ll='ls -l'\nexport OPENAI_BASE_URL=http://localhost:4000\n"), 0o640)
	after, _ := Files{}.Collect(context.Background(), env)
	changes := diffOf(t, "files", before, after)
	if len(changes) != 2 {
		t.Fatalf("changes = %+v", changes)
	}
	// You add your own line after the agent finished.
	_ = os.WriteFile(rc, []byte("export PATH=$HOME/bin:$PATH\nalias ll='ls -l'\nexport OPENAI_BASE_URL=http://localhost:4000\nexport EDITOR=vim\n"), 0o640)
	for _, c := range changes {
		if strings.Contains(c.Key, "OPENAI") {
			if err := (Files{}).Undo(env, c).Apply(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, _ := os.ReadFile(rc)
	want := "export PATH=$HOME/bin:$PATH\nalias ll='ls -l'\nexport EDITOR=vim\n"
	if string(got) != want {
		t.Errorf("rc = %q\nwant %q", got, want)
	}
	info, _ := os.Stat(rc)
	if info.Mode().Perm() != 0o640 {
		t.Errorf("mode changed to %v", info.Mode().Perm())
	}
	backups, _ := filepath.Glob(filepath.Join(env.Store.Dir, "backups", "*", "*"))
	if len(backups) == 0 {
		t.Error("no backup written before editing")
	}
}

func TestCrontabUndoRewritesViaStdin(t *testing.T) {
	f := newFake().on("crontab -l", "0 * * * * backup.sh\n*/5 * * * * agent-sync.sh\n")
	env := testEnv(t, f, "linux")
	c := added("crontab", "crontab#1|*/5 * * * * agent-sync.sh", snapshot.Item{Value: "*/5 * * * * agent-sync.sh", Attrs: map[string]string{"line": "2"}})
	if err := (Crontab{}).Undo(env, c).Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.stdin["crontab -"]; got != "0 * * * * backup.sh\n" {
		t.Errorf("new crontab = %q", got)
	}
}

func TestCrontabMissingIsEmpty(t *testing.T) {
	f := newFake().fail("crontab -l", "crontab: no crontab for sujal")
	items, err := Crontab{}.Collect(context.Background(), testEnv(t, f, "linux"))
	if err != nil || len(items) != 0 {
		t.Fatalf("items=%v err=%v", items, err)
	}
}

func TestGitConfig(t *testing.T) {
	items := parseGitConfig([]byte("user.email=me@example.com\nsafe.directory=/a\nsafe.directory=/b\nalias.lg=log --graph=x\n"))
	if got := keys(items); !reflect.DeepEqual(got, []string{"user.email=me@example.com", "safe.directory=/a", "safe.directory#2=/b", "alias.lg=log --graph=x"}) {
		t.Fatalf("got %v", got)
	}
	env := testEnv(t, newFake(), "linux")
	ch := diffOf(t, "gitconfig",
		[]snapshot.Item{{Key: "user.email", Value: "me@example.com", Attrs: map[string]string{"name": "user.email"}}},
		[]snapshot.Item{{Key: "user.email", Value: "agent@example.com", Attrs: map[string]string{"name": "user.email"}}})
	a := GitConfig{}.Undo(env, ch[0])
	if a.Command != "git config --global --fixed-value --replace-all user.email me@example.com agent@example.com" {
		t.Errorf("changed: %s", a.Command)
	}
}

func TestPortsParsers(t *testing.T) {
	lsof := "p812\ncpostgres\nR1\nf7\nn127.0.0.1:5432\nf8\nn[::1]:5432\np9001\ncnode\nR9000\nf22\nn*:3000\n"
	ls := parseLsof([]byte(lsof))
	if len(ls) != 3 || ls[0].port != "5432" || ls[0].ppid != 1 || ls[2].command != "node" || ls[2].ppid != 9000 {
		t.Fatalf("lsof: %+v", ls)
	}
	ss := `LISTEN 0 511 *:3000 *:* users:(("node",pid=4242,fd=21))
LISTEN 0 4096 127.0.0.53%lo:53 0.0.0.0:*
LISTEN 0 128 [::]:8080 [::]:* users:(("python3",pid=77,fd=3))
`
	got := parseSS([]byte(ss))
	if len(got) != 2 || got[0].port != "3000" || got[0].pid != 4242 || got[1].port != "8080" || got[1].command != "python3" {
		t.Fatalf("ss: %+v", got)
	}
}

func TestSameProgram(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"/usr/local/bin/node", "node", true},
		{"python3.12", "python3", true},
		{"com.docker.backend", "com.docker.ba", true},
		{"nginx", "node", false},
		{"", "node", false},
	} {
		if got := sameProgram(c.a, c.b); got != c.want {
			t.Errorf("sameProgram(%q,%q) = %v", c.a, c.b, got)
		}
	}
}

func TestStopProcessRefusesRecycledPID(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip("no sleep binary")
	}
	// Reap the child as soon as it exits; a zombie would still look alive.
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	defer func() { _ = cmd.Process.Kill(); <-done }()
	env := testEnv(t, ExecRunner{}, "linux")
	pid := cmd.Process.Pid
	if err := stopProcess(context.Background(), env, pid, "node", false); err == nil {
		t.Fatal("should refuse: pid belongs to sleep, not node")
	}
	if err := stopProcess(context.Background(), env, pid, "sleep", false); err != nil {
		t.Fatalf("stop sleep: %v", err)
	}
	if err := stopProcess(context.Background(), env, 1, "init", false); err == nil {
		t.Error("must never signal pid 1")
	}
}

func TestDockerParseAndUndo(t *testing.T) {
	items := parseDocker(
		[]byte(`{"ID":"ab12","Names":"pg","Image":"postgres:17","State":"running"}`+"\n"),
		[]byte(`{"Driver":"local","Name":"pgdata"}`+"\n"),
		[]byte(`{"Repository":"postgres","Tag":"17","ID":"sha1","Size":"438MB"}`+"\n"+`{"Repository":"<none>","Tag":"<none>","ID":"sha2","Size":"1GB"}`+"\n"),
	)
	if got := keys(items); !reflect.DeepEqual(got, []string{"container/pg=running", "volume/pgdata=", "image/postgres:17=sha1", "image/sha2=sha2"}) {
		t.Fatalf("got %v", got)
	}
	env := testEnv(t, newFake(), "linux")
	if a := (Docker{}).Undo(env, added("docker", "container/pg", items[0])); a.Command != "docker rm -f pg" || a.Phase != PhaseStop {
		t.Errorf("container: %+v", a)
	}
	if a := (Docker{}).Undo(env, added("docker", "volume/pgdata", items[1])); a.Phase != PhaseCleanup {
		t.Errorf("volumes go after containers: %+v", a)
	}
}

func TestBinsSkipsShimsOwnedByOtherTools(t *testing.T) {
	env := testEnv(t, newFake(), "linux")
	bin := filepath.Join(env.Home, ".local", "bin")
	_ = os.MkdirAll(bin, 0o755)
	_ = os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh"), 0o755)
	_ = os.Symlink(filepath.Join(env.Home, ".local/share/uv/tools/ruff/bin/ruff"), filepath.Join(bin, "ruff"))
	_ = os.Symlink("/opt/thing", filepath.Join(bin, "thing"))
	items, _ := Bins{}.Collect(context.Background(), env)
	var names []string
	for _, it := range items {
		names = append(names, filepath.Base(it.Key))
	}
	if !reflect.DeepEqual(names, []string{"claude", "thing"}) {
		t.Fatalf("got %v", names)
	}
	a := Bins{}.Undo(env, added("bin", items[0].Key, items[0]))
	if err := a.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(items[0].Key); !os.IsNotExist(err) {
		t.Error("binary not moved to trash")
	}
}

func TestSystemdUnitStatesUseOutputNotExitCode(t *testing.T) {
	f := newFake()
	f.bins["systemctl"] = true
	f.replies["systemctl --user is-active a.service b.timer"] = reply{out: "active\ninactive\n", err: os.ErrInvalid}
	got := unitStates(context.Background(), testEnv(t, f, "linux"), "is-active", []string{"a.service", "b.timer"})
	if !reflect.DeepEqual(got, []string{"active", "inactive"}) {
		t.Errorf("got %v", got)
	}
}

func TestShellJoin(t *testing.T) {
	got := shellJoin([]string{"git", "config", "--add", "alias.lg", "log --graph", "it's"})
	if got != `git config --add alias.lg 'log --graph' 'it'\''s'` {
		t.Errorf("got %s", got)
	}
}
