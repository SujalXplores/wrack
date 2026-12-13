# wrack

See what an AI agent left behind on your machine, and put it back.

On a beach, the wrack line is the strip of seaweed and junk the tide leaves behind. Coding agents leave one too: a Homebrew package, a global npm install, a line in `~/.zshrc`, a LaunchAgent that runs at login, a dev server still holding port 3000. Git and agent checkpoints only cover your repo, so none of that shows up in a diff.

wrack snapshots that machine state before a session and diffs it after. Then it undoes each change with the tool that made it.

```console
$ wrack run -- claude
wrack: saved 20261213-091502-3fa1, running claude
...

8 added, 1 changed since "claude" (38 minutes ago)

brew
  + redis 7.4.2
  + 3 dependencies (--all to list)
npm
  + vercel@41.2.0
launchd
  + homebrew.mxcl.redis  (loaded)
files
  ~/.zshrc
    + export OPENAI_API_KEY=sk-p****
gitconfig
  ~ user.email = agent@example.com  (was you@example.com)
ports
  + :3000 node (pid 48211)  detached

Undo with: wrack revert claude
```

```console
$ wrack revert claude
8 added, 1 changed since "claude" (40 minutes ago)

  1. stop node on :3000                                     kill 48211
  2. stop brew service redis                                brew services stop redis
  3. uninstall redis                                        brew uninstall --formula redis
  4. uninstall vercel                                       npm uninstall -g vercel
  5. remove 3 dependencies if unused                        brew uninstall --formula <each unused dependency>
  6. remove from ~/.zshrc: export OPENAI_API_KEY=sk-p****   edit ~/.zshrc (backup kept)
  7. set user.email back                                    git config --global --fixed-value --replace-all user.email you@example.com agent@example.com

Apply 7 actions? [y/N]
```

## Install

```sh
go install github.com/SujalXplores/wrack/cmd/wrack@latest
```

Or download a binary from [Releases](https://github.com/SujalXplores/wrack/releases). wrack runs on macOS and Linux, has no dependencies outside the Go standard library, and never needs root.

## Use it

Wrap any agent. Its exit code passes through unchanged.

```sh
wrack run -- claude
wrack run -l refactor -- codex exec "upgrade the test runner"
```

Or take snapshots yourself:

```sh
wrack snap -l before-upgrade   # record machine state
# ...let the agent work...
wrack report before-upgrade    # what changed since then
wrack revert before-upgrade    # undo it, after showing you the plan
wrack sweep                    # only stop leftover servers and containers
```

| Command | What it does |
|---|---|
| `wrack run [-l label] -- cmd...` | Snapshot, run the command, snapshot again, print the report. |
| `wrack snap [-l label]` | Record machine state now. `-q` prints only the ID. |
| `wrack report [from] [to]` | Show changes. Defaults to the latest snapshot vs. right now. `--json` for scripts and agents, `--exit-code` to exit 3 when something changed. |
| `wrack revert [from]` | Plan and apply the undo. `--dry-run`, `--pick` to choose each step, `--only brew,files`, `--yes` for scripts. |
| `wrack sweep [from]` | Stop listeners and containers started since the snapshot. Leaves packages and files alone. |
| `wrack list` / `wrack prune` | Show snapshots, delete old ones (keeps 20). |
| `wrack sources` | Show which sources work on this machine. |

A snapshot ref is `latest` (the default), a label, an ID, a unique ID prefix, or `now`.

## What it watches

| Source | Recorded | Undo |
|---|---|---|
| `brew` | formulae, casks, taps | `brew uninstall`, `brew untap`, reinstall. Dependencies that arrived in the same window are removed only if nothing else uses them. |
| `npm`, `pnpm` | global packages and versions | uninstall, reinstall, or install the old version |
| `pipx`, `uv`, `cargo` | installed tools and versions | uninstall or reinstall at the old version |
| `bin` | `~/.local/bin`, `~/bin`, Go's bin dir | move new binaries to wrack's trash |
| `launchd` (macOS) | `~/Library/LaunchAgents` plists and whether they are loaded | `brew services stop` for Homebrew services, otherwise `launchctl bootout` and trash the plist. Edited or deleted plists are restored. |
| `systemd` (Linux) | user units and their enabled/active state | disable and trash new units, restore edited or deleted ones |
| `crontab` | each line | remove or restore single lines |
| `files` | each line of `~/.zshrc`, `~/.bashrc`, `~/.profile` and friends, fish config, `~/.ssh/config`, `~/.npmrc`, `/etc/hosts` | remove the exact lines that were added, put back removed ones. Your own later edits stay. |
| `gitconfig` | `git config --global` entries | unset, restore, or set the old value |
| `ports` | TCP listeners owned by you | SIGTERM, then SIGKILL with `--force` |
| `docker` | containers, volumes, images | `docker rm -f`, `docker volume rm`, `docker image rm`, start or stop containers |

wrack deliberately does not watch your whole disk. It looks at the places where agents change machines in ways that last, and that a code review will never show you.

## How revert stays safe

- It always prints the plan first. Without a terminal it changes nothing unless you pass `--yes`.
- Files are backed up before every edit, and files it removes are moved to a trash folder, never deleted.
- Before stopping a process it checks the PID still belongs to the same program, so a recycled PID is left alone.
- If a source fails to collect in either snapshot (Docker not running, say), it is left out of the diff and listed as not compared. A failed read never looks like "everything was removed".
- Changes it cannot undo, like a Homebrew upgrade or a deleted container, are listed under "Needs you" with the reason.

## With Claude Code

Take a snapshot every time a session starts by adding this to `~/.claude/settings.json`:

```json
{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [{ "type": "command", "command": "wrack snap -q -l claude >/dev/null" }]
      }
    ]
  }
}
```

Then `wrack report claude` shows what the current session has changed so far. A snapshot takes a second or two, which is longer than Claude Code allows `SessionEnd` hooks, so take the "after" view on demand instead.

[`skills/wrack/SKILL.md`](skills/wrack/SKILL.md) teaches an agent to check `wrack report --json` and clean up after itself before it says it is done.

## Privacy

Everything stays on your machine, in `~/.local/state/wrack` (or `$XDG_STATE_HOME/wrack`, or `$WRACK_HOME`). Snapshots keep raw values because restoring a line needs the original text, so they are written with `0600` permissions in a `0700` directory. Anything that looks like an API key, token, password, or URL credential is masked in every report and in JSON output. `--reveal` turns masking off. `wrack prune` deletes old snapshots and any saved file copies they referenced.

## Limits

- Homebrew can't install an older version on request, so upgrades are reported, not reverted.
- wrack can stop processes but not restart ones that disappeared.
- `/etc/hosts` needs root to edit, so wrack prints what to change instead of using sudo.
- Only macOS and Linux.

## Development

```sh
make test    # go vet + tests with the race detector
make lint    # gofmt + staticcheck
make build
```

Sources live in [`internal/source`](internal/source). Each one collects items and knows how to undo a change to them. Adding a source means implementing `Collect`, `Describe` and `Undo`, plus a test that feeds it real command output.

## License

[MIT](LICENSE)
