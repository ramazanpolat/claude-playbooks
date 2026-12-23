# 19 — the terminal UI

```
cpb APPLY playbook.cpb
cpb tui
```

`cpb tui` shows what the grammar reads, on one screen per object:

| Key | Screen | The statement behind it |
|---|---|---|
| `1` | the live sessions, by state, under their accounts' usage | `cpb SHOW SESSIONS`, `cpb SHOW USAGE` |
| `2` | Playbooks | `cpb SHOW PLAYBOOKS` |
| `3` | Accounts | `cpb SHOW ACCOUNTS`, `cpb SHOW USAGE` |
| `4` | Env sets | `cpb SHOW ENVS` |
| `5` | Defaults | `cpb SHOW DEFAULTS` |
| `o` | all of the selection; for a playbook, the variables a launch gets | `cpb EXPLAIN PLAYBOOK browsed` |
| `c` | the selection as statements | `cpb SHOW CREATE PLAYBOOK browsed --skip-secrets` |

**Change it from there.** Press `2`, then `enter` on `browsed`, choose **Env
sets**, press `space` on `tools` to take it off and `enter`. The box shows the
statement and what cpb says it would do:

```
ALTER PLAYBOOK browsed USE ENV ''

Env sets now    tools
Env sets after  none

Changes playbook browsed.
```

`enter` applies it, `esc` goes back. The same line works in a script: `cpb "ALTER
PLAYBOOK browsed USE ENV ''"`.

**Take what you see with you.**
- `y` copies the statement, or on Sessions the command that resumes the
  session once it ends.
- `e` writes the SHOW CREATE text as `browsed.cpb` in this folder. It
  asks before replacing a file.

The `.check` cannot open a terminal in CI. It checks the refusal off a
terminal, each screen's statement, and the plan of the change above.

Reference: [cpb tui](../../SPEC.md#cpb-tui).
