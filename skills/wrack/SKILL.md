---
name: wrack
description: Check what this session changed on the user's machine outside the repo (packages, shell files, services, listening ports, containers) and clean up anything the user did not ask for. Use before reporting a task as done whenever you installed something, started a server, or edited a dotfile.
---

# Clean up after yourself with wrack

`wrack` records machine state outside the repository and diffs it. Use it so the user does not find leftovers from your work days later.

## Before you start

If the user has no snapshot for this session yet, take one:

```sh
wrack snap -q -l claude
```

Skip this if a SessionStart hook already does it (`wrack list` shows a recent `claude` snapshot).

## Before you say you are done

1. Read what changed:

   ```sh
   wrack report claude --json
   ```

2. Sort each change into one of two groups:
   - Part of the task. The user asked for it, or the result depends on it. Keep it.
   - A side effect. A dev server you started to test something, a tool you installed only to run once, a line you added to a shell file as a workaround. Clean it up.

3. Stop leftover servers and containers:

   ```sh
   wrack sweep claude --yes
   ```

4. Undo other side effects, one source at a time, after checking the plan:

   ```sh
   wrack revert claude --only npm,files --dry-run
   wrack revert claude --only npm,files --yes
   ```

5. In your final message, list what you kept outside the repo and why, in one short line each.

## Rules

- Never revert something the user asked for, and never revert changes in sources you did not touch.
- Always run `--dry-run` before `--yes` and read the plan.
- Items under "Needs you" cannot be undone automatically. Tell the user about them.
- Values that look like secrets are masked in the output. Do not pass `--reveal`.
