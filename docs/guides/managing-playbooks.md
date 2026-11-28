# Managing playbooks

Creating, installing, linking, launching, renaming, updating and deleting them,
and keeping a whole setup in one playbook file. The statements below are the
[CLI grammar](../../SPEC.md); keywords are
case-insensitive.

cpb reuses your existing Claude Code authentication for new playbooks, so a new
playbook normally opens Claude Code directly instead of asking you to log in
again. How depends on whether you use a long-lived token; see
[Authentication](authentication.md).

## Create your own playbook

```bash
cpb CREATE PLAYBOOK experiment
experiment
```

This creates `~/.claude-playbooks/experiment`, drops in a starter `CLAUDE.md`
that introduces the playbook concept to the session opened inside it, syncs
Claude auth metadata, and registers a launcher command named `experiment`: a
symlink to the `cpb` binary on your PATH. It works immediately, in
every shell, with no rc-file edit.

```bash
cpb CREATE PLAYBOOK backend SET launcher = 'be'          # the launcher is `be`
cpb CREATE PLAYBOOK scratch SET launcher = ''          # no launcher
cpb CREATE PLAYBOOK boxed SET sandbox.always = true, login = isolated   # always sandboxed, with its own login
cpb CREATE PLAYBOOK IF NOT EXISTS experiment  # a no-op when it exists
cpb CREATE OR ALTER PLAYBOOK experiment SET global_instructions = inherited   # creates, or applies the SET list as ALTER would
```

Run it without the launcher, passing Claude Code flags after the name:

```bash
cpb run experiment
cpb run experiment --model claude-opus-5 --permission-mode auto
```

## See what is installed

```bash
cpb SHOW                          # the same as SHOW PLAYBOOKS
cpb SHOW PLAYBOOK experiment      # path, version, source, launcher, env sets, variables, sandbox
cpb SHOW PLAYBOOKS --json         # the form for scripts
```

```
NAME        VERSION  LAUNCHER  ENV SETS  SOURCE
awesome     1.4.0    ap        tracing   https://github.com/user/awesome
experiment  -        -         -         -
```

The human layout may change between releases; scripts read `--json`.

## Install a shared playbook repo

`CREATE PLAYBOOK … FROM` installs from a source: it clones a git repository or copies a local directory, installs it under the name
you give and creates its launcher: the name you give, unless you name another
one. A source never chooses this machine's commands: a `launcher` in its manifest is ignored, with a note.

```bash
cpb CREATE PLAYBOOK awesome-dba FROM https://github.com/ramazanpolat/awesome-claude-playbooks BRANCH v2.0.0 SUBDIR playbooks/dba
cpb CREATE PLAYBOOK team-tools FROM https://github.com/user/awesome BRANCH main SET launcher = 'tt'
cpb CREATE PLAYBOOK mine FROM ~/dev/my-playbook        # a local directory, copied
```

### Install one playbook from a larger repo

```bash
cpb CREATE PLAYBOOK dba FROM https://github.com/user/awesome SUBDIR playbooks/dba SET launcher = 'ap-dba'
cpb CREATE PLAYBOOK dba FROM https://github.com/user/awesome/tree/main/playbooks/dba   # the same, as a GitHub tree URL
```

Cherry-picked installs are flat top-level playbooks. Branch names containing `/`
are resolved against the repository's remote refs; `BRANCH` makes the boundary
explicit.

## Develop a playbook in place

`LINK` registers a directory you are editing outside `~/.claude-playbooks`, so
changes are live:

```bash
cpb CREATE PLAYBOOK dev LINK ~/dev/my-playbook
cpb CREATE PLAYBOOK dev LINK ~/dev/my-playbook SET launcher = ''
```

A statement never prompts, so the target needs a `.playbook` first (at least
`name = "..."`). A linked playbook's manifest belongs to the target: its
environment and plugin clauses are refused, edit the target's files instead.
Dropping a linked playbook removes only the symlink.

## Launcher commands

`CREATE PLAYBOOK` registers each playbook as a **launcher command**:
a symlink to the `cpb` binary placed next to it (falling back to
`~/.local/bin` when that directory is not writable):

```text
~/.local/bin/experiment -> /usr/local/bin/cpb
```

Invoked through the link, the binary sees the link's name in `argv[0]` and
behaves as `cpb run <name>`, the multicall pattern of busybox and git. The name
resolves against the live registry (directory name first, then the manifest's
`launcher`) at invocation time, so the launcher carries no state that can go stale.
Launchers work from any shell, in scripts and in cron.

