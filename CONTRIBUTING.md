# Contributing to wrack

Thanks for helping. wrack is small on purpose, so most contributions fit in one afternoon: a new source, a parser fix for a tool's output, or a clearer message.

## Ground rules

- **Never make undo riskier.** A revert that does nothing is fine. A revert that removes something the user wanted is a bug. When in doubt, return a "Needs you" action instead of an automatic one.
- **No new dependencies** unless there is no reasonable way around it. wrack builds with the Go standard library only, and users run it with access to their whole home directory.
- **Parse the tool's own output.** Prefer a tool's JSON or porcelain mode over scraping files it owns.
- **Keep output short and plain.** Reports are read by people and by agents, so every line should be worth reading.

## Set up

You need Go 1.24 or newer, on macOS or Linux.

```sh
git clone https://github.com/SujalXplores/wrack
cd wrack
make test       # vet + tests with the race detector
make lint       # gofmt + staticcheck
make build      # ./wrack
```

Try your build without touching your real snapshots:

```sh
WRACK_HOME=$(mktemp -d) ./wrack snap -l test
WRACK_HOME=... ./wrack report test
```

## Where things live

| Path | What it does |
|---|---|
| `cmd/wrack` | `main`: wires the real environment together. |
| `internal/cli` | Commands, flag parsing, rendering, the revert flow. |
| `internal/snapshot` | Snapshot types, the on-disk store, diffing. |
| `internal/source` | One file per area of the machine. Each source collects items and knows how to undo changes. |
| `internal/mask` | Hides secrets in everything wrack prints. |
| `assets` | Logo, banner, demo. |

## Adding a source

A source is anything that implements `source.Source`:

```go
type Source interface {
	Name() string
	Available(env *Env) error                                  // nil when this machine has the tool
	Collect(ctx context.Context, env *Env) ([]snapshot.Item, error)
	Describe(env *Env, it snapshot.Item) string                // one line for reports
	Undo(env *Env, c snapshot.Change) *Action                  // nil if another action covers it
}
```

1. Create `internal/source/<name>.go`. Look at `packages.go` (Pipx is the shortest complete example) and copy its shape.
2. Pick a stable `Key` for each item, such as the package name, and put what should count as a change in `Value`, such as the version. Extra display data goes in `Attrs`.
3. Write `Undo` for added, removed and changed items. Use the `command(...)` helper for anything that is one program call. Use `manual(...)` when wrack can't do it safely.
4. Pick the right `Phase` so actions run in a sensible order: stop processes, then services, then packages, then cleanup, then file edits.
5. Register it in `All()` in `source.go`.
6. Add tests in `source_test.go` that feed the parser **real output** from the tool (paste it from your terminal) and check the undo commands. The fake runner in `fake_test.go` lets you script command output without installing anything.
7. Add a row to the "What it watches" table in the README.

If collecting can fail for an expected reason, like a daemon not running, return `unavailable("reason")` so the source is skipped quietly instead of reported as broken.

## Pull requests

- Keep each PR to one change. Small PRs get reviewed the same day.
- Run `make test lint` before pushing. CI runs the same checks on macOS and Linux.
- Write commit messages in the imperative ("Add bun source", "Fix lsof parsing for IPv6"), with a body that says why when it isn't obvious.
- Add a line under "Unreleased" in `CHANGELOG.md` for anything a user would notice.

## Credit

Every merged pull request gets you onto the contributors wall in the README, and your change is credited by name in the changelog and the release notes.

## Reporting bugs

Open an issue with the command you ran, what you expected, and the output. `wrack sources` and `wrack version` help a lot. Check the output for anything private before pasting it. wrack masks values that look like secrets, but it can't catch everything.

Security problems go through [SECURITY.md](SECURITY.md), not public issues.

## Releasing (maintainers)

1. Move the "Unreleased" notes in `CHANGELOG.md` under a new version heading.
2. Publish a GitHub release with a tag like `v0.2.0` and the changelog notes. Click "Generate release notes" too, so new contributors are listed and thanked.
3. The release workflow builds the binaries, attaches them to that release, and publishes the same version to npm as `wrack`.

To check the npm package locally, run `make npm` and look in `dist/npm`.

### npm publishing setup (once)

The release workflow publishes with npm trusted publishing, so no npm token is stored anywhere. npm only lets you add a trusted publisher to a package that already exists, and it is removing direct publishing with granular tokens in January 2027, so publish the first version from your own machine:

1. On the release commit, run `npm login`, then `make npm NPM_VERSION=0.1.1` (the version you are releasing) and `npm publish dist/npm`. npm asks for your two-factor code.
2. Publish the GitHub release for that version as usual. The workflow still attaches the binaries, sees that version is already on npm and skips publishing it.
3. On the day of the next release, before publishing it, open the `wrack` package on npmjs.com, then Settings, Trusted publishing, GitHub Actions. Enter `SujalXplores`, `wrack` and `release.yml`, leave the environment empty, and allow `npm publish`. npm drops a trusted publisher that hasn't published within 2 days, so add it close to the release.
