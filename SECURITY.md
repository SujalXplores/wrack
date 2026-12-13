# Security policy

wrack runs commands on your machine and reads files that often contain secrets, such as `~/.zshrc` and `~/.npmrc`. We take reports about it seriously.

## Reporting a vulnerability

Please **don't open a public issue**. Use GitHub's private reporting instead: open the [Security tab](https://github.com/SujalXplores/wrack/security) and choose "Report a vulnerability". If that isn't available, contact the maintainer through the email on [@SujalXplores](https://github.com/SujalXplores)'s profile.

Include what you ran, what happened, and the version (`wrack version`). You can expect a first reply within a few days.

## In scope

- A revert that changes or deletes something it shouldn't, or acts on the wrong process.
- Secrets showing up unmasked in `report`, `revert` or `--json` output (without `--reveal`).
- Snapshot or backup files readable by other users.
- Command injection through package names, file contents, labels or other collected data.

## Out of scope

- Anything that needs an attacker who already runs code as your user.
- Secrets that don't match a common pattern. Masking is a best effort, so please report these as normal issues with an example.

## Supported versions

Fixes go into the latest release only.