A playbook has one launcher: the name `SET launcher` gave it, or its own name.

A new launcher never takes the name of a command you already have. `claude`,
a keyword, or a name already on your PATH (`git`, `python3`) is refused before
anything is created, naming the command it would hide. Give the playbook
another launcher, or none:

```bash
cpb CREATE PLAYBOOK git SET launcher = 'git-pb'   # the playbook is git, the command git-pb
cpb CREATE PLAYBOOK python3 SET launcher = ''     # no launcher: cpb run python3
```

```bash
cpb ALTER PLAYBOOK experiment SET launcher = 'exp'          # set or replace it
cpb ALTER PLAYBOOK experiment SET launcher = 'experiment'   # back to the name
cpb ALTER PLAYBOOK experiment SET launcher = ''           # none
```

Dropping a playbook removes the launchers named for it. It never removes a
launcher another playbook still claims, by spelling or, on a case-insensitive
filesystem, by being the same entry under another spelling. Launchers are only
ever written for the default playbooks root.

## Temporary sessions

`start` runs Claude Code on any directory without registering a playbook:

```bash
cpb start /tmp/scratch
cpb start /tmp/scratch --model claude-opus-5
cpb start /tmp/scratch --delete        # remove the directory when the session ends
```

`--delete` counts only before the path or right after it; later in the line it
goes to `claude` untouched.

## Rename and drop

```bash
cpb ALTER PLAYBOOK experiment RENAME TO lab
cpb ALTER PLAYBOOK lab RENAME TO experiment SET launcher = 'exp'
cpb DROP PLAYBOOK experiment              # asks for confirmation on a terminal
cpb DROP PLAYBOOK IF EXISTS awesome --yes
```

`RENAME TO` is not combined with other clauses in one statement, except the
launcher: use two, so each applies whole or not at all. The launcher itself is
an ordinary key, so `ALTER PLAYBOOK lab SET launcher = 'l', model = 'opus'`
is one statement; the launcher name is checked before anything is written.

## Plugins and the agent

A playbook is Claude Code's user scope, so its plugins and its main-thread agent
are its own:

```bash
cpb ALTER PLAYBOOK k ADD MARKETPLACE team FROM 'github:example/team-plugins' \
    ADD PLUGIN reviewer@team SET agent = 'reviewer'
```

