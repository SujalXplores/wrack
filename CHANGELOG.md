# Changelog

## 0.1.0

First release.

- `snap`, `report`, `revert`, `sweep`, `run`, `list`, `prune` and `sources` commands.
- Sources: Homebrew, npm, pnpm, pipx, uv, cargo, user bin directories, launchd, systemd user units, crontab, shell and tool config files, global git config, TCP listeners and Docker.
- Revert shows a plan first, backs up every file it edits, moves removed files to a trash folder, and checks a PID still belongs to the same program before stopping it.
- Secrets are masked in all output, including `--json`.
