<p align="center">
  <img src="assets/banner.svg" alt="wrack: see what your AI agent left on your machine, then put it back" width="100%">
</p>

<p align="center">
  <a href="https://github.com/SujalXplores/wrack/actions/workflows/ci.yml"><img src="https://github.com/SujalXplores/wrack/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/SujalXplores/wrack/releases/latest"><img src="https://img.shields.io/github/v/release/SujalXplores/wrack?color=14b8a6&label=release" alt="Latest release"></a>
  <a href="https://pkg.go.dev/github.com/SujalXplores/wrack"><img src="https://pkg.go.dev/badge/github.com/SujalXplores/wrack.svg" alt="Go Reference"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/SujalXplores/wrack?color=14b8a6" alt="Go version">
  <img src="https://img.shields.io/badge/dependencies-0-14b8a6" alt="Zero dependencies">
  <img src="https://img.shields.io/badge/macOS%20%7C%20Linux-0A1020" alt="macOS and Linux">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/SujalXplores/wrack?color=F2C879" alt="MIT license"></a>
  <a href="https://github.com/SujalXplores/wrack/stargazers"><img src="https://img.shields.io/github/stars/SujalXplores/wrack?style=flat&color=FF7A66&label=stars" alt="GitHub stars"></a>
</p>

<p align="center">
  <b>Your AI agent changed more than your repo.</b><br>
  wrack shows you exactly what, and puts it back with one command.
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#what-it-watches">What it watches</a> ·
  <a href="#faq">FAQ</a> ·
  <a href="#contributors">Contributors</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

<p align="center">
  <img src="assets/demo.svg" alt="Terminal demo: wrack run reports the packages, shell lines and servers an agent session left behind, then wrack revert undoes them" width="820">
</p>

## Why

Coding agents like Claude Code, Codex and Cursor run real shell commands on your machine. Along the way they `brew install` things, add `export` lines to `~/.zshrc`, install global npm packages, write LaunchAgents that start at login, and leave dev servers running on port 3000.

`git diff` shows none of that. Agent checkpoints only rewind files inside the project. So the leftovers pile up, and weeks later you find a background service you never asked for.

**wrack** is the wrack line for your machine: the strip of debris the tide leaves behind, made visible and easy to clean up.

## How it works

| Step | Command | What happens |
|---|---|---|
| **1. Snapshot** | `wrack snap` | Records your packages, shell files, services, ports and containers. Takes a few seconds and stays on your machine. |
| **2. Diff** | `wrack report` | Shows what changed since then, grouped by tool, with secrets masked. |
| **3. Revert** | `wrack revert` | Shows a plan, asks you, then undoes each change with the tool that made it: `brew uninstall`, `npm uninstall -g`, `launchctl bootout`, or removing the exact line from `~/.zshrc`. |

Or do all three around a session with `wrack run -- <your agent>`.

## Install

**With npm** (macOS and Linux, Node 18+):

```sh
npm install -g wrack
# or run it once without installing
npx wrack --help
```

**With Go** (1.24+):

```sh
go install github.com/SujalXplores/wrack/cmd/wrack@latest
```

**Prebuilt binary** (macOS Apple Silicon shown; use `darwin_amd64`, `linux_amd64` or `linux_arm64` as needed):

```sh
curl -fsSL https://github.com/SujalXplores/wrack/releases/latest/download/wrack_darwin_arm64.tar.gz | tar -xz wrack
sudo mv wrack /usr/local/bin/
```

**Shell completion** (optional):

```sh
source <(wrack completion bash)                        # bash: add to ~/.bashrc
wrack completion zsh > "${fpath[1]}/_wrack"            # zsh
wrack completion fish > ~/.config/fish/completions/wrack.fish
```

wrack is a single binary with no dependencies, and it never needs root.

## Quick start

```sh
wrack run -- claude          # snapshot, run the agent, report what it left behind
wrack revert claude          # review the plan and undo it
```

That's the whole loop. If you'd rather take snapshots yourself:

```sh
wrack snap -l before-upgrade   # 1. record machine state
                               # 2. let the agent work
wrack report before-upgrade    # 3. see what changed
wrack revert before-upgrade    # 4. undo it, after you approve the plan
wrack sweep                    # or only stop leftover servers and containers
```

<details>
<summary><b>All commands</b></summary>

| Command | What it does |
|---|---|
| `wrack run [-l label] -- cmd...` | Snapshot, run the command, snapshot again, print the report. The command's exit code passes through. |
| `wrack snap [-l label]` | Record machine state now. `-q` prints only the ID. |
| `wrack report [from] [to]` | Show changes, by default from the latest snapshot to now. `--json` for scripts and agents, `--exit-code` exits 3 when something changed, `--all` lists every Homebrew dependency. |
| `wrack revert [from]` | Plan and apply the undo. `--dry-run`, `--pick` to approve each step, `--only brew,files`, `--yes` for scripts, `--force` to SIGKILL stubborn processes. |
| `wrack sweep [from]` | Stop listeners and containers started since the snapshot. Leaves packages and files alone. |
| `wrack list` | Show saved snapshots. |
| `wrack prune [--keep N]` | Delete old snapshots (keeps 20). |
| `wrack sources` | Show which sources work on this machine. |
| `wrack completion <shell>` | Print a bash, zsh or fish completion script. |

