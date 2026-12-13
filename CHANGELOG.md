# Changelog

All notable changes to wrack are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## Unreleased

- Sort TCP port changes numerically in text and JSON reports ([#8](https://github.com/SujalXplores/wrack/pull/8), thanks [@AyushPaul26](https://github.com/AyushPaul26)).

## 0.1.0 (2026-12-13)

First release.

- `snap`, `report`, `revert`, `sweep`, `run`, `list`, `prune` and `sources` commands.
- Sources: Homebrew, npm, pnpm, pipx, uv, cargo, user bin directories, launchd, systemd user units, crontab, shell and tool config files, global git config, TCP listeners and Docker.
- Revert shows a plan first, backs up every file it edits, moves removed files to a trash folder, and checks a PID still belongs to the same program before stopping it.
- Secrets are masked in all output, including `--json`.
- Shell completions for bash, zsh and fish (`wrack completion <shell>`), included in release archives.