The marketplace and plugin clauses run Claude Code's own `claude plugin …` with
the playbook as `CLAUDE_CONFIG_DIR`, reading the state first so a repeat runs
nothing; `SET agent = '<agent>'` writes `agent` in the playbook's `settings.json`. Sources,
rules and the confirmation guard for marketplace-declared commands are in
[Plugins and the agent](../../SPEC.md#plugins-and-the-agent).

## One file for a whole setup

A **playbook file** (conventionally `playbook.cpb`) holds statements, one per
`;`, and `APPLY` runs it. `SHOW CREATE` writes one from what is installed:

```bash
cpb SHOW CREATE ALL > playbook.cpb       # env sets, accounts, DEFAULTS, playbooks, plugins
cpb APPLY playbook.cpb --dry-run         # what would change, nothing written
cpb APPLY playbook.cpb                   # on another machine, or again here: nothing changes
```

`APPLY` checks every statement (syntax, secret references, `DROP PLAYBOOK` needs
`--yes`) before writing anything, then runs them in order and stops at the first
failure; every statement `SHOW CREATE` writes is safe to repeat, so running the
fixed file again is the recovery. `SHOW CREATE` never prints a credential: a
credential-looking literal becomes a comment and the command exits non-zero
unless `--skip-secrets`. An env set with such a comment is written as
`CREATE ENV IF NOT EXISTS` plus `ALTER ENV`, so applying the file keeps the
value already stored instead of rebuilding the set without it. A file can `INCLUDE 'base.cpb'` another, relative to
itself, so layers stack; see
[playbook.cpb](../../SPEC.md#playbookcpb-show-create-and-apply) and
[INCLUDE](../../SPEC.md#include).

## Update

A playbook built by `APPLY` (the files gave it name-less statements) updates
from those files: `cpb update <name>` applies them again and removes what
they no longer set (see [the `[apply]` record](../../SPEC.md#the-apply-record)).
The rest of this section is about a playbook installed from a source.

Update pulls the playbook from the source recorded in its `.playbook`:

```bash
cpb update awesome --dry-run    # the available version, what it would replace, the migrate step; changes nothing
cpb update awesome
```

A dry run that cannot compare the files says `replaces:  not known` and
exits 3; a script can tell that from an answer, which exits 0. Ctrl-C while
the source is being fetched removes what was fetched and changes nothing.

Git installs record their repository, branch and selected subdirectory, and a
flat, non-linked install updates natively from that source. There is no
delegated update script: the CLI owns the update.

The update replaces only the top-level entries the source itself ships, in place.
Runtime state the source knows nothing about (`data/`, `projects/`, `sessions/`,
`history.jsonl`) is never read, moved or copied, so a session writing to it
during the update cannot lose work. Replaced entries are moved to a timestamped
`.<name>.bak.<stamp>` beside the install first, and rolled back if the overlay
fails. After a successful update the backup keeps only the replaced files (the
old `.playbook` and the preserved files, which hold values, are removed from
it), only the last update's backup is kept, and `DROP PLAYBOOK` removes it.

A source's own `[play]`, `[apply]`, `[skills]` and `[mcp]` records are never
adopted, at install or update: they describe what was done to the author's
install. A source URL carrying a credential (`https://TOKEN@host/…`) is
refused; authenticate with a git credential helper or an SSH remote. Nor
does a source bring one machine's runtime state: installing from a directory
that was used as a config directory leaves its session records, set-aside
logins and backups out, with a note.

Local configuration survives even when the source ships its own copy:
`settings.json`, `settings.local.json`, `.credentials.json` and `.claude.json`
are always restored over the incoming files, and a playbook names anything
further in its manifest:

```toml
[update]
preserve = ["settings.json", "config/local.toml"]
```

New stock settings still arrive alongside (conventionally
`settings.json.template`) for you to merge by hand.

A source can declare a **migrate step**, a script that adapts the install's
own data once the new files are in place:

```toml
[update]
migrate = "migrations/apply.sh"
```

It runs as `<script> <from-version> <to-version> <install-dir>`, in the
install directory, after the registry lock is released (so it may run cpb
statements itself), and it is expected to be idempotent. Nothing runs that the
source does not declare. The step is agreed to before anything changes:
`--dry-run` shows it with its sha256; on a terminal, `update` asks; otherwise
it needs `--yes`, and without it the update is refused and nothing changes.
The script must resolve inside the playbook, and it runs only if its bytes are
still the ones previewed, checked before the lock is released.

A playbook kept by `cpb play` updates from its recorded recipe instead: see
[Play someone else's playbook](play.md). Linked playbooks and manifests that
select their config through a top-level `subdir` cannot be updated this way.
`cpb self-update` updates cpb itself; see
[Installation](installation.md#updating-the-tool).

## Use temporary config locations

For tests or demos, keep playbooks away from your real files:

```bash
CPB_PLAYBOOKS_DIR=/tmp/playbooks cpb CREATE PLAYBOOK demo
cpb --playbooks-dir /tmp/playbooks CREATE PLAYBOOK demo
```

Before a statement, only `--playbooks-dir` and `--launcher-dir` are accepted.
Launcher commands are only managed for the default root (`~/.claude-playbooks`),
so a temporary root never touches your PATH.

## A playbook's bin directory

Some playbooks ship CLI tools in `bin/`. Add them to your PATH yourself:

```bash
export PATH="$HOME/.claude-playbooks/experiment/bin:$PATH"   # in ~/.zshrc
```

## Relationship to CLAUDE.md

A playbook's `CLAUDE.md` is loaded as standing instructions at the start of every
session in it. It is separate from a project's `CLAUDE.md`, and both are loaded:
the playbook's says *how you work*, the project's *what you are working on*.

### The machine's own CLAUDE.md

Claude Code also loads the CLAUDE.md of every directory above the one it
starts in, and `~/.claude`, your machine's own configuration, is one of them.
Without a guard, `~/.claude/CLAUDE.md` and `~/.claude/rules/` would load into
every playbook you run under your home directory. A new playbook has the
guard: its `global_instructions` setting is `'excluded'`.

```bash
cpb EXPLAIN PLAYBOOK work                                        # Global instructions: excluded …
cpb ALTER PLAYBOOK work SET global_instructions = 'inherited'    # let them load
cpb ALTER PLAYBOOK work RESET global_instructions                # back to 'excluded'
cpb "SELECT name, global_instructions FROM PLAYBOOKS"            # which playbooks load them
```

A playbook created before the setting existed loads them until you run
`SET global_instructions = 'excluded'` in it; nothing is changed for you. The
setting stops the loading, not reading: an agent can still open those files
with its Read tool. Reference: [Playbook properties](../../SPEC.md#playbook-properties).