A snapshot ref is `latest` (the default), a label, an ID, a unique ID prefix, or `now`.

</details>

## What it watches

| Source | What's recorded | How it's undone |
|---|---|---|
| **brew** | formulae, casks, taps | `brew uninstall`, `brew untap`, reinstall. Dependencies that arrived in the same window are removed only if nothing else uses them. |
| **npm**, **pnpm** | global packages and versions | uninstall, reinstall, or go back to the old version |
| **pipx**, **uv**, **cargo** | installed tools and versions | uninstall, or reinstall at the old version |
| **bin** | `~/.local/bin`, `~/bin`, Go's bin dir | move new binaries to wrack's trash |
| **launchd** <sub>macOS</sub> | `~/Library/LaunchAgents` and whether each is loaded | `brew services stop` for Homebrew services, otherwise `launchctl bootout`. Edited or deleted plists are restored. |
| **systemd** <sub>Linux</sub> | user units and their enabled/active state | disable new units, restore edited or deleted ones |
| **crontab** | each line | remove or restore single lines |
| **files** | each line of `~/.zshrc`, `~/.bashrc`, `~/.profile` and friends, fish config, `~/.ssh/config`, `~/.npmrc`, `/etc/hosts` | remove exactly the lines that were added. Your own later edits stay. |
| **gitconfig** | `git config --global` | unset, restore, or set the old value |
| **ports** | TCP listeners you own | SIGTERM, or SIGKILL with `--force` |
| **docker** | containers, volumes, images | remove what's new, start or stop containers |

wrack doesn't scan your whole disk. It watches the places where agents make changes that last, and that a code review will never show you. [Want another one?](https://github.com/SujalXplores/wrack/issues/new?template=new_source.yml)

## Safe by design

- **You see the plan first.** Nothing changes until you say yes. Without a terminal it refuses unless you pass `--yes`.
- **Nothing is deleted.** Files are backed up before every edit, and removed files go to a trash folder you can restore from.
- **No wrong kills.** Before stopping a process, wrack checks the PID still belongs to the same program.
- **No false alarms.** If a source can't be read (Docker isn't running, say), it's left out of the diff instead of showing up as "everything removed".
- **Honest about limits.** Changes it can't undo safely, like a Homebrew upgrade, are listed under "Needs you" with the reason.
- **Secrets stay hidden.** API keys, tokens and passwords are masked in every report and in `--json`.

## Works with your agent

**Any agent:** wrap it.

```sh
wrack run -- codex
wrack run -l cursor-task -- cursor-agent "migrate to vitest"
```

**Claude Code:** snapshot every session automatically. Add this to `~/.claude/settings.json`:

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

Then run `wrack report claude` whenever you want to see what the current session changed.

**Let the agent clean up after itself:** [`skills/wrack/SKILL.md`](skills/wrack/SKILL.md) teaches an agent to read `wrack report --json` and sweep its own leftovers before it says it's done.

## FAQ

<details>
<summary><b>Isn't this what git or agent checkpoints do?</b></summary>

Those track files inside your project. wrack tracks your machine: package managers, shell startup files, services, ports and containers. The two work well together.
</details>

<details>
<summary><b>Will revert undo things I changed myself?</b></summary>

wrack sees every change since the snapshot, whoever made it. That's why it always shows the plan first. Use `--pick` to approve steps one by one, or `--only brew,npm` to limit it to certain sources.
</details>

<details>
<summary><b>Does anything leave my machine?</b></summary>

No. Snapshots live in `~/.local/state/wrack` (or `$XDG_STATE_HOME/wrack`, or `$WRACK_HOME`). They keep raw values, because restoring a line needs the original text, so they're written with `0600` permissions in a `0700` directory. `wrack prune` deletes old ones.
</details>

<details>
<summary><b>What can't it undo?</b></summary>

Homebrew can't install an older version on request, so upgrades are reported but not reverted. wrack can stop processes but can't restart ones that disappeared. `/etc/hosts` needs root, so wrack tells you what to change instead of using sudo.
</details>

<details>
<summary><b>Windows?</b></summary>

Not yet. wrack supports macOS and Linux. WSL counts as Linux.
</details>

<details>
<summary><b>Why the name?</b></summary>

On a beach, the wrack line is where the tide leaves its seaweed and junk. An agent session is the tide.
</details>

## Contributors

Thanks to everyone who has helped build wrack. Your avatar joins this wall automatically when your first pull request is merged.

<a href="https://github.com/SujalXplores/wrack/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=SujalXplores/wrack" alt="People who have contributed to wrack">
</a>

## Contributing

wrack is young and built to grow one source at a time. Adding support for a new tool is usually one small file and a test. [CONTRIBUTING.md](CONTRIBUTING.md) walks through it, and the [good first issues](https://github.com/SujalXplores/wrack/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22) are a good place to start.

```sh
git clone https://github.com/SujalXplores/wrack && cd wrack
make test
```

## Like it?

If wrack caught something your agent left behind, [give it a star ⭐](https://github.com/SujalXplores/wrack/stargazers). It helps other people find it, and it tells me which direction to keep building in.

## License

[MIT](LICENSE) © Sujal
