# The terminal UI

`cpb tui` shows who is working, who is stopped at a usage limit and how much
each account has left, and changes playbooks, accounts, env sets and defaults
without a statement to remember. It is a view of the grammar: every screen is
a `cpb SHOW …` you could run, and every change is a statement you see first.

```
cpb tui
```

## The board

```
  Sessions 7  Playbooks 3  Accounts 4  Env sets 3  Defaults  Log       by state

  home            3 live  5h ━━━─────  41% 2h 00m   7d ━━━━━━──  72% 3d 0h
  work            3 live  5h ━━──────  26% 1h 20m   7d ━━━━━━━━ 100% 3d 0h
  gateway         1 live  no usage reported
────────────────────────────────────────────────────────────────────────────────
    Session                       Playbook Account Folder  Worktree      Active
  Stopped at a limit 1
▌ ■ release notes                 alpha    work    app                    limit
  Working 2
  ● translate the guide           router   gateway docs    guide-tr         now
  ● chapter two                   writer   home    book                     now
  Idle under an hour 1
  ○ outline                       writer   home    book                     28m
  Idle today 1
  □ fix the login test            alpha    work    app     fix/login-test    3h
  Quiet for a day or more 2  folded

────────────────────────────────────────────────────────────────────────────────
  release notes  limit resets in 3d 0h
  work, Opus 5.5, ~/DEV/app
  ttys039, pid 40049, started 2d ago
  cd '/home/me/DEV/app' && al --resume bfb2d221-403f-46da-8216-e39b2a71dae9
 enter act  f find  g group  space fold  y copy resume        cpb SHOW SESSIONS
```

- **The accounts in use** are on top: how much of the 5-hour and the weekly
  allowance is used, and when each resets. A wider terminal also says when one
  is about to run out at the pace so far, `week runs out in ~1d 13h`.
- **The sessions** are sorted by what needs you: `■` stopped at a limit, `●`
  working, `○` idle, `·` quiet for a day or more. `□` is an idle one whose
  account is at a limit, so it could not go on if you asked.
- **Everything about the selected one** is under the list, or beside it on a
  wide terminal. `o` opens all of it.
- **`g`** groups by account, playbook or folder instead, and `space` folds a
  group.
- **`y` copies the command that resumes a session** once it ends, from any
  folder. A running session is not resumed, since two processes on one session
  corrupt it. Past sessions are in Claude Code's own picker: `<launcher>
  --resume` in the folder they ran in.

`1` to `6` are the other views: Playbooks, Accounts, Env sets, Defaults, and a
Log of what you changed, copied and exported.

## Find anything

`f` opens one line that everything answers:

| Type | To get |
|---|---|
| `rout` | the sessions, playbooks, accounts and env sets with that in their name |
| `is:limit`, `is:working @claude-work` | the sessions in that state, on that account |
| `cwd:dev/app` | the sessions whose folder has that in its path |
| `wt:login`, `wt:` | the sessions in a git worktree with that in its name or path; in any worktree |
| `alpha model` | what you can do: change alpha's model |

`enter` goes there, or starts the action.

## Change something

`enter` lists what can be done with the selection:

```
╭──────────────────────────────────────────────────────────────────────────╮
│  alpha                                                                   │
│                                                                          │
│  ▌ 1  Accounts                 work                                      │
│    2  Model                    Opus 5.5                                  │
│    3  Env sets                 none                                      │
│    4  Variables                none of its own                           │
│    5  Settings                 launcher, login, agent, status line       │
│    6  Rename                                                             │
│    7  Type another change                                                │
│    8  Show it as statements                                              │
│    9  Export it as alpha.cpb                                             │
│       Drop it…                                                           │
│                                                                          │
│  enter choose   esc close                                                │
╰──────────────────────────────────────────────────────────────────────────╯
```

Pick, reorder or fill in what it asks, and the statement comes back with cpb's
own plan for it:

```
╭──────────────────────────────────────────────────────────────────────────╮
│  ALTER PLAYBOOK alpha USE ACCOUNT work, gateway                          │
│                                                                          │
│  Accounts now    work                                                    │
│  Accounts after  work, gateway                                           │
│                                                                          │
│  Changes playbook alpha.                                                 │
│  Live sessions keep what they started with until relaunched (3 now).     │
│                                                                          │
│  enter apply   y copy the statement   esc back                           │
╰──────────────────────────────────────────────────────────────────────────╯

```

- **Nothing has happened yet.** `enter` applies it, `esc` goes back and keeps what
  you typed, `y` copies the statement for a script.
- **When cpb refuses**, its reason is there instead, and there is nothing to
  apply.
- **Live sessions keep what they started with.** A new account, model or
  variable reaches them when they are relaunched.
- **Deleting a playbook** deletes its history too, so it asks for the name.
- **`n`** makes a new playbook, account or env set.
- **`:`** takes a statement as you would type it after `cpb`, with the same plan
  before it runs. What the menus do not cover, such as plugins and MCP servers,
  is done here. `INCLUDE` is not taken: run a file with `cpb APPLY`.

## Secrets

- **Stored secrets are never shown.** cpb withholds them before the TUI reads
  anything: a reference shows as the reference, a plaintext credential as
  `(redacted, plaintext)`.
- **Set a secret as a reference**, such as `keychain:gh-token`. If you type the
  secret itself, it is masked as you type, and the form asks for a reference.
- **An account's identity label** is left out, so a shared screen does not show
  an e-mail address. The file `e` exports has it.

## Take it with you

| Key | What |
|---|---|
| `y` | copy a session's resume command, or the statement that shows the selection |
| `c` | show the selection's `SHOW CREATE`, without secrets; `y` there copies the text |
| `e` | write that text as `<name>.cpb` in this folder, a recipe `cpb APPLY` re-applies; an existing file is replaced only after a typed `y` |

## Good to know

- **`?`** lists every key.
- **It needs a terminal.** In a script, use the statement a screen names at the
  right of its last line, with `--json`, or `cpb SELECT …`.
- **It gives the terminal back** however it ends: `q`, Ctrl-C, a kill, or a
  crash.
- **Colours** follow your terminal's background. With `NO_COLOR` there are none,
  and the marks and words still say everything.
- **Plain `cpb`** in a terminal ends with the hint `Browse and manage them:
  cpb tui`.

Reference: [cpb tui](../../SPEC.md#cpb-tui).
