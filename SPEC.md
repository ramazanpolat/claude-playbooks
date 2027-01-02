# cpb specification

`cpb` is a CLI tool for creating and managing **Claude Code playbooks**. A playbook is an isolated Claude Code instance — a directory with its own settings, CLAUDE.md, hooks, MCP servers, and history, completely separate from the default `~/.claude/` installation and from every other playbook.

Playbooks solve a simple problem: Claude Code stores everything in a single config directory. If you want to try a new hook, a different model default, or a custom CLAUDE.md without risking your main setup, you need a separate environment. Under the hood, a playbook is just a directory, and Claude Code reads from wherever `CLAUDE_CONFIG_DIR` points. `cpb` makes creating, running, sharing, and maintaining those directories easy.

This is the specification of cpb v4: what every statement, command and file
does. A section that describes something not built yet is marked **planned**.

## Concepts

### Isolation

Every playbook is a directory that Claude Code treats as its entire configuration root. Launching Claude Code with `CLAUDE_CONFIG_DIR=<dir>` gives it a separate configuration: its own settings, plugins, memory and login state.

```bash
# Default Claude Code
claude

# An isolated playbook
CLAUDE_CONFIG_DIR=~/.claude-playbooks/experiment claude
```

`cpb` is a thin convenience layer over this pattern.

**Separate, not sealed.** Claude Code still walks from the working directory
up through its ancestors loading CLAUDE.md files, and `$HOME/.claude`, the
machine's own configuration, is one of them: a playbook run anywhere under
`$HOME` loads `~/.claude/CLAUDE.md` and `~/.claude/rules/` unless its
`global_instructions` setting is `'excluded'`, which a new playbook's is (see
"Playbook properties"). The login is shared with `~/.claude` unless `login` is
`'isolated'`.

### The playbooks root

All playbooks live under a single **playbooks root** directory. The default is `~/.claude-playbooks/`. This is configurable via the `--playbooks-dir` flag or the `CPB_PLAYBOOKS_DIR` environment variable, applied globally to every command.

### Playbook discovery

Discovery is a single, flat rule:

- **Each direct child directory of the playbooks root is exactly one playbook.**

That is the whole rule. There is no nesting, no groups, no "container" type, no depth limit to reason about, and no manifest declaration that changes discovery. A directory does not need a `.playbook` file to be a playbook; if one is present it supplies metadata only.

```
~/.claude-playbooks/
    experiment/                 ← playbook (no manifest needed)
        CLAUDE.md
    sre/                        ← playbook (installed from a monorepo subdir)
        .playbook               ← optional metadata
        CLAUDE.md
        settings.json
    dba/                        ← playbook
        CLAUDE.md
```

Directories nested more deeply than the first level are just ordinary files belonging to a playbook — they are never themselves discovered as playbooks. If you drop a whole monorepo into the root by hand, the tool sees one playbook (the top directory), not the playbooks inside it; use `CREATE PLAYBOOK <name> FROM <source> SUBDIR <dir>` to extract the slice you actually want.

### Playbook names

A playbook's **name** is simply its directory name under the playbooks root:

- `experiment`
- `sre`
- `dba`

Names are used wherever a playbook is referenced: `run`, `auth status`, `update`, and every statement that names a playbook. Env set names are a separate namespace (`CREATE ENV`).

The charset is enforced for names being **created** (`CREATE PLAYBOOK`, with `FROM`, `LINK` or neither, and `ALTER PLAYBOOK … RENAME TO`): a name must match `^[A-Za-z0-9_][A-Za-z0-9_-]*$` — letters, digits, underscores and dashes, starting with an alphanumeric or underscore. A playbook name is interpolated into a launcher command name, a `run <name>` argument, and commands printed for the pilot to paste, so shell metacharacters are rejected at the front door rather than escaped at each site. Names must not start with `.` (to avoid hidden directories) and must not contain `/` or `\` (names are single directory segments, never paths). Lookup paths (`DROP PLAYBOOK`, discovery) only require a single path segment, so an existing playbook with an odd name can still be listed, run and removed.

### Objects

| Object | What it is | Lives at |
|---|---|---|
| `PLAYBOOK` | an installed playbook: dir, launcher, source, attached ENVs, own variables | `<root>/<name>/` |
| `ENV` | an **env set**: a named, reusable set of variables | `<root>/.env-sets/<name>.toml` |
| `DEFAULTS` | the machine-wide layer under every playbook: an ordered list of env sets; a singleton, no name | `<root>/.env-sets/.defaults` |
| `ACCOUNT` | where requests go and how they authenticate: provider, address, identity, one credential, model names (since v4.2.0) | `<root>/.accounts/<name>.toml` |

Two words keep the variables apart: **`ENV` is a named set**, **`VAR` is one
variable**. "Profile" is deliberately not a keyword: it would be ambiguous with other
tools' profiles.

**A playbook routed away from Anthropic** runs on an account whose
`base_url` is not Anthropic's, and sends every request there, with what its
`CLAUDE.md` holds. The `CLAUDE.md` that `CREATE PLAYBOOK` writes imports
nothing; whatever you add to it, `@` imports included, goes along. Such an
account carries the provider's own key, and none of your Claude logins is
reachable during its runs; `SET login = 'isolated'` gives the playbook a login
of its own (a shared one is refused on such an account), and
`global_instructions = 'excluded'` (the default) keeps `~/.claude`'s
CLAUDE.md and rules out of it ([example 15](examples/15-third-party-route/)).

## Statement grammar

### Shape

One regular grammar, read and written like DDL: you *command* cpb.

```
cpb  <VERB>   <OBJECT>   <name>   <clause> <clause> ...
     ALTER    PLAYBOOK   work     USE ENV tracing  SET VAR FOO=1
```

- Keywords are **case-insensitive**. Docs write them in capitals.
- Clauses are **two words** (`SET VAR`, `USE ENV`), never hyphenated.
- Lists are **space-separated**, without commas. An unquoted comma at the
  end of an item is read as a separator when another item follows it
  (`SET A=1, B=2`, `USE ENV a, b`); a final value keeps its comma, so
  `SET NO_PROXY=a,b,` stores `a,b,`. Quote a value to be explicit. In a
  file a comma after a quoted item, or standing alone, always separates
  (`'a', 'b'`, `'a' , 'b'`). MCP `ARGS` are the exception for unquoted
  words: `ARGS a, b` keeps `a,` as written, since an argument may end in
  a comma.
- Names follow the rules each object already has: a playbook name is
  letters, digits, `_` and `-`; an env set name also allows dots
  (`glm-5.3`). An **unquoted keyword is not a valid new name** (refused with an error naming the keyword); quoted, it is one, which is how `SHOW CREATE` writes such a name back, and an existing object whose name is a keyword can be addressed in the name slot. A launcher name is never a keyword, quoted or not.
- **Global flags go before the verb** (`cpb --playbooks-dir X ALTER …`), and
  `CPB_PLAYBOOKS_DIR` works as it does for every command. cpb recognises a statement before
  its flag parser runs, so every word after the verb belongs to the
  statement: `SET VAR OPTS=-v` is a value, and `--dry-run` /
  `--skip-secrets` are the statement's own.

### Grammar

```
command    := write | read | select | APPLY <file> [<file> ...] [TO <playbook|dir>] [--dry-run] [--yes]
                                           TO: see "Targets"
                                           select: see SELECT

write      := CREATE ENV [IF NOT EXISTS] <name> [env-clause ...]
            | CREATE OR REPLACE ENV <name> [env-clause ...]
            | ALTER  ENV <name> env-clause ...
            | DROP   ENV [IF EXISTS] <name>
            | CREATE [OR ALTER] PLAYBOOK [IF NOT EXISTS] <name> [origin] [SET property, ...] [RESET key, ...] [USE ENV <env> ...]
                                           RESET: OR ALTER only; on a new playbook, it acts on what FROM installed
            | ALTER  PLAYBOOK [<name>] pb-clause ...   no name: a recipe, see "Targets"
            | DROP   PLAYBOOK [IF EXISTS] <name> [--yes]
            | ALTER  DEFAULTS defaults-clause ...
            | CREATE [OR REPLACE] ACCOUNT [IF NOT EXISTS] <name> SET account-pair, ... [AS PLAINTEXT] [ADD MODEL ...]
            | ALTER  ACCOUNT <name> { SET account-pair, ... [AS PLAINTEXT] | RESET <key>, ...
                                    | ADD MODEL '<id>' [LABEL '<text>'] [DESCRIPTION '<text>'] [BEHAVES AS '<id>']
                                    | DROP MODEL '<id>' } ...
            | DROP   ACCOUNT [IF EXISTS] <name>
                                           see "CREATE / ALTER / DROP ACCOUNT"; an account's ADD MODEL rows
                                           show on every launch on it, and name its slots (model_picker.mode
                                           is an account key too); see "Account model rows"
            | CREATE SECRET [IF NOT EXISTS] '<ref>' [--dry-run] [--json]
                                           asks a person for the value at their own terminal; the value is
                                           never part of the statement; see "CREATE SECRET"

origin     := FROM <source> [BRANCH <ref>] [SUBDIR <dir>]   install from a source
            | LINK <dir>                                    develop in place
property   := <key> = <value>             launcher, login, global_instructions, model, agent, sandbox.<key>,
                                           statusline.command, statusline.refresh, model_picker.mode,
                                           model_picker_defaults, failover, label_vars
                                           see "Playbook properties"
value      := '<string>' | <word> | <integer> | true | false | [ '<string>', ... ] | '<item>,<item>'
                                           a one-word value bare or quoted; a list also comma-joined

env-clause := SET [VAR] <key>=<value> ... [AS PLAINTEXT]
                                           literal values; AS PLAINTEXT: see Secrets
            | SET [VAR] <key> FROM '<ref>' secret by reference; resolved at launch
            | BLOCK [VAR] <key> ...        removed at launch even if the shell exports it
            | UNSET [VAR] <key> ...        forgotten; the layer below applies again
            | DESCRIPTION '<text>'

set-clause := USE ENV <env> ...            replace the attached list with exactly these, in order
            | ADD ENV <env> [FIRST | LAST | BEFORE <env> | AFTER <env>]
                                           insert one (default LAST)
            | DROP ENV <env> ...           detach
            | REPLACE ENV <old> WITH <new> swap one set, keeping its position
                                           USE ENV '' states the empty list
            | USE ACCOUNT <account>, ...   the accounts it may run on, the first by default
                                           USE ACCOUNT '' states the empty list

defaults-clause := set-clause
            | SET secret_helper = '<command>'   the secret helper (see Secrets)
            | RESET secret_helper
            | SET failover = 'off' | 'on', failover_accounts = ['<account>', ...],
                  failover_max_context = <tokens>   account failover (see Account failover)
            | SET machine_models = ['<model>', ...]   the models of the machine's own login
            | RESET failover, failover_accounts, failover_max_context, machine_models
            | SET label_vars = ['<NAME>', ...]   launch labels from the environment
                                           (see Session labels)
            | RESET label_vars
            | ADD MODEL '<id>' [LABEL '<text>'] [DESCRIPTION '<text>'] [BEHAVES AS '<id>']
                                           a row every launch offers; see "Model picker"
            | DROP MODEL '<id>'

pb-clause  := set-clause
            | SET VAR <key>=<value> ... [AS PLAINTEXT]
                                           the playbook's own layer
            | SET VAR <key> FROM '<ref>'
            | BLOCK VAR <key> ...
            | UNSET VAR <key> ...          forget the playbook's own entry (set, ref or block)
            | RENAME TO <name>
            | ADD MARKETPLACE <name> FROM '<source>'   see "Plugins and the agent"
            | DROP MARKETPLACE <name>
            | ADD PLUGIN <plugin>@<marketplace>
            | DROP PLUGIN <plugin>@<marketplace>
            | ADD MCP SERVER <name> mcp-target [mcp-part ...]   see "An agent's configuration"
            | DROP MCP SERVER <name>
            | ALLOW TOOL '<rule>' ...      settings.json permissions.allow
            | DENY TOOL '<rule>' ...       settings.json permissions.deny
            | UNSET TOOL '<rule>' ...      forget a rule, allowed or denied
            | SET property, ...            change properties; see "Playbook properties"
            | SET IF UNSET property, ...   whole, and only where none of them is set;
                                           keys whose default is no value; also in CREATE OR ALTER
            | RESET <key>, ...            back to the default
            | ADD MODEL '<id>' [LABEL '<text>'] [DESCRIPTION '<text>'] [BEHAVES AS '<id>']   see "Model picker"
            | DROP MODEL '<id>'
            | ADD SKILL <name> FROM '<dir>'
            | ADD SKILL <name> FROM <git-url> [BRANCH <ref>] [SUBDIR <dir>]
            | DROP SKILL <name>

mcp-target := COMMAND '<command>' [ARGS '<arg>' ...]    a stdio server
            | URL '<url>' [TRANSPORT SSE]               a remote server (HTTP unless SSE)
mcp-part   := VAR <key>=<value> ...          literal values; a credential needs FROM
            | VAR <key> FROM '<ref>'
            | HEADER '<name>' '<value>'
            | HEADER '<name>' FROM '<ref>'

read       := SHOW [ PLAYBOOKS | ENVS | ACCOUNTS | DEFAULTS | PLAYBOOK <name> | ENV <name> | ACCOUNT <name> ] [--json]
            | SHOW SESSIONS [FOR PLAYBOOK <name>] [--json]
            | SHOW ASK HISTORY [FOR PLAYBOOK <name>] [BEFORE <id>] [LIMIT <n>] [--json]
            | SHOW ASK RECORD <id> [--json]
            | SHOW CREATE { PLAYBOOK <name> | ENV <name> | ACCOUNT <name> | ALL } [--skip-secrets]
            | EXPLAIN PLAYBOOK <name> [--json]
```

The alternatives are exclusive, and the parser enforces them: `OR REPLACE`
(an env set) or `OR ALTER` (a playbook) cannot be combined with `IF NOT
EXISTS`; a playbook has one origin, `FROM` or `LINK`,
and `BRANCH` / `SUBDIR` only with `FROM`; of the properties `LINK` takes
only `launcher`. The clauses of `origin` and `SET` may come in any order.
`DROP PLAYBOOK` asks for confirmation on a terminal; `--yes` skips it.

Two limits keep every statement whole-or-nothing:

- `RENAME TO` is not combined with other clauses in one statement, except
  the launcher: a rename after an environment write could not be undone as
  one step. `RENAME TO <name> SET launcher = '<launcher>'` is one statement;
  the environment change is a second. The launcher itself is an ordinary
  key: `SET launcher = 's', model = 'x'` is one statement. Its name is
  checked before anything is written, and it changes last, only where it
  differs.
- `CREATE PLAYBOOK … LINK <dir>` needs the target to have a `.playbook`: a
  statement never prompts for one. The sandbox does not apply to `LINK`,
  whose manifest belongs to the target.

Inside `ALTER ENV` the word `VAR` is optional (`SET FOO=1`): the object
already says it. Inside `ALTER PLAYBOOK` it is required (`SET VAR FOO=1`),
because a playbook has other things to set.

Order matters for env sets: a later set overrides an earlier one. `USE ENV a b`
states the whole list, so it is the idempotent form; `ADD ENV` places one set
without restating the rest.

`CREATE [OR ALTER] PLAYBOOK` takes `USE ENV a b …`, the whole list: on a
new playbook it attaches the sets, each of which must exist before anything
is created; on one that exists, `CREATE OR ALTER` replaces the attached
list only where it differs, and a statement without `USE ENV` keeps the
list it finds. `ADD`, `DROP` and `REPLACE ENV` edit a list that exists, so
they stay in `ALTER`. `SHOW CREATE` writes the list on the `CREATE`.

`REPLACE ENV <old> WITH <new>`, in `ALTER PLAYBOOK` and `ALTER DEFAULTS`,
swaps one set for another at old's position: switching a playbook from one
account's env set to another's is one clause. Run twice, it changes nothing:

| old | new | result |
|---|---|---|
| attached | the same set | no change |
| attached | not attached | replaced at old's position |
| attached | attached elsewhere | an error: drop one, or state the list with `USE ENV` |
| not attached | attached | no change (already switched) |
| not attached | not attached | an error: `ADD ENV` attaches a set |
| any | no such env set | an error naming it |

A recipe states `USE ENV`; `REPLACE ENV` is for typing at the prompt, and
`SHOW CREATE` never writes it (it writes the whole `USE ENV` list).

One rule keeps the verbs apart: **`DROP` acts on objects** (an ENV, a
playbook) and **`UNSET` acts on variables**. So `DROP ENV
router` inside `ALTER PLAYBOOK` detaches that set, and `UNSET VAR FOO`
forgets the playbook's own `FOO`.

`IF NOT EXISTS` / `IF EXISTS` turn "already there" / "not there" into a no-op
instead of an error; they sit before the name, as in ClickHouse.
`CREATE OR REPLACE ENV` replaces the set's whole content.
`CREATE PLAYBOOK IF NOT EXISTS` never re-clones an existing playbook, and
leaves it as it is, its `SET` list included. `CREATE OR ALTER PLAYBOOK`
converges: it creates the playbook, or, on one that exists, applies its `SET`
list as `ALTER PLAYBOOK … SET` would (the properties, then the launcher,
each only where it differs), so the statement applied again changes
nothing. Either way, what is fixed at creation (`FROM`, `BRANCH`, `SUBDIR`,
`LINK`) is only compared; a different source is a warning (*Drift*).

`DROP ENV` is refused while a playbook or `DEFAULTS` uses the set; the error
lists the users.

Clauses in one command apply **atomically**: all or none, validated before
anything is written. Validation includes the secret helper's check for
every `SET … FROM` (see Secrets). The exception is the clauses that run
Claude Code's own commands or change files under the playbook, the
marketplace, plugin, MCP server and skill clauses: they run in order, the first failure stops the statement and names
what already ran, and running it again finishes it (see "Plugins and the
agent", and "An agent's configuration" for replacing an MCP server).

### Where each clause writes

The grammar is a front end over the files cpb keeps. Nothing
stores commands; files store the result.

| Clause | Writes |
|---|---|
| `CREATE / ALTER / DROP ENV` | `<root>/.env-sets/<name>.toml`: `description`, `[set]`, `[refs]`, `block` |
| `ALTER PLAYBOOK … USE / ADD / DROP / REPLACE ENV` | the playbook's `.playbook`, `[env] sets = [...]` |
| `ALTER PLAYBOOK … SET VAR K=V` | `.playbook` `[env.set]` |
| `ALTER PLAYBOOK … SET VAR K FROM '<ref>'` | `.playbook` `[env.refs]` |
| `ALTER PLAYBOOK … BLOCK VAR K` | `.playbook` `[env] block = [...]` |
| `ALTER PLAYBOOK … UNSET VAR K` | removes K from whichever of the three holds it |
| `ALTER DEFAULTS … USE / ADD / DROP / REPLACE ENV` | `<root>/.env-sets/.defaults`, one set name per line, in order |
| `ALTER DEFAULTS SET / RESET secret_helper` | `<root>/.env-sets/.secret-helper`, one line: the command |
| `ALTER DEFAULTS SET / RESET failover, failover_accounts, failover_max_context, machine_models` | `<root>/.env-sets/.failover`, TOML (`failover`, `accounts`, `max_context`, `machine_models`), mode `0600`; removed when nothing is set |
| `ALTER PLAYBOOK … SET failover` | the playbook's `.playbook`, `failover = "on"` or `"off"` (none for `'inherited'`) |
| `ALTER DEFAULTS SET / RESET label_vars` | `<root>/.env-sets/.label_vars`, TOML (`names`), mode `0600`; removed when empty |
| `ALTER PLAYBOOK … SET label_vars` | the playbook's `.playbook`, `label_vars = [...]` (none when empty) |
| `CREATE / ALTER / DROP ACCOUNT` | `<root>/.accounts/<name>.toml` |
| `ALTER PLAYBOOK … USE ACCOUNT` | the playbook's `.playbook`, `[env] accounts = [...]` |
| `ALTER DEFAULTS USE ACCOUNT` | `<root>/.accounts/.default`, one name |
| `ALTER DEFAULTS ADD / DROP MODEL` | `<root>/.model-picker`, `{"options": [...]}`, mode `0600`; nothing in any playbook: each launch passes the rows (see *Model picker*) |
| `ALTER PLAYBOOK … SET / RESET model_picker_defaults` | the playbook's `.playbook`, `model_picker_defaults = "excluded"` (absent: `'inherited'`) |
| `CREATE / DROP PLAYBOOK`, `RENAME TO`, `SET launcher` / `RESET launcher` | the playbook dir, the registry and the launcher |
| `ALTER PLAYBOOK … ADD / DROP MARKETPLACE`, `ADD / DROP PLUGIN` | nothing directly: runs `claude plugin …` with the playbook as `CLAUDE_CONFIG_DIR` (see "Plugins and the agent") |
| `ALTER PLAYBOOK … SET / RESET agent` | the playbook's `settings.json`, `agent` |
| `ALTER PLAYBOOK … ADD / DROP MCP SERVER` | nothing directly: runs `claude mcp add-json / remove --scope user` for the playbook; a reference also writes the playbook's `[env.refs]` (see "An agent's configuration") |
| `ALTER PLAYBOOK … ALLOW / DENY / UNSET TOOL` | the playbook's `settings.json`, `permissions.allow` / `permissions.deny` |
| `ALTER PLAYBOOK … SET / RESET statusline`, `SET / RESET model` | the playbook's `settings.json`, `statusLine` / `model` |
| `ALTER PLAYBOOK … ADD / DROP SKILL` | `<playbook>/skills/<name>` (a link or a copy) and the manifest's `[skills.<name>]` record |
| `ALTER PLAYBOOK … SET` / `RESET sandbox.<key>` | the playbook's `.playbook`, `[sandbox]` |
| `ALTER PLAYBOOK … SET login` / `RESET login` | the playbook's `.playbook`, `isolated_login` |
| `ALTER PLAYBOOK … SET global_instructions` / `RESET global_instructions` | the playbook's `settings.json`, one `claudeMdExcludes` entry |

A key lives in exactly one of `set`, `refs`, `block` within a layer; writing
it to one removes it from the others.

### Examples

```
cpb CREATE ACCOUNT router SET provider = 'gateway', base_url = 'http://localhost:8080/v1', auth_token FROM 'keychain:router-token', model = 'glm-5.3'
cpb ALTER ACCOUNT router RESET model
cpb ALTER PLAYBOOK work USE ACCOUNT router, claude-work
cpb CREATE ENV proxy SET HTTPS_PROXY=http://proxy.example:3128
cpb ALTER ENV proxy UNSET HTTPS_PROXY
cpb ALTER PLAYBOOK work USE ENV tracing proxy
cpb ALTER PLAYBOOK work ADD ENV thinking FIRST
cpb ALTER PLAYBOOK work ADD ENV ca-bundle AFTER tracing
cpb ALTER PLAYBOOK work DROP ENV proxy
cpb ALTER PLAYBOOK work REPLACE ENV tracing WITH tracing-verbose
cpb ALTER PLAYBOOK work BLOCK VAR HTTP_PROXY
cpb ALTER DEFAULTS USE ENV claude-default corp-proxy
cpb ALTER DEFAULTS SET secret_helper = 'my-keychain-helper'
cpb CREATE PLAYBOOK scratch FROM https://github.com/example/work-playbook SET launcher = 'sc'
cpb ALTER PLAYBOOK scratch SET launcher = 'scr'
cpb ALTER PLAYBOOK scratch RENAME TO lab
cpb DROP PLAYBOOK lab
cpb SHOW ENVS
cpb EXPLAIN PLAYBOOK work
cpb SHOW CREATE ALL > playbook.cpb
cpb APPLY playbook.cpb --dry-run
cpb ALTER PLAYBOOK work ADD MCP SERVER sentry URL 'https://mcp.sentry.dev/mcp' HEADER 'Authorization' FROM 'keychain:sentry-auth'
cpb ALTER PLAYBOOK work ALLOW TOOL 'Bash(git diff *)' SET model = 'opus'
cpb ALTER PLAYBOOK work SET statusline.command = 'bash ~/bin/statusline.sh'
cpb ALTER PLAYBOOK work ADD SKILL release-notes FROM 'github:acme/skills' SUBDIR release-notes
cpb APPLY agent.cpb TO lab
cpb APPLY agent.cpb TO '~/.claude' --dry-run
cpb "SELECT name, version FROM PLAYBOOKS"
cpb "SELECT playbook, key FROM VARS WHERE effective ORDER BY playbook"
```

Every clause has a runnable example under [`examples/`](examples/),
applied in CI.

## CREATE and DROP PLAYBOOK

### `CREATE PLAYBOOK <name>`

Creates `<root>/<name>/` with a `CLAUDE.md` that says what a playbook is and imports nothing (replace it with the playbook's own instructions), links the machine's login (see *Authentication preparation*), and registers a launcher named `<name>`, or the one `SET launcher = '<launcher>'` names, recorded as the manifest's `launcher` (`launcher = '<name>'` is the default and records nothing). `SET launcher = ''` registers none and prints `cpb run <name>` instead. `SET model = …` and `SET agent = …` are written into the new playbook's `settings.json` in the same statement, as an `ALTER` of it would. `SET login = 'isolated'` writes `isolated_login = true` before the login is linked, so the playbook shares none; the `global_instructions` property, `'excluded'` unless `SET` says `'inherited'`, writes its `claudeMdExcludes` entry, and `SET sandbox.always = true` writes `[sandbox] always = true` (it needs `login = 'isolated'` in the same `SET`). A name that is taken refuses (`playbook "<name>" already exists (write CREATE PLAYBOOK IF NOT EXISTS to keep it)`); `IF NOT EXISTS` leaves an existing playbook unchanged, its `SET` list included. The launcher names are checked before the directory exists, under the registry lock (see *Launchers*).

### `CREATE PLAYBOOK <name> LINK <dir>`

Registers a directory in place: `<root>/<name>` becomes a symlink to `<dir>`, and nothing is copied. The directory must have a `.playbook`; a statement never prompts for one. The launcher is `SET launcher = '<launcher>'`, else the target manifest's `launcher`, else `<name>`. A launcher that differs from the target manifest's is refused: that manifest is shared with every registry that links the directory, so it is the target's state, and statements that write it are refused too (see *Environment overrides*). A login the directory carries is set aside before the credential sync, unless the directory is isolated (`isolated_login = true` keeps its own). Nothing in the directory is deleted, and `DROP PLAYBOOK` removes only the link. Of the properties, `LINK` takes only `launcher`.

A linked playbook is launched as the directory its link names, spelled as the link spells it (`<dir>` made absolute), not as `<root>/<name>`. Claude Code names a config directory's macOS Keychain items by its `CLAUDE_CONFIG_DIR` string exactly as given, a link not resolved, so the directory launched where it lives and linked from any number of roots finds one login. A login Claude Code holds only under the link's own path (from earlier launches through the link) is kept: while the directory's own name holds no login and the link's does, the link's path is passed. `cpb auth status`, `cpb ask` (its own sign-in and the launches it checks) and the route `EXPLAIN PLAYBOOK` reports use the same directory as the launch.

### `CREATE PLAYBOOK <name> FROM <source>`

Installs a single playbook from a source, as `<name>`: `FROM` reads "install from a source", a Git repository or a local directory. The result is always **one flat playbook** under the playbooks root.

It always **copies** the source into the playbooks root — Git URLs via clone, local directories via recursive copy. The installed playbook is a self-contained, independent copy; later edits to the original source do not affect it. To keep an *external* directory in place and expose it under the playbooks root as a symlink instead of a copy, use `CREATE PLAYBOOK <name> LINK <dir>`.

```bash
cpb CREATE PLAYBOOK pai FROM https://github.com/user/pai                     # a Git repository
cpb CREATE PLAYBOOK repo FROM https://github.com/user/repo BRANCH dev        # a branch or tag
cpb CREATE PLAYBOOK mine FROM ~/dev/my-playbook                              # a local directory, copied
cpb CREATE PLAYBOOK sre FROM https://github.com/user/repo SUBDIR playbooks/sre SET launcher = 'sre'
                                                                             # one playbook out of a monorepo
cpb CREATE PLAYBOOK sre FROM https://github.com/user/repo/tree/main/playbooks/sre SET launcher = 'sre'
                                                                             # the same, as a GitHub tree URL
```

**Source types:**

| Source | Behaviour |
|--------|-----------|
| URL (`http://`, `https://`, `git@`, `git://`, `ssh://`, `file://`) | Shallow-cloned (`git clone --depth=1`) into the install directory |
| GitHub `/tree/<ref>/<path>` URL | Recognized and split automatically into clone URL + `BRANCH <ref>` + `SUBDIR <path>`; remote refs are consulted so branch names containing `/` work |
| Anything else | Treated as a local filesystem path and **copied** into the install directory |

**Clauses:**

| Clause | Description |
|------|-------------|
| `SUBDIR <path>` | Install only this subdirectory of the source (see below) |
| `BRANCH <ref>` | Git URL only: clone this branch/tag/ref instead of the default branch |
| `SET launcher = '<launcher>'` | Custom launcher command name for the installed playbook |
| `SET launcher = ''` | Skip launcher creation |
| `SET sandbox.always = true, login = 'isolated'` | Set `[sandbox] always = true` and `isolated_login = true` on the installed manifest: every launch is sandboxed and the playbook authenticates on its own. The other `sandbox.<key>` properties are written into the installed manifest in the same statement. A `[sandbox]` block shipped by the source is never adopted, with or without this clause (`Note: ignoring the [sandbox] block shipped in the source's .playbook; sandbox settings are install-local ...`). |
| `SET login = 'isolated'` | Set `isolated_login = true` without a sandbox |
| `SET global_instructions = 'inherited'` | Let `~/.claude`'s `CLAUDE.md` and rules load into the install (by default, `'excluded'` writes the `claudeMdExcludes` entry into its `settings.json`) |

**Steps (no `SUBDIR`):**
1. Stage the source (Git URL → `git clone --depth=1`, with `BRANCH <ref>` if given, into a temp dir; local path → read in place) so its `.playbook` can be consulted.
2. The install directory is `<name>`; the source manifest's `name` never chooses it.
3. Check the target doesn't already exist under the playbooks root.
4. Preflight command names against the registry under the registry lock — the name and the launcher name (`SET launcher`, else the name) — erroring **before anything is copied** if a name already addresses another playbook or the launcher cannot be created (see *Launchers*).
5. Copy the staged tree into the target. The installed directory **is** the playbook. If a `.playbook` is present it supplies metadata; if not, the directory is still a valid playbook.
6. Register a launcher command per the rules below.
7. Print a summary.

The source never gets a `.playbook` written into it, and does not need one.

**Steps (with `SUBDIR <path>`):**
1. Fetch the source as above into a scratch location (for URLs, a temp directory; for local paths, the source itself).
2. Verify `<source>/<path>` exists and is a directory.
3. Copy `<source>/<path>` into `~/.claude-playbooks/<name>/`. For URL sources, the rest of the clone is discarded.
4. Treat the result as one flat playbook. Any `.playbook` already inside `<source>/<path>` provides metadata for that one playbook.

`SUBDIR` is how you consume a monorepo — a repo laid out as `playbooks/sre`, `playbooks/dba`, `playbooks/frontend`, etc. Each `CREATE PLAYBOOK … FROM … SUBDIR` (or `/tree/<ref>/<path>` URL) copies everything under that one directory into its own playbook. To take several, write several statements (a playbook file holds them).

**Default command name**

One launcher is registered, named by `SET launcher`, else `<name>`. `SET launcher = ''` skips it. A source never chooses the launcher: a `launcher` in the source manifest is dropped with a note, since the commands a playbook answers to on this machine are the installer's choice.

The login is the statement's: `SET login = 'isolated'` or `'shared'` wins over the source manifest's `isolated_login`, with a note when they differ. Without `SET login`, the source's `isolated_login` is kept. When `SET launcher` differs from what the installed manifest records, the name is written into the installed playbook's `.playbook` — a custom command name is only resolvable at invocation time through the manifest `launcher` field (on manifest-write failure the install is rolled back).

**Command-name collision handling**: collisions against the registry are a hard **pre-copy error**, not a skip-with-warning — `launcher name "sre" already addresses playbook "other". Pick another name`, and nothing is copied. Only a *foreign file* (not a launcher) already occupying the name in the launcher directory degrades to a post-install warning: the playbook is installed and runnable via `cpb run <name>`, and the warning suggests renaming or removing the conflicting file.

**CLAUDE.md warning:** if the installed playbook has no `CLAUDE.md`, a warning is printed. Claude Code works without one, but most playbooks benefit from having one.

**Errors:**
- `BRANCH` with a local path → `BRANCH only applies to Git URLs`
- `SUBDIR` path missing in source → `source.subdir "<path>" not found below <source root>: <stat error>` (it is resolved as a source-relative path, so it reports under that field name)
- Source not found → `'~/dev/foo' not found`
- Source is a file → `'~/dev/foo' is not a directory`
- Name already taken → `"myrepo" already exists at ~/.claude-playbooks/myrepo; choose another name`
- Command name taken → `launcher name "sre" already addresses playbook "other". Pick another name`
- `git` not on PATH → `'git' command not found`
- Clone fails → git's error output is shown directly

**Sample output:**
```
Cloning https://github.com/user/repo (branch main) (subdir playbooks/sre)...
Installed "sre" at ~/.claude-playbooks/sre
Launcher: sre  (at /Users/you/.local/bin/sre)

Run it now:
  sre
```

No shell reload is needed — the launcher is a symlink in a PATH directory, live the moment it is written. If the launcher directory is not on PATH, or another executable shadows the command, a warning explains the fix.

**A source never carries a login.**
- `CREATE PLAYBOOK … FROM` leaves a source's
  `.credentials.json` out of the install, whether it is a file or a link.
  It also leaves out the account state in its `.claude.json`: `oauthAccount`,
  `userID`, the onboarding and install markers, and the cached feature flags.
  Each prints one stderr line naming the source and the keys, never a value.
- `LINK` deletes nothing in your directory. It renames a
  `.credentials.json` there to `.credentials.json.cpb-ignored-<stamp>`, and
  backs up `.claude.json` to `.claude.json.cpb-backup-<stamp>` before
  removing the same keys. A directory with `isolated_login = true` keeps both.
- `update` keeps the install's own files (see *`cpb update <name>`*).

**A source never carries cpb's records, runtime state, or a credential in its URL.**
- A source that has been used as a config directory holds one machine's
  history. Its session records (`projects/`, `sessions/`, `session-env/`,
  `history.jsonl`, `todos/`, `shell-snapshots/`, `statsig/`,
  `file-history/`, `ide/`, `debug/`, `telemetry/`, `plans/`,
  `paste-cache/`), cpb's `.apply/` record, every file beside the login
  stores (`.credentials.json.*`: set-aside logins, run locks; `.claude.json.*`:
  state backups) and every `*.cpb-backup-*` file are left out of the install,
  from a directory and from a git repository alike, with one stderr line
  naming them (`Note: left <source>'s history.jsonl, projects out: session
  records and set-aside logins belong to the machine that made them, never
  to a playbook`). `update` leaves them out of the overlay the same way, so
  a source's never replaces the install's own.
- The `[play]`, `[apply]`, `[skills]` and `[mcp]` records describe what was
  done to one install. A source's copies are dropped, each with one stderr
  line (`Note: ignoring the [apply] record shipped in the source's
  .playbook; it records what was done to one install`); the skill files and
  MCP configuration the source ships stay. `update` keeps the live records.
- A source URL that carries a credential (`https://TOKEN@host/…`,
  `https://user:password@host/…`) is refused before anything is fetched,
  dry run included, with the URL masked (`source https://<redacted, N
  chars>@host/… carries a credential in its URL; cpb never records one: use
  a URL without it, authenticated by a git credential helper or an SSH
  remote`). A user name alone on another scheme (`ssh://git@host/o/r`) is
  not a credential. An install recorded with one before this rule still
  updates; its URL is masked in `SHOW`, `SELECT`, `update` and git's output,
  and `SHOW CREATE` withholds its statement.

### `DROP PLAYBOOK [IF EXISTS] <name> [--yes]`

Deletes the playbook's directory (for a `LINK`, only the link, also when its target is gone), and the backup an earlier `update` left beside it, then retires its launchers by the rule in *Launchers*, printing `Removed launcher "<n>"` or `Kept launcher "<n>" (still addresses playbook "<other>")` for each. Without `--yes` it first shows the playbook, its location, its launchers and how many files go, and asks on stdin; any answer but `y` or `yes`, end of input included, prints `Cancelled.` and deletes nothing. The confirmation runs before the registry lock is taken; the playbook is found again under the lock, and nothing is removed if it moved meanwhile (`"<name>" disappeared while waiting for confirmation (deleted or renamed concurrently); nothing removed`). An unknown name refuses (`unknown playbook "<name>". `cpb SHOW PLAYBOOKS` lists them`); `IF EXISTS` makes it a no-op. In a file, `APPLY` never takes a drop on the file's word (see *playbook.cpb: SHOW CREATE and APPLY*). Under a custom playbooks root, launchers are not touched.

## CREATE / ALTER / DROP ENV and ALTER DEFAULTS

### Layers at launch

**Layering.** Later layers win:

```text
process environment
  + each env set in DEFAULTS, in list order (`ALTER DEFAULTS USE ENV …`)
  + each env set in env.sets, in list order
  + the table's own env.set
  - the table's own env.block
  + one-off launch flags, in command-line order
  + the launch's account (since v4.2.0): the variables it renders, every
    other variable an account owns removed; no layer above may set one
  + CLAUDE_CONFIG_DIR (bound by the tool; reserved -- to the playbook's
    install directory, or to $CPB_CONFIG_DIR when the caller set it)
  - CPB_CONFIG_DIR (consumed by the launch; never reaches the child.
    Bound here, after every layer above, so no layer can reintroduce it)
  = the child claude process's environment
```

DEFAULTS apply to every launch of every playbook, manifest or not, and to `start`. It is recorded in `<playbooks root>/.env-sets/.defaults` (mode `0600`, one env set name per line). A default that names a missing or invalid env set refuses the launch like any other env set. Only an absent marker means "no default": an empty marker, one holding an invalid name, or a dangling symlink refuses the launch too, rather than silently dropping the layer (and the token decision it may carry); `ALTER DEFAULTS USE ENV …` replaces such a marker.

**Semantics at launch.** The table is first flattened: each env set in `env.sets`, in order, then the table's own `set`/`block` on top, where a later `set` cancels an earlier `block` of the same key and vice versa. `PrepareLaunchEnv` then builds the child's environment as: the process environment; the authentication branch (isolation, long-lived token, or stored credentials); flattened `set` entries overriding any inherited value; flattened `block` entries removed; finally `CLAUDE_CONFIG_DIR` bound to the launch's config directory (the playbook, or the caller's override, below). An env set named by the manifest that does not exist under `<playbooks root>/.env-sets/` refuses the launch: `env set "x" not found in <dir> (create it with: cpb CREATE ENV x SET KEY=VALUE)`; one that exists but cannot be read or parsed refuses it too: `env set "x": invalid env set at <path>: <reason>`. Neither is downgraded to the advisory warning other preparation failures get, and the refusal happens before any credential sync or quarantine touches the config directory. `start` resolves env sets from the root named by its `--playbooks-dir` (or `CPB_PLAYBOOKS_DIR`), the same root `run` uses. Whether the long-lived token is active is decided **with the block applied**: `unset` of `CLAUDE_CODE_OAUTH_TOKEN` means inactive (the stored-credentials path runs, the playbook's own grant is not quarantined); a token the process environment carries never counts and is removed at every launch. Since v4.2.0 a per-playbook token comes only from the launch's account (`claude_token`); a layer that sets the variable refuses the launch (*CREATE / ALTER / DROP ACCOUNT*). The manifest governing a config directory is the nearest valid one walking up from it (for `start` on a directory below a playbook, the nearest manifest on the way up governs); `EXPLAIN PLAYBOOK <playbook>` shows what the governing block puts in effect, while `ALTER PLAYBOOK <playbook> SET VAR` edits the root manifest.

`EXPLAIN PLAYBOOK <name>` prints every variable that a launch would change,
its effective value, and the layer that decided it:

```
SENTRY_DSN            <from keychain:sentry-dsn>       <- ENV tracing
MAX_THINKING_TOKENS   8000                             <- PLAYBOOK work
HTTP_PROXY            (blocked)                        <- PLAYBOOK work
OPENAI_API_KEY        <plaintext, 51 chars>            <- PLAYBOOK work
FOO                   bar                              <- DEFAULTS (ENV claude-default)

Secret helper: my-keychain-helper (from CPB_SECRET_HELPER)
Global instructions: excluded (default): ~/.claude's CLAUDE.md and rules are not loaded (SET global_instructions = 'inherited' loads them)
Account: router (gateway http://localhost:8080/v1, auth_token from a reference; the playbook's first)
```

The `Secret helper:` line names the helper that resolves this playbook's
references and where it came from (`setting` or `CPB_SECRET_HELPER`), or
reads `Secret helper: (none)`. The variables an account owns never appear in
the table: the `Account:` line names the account a launch with no flags runs
on, its provider and address, its kind of credential (never a value) and why
it was chosen, or `Account: a launch would be refused: <reason>`.

### Secrets (optional)

Secret references are **optional**: cpb works fully without them, and
nothing else in the grammar depends on them. They follow git's
`credential.helper` pattern: cpb defines a small interface, and you
configure a program that implements it (for example a keychain helper).
cpb never names or discovers one.

**Configuring the helper**:

- `ALTER DEFAULTS SET secret_helper = '<command>'` stores it and
  `ALTER DEFAULTS RESET secret_helper` removes it. It appears in
  `SHOW DEFAULTS` and in `SHOW CREATE ALL`.
- `CPB_SECRET_HELPER=<command>` in the environment overrides the stored
  setting for that process (devbox projects, tests). `EXPLAIN PLAYBOOK`
  says which of the two is in effect. It is a **reserved key** (since
  v4.7.0): a playbook, a recipe, an env set, `--env`, `--env-file` and a
  settings file's `env` cannot declare it, and a launch passes on what your
  own environment holds, never a layer's value. A cpb started inside a
  session runs in that session's environment, so store secrets from your
  own shell.
- The helper is **one command**: a name on `PATH` or an absolute path, with
  no arguments. cpb execs it directly with an argument vector, never
  through `sh -c`. A value with whitespace is refused.
- The helper is **never cpb itself** (since v4.7.0). A `secret_helper` or
  `CPB_SECRET_HELPER` whose executable is cpb's own binary (the same file,
  through a symlink or a hard link) is refused at `ALTER DEFAULTS SET`, at
  every check and at launch, with one line saying to unset it so cpb's
  default helper (below) is used. The default helper's mode is internal to
  cpb, not a helper: a wrapper of your own that runs it is not supported,
  and gets none of the store cpb hands the default helper.

`SET <key> FROM '<ref>'` stores the **reference** only, as an opaque string.
cpb checks one thing about its shape, a scheme followed by a colon
(`keychain:…`, `op://…`, `vault:…`), so a value pasted where a reference
belongs is refused, and never echoed. Everything else about a reference is
the helper's business, except `cpb:<name>`, whose `<name>` is a lowercase
letter or digit, then up to 63 of `a-z`, `0-9`, `.`, `_` and `-`
(refused otherwise, without quoting it, in every statement that takes a
reference and in the playbook, env-set and account files that hold one).

**The helper interface** (cpb's own contract):

- **Check**, at write time: `<helper> --check KEY=REF`. Exit 0 means the
  reference resolves. Anything else fails the statement, showing the
  helper's own message, which must never contain the value. Exit 4 means
  it is not stored (since v4.7.0): the one failure the store step below
  acts on. Any other, such as a store that is locked or cannot be reached,
  is refused as before.
- **Exec**, at launch: `<helper> K1=REF1 [K2=REF2 …] -- claude <args>`. The
  helper resolves the references, sets them in the environment of that one
  command, and execs it. cpb fetches no values; there is no value-returning
  call, and none may be built. A non-zero exit before `claude` starts means
  cpb did not launch, and the helper's message says why. Since v4.9.0, when
  a host launch through the helper ends with an error, cpb then checks each
  of the account's own references (`--check`, in the environment the launch
  gave the helper, its output not shown); for the
  first that does not resolve it adds a last line naming the account, the
  key (`auth_token`, `api_key`, `claude_token`, or `header <Name>`) and the
  reference's scheme, never a value. When the account's `base_url` is on
  this machine (`localhost`, `127.0.0.1`, `::1`), the line adds that the
  local server behind it may not be running and that `SHOW ACCOUNT <name>`
  shows what the account points at: a local server may write the very
  secret the account reads. For a route stated in an env set it names
  `SHOW ENV <name>` instead; for one stated in the playbook's own block or
  the launch's flags, that layer. A launch that succeeds is not checked.
- **Store** (optional, since v4.7.0): `<helper> --store REF`, the value on
  its stdin, never an argument. Exit 0 means it is stored. A helper without
  it exits non-zero (cpb then says to store the value with your own tool and
  run again). Only the store step below calls it.
- **Not stored, for a `cpb:` reference** (since v4.13.0): when `--check`
  exits 4, or a launch through cpb's default helper finds no value, the
  refusal names the command that stores it, `cpb "CREATE SECRET
  'cpb:<name>'"`, with `--playbooks-dir` when the registry is not the default
  one. A helper that cannot answer (exit 5) never gets that
  advice, and neither does a file that changes the helper before the
  reference.
- **Time.** cpb waits at most 90 seconds for each `--check` and `--store`
  it runs; a helper that has not answered by then is stopped, and the
  statement or the step fails with nothing written.

**Without a configured helper**, cpb stays fully usable. A `cpb:<name>`
reference is resolved by cpb's default helper (below). Any other `SET … FROM`
is refused, and so is launching a playbook whose layers hold one, each with
one line: "no secret helper configured (ALTER DEFAULTS SET secret_helper =
…)". Literal values work without one.

**cpb's default helper** (since v4.7.0) is used only when no helper is
configured (neither `secret_helper` nor `CPB_SECRET_HELPER`) and every
reference involved is `cpb:<name>`; a configured helper always wins, for
`cpb:` references too. It is cpb's own binary run in a helper mode, as a
process of its own: it speaks the interface above (`--check`, exec,
`--store`), so the cpb that launches still never holds a value, and one
verb of its own, `--ready REF`, which only the store step calls (below). It
keeps values in the operating system's store:

| System | Store | Item |
|---|---|---|
| macOS | the default Keychain (normally the login one), through `/usr/bin/security` | a generic password, service `cpb`, account `<name>`, label `cpb/<name>`; at most 1536 bytes |
| Linux, a keyring answers | the Secret Service (GNOME Keyring, KWallet, …): asked over D-Bus whether it holds a name, through libsecret's `secret-tool` for a value | attributes `service=cpb`, `name=<name>`, label `cpb <name>`; at most 4096 bytes |
| Linux, no keyring (since v4.7.0): no `secret-tool`, or no keyring daemon or session bus | the file store, `$XDG_DATA_HOME/cpb/secrets/` (default `~/.local/share/cpb/secrets/`) | the file `<name>`, mode `0600`, in a `0700` directory: **plaintext at rest**; at most 4096 bytes |
| other | none | a `cpb:` reference is refused, naming the fix: configure a helper of your own |

- **A store that cannot answer** is never "not stored": `--check` and
  `--store` exit 5, with one line naming the store, the reason and the fix,
  so the store step below is not offered against it. On Linux,
  whether a name is stored is asked of the Secret Service over the session
  bus, with `org.freedesktop.Secret.Service.SearchItems` (attributes
  `service=cpb`, `name=<name>`). It returns the paths of the
  unlocked and of the locked items that match, and nothing else: no value
  is read, nothing is unlocked, and no prompt comes up, on a desktop or
  off one. The bus is the one cpb's own environment names, as libsecret
  finds it: `DBUS_SESSION_BUS_ADDRESS`, else `$XDG_RUNTIME_DIR/bus` when it
  exists; cpb never starts one. Only two answers mean "no keyring" and let
  the file store answer: no session bus at all, and a bus on which
  `org.freedesktop.secrets` is not provided by any program or `.service`
  file (the bus answers `org.freedesktop.DBus.Error.ServiceUnknown`; a bus
  that answers with another error name fails closed). Anything else (an
  address that does not answer, a Secret Service that fails the search, or
  one that does not answer within the 60-second limit below) is a store
  that cannot answer, exit 5: nothing is written, to the keyring or the
  file, and a read (a launch) never falls back to the file. `secret-tool`
  runs only to read a value (`lookup`) and to store one (`store`), with
  `LC_ALL=C`.
  **`CPB_SECRET_FILE_STORE=1`** is the deliberate way to the file store on
  such a machine: set in cpb's own environment (the shell cpb runs in;
  cpb hands it to the helper, and neither a playbook's or recipe's
  environment nor the helper process's own ever sets it, so a helper
  started without cpb's hand-over has no opt-in; it belongs in the
  environment of the one machine that needs it, never in a playbook, and
  a playbook, an env set, `--env` or `--env-file` that declares it is
  refused), it lets the file store answer when the Secret Service fails
  outright, never when it is slow (a timeout) or holds the name locked.
  The exit-5 line names it. The prompt and the report then say why the
  file keeps the value. A **locked keyring** item is listed by the search
  as locked; `secret-tool store` would replace it once the keyring is
  unlocked, so a locked item is a store that cannot answer ("unlock the
  keyring, then run this again"): `--store` writes it neither in the
  keyring nor beside it in the file. As on macOS, a check brings up no
  unlock prompt, whoever runs it (`--dry-run`, `--json`, an agent's
  session). A Secret Service that does not
  answer in time is one too, never a reason to use the file. A file store
  that cannot be trusted (below), with no keyring holding the name, is one.
  On macOS any `security` failure other than "item not
  found" (its exit 44) is one, and the line names the fix (unlock the
  Keychain, `security unlock-keychain`, or configure a helper of your own).
  A **presence check brings up no dialog**: `--check` asks
  `find-generic-password` without `-w`, which answers on a locked Keychain
  as on an unlocked one (0, or 44), so it reports a missing name as not
  stored whatever the lock, from any caller (`--dry-run`, `--json`, an
  agent's session). A **Keychain locked where it cannot show its unlock
  dialog** (an SSH session, say) is found by `--ready`, which the store
  step runs right before it asks a person for a value and nowhere else:
  it asks `security show-keychain-info`, which carries no value. There it
  exits 36 (errSecInteractionNotAllowed, -25308, as an exit status), and
  `--ready` exits 5 saying the Keychain is locked and how to unlock it
  (`security unlock-keychain`), so the step asks for nothing. A desktop
  session in which macOS cannot run the dialog gives exit 152 instead, at
  once (observed on macOS 12.7.6 through Screen Sharing). Other errors share
  that exit status, so cpb asks `show-keychain-info` once more through
  `security -i`, which prints the whole number, and says "locked" only for
  -60008 (errAuthorizationInternal); a read or an add that exits 152 does the
  same, a presence check does not. In a session
  that can show the dialog, that call waits for it, up to the 60-second
  limit below, before anything is typed. Every later call that meets a
  locked Keychain says the same with exit 5: reading the value (exit 36,
  nothing on stderr) and the add (exit 36, and on stderr
  `add-generic-password: returned -25308` after a line whose text is
  localised; the number, the exit status, or the English text is enough,
  read in-process and never printed). Observed
  over `ssh localhost` with a locked throwaway keychain on GitHub's runner
  images macos-15-arm64 20261104.0514.1 (macOS 15.8.2) and macos-26-arm64
  20261102.0473.1 (macOS 26.7.2); in the runner's own session, which has a
  window server, each of those calls waited until it was stopped at 20
  seconds.
- **Time.** Each call to `security` or `secret-tool` is stopped after 60
  seconds (time enough to answer an unlock dialog), and the per-name lock
  is waited on for 30 seconds; either ending is exit 5, and the lock's line
  names the locked name and nothing else. This holds for every call: the
  check, the store, the read-back after a store (whose line then says the
  value may be stored) and the read before a launch. The file store calls
  no tool.
- **The file store** (Linux, since v4.7.0) is for a server, a container or
  a VM with no keyring, where the alternative would be no store at all.
  - It is used when `secret-tool` is not installed, or when no Secret
    Service can be reached (the two messages above). A relative
    `XDG_DATA_HOME` is ignored, as the XDG rules say. A read the file
    serves while `secret-tool` is installed (a launch, `cpb ask`) says so
    in one stderr line: which file, and that the keyring does not hold the
    name or cannot be reached. `--store`'s own read-back stays quiet.
  - **Whose store.** The store is the one of the cpb that runs the helper,
    never the launch's: cpb resolves the file store's directory, its lock
    directory and `secret-tool` (on its own `PATH`), takes its own `HOME`,
    `DBUS_SESSION_BUS_ADDRESS`, `XDG_RUNTIME_DIR` and `DISPLAY` and its own
    `CPB_SECRET_FILE_STORE`, and hands them to the default helper
    (`CPB_SECRET_STORE_*`, for every call: `--check`, `--ready`, `--store`,
    a launch, `cpb ask` on an account whose token is a `cpb:` reference).
    The helper uses them for its store, its per-name locks and its tools,
    and drops them before it runs the command. cpb drops every
    `CPB_SECRET_STORE_*` and `CPB_SECRET_FILE_STORE` from every helper's
    environment before it adds its own, so nothing in a launch environment
    stands in for the hand-over, and a helper refuses a handed path that is
    not absolute. With nothing handed, the helper's directory, locks and
    `secret-tool` come from its own lookup, and it has no opt-in. So a
    playbook or a recipe that sets `XDG_DATA_HOME`, `XDG_CACHE_HOME`, `HOME`
    or the bus never moves a launch to another directory, another lock or
    from the keyring to the file while `--check` reports the store cpb sees. It keeps values up to 4096 bytes, as the Secret Service
    does, so a value fits whichever store takes it.
  - **Two stores on one machine** (a keyring that starts later, or stops):
    reads and `--check` look in the keyring when it answers, then in the
    file; `--store` writes to the keyring when it answers, else to the
    file. A name found in either refuses `--store`. A name in both is the
    keyring's, and `--check` says in one stderr line where the file copy
    is. A read (a launch, the read-back after a store) that finds the
    keyring's item locked stops there, exit 5, and never falls back to the
    file's copy. Where cpb itself shows where a value would go (the store step's
    prompt, `cpb play --check --json`), it asks the keyring with `lookup`
    alone, whose output goes nowhere, so no value passes through cpb; a
    keyring that cannot answer is said so, never shown as "the file".
  - **The write goes where the prompt said.** The store step passes the
    store its prompt named to `--store REF --into <store>` (the default
    helper's own option): a write that would go elsewhere now (the keyring
    gone since the prompt, or back) stores nothing and exits 5 ("would now
    be written to …, not to … as you were told"). Before the first prompt,
    `--ready` asks what the write would meet: a keyring that cannot answer
    or holds the name locked, or a file store that cannot be made or
    trusted (a read-only home), stops the step before anything is typed.
  - **Trust.** The directory and the file are never followed through a
    symbolic link, must be owned by the user, and must grant group and
    others nothing (`0700`, `0600`); otherwise nothing is read or written,
    and the line says what is wrong (for an open mode, the `chmod` that
    fixes it). Every directory above the store must be owned by root or the
    user and writable by no one else, unless it is sticky as `/tmp` is
    (links among them are judged by where they lead). The directory is then
    opened once, without following a link, and every file in it is reached
    through that handle (`openat`, `fstatat`, `linkat`), so nothing can be
    swapped in between a check and its use. The ancestors are judged before
    any missing directory is made. The user's private group is the
    primary group of the user's account in `/etc/passwd` (found by uid,
    never by `$USER`), named as the user, with no other member listed in
    `/etc/group` and the primary group of no other account; an account or a
    group kept only in a directory service (LDAP) counts as shared. A root-owned volume mounted group-writable for a pod (a
    Kubernetes `fsGroup` mount) is refused too: put the file store on a
    volume the user owns and alone can write, or use a helper of your own.
    The refusal names the directory, who else could change it, and the
    `chmod`. Confidentiality rests on the directory handle and the
    `0700`/`0600` modes; this rule keeps the path to them from being
    swapped. The file layer refuses a name that is not a plain file name,
    beside the grammar.
  - **Writing** never replaces: the value goes to a temporary file (`0600`,
    created exclusively, `.tmp-<name>~…`) in the same directory, is
    synced, and is linked to its name, which fails when the name exists (a
    dangling link included). Every store step, under the per-name lock,
    first removes any temporary file of that name a killed write left
    behind (each may hold the value, and one linked before the kill is a
    second name for it), and so does a read when no write holds the lock.
  - **Reading** refuses a file that does not hold what `--store` would have
    written: empty, ending in a line end, holding a byte outside printable
    ASCII, or longer than 4096 bytes. The line names the file and the
    problem, never the value.
  - **By hand.** On a machine with no keyring, a value can also be put
    there without `cpb play`: the file `<dir>/<name>`, mode `0600`, in the
    `0700` directory, holding the value alone with no line end, as
    `printf '%s'` writes it, never `echo` or an editor. Read the value
    without echo and without the shell's history, for example in bash
    `read -rs v && (umask 077; mkdir -p ~/.local/share/cpb/secrets &&
    printf '%s' "$v" > ~/.local/share/cpb/secrets/<name>); unset v`.
  - **What it does not do.** The value is plaintext at rest: the user and
    root can read it, and it goes with a home, container or VM that is
    thrown away. The store step's prompt says so, and so does `cpb play
    --check --json` (`secrets[].store = "file"` and its `path`) before the
    step. To remove a value, delete its file (and any `.tmp-<name>~*`
    beside it that a killed write may have left).
  - The directory is outside every playbooks root: an export (`SHOW
    CREATE`) carries a `cpb:<name>` reference and never its value, and no
    statement copies, resets or drops the directory.

- **Values.** Printable ASCII only (space to `~`: no tab, newline or
  non-ASCII character), and no longer than the store keeps whole: 1536
  bytes in the Keychain, 4096 in the Secret Service. Any other value is
  refused before anything is written. macOS's `security` prints any other
  value as hex when it is read, so it would not reach the launch as given.
  Both tools cut a longer value short without saying so: `security -i`
  reads its commands in lines of 4096 bytes, and the add carries the value
  as hex after up to 172 bytes of its own, so about 1960 bytes fit;
  `secret-tool store` keeps the first 8192 bytes of its stdin (measured,
  libsecret 0.21). A cut value would be stored, found by `--check`, and
  launched as given. A helper of your own takes any value, up to 64 KiB
  through the store step.
- **Writing.** On macOS the add command goes to `security -i` on its stdin,
  the value hex-encoded (`-X`), so it is in no argument list. On Linux it
  goes to `secret-tool store` on its stdin. Neither tool's output is shown.
  After every write the value is read back and compared: another program
  may write the same item at the same moment, so no exit status proves the
  value stored is the one given, and a store that does not hold it reports
  it as not stored. (`security -i` does exit with its add's status: 45 for
  an item that exists, 36 for a locked Keychain, on the images named
  above.)
- **Never in place.** `--store` of a name that is stored already is refused
  (no `-U`): rotating a secret is a new name, verified, then the old one
  retired. Default helpers storing one name take a lock on it first (an
  empty file, `cpb/secret-locks/<name>.lock` in the user's cache
  directory), so two of them never both find it absent. The rule binds
  cpb's helpers only: another program of the same user can write the same
  item at the same moment, and `secret-tool store` replaces a matching
  item.
- **macOS access setting.** The item is created by `/usr/bin/security`
  without `-A` or `-T`, so its access list trusts the program that created
  it and nothing else: the decrypt entry lists `/usr/bin/security` alone
  (checked on a throwaway keychain). The default helper reads it through
  that same program, so a launch asks for nothing; another application that
  asks for the value gets the Keychain's own prompt. That list stops other
  applications, not other processes of the same user: any of them can run
  `/usr/bin/security` too.

**The store step** (since v4.7.0; `cpb play`, `--keep` and `cpb update` of a
played playbook). When a recipe's secret reference is not stored yet (the
helper's `--check` exits 4):

- **the plan** shows it ("Not stored on this machine yet: `<ref>`") instead
  of refusing, and `--json` lists it as `"not_stored"`. A run that only plans
  (`--dry-run`, `--check`) never stores anything;
- **after the person typed the reference** (its typed confirmation), cpb
  names where the value will be written (for the default helper the store
  and the item, for another helper the helper) and asks for it **twice**,
  with echo off, from standard input, which must be a terminal (below). A
  stored value is never replaced, so a typo nobody saw would be permanent;
- **editing:** Backspace removes the last character, all of its bytes, and
  `^U` the whole line;
- **entries that differ, or a line that is refused** store nothing, say
  why, and are asked for again, three attempts in all; after the third the
  run stops, saying to store the value with your own tool and run again. A
  line is refused when a key that sends an escape sequence (an arrow,
  Delete, Home, a function key, Alt with a key) or any other control key
  (`^A`, `^W`, `^D` inside a line, …) was pressed, since with echo off what
  it added or dropped is not seen, or when it is longer than the store
  keeps (the default helper's store's limit, else 64 KiB), or when it is a
  paste of more than one line, or when more than line ends followed it
  (below);
- **before the first prompt**, with the default helper only, the step runs
  its `--ready REF`, which asks the store, with nothing that carries a
  value, whether it can take one (on macOS `security show-keychain-info`,
  which brings up the Keychain's unlock dialog now where one can be shown;
  on Linux nothing is asked). The step says first that it is asking, and
  keeps the terminal's echo off while it waits (`^C` still works): what is
  typed meanwhile is not shown, and is discarded before the first prompt,
  saying so, never read as the value. Exit 5 stops the step with the
  store's reason and nothing asked for. A configured helper is never sent
  it;
- **pastes:** the read turns the terminal's bracketed paste on (and off
  after), so on a terminal that has it a paste arrives between its markers
  and is read to its end marker, whatever its gaps: one line with its
  newline is the value, more than one line is refused. Inside a paste,
  Backspace, `^U` and `^D` are refused as control keys (what they removed
  is not seen). A paste whose end marker has not come a second after a
  line end inside it is named, once, with how to stop (`^C`);
- **after every read**, while echo is still off, the input waiting on the
  terminal is taken, at once whenever any is waiting, until nothing has
  come for 300 ms; only then is the terminal's mode put back, and what
  came in between is discarded too. Where the waiting count can be read
  (Linux and macOS), that input is read, kept nowhere, and looked at
  first: a line followed by anything but line ends is refused ("more
  input followed the line"), so a paste of several lines is refused on a
  terminal without bracketed paste too, when its rest is waiting or comes
  within 300 ms, and so are keys typed within 300 ms of Enter. So what was
  typed or pasted past the line is never shown once echo is back, never
  fills the confirmation and, once cpb exits, never reaches the shell.
  Input that keeps arriving for 10 seconds without such a pause is named,
  once, and the step goes on taking it until it stops. A `^C` in the drain
  ends the step with nothing stored, and when other input was arriving
  with it (after that notice, or among the input it came with) it says
  that what arrives after may be shown and reach the shell. A signal to
  cpb ends the drain at once, with the same caveat when input was
  arriving (taken already, or waiting). A terminal whose input can be
  neither counted nor discarded stops the step, saying why. A terminal without bracketed paste whose paste
  pauses for longer than 300 ms is the one case left: what comes after
  the pause is shown, and answers the next prompt;
- the value goes to `<helper> --store REF` on stdin, and the reference is
  checked again before anything is applied;
- **an empty answer (to either prompt), ^C, a closed terminal, a signal to
  cpb (`SIGINT`, `SIGTERM`, `SIGHUP`) while it waits, or a helper that
  fails or does not answer** stops the run with nothing stored and nothing
  written. The step catches those signals itself wherever it runs (`cpb
  play`, `--keep`, `cpb update`), so the terminal is put back first. A
  signal that arrives while the helper stores the value does not stop the
  helper; the step stops right after it, saying whether the value was
  stored, and nothing else is written. When the helper failed after the
  signal (a ^C reaches the whole foreground process group, the helper
  included, perhaps after its write), the step asks the store once
  (`--check`) and says only what that shows: "an item named `<ref>`
  exists now", "not stored", or "may be stored: run this again to see".
  A signal after the step's last check stops the run the same way, also
  one that reaches the step's own guard just as it ends. A helper's
  `--store` that exits 5 (the store could not answer) is followed by the
  same one check, with the same three answers; the step never sends the
  person to another tool then.
- **A reference used more than once** is one secret: listed, checked and
  asked for once.

The step runs only when **all** of these hold, and otherwise a reference that
does not resolve is refused as before, naming why and asking the person to
run the command from their own terminal:

- standard input and output are both a terminal, and cpb can discard
  terminal input on this system (Linux and macOS; elsewhere the step does
  not run);
- the run has no `--yes`, and no `--trust-secret` confirmed this reference;
- the environment shows no agent session (`CLAUDECODE` or
  `CLAUDE_CODE_ENTRYPOINT` set, even to an empty value). This is a
  courtesy check, not a boundary: a program that clears both passes it.

No flag, environment variable or file ever supplies a value, and none may be
added.

**What the step does not cover.** It keeps the value out of argument lists,
out of cpb's output and files, and so out of any log or transcript of them. It
does not hide the value from the person's own processes. A program that drives
a terminal of its own (a pseudo-terminal it started) can pass the terminal
test. Any process of the same user can ask the operating system's store for
the value, an agent's included. Keeping a secret from an agent that runs as
you is a sandbox's job, not this step's.

#### CREATE SECRET

`CREATE SECRET [IF NOT EXISTS] '<ref>' [--dry-run] [--json]` (since v4.13.0)
is the store step called alone: it asks for one reference's value at the
person's terminal and stores it.

```bash
cpb "CREATE SECRET 'cpb:arena-key'"
```

- **The value is never in the statement.** There is no clause for it. A word
  after the reference is refused, and so is a reference that is not one, has
  a control character in it, or has a known credential's shape or a password
  in its address (`scheme://user:password@host`). Either may be the value, so no message repeats it; the refusal says that what was typed is
  now in the shell's history, and that a real value is to be replaced at its
  provider.
- **Which references.** `cpb:<name>` with cpb's default helper; with a helper
  of your own, any reference it stores through `--store`.
- **The helper is asked first**, with `--check`. Exit 4 (not stored) goes on to
  ask the person. Exit 0 means the name is taken: refused, with nothing asked,
  or, with `IF NOT EXISTS`, left as it is with exit status 0. Anything else,
  exit 5 included, fails, with `IF NOT EXISTS` too: a store that cannot answer
  is never taken for one that holds the secret. A name that another program
  takes between that check and the write is not replaced, and the refusal says
  that the item exists now.
- **A misspelt one** (`CREAT SECRET …`) is not offered as a question for `cpb
  ask`, which would repeat it, and a step of `cpb ask` that holds a word too
  many is shown and recorded as `cpb CREATE SECRET …` alone.
- **Then the store step runs**, with its rules above: both ends a terminal, no
  agent session, `--ready` before anything is asked, two entries that agree.
  Where it cannot run, the refusal names the reason and the command to run in
  your own terminal. What the step does not cover holds here too: a program
  that drives a terminal can pass the terminal test, the agent check is a
  courtesy check, not a boundary, and any process of the same user can ask the
  operating system's store for the value.
- **`--dry-run`** says whether the reference is stored and where its value would
  go. It asks nothing, so it needs no terminal.
- **`--json`** prints `{"reference", "store", "stored"}` on standard output, never
  a value or its length; `store` is `keychain`, `secret-service`, `file` or
  `helper` (a helper of your own). The step then speaks on standard error, which
  must be the terminal in standard output's place.
- **Not in a playbook file.** `APPLY` and `cpb play` refuse a file that holds
  one: a file names the reference it needs. `cpb ask` marks it as a step that
  asks for a credential.
- There is no `OR REPLACE`, `DROP SECRET` or `SHOW SECRETS`. A new value gets a new
  name, and what used the old one is pointed at it.

`FROM` also names a playbook's source in `CREATE PLAYBOOK`; the position
disambiguates.

- The value never appears in a file, in argv, or in any `SHOW`/`EXPLAIN`
  output.
- A sandboxed launch of a playbook with references is refused, with a message saying so.
- **An account's credential takes a reference** (since v4.2.0):
  `claude_token FROM '<ref>'` (and `auth_token`, `api_key`) on an `ACCOUNT`
  makes that credential the launch's, exactly as a value would (for a Claude
  token: the playbook's stored login is quarantined, the global plan
  descriptors are not injected), and the helper sets it when it execs
  `claude`; cpb never holds the value. A token exported in the shell is
  removed first, so it cannot stand in if the helper fails. Switch a
  playbook's account with `USE ACCOUNT` (its first is the default) or pick
  one for a launch with `--account` (*CREATE / ALTER / DROP ACCOUNT*). An env
  set or a playbook's block that sets `CLAUDE_CODE_OAUTH_TOKEN`, a value or a
  reference, refuses the launch, naming where. A key whose value cpb must read
  itself would never take a reference; the list lives in one place
  (`manifest.RefRefusedKeys`) and is empty today.

**The grammar refuses a credential-looking literal**: a
`SET [VAR] K=V` whose key looks like a credential, or whose value has a
known credential's shape whatever its key (`SET VAR OPENAI=sk-…`), is
refused, naming the key and never the value, and pointing at
`SET K FROM '<ref>'`. Both rules are the ones SHOW redacts by (see
[Redaction](#redaction)). Under a credential's name, a value that cannot be
a secret is let through: empty, an integer of at most 18 digits, or
`true`/`false`, so `SET VAR MAX_THINKING_TOKENS=8000` works.
**`AS PLAINTEXT` stores one knowingly**, for a pilot
without a secret helper: `SET VAR SENTRY_AUTH_TOKEN=… AS PLAINTEXT` (an
account's credential the same way: `CREATE ACCOUNT … SET …, auth_token = '…'
AS PLAINTEXT`). It
applies to every literal in its `SET` clause and never to a reference. It
keeps cpb usable standalone, and it is loud where it matters: `EXPLAIN` marks
such an entry `(plaintext)`, and `SHOW CREATE` never carries the value (see
playbook files). The refusal is the grammar's: a manifest or env set file that already holds such a literal is read and launched as it is, and `SHOW` redacts the value.

All output redacts credential-looking literals; no form prints the value.

## CREATE / ALTER / DROP ACCOUNT

An **account** (since v4.2.0) is one record that says where a playbook's
requests go and how they authenticate: the provider, its address, who you
are there, one credential, and that provider's model names. A playbook
names the accounts it may run on; at launch cpb **derives** every routing,
credential and model variable from the account it runs on. Those variables
are never set one by one, so an address cannot change while its key stays
behind.

```sql
CREATE ACCOUNT glm SET provider = 'gateway', base_url = 'http://localhost:4000/v1',
  auth_token FROM 'keychain:glm', model = 'glm-5.3', description = 'GLM through the router';
CREATE ACCOUNT claude-work SET provider = 'anthropic', identity = 'me@work.example',
  claude_token FROM 'keychain:claude-work';
CREATE ACCOUNT console SET provider = 'anthropic', api_key FROM 'keychain:anthropic-api';
CREATE ACCOUNT mine SET provider = 'anthropic', auth = 'claude_login';

ALTER PLAYBOOK reviewer USE ACCOUNT glm, claude-work;   -- may run on these; the first by default
cpb run reviewer --account claude-work                  -- one launch on the other
ALTER DEFAULTS USE ACCOUNT mine;                        -- for playbooks that name none
ALTER ACCOUNT glm RESET identity, model;                -- back to no value
SHOW ACCOUNTS;  SHOW ACCOUNT glm;  DROP ACCOUNT glm;
```

### The record

| Key | Value |
|---|---|
| `provider` | `'anthropic'`, `'gateway'` (anything that speaks the Anthropic API: a router, a proxy, another vendor's endpoint), `'bedrock'`, `'vertex'` or `'foundry'`. Required. |
| `base_url` | Where requests go. Required for `gateway`; for `anthropic`, only `https` on `anthropic.com` or a subdomain; for a cloud provider, its endpoint override. `https`, or `http` only to `localhost`, `127.0.0.1` or `::1`; no `user:password@`. |
| the credential | Exactly one: `auth_token FROM '<ref>'` (sent as `Authorization: Bearer`), `api_key FROM '<ref>'` (`X-Api-Key`), `claude_token FROM '<ref>'` (a Claude subscription token, `claude setup-token`), `helper = '<command>'` (an `apiKeyHelper` that prints the key), or `auth = 'claude_login'` (the playbook's own Claude login, see *login*), `auth = 'cloud'` (the cloud's own credential chain), `auth = 'none'` (a local router that takes no key; since v4.3.1 the launch sets `ANTHROPIC_AUTH_TOKEN` to the fixed, non-secret `cpb-no-credential`, because Claude Code does not start with an address and no credential, and it ranks above any stored login). A literal instead of a reference needs `AS PLAINTEXT` after the list, as in an env set. |
| `identity` | Who you are there, free text (an email). A label: `SHOW ACCOUNT` and `SHOW CREATE` show it; cpb does not check it against the login or the credential. |
| `access` | `'any'` (the default): any playbook may use it. `'listed'`: only a playbook whose own `USE ACCOUNT` list names it. |
| `claude_login_trusted` | `true` lets a Claude credential (`claude_login`, `claude_token`) reach a `gateway` address, a gateway you trust that forwards to Anthropic; `https` only. Default `false`. |
| `model`, `opus_model`, `sonnet_model`, `haiku_model`, `fable_model` | The provider's model names: the default model of a new session (`ANTHROPIC_DEFAULT_MODEL`), and what the `opus`, `sonnet`, `haiku` and `fable` aliases resolve to. |
| `models` | The models usable on the account, `['claude-opus-*', 'claude-sonnet-*']`: a closed list of model id patterns, `*` (any run of characters) the only wildcard. A model that matches none is not usable there; `[]` says nothing is; with no list it is not known. You state it: cpb asks no provider, and does not take it from the picker rows. Only failover reads it (*Account failover*). |
| `header.<Name>` | An extra request header (since v4.3.0), by reference only: `header.<Name> FROM '<ref>'`, for a gateway behind an access proxy that asks for headers of its own. At most 8, on an `anthropic` or `gateway` account. A name is letters, digits and dashes, and one name per account in any case; `Authorization`, `Proxy-Authorization`, `X-Api-Key`, `anthropic-*`, `Host`, `Content-Length`, `Content-Type`, `Transfer-Encoding` and `Connection` are refused (the credential's, Anthropic's API's, or the request's own). See *Headers at launch*. |
| `model_picker.mode` | `'only'` hides Claude Code's built-in `/model` rows on a launch whose playbook states no mode of its own; `'append'` (the default) adds the account's rows after them (since v4.10.0, *Account model rows*). |
| `description` | Free text. |

An account also keeps **model picker rows** (since v4.10.0): `ADD MODEL` and
`DROP MODEL`, as a playbook's, offered on every launch on the account, and
naming the slot whose model they are (*Account model rows*).

Which credentials a provider takes:

| provider | credentials |
|---|---|
| `anthropic` | `api_key`, `auth_token`, `claude_token`, `helper`, `auth = 'claude_login'` |
| `gateway` | `auth_token`, `api_key`, `helper`, `auth = 'none'`; `claude_token` and `auth = 'claude_login'` only with `claude_login_trusted = true` and an `https` address |
| `bedrock`, `vertex`, `foundry` | `auth = 'cloud'` |

### Statements

```
write += CREATE ACCOUNT [IF NOT EXISTS] <name> SET account-pair, ... [AS PLAINTEXT] [ADD MODEL ...]
       | CREATE OR REPLACE ACCOUNT <name> SET account-pair, ... [AS PLAINTEXT] [ADD MODEL ...]
       | ALTER  ACCOUNT <name> account-clause ...
       | DROP   ACCOUNT [IF EXISTS] <name>
account-clause := SET account-pair, ... [AS PLAINTEXT]
               | RESET <key>, ...            back to the default (no value, 'any', false)
               | ADD MODEL '<id>' [LABEL '<text>'] [DESCRIPTION '<text>'] [BEHAVES AS '<id>']
               | DROP MODEL '<id>'           ALTER only
account-pair   := <key> = <value>
               | <credential> FROM '<ref>'    auth_token, api_key, claude_token
               | header.<Name> FROM '<ref>'   a request header; RESET header.<Name> removes it
set-clause    += USE ACCOUNT <account>, ...  (PLAYBOOK and DEFAULTS) the whole list; USE ACCOUNT '' empties it
read          += SHOW ACCOUNTS [--json] | SHOW ACCOUNT <name> [--json] | SHOW CREATE ACCOUNT <name>
```

- An account name is lowercase: letters `a-z`, digits, dots, dashes and
  underscores (the store may sit on a case-insensitive filesystem, where
  `Work` and `work` are one file). `machine` is reserved: it names the
  implicit account (below). A name that looks like a credential is refused
  without being printed, and no error that names an account prints such a
  value.
- **Whole records.** `CREATE` needs `provider` and a credential. A new
  credential replaces the old one (`SET api_key FROM …` on an account that
  had `auth_token`). `RESET` takes `base_url`, `identity`, `access`,
  `claude_login_trusted`, the model keys, `models`, `model_picker.mode` and `description`, never
  `provider` or the credential.
- **Moving an account moves its credential.** `ALTER ACCOUNT … SET` of
  `provider` or `base_url` is refused unless the same statement states the
  credential: `ALTER ACCOUNT glm SET base_url = 'https://new.example/v1',
  auth_token FROM 'keychain:glm-new'`. Restating the same reference is
  allowed; it says so outright. A change of `base_url` also clears
  `claude_login_trusted` unless the same statement sets it again: trust is
  given to one address. Headers are for one address too: a change of
  `provider` or `base_url` removes every header the same statement does not
  set again, and says so.
- **Headers at launch.** A header's value is never stored or seen by cpb:
  the reference is checked with the secret helper when written, and at
  launch the helper resolves each value into a variable of its own
  (`CPB_ACCOUNT_HEADER_<n>`) and execs cpb's header step instead of claude:
  `<helper> … CPB_ACCOUNT_HEADER_0='<ref>' … -- cpb __account-headers <Name>
  … -- claude <args>`. The step joins the values into
  `ANTHROPIC_CUSTOM_HEADERS` (`<Name>: <value>`, one per line), removes every
  `CPB_ACCOUNT_HEADER_*` variable, and execs claude. A value the helper left
  empty, or one holding a line break (which would start another header),
  stops the launch naming the header, never its value. A
  `CPB_ACCOUNT_HEADER_*` or `ANTHROPIC_CUSTOM_HEADERS` from the shell never
  reaches claude. `SHOW ACCOUNT` lists each header's name and reference,
  `EXPLAIN`'s `Account:` line its names; a sandboxed launch with headers is
  refused, as for any reference.
- `CREATE OR REPLACE ACCOUNT` states the record whole; `IF NOT EXISTS`
  leaves an existing one as it is.
- `DROP ACCOUNT` is refused while a playbook or `DEFAULTS` names it; the
  error lists them.
- Stored at `<root>/.accounts/<name>.toml` (mode `0600`, in a directory of
  mode `0700`): references and
  values written with `AS PLAINTEXT`, never a resolved secret. The
  playbook's list is the manifest's `[env] accounts = [...]`; `DEFAULTS`'
  is `<root>/.accounts/.default`, one name.

### Which account a launch runs on

1. `--account <name>` on `cpb run` or `cpb start`;
2. else the first account of the playbook's `USE ACCOUNT` list;
3. else the `DEFAULTS` account;
4. else a route stated in one layer, when the layers state one (below);
5. else `machine`.

EXPLAIN gives the reason with the name: `--account`, `the playbook's
first`, `DEFAULTS`, `inherited: the playbook names no account` (`machine`,
with none named anywhere; `USE ACCOUNT machine` names it), or `a route
stated in <layer>`.

**A route stated in one layer** (since v4.3.0). A playbook that names no account, on a
machine whose `DEFAULTS` names none, may state its route in one layer: one
env set it uses, its own block (`SET VAR`), or the launch's flags
(`--env`, `--env-set`, `--env-file`, together). The layer gives
`ANTHROPIC_BASE_URL` with exactly one key, `ANTHROPIC_AUTH_TOKEN` or
`ANTHROPIC_API_KEY` (a value or a reference), and may give
`ANTHROPIC_CUSTOM_HEADERS`. The launch runs on an account derived from it
for that launch, never written or listed (its name is `env:<set>`,
`block:<playbook>` or `flags:<host>`, colon forms no stored account can
take), so every account rule applies: the address
rules of `base_url`, a playbook that shares the machine's Claude login
refused, an isolated one's login kept out, the provider `anthropic` for an
Anthropic address and `gateway` otherwise, and nothing the shell exports
standing in. Model variables (`ANTHROPIC_MODEL`,
`ANTHROPIC_DEFAULT_<TIER>_MODEL`, `ANTHROPIC_SMALL_FAST_MODEL`) may come
from any of the playbook's layers on such a route. Refused, naming the
layers and the keys and never a value:

- the address and its key (or headers) from different layers;
- an address with no key (a router that takes none is an account with
  `auth = 'none'`), or with both keys;
- a route in a `DEFAULTS` env set, which would reach every playbook
  (`ALTER DEFAULTS USE ACCOUNT` says it for all of them);
- a route beside an account the launch names (`--account`, `USE ACCOUNT`,
  `DEFAULTS`): the account says it;
- any other variable an account owns (a Claude token, a cloud provider,
  client certificates and the rest), and any of them in a settings file;
- a route in a `.playbook` cpb does not keep in its registry: the one
  governing a `cpb start` directory, or a `LINK` target's, which someone
  else may have written;
- `ANTHROPIC_CUSTOM_HEADERS` by reference (an account's `header.<Name>`
  takes references), or with a header name an account would refuse; and a
  sandboxed launch on a layer route that carries custom headers, which
  would enter the sandbox as a plain variable.

**Who may use which account.** Both sides are allow-lists, and both must
agree:

- A playbook with a `USE ACCOUNT` list runs only on accounts it lists:
  `--account` with any other is refused, naming the list.
- A playbook with no list may run on any account whose `access` is `'any'`.
- An account with `access = 'listed'` runs only for a playbook that lists
  it, and cannot be the `DEFAULTS` account.
- An organization's playbook stays on the organization's accounts this
  way: its install recipe (applied with `cpb APPLY`) is a
  `CREATE OR ALTER PLAYBOOK` that sets `login = 'isolated'` and
  `USE ACCOUNT machine` (the playbook's own login) or names the
  organization's accounts; on a playbook installed earlier it applies both
  (`IF NOT EXISTS` would leave that playbook unchanged). `--account` with any other, on a
  launcher, `cpb run` or `cpb ask`, is refused; a `DEFAULTS` account is not
  used; failover moves a session only to an account the list names and
  leaves it where it is when none is left (*Account failover*); `cpb update`
  keeps the list; `SHOW CREATE PLAYBOOK` writes it. The person who owns the
  machine can still change the list or the accounts it names.
- Only you set a playbook's list. `CREATE … FROM` ignores a source
  manifest's `[env]` block, its `accounts` list with it (one stderr line),
  `cpb update` keeps the installed list, `cpb play` refuses a recipe that
  states `USE ACCOUNT`, and `cpb play --account` refuses a `listed` account. An account is local to the machine, so a playbook from
  elsewhere can never name its way into one.

**`machine`** is the account of a launch that names none: Anthropic, the
playbook's own login (shared or isolated, per its `login`) and, on a shared
playbook, the machine's long-lived token file, exactly as before accounts
existed.

### Derived at launch

cpb removes every **reserved variable** from the environment it starts
with, then sets exactly what the account renders. The reserved variables:

- routing: `ANTHROPIC_BASE_URL`, `ANTHROPIC_BEDROCK_BASE_URL`,
  `ANTHROPIC_BEDROCK_MANTLE_BASE_URL`, `ANTHROPIC_VERTEX_BASE_URL`,
  `ANTHROPIC_FOUNDRY_BASE_URL`, `ANTHROPIC_AWS_BASE_URL`,
  `ANTHROPIC_UNIX_SOCKET`, `CLAUDE_CODE_USE_BEDROCK`,
  `CLAUDE_CODE_USE_VERTEX`, `CLAUDE_CODE_USE_FOUNDRY`,
  `CLAUDE_CODE_USE_MANTLE`, `CLAUDE_CODE_USE_ANTHROPIC_AWS`, the
  `CLAUDE_CODE_SKIP_*_AUTH` switches;
- credentials: `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_API_KEY`,
  `CLAUDE_CODE_OAUTH_TOKEN`, `CLAUDE_CODE_OAUTH_REFRESH_TOKEN`,
  `CLAUDE_CODE_OAUTH_SCOPES`, `ANTHROPIC_CUSTOM_HEADERS`,
  `ANTHROPIC_FOUNDRY_API_KEY`, `ANTHROPIC_FOUNDRY_AUTH_TOKEN`,
  `ANTHROPIC_AWS_API_KEY`, `AWS_BEARER_TOKEN_BEDROCK`,
  `CLAUDE_CODE_CLIENT_CERT`, `CLAUDE_CODE_CLIENT_KEY`,
  `CLAUDE_CODE_CLIENT_KEY_PASSPHRASE`, and Anthropic profiles and
  federation: `ANTHROPIC_PROFILE`, `ANTHROPIC_CONFIG_DIR`,
  `ANTHROPIC_FEDERATION_RULE_ID`, `ANTHROPIC_ORGANIZATION_ID`,
  `ANTHROPIC_SERVICE_ACCOUNT_ID`, `ANTHROPIC_IDENTITY_TOKEN`,
  `ANTHROPIC_IDENTITY_TOKEN_FILE`, `ANTHROPIC_WORKSPACE_ID`;
- models: `ANTHROPIC_MODEL`, `ANTHROPIC_DEFAULT_MODEL`,
  `ANTHROPIC_DEFAULT_OPUS_MODEL`, `ANTHROPIC_DEFAULT_SONNET_MODEL`,
  `ANTHROPIC_DEFAULT_HAIKU_MODEL`, `ANTHROPIC_DEFAULT_FABLE_MODEL`,
  `ANTHROPIC_SMALL_FAST_MODEL`, `CLAUDE_CODE_SUBAGENT_MODEL`.

The slots' names, `ANTHROPIC_DEFAULT_<TIER>_MODEL_NAME` and
`ANTHROPIC_DEFAULT_<TIER>_MODEL_DESCRIPTION`, are not reserved. Since v4.10.0
an account sets them from its model picker row for the slot's model, when it
has one (*Account model rows*); otherwise they come from the layers, as
before.

A cloud's own credential chain (`AWS_*`, `GOOGLE_APPLICATION_CREDENTIALS`,
the Vertex project and region) is not reserved: Claude Code reads it only
when a cloud switch is on, and only a cloud account turns one on.

- **Nothing else sets them.** A launch whose layers set a reserved
  variable (an env set, `DEFAULTS`, the playbook's `SET VAR`, a launch
  flag) is refused before anything changes, naming the layer and the
  variable, and, when an env set holds an address and a key together, the
  `CREATE ACCOUNT` statement that replaces it (built from references, never
  values). `EXPLAIN` says so in `route.refused`. The statements still store
  such a variable, as the files of a release before accounts hold it: the
  refusal is the launch's, so every file stays readable and `SHOW CREATE`
  stays exact.
  `BLOCK VAR` of a reserved variable is accepted: cpb removes it anyway.
  On `machine` alone, `BLOCK VAR CLAUDE_CODE_OAUTH_TOKEN` still keeps the
  machine's token file out, as before accounts.
- **Settings files too.** The playbook's `settings.json` and the working
  folder's `.claude/settings.json` and `.claude/settings.local.json` apply
  their `env` over the environment cpb hands Claude Code, and may name an
  `apiKeyHelper`. A launch is refused when any of them sets a reserved
  variable or an `apiKeyHelper` (one that cannot be read or parsed refuses
  too, and so does one that is not a regular file, a FIFO, a device or a
  folder, which cpb refuses without waiting on it; a `.claude` that is a
  file holds none): routing and credentials come from the account, never from a file a
  repository carries. So is a `--settings` passed through to `claude`
  (`--settings <file>`, `--settings=<file>` or inline JSON) that does the
  same, keys matched exactly as Claude Code reads them; one whose file
  cannot be checked refuses too. Every argument is scanned, past a `--` as
  well (it may be another option's value): the check fails closed. A sandboxed launch takes `--settings` as
  inline JSON only: a file is read inside the sandbox, out of cpb's sight.
- **What the account renders.** `anthropic`: its `base_url`, if any, as
  `ANTHROPIC_BASE_URL`. `gateway`: `ANTHROPIC_BASE_URL`. `bedrock`,
  `vertex`, `foundry`: `CLAUDE_CODE_USE_<CLOUD>=1`, and `base_url` as that
  cloud's base URL variable. The credential: `auth_token` as
  `ANTHROPIC_AUTH_TOKEN`, `api_key` as `ANTHROPIC_API_KEY`, `claude_token` as
  `CLAUDE_CODE_OAUTH_TOKEN` (references through the secret helper, which
  sets them for the one exec), `helper` as `apiKeyHelper` in a launch-only
  `--settings` argument (so a `--settings` passed through to `claude` is
  refused on a `helper` account: `claude` takes one); `claude_login`,
  `cloud` and `none` render nothing.
  The model keys as `ANTHROPIC_DEFAULT_MODEL` and
  `ANTHROPIC_DEFAULT_<TIER>_MODEL`. Always: `ANTHROPIC_CONFIG_DIR` set to a
  directory of cpb's in the config directory, recreated empty at every
  launch (anything in it, or a link in its place, is removed), so an
  Anthropic profile in `~/.config/anthropic` (which Claude Code reads with
  no variable set) is never the credential. A
  variable is removed, never set to the empty string, which can still hold
  its place in Claude Code's credential order.
- **The login follows the account.** Only an account with `auth =
  'claude_login'` (or `machine`) reaches a stored Claude login. Every other
  account runs with none reachable: a shared playbook (whose store is the
  machine's) is refused before anything changes, naming the fix, `SET login
  = 'isolated'`; an isolated playbook that holds a login of its own sets it
  aside for the run on Linux, and on macOS, where the login lives in the
  Keychain and is never moved, shadows it (since v4.3.1) when the claude it
  runs is 2.1.225 or newer: the run's `CLAUDE_CODE_OAUTH_TOKEN` is set to
  the placeholder `cpb-no-claude-login`, which Claude Code ranks above any
  stored login (below the account's own key, its key helper and a cloud's
  credentials) and, since 2.1.225, keeps on a 401 instead of adopting a
  stored login,
  so the login reaches neither the account's address as a fallback nor, on
  an account with `auth = 'none'`, as its only credential. With an older
  claude, or one whose version cannot be told, the launch is refused as
  before, naming the version. Nothing is set aside on macOS, so the refusals below that protect a set-aside login do
  not apply there. On Linux the launch is refused, never
  warned about, when the login cannot be set aside, when the store cannot be
  read (it may hold one), or when a login is still reachable after the
  set-aside (a store that is a link to another login, say). The machine's
  own directory, or a store that is the machine's credentials file, is
  refused before anything moves: cpb never sets the machine's login aside.
  Concurrent runs of one isolated playbook do not mix the two: a launch that
  uses the playbook's own login is refused while a run that keeps that login
  aside is live, and a launch on an account that uses no Claude login is
  refused while the playbook holds its login and another session of it is
  live (Linux only: on macOS the login stays in place). A Claude credential reaches a non-Anthropic address only through
  `claude_login_trusted`.
- **Sandboxed launches** render the same account inside the sandbox.
  `claude` starts from a plain shell (`bash -c`, with `BASH_ENV` and `ENV`
  removed, so no startup file runs): the sandbox's login shell
  is read, in a subshell with no input, for its `PATH` only, and every
  reserved variable the launch does not pass is removed, credentials and any
  placeholder the sandbox's own environment carries included. So a profile
  inside the sandbox can neither re-route the run nor slip a credential into
  it, and no value is ever on a command line. On an account that uses no
  Claude login, a sandboxed launch is refused while the playbook holds a
  login of its own in any form (a store with a login, a login set aside, any
  other copy of a login beside the store, a store link that isolation does
  not detach): the playbook directory is mounted into the sandbox, so a
  login there would still be readable. Fix: `/logout`
  in it, run it unsandboxed (Linux sets the login aside), or use another
  playbook. A sandbox is bound to the account it was created for, recorded
  on the host outside any mount; a launch on another account is refused,
  and `--sandbox-fresh` recreates it for the new one (a sandbox from before
  v4.2.0 counts as created for `machine`).
- **A playbook is one trust zone.** Every account it lists runs with the
  same config directory, settings and hooks, so a session on one account can
  change what a later run on another account uses. Accounts separate where
  requests go and which credential they carry, not what a playbook's
  sessions may write. Keep a model you would not trust with your Claude
  credential in a playbook of its own.

`EXPLAIN PLAYBOOK` names the account, why it was chosen, and what it
renders (`Account: glm (gateway http://localhost:4000/v1, auth_token from a
reference; the playbook's first)`); `--json` has `route.account`.

### Account failover

(Since v4.8.0.) When a session stops at a usage limit, a launch with failover
on can move it to another account by itself: the launching cpb ends that
claude and resumes the same session on the next listed account, in the same
terminal and folder. It is what a person would otherwise do by hand, `/exit`
then `cpb run --account <other> <playbook> --resume <id>`. It is off unless
turned on.

```sql
ALTER DEFAULTS SET failover = 'on', failover_accounts = ['claude-work', 'claude-home'];
ALTER ACCOUNT claude-work SET models = ['claude-*'];                        -- which models each account has
ALTER ACCOUNT claude-home SET models = ['claude-opus-*', 'claude-sonnet-*'];
ALTER DEFAULTS SET machine_models = ['claude-*'];   -- the same for machine, which has no account
ALTER DEFAULTS SET failover_max_context = 400000;   -- optional; no cap by default
ALTER PLAYBOOK scratch SET failover = 'off';         -- 'inherited' (the default), 'on' or 'off'
cpb run --failover reviewer                          -- one launch; --no-failover the opposite
```

- **On or off.** The launch flag decides, else the playbook's `failover`
  (`'on'`, `'off'`), else DEFAULTS' `failover`; off by default. A session
  launched without it is never touched: only the cpb that launched a session
  watches it. Not for `cpb start`, `cpb play`, a sandboxed launch or one
  with `CPB_CONFIG_DIR` (`--failover` there is refused). `--no-failover`
  reads no setting, so one that cannot be read does not stop the launch.
  A launch with failover on reads the settings again, by the same rule, when
  a move is due: turned off since (in DEFAULTS or by the playbook), or no
  longer readable, the session is not moved, and cpb says why once; the
  accounts, their models and the cap are the ones set by then. `--failover`
  still wins.
  Turning it on does not reach a session launched without it.
  A launch that passes claude a flag a resume would not keep (any but the
  carried ones below, `--model`, `--resume`, `--continue`, `--fork-session`
  and the first prompt) has failover off and says so; `--failover` there,
  or with no account listed, is refused.
- **When.** The launch looks at its own session every 10 seconds and moves it
  only when all of these hold:
  - Claude Code's session file says `idle`: no turn, and no background shell,
    subagent or monitor (those show `busy` or `shell`); the session is an
    interactive one, its id has a session id's shape, and its start time
    matches its process (otherwise cpb says so once and leaves this limit);
  - the transcript ends at Claude Code's limit line (*Stopped at a limit*),
    written after this launch started (a limit the launch before ran into
    is not acted on again), and that limit resets more than 30 minutes from
    now: a sooner one is left to Claude Code, which continues by itself at
    the reset;
  - the transcript has not changed for 2 minutes;
  - the folder to resume from is known: the first of the launch's folder,
    the session file's folder (each also with symlinks resolved) and the
    transcript's folders whose encoded name is that of the project
    directory holding the transcript, where Claude Code finds the session.
    The launch's folder comes first: two folders can share one encoded name
    (`my-app`, `my/app`). None, or one holding a control character, a
    direction mark, embedding, override or isolate, or a line or paragraph
    separator, is no switch, said once;
  - a resume would not be refused: that folder is there, the playbook holds
    the transcript, and no other live process runs the session.
  Just before it ends anything, cpb checks again that it is the same
  session, still idle, in the same process (its start time), with the
  transcript unchanged, and that the process is the launch's own (claude,
  or the child of the launch's secret helper). A switch that does not
  happen leaves the next poll free to decide again.
- **Where to.** The first account of DEFAULTS' `failover_accounts`, in order,
  that:
  - is not the one the session runs on, and was not tried in this episode
    (each account at most once, so it never loops);
  - is not known to be at a limit (a live session cpb launched on it shows
    `at_limit`, or the latest figure of the allowance it draws on from this
    playbook is at 100% of a window that has not reset: a Claude login's
    figure is the login's, `machine` or `playbook:<name>`, as in *SHOW
    USAGE*). Otherwise a refused request costs nothing: the next
    poll sees the new limit and moves on;
  - is the same kind as the session's account (a Claude login or token
    sent to Anthropic, or the same provider at the same address: a gateway
    trusted with a Claude login is its own kind), unless listed as
    `'<account> (any provider)'`;
  - has the session's model in its list (*The model* below);
  - the playbook may run on, with every refusal a launch on it would give
    checked first, before anything changes (the account, the login guards,
    the secret helper of its references, its headers).
  At most 3 switches per session in 5 hours. When no account is left, cpb
  says so once, in one line with the session's model and, for each listed
  account, why not, and leaves the session as it is.
- **The model.** A session is never moved to an account where its model is not
  usable, and never goes on with another model than its own, whatever the
  kind of account.
  - Which models an account has is its `models` list; for `machine`, the
    machine's own login, which has no account to keep one, DEFAULTS'
    `machine_models`, in the same form. An account whose list does not hold the
    model is passed over. So is one with no list: its models are not known, and
    the line names the statement that sets them (`ALTER ACCOUNT <account> SET
    models = [...]`, `ALTER DEFAULTS SET machine_models = [...]`). An empty
    list, `[]`, says that nothing is usable there. The lists are read when the
    move is due.
  - The session's model is that of its last answer. The lines Claude Code
    writes as answers itself (model `<synthetic>`, or an API error, as a
    stopped session ends in) and a subagent's are none. When nothing has
    answered since this launch, it is the model the launch named (`--model`),
    else that of the last answer before it; when there is none of these it is
    not known, and the session stays.
  - A `/model` with no answer after it is not seen: the transcript records it by
    a display name only, so the rule reads the last answer's model.
  - A `[1m]` at the end of a model is left out before it is matched:
    `claude-opus-*` holds `claude-opus-5-5[1m]` too, and a pattern is written
    without it. Otherwise a pattern matches the whole id, as written: an alias
    the launch named (`--model opus`) matches only a pattern that holds
    `opus`.
  - On an account of another kind the list holds the ids that work there, and
    the resume names the session's id unchanged. A gateway that knows the model
    by another id does not have it.
- **What moves.** cpb ends claude with SIGTERM (Claude Code removes its
  session file, the transcript stays, a playbook's SessionEnd hook runs; one
  that has not ended 10 seconds later is killed) and runs the same launch
  again, from the folder above, with `--account <next>` and `--resume <id>`,
  keeping `--failover` and `--no-sandbox` when the launch had them, and the
  launch's `--env-file` paths and playbooks root made absolute against the
  folder it ran in. A Ctrl-C (to cpb, with the terminal in its ordinary
  mode) is caught, not passed on, from just before cpb ends the old claude
  until the watcher next sees the new claude's session file, confirmed by
  its start time (at its check interval, so a secret helper that runs
  first is covered); a file never confirmed keeps it caught until the
  launch returns. Inside claude it is claude's:
  - the session's model (`--model`, above); and only claude's flags a resume
    can carry safely (`--permission-mode`, `--effort`, `--fallback-model`,
    `--agent`, `--append-system-prompt`, `--system-prompt`, `--settings`
    (a file's path made absolute, and checked from the launch's folder
    before the switch; `~/…` as it is),
    `--dangerously-skip-permissions`, `--allow-dangerously-skip-permissions`,
    `--verbose`, `--strict-mcp-config`); never the first prompt, nor a flag
    that takes a list;
  - as its prompt, Claude Code's own continue text, after a first line that
    says what moved: `[cpb: this session moved from account <a> (weekly
    limit, resets <time>) to <b>; its context, about <n> tokens, is read
    again on <b> with no cache.]`. The prompt the limit refused is in the
    transcript, so the model answers it.
  - Text typed in the input box and not sent is lost.
  - A launch on the new account that ends with an error before the session
    ran (the transcript is as it was: refused, or its secret helper failing
    before claude runs) resumes the session on the account it came from,
    with no prompt, and says it did not move; that switch's `outcome` is
    `'failed'`. When that fails too, cpb says nothing runs the session and
    prints the command that resumes it by hand, quoted for any POSIX
    shell, with the playbooks root when one was given. A value it does not
    show becomes a placeholder after its flag's name: an `--env` value, an
    inline `--settings` JSON, and a value holding a control character
    (other than a newline or a tab), a direction mark, embedding, override
    or isolate (U+061C, U+200E, U+200F, U+202A-U+202E, U+2066-U+2069) or a line or
    paragraph separator. Such a line starts with `# ` and stays one line
    (a value holding a newline is then not shown either), so pasted as it
    is it runs nothing, and cpb says to replace each placeholder and remove
    the `#` first. A way back whose claude ran and then
    ended with an error is reported as any launch: the session stayed on
    the old account. A launch on the new account that wrote to the
    transcript and then failed ran the session: that is a move, and its
    error is the launch's.
  - A session that cannot answer on the new account did not move: nothing
    has answered it since the switch, and the transcript ends at Claude
    Code's error for a model that account does not have (`model_not_found`)
    or for its credential refused (`authentication_failed`). Once the
    session has been idle and the transcript unchanged for 2 minutes, with
    the same checks as for a move, cpb ends that claude and resumes the
    session on the account it came from, with no prompt and the session's
    own model. It says which account could not answer, why (naming the
    model), and how to go on there; that switch's `outcome` is `'failed'`.
    cpb never picks another model. Both accounts count as tried: when the
    session meets the limit again, it moves on to the next listed one. A
    message or a local command (`/model`) after the error clears it until the
    next one: with nothing after it the session stays, a message that is
    refused too brings it back after the same 2 minutes, and an answer
    settles the move, which cpb then never looks at again. Any other error
    may pass, and is left alone. When the way back cannot
    be made (failover is off by then, say), the session stays, and cpb says
    so once.
- **Cost.** The new account reads the whole context again with no cache.
  `failover_max_context` (tokens) is an optional cap above which cpb does
  not switch and says why; there is none by default. Under a cap, a context
  whose size the transcript's last 256 KiB does not show is not switched
  either.
- **What it says.** A line on stderr at each switch, the switches and any
  "did not switch" reason at the end, the first line of the continue
  prompt in the session itself, and `switches` in the launch record (*SHOW
  SESSIONS*), each with its `outcome`, `'moved'` or `'failed'`. It never
  acts on a session it did not launch, and touches no credential beyond
  what `--account` does. Folders it names are quoted.
- **Without a restart.** An account whose credential is a `helper` gets its
  key from the helper again while the session runs (Claude Code re-runs an
  `apiKeyHelper` after `CLAUDE_CODE_API_KEY_HELPER_TTL_MS`), so a helper
  that picks the key can rotate keys of one provider address on its own.
  cpb does not do that; a Claude login or token needs the restart above.
- `EXPLAIN PLAYBOOK` says what a launch would do (`Failover: on (DEFAULTS);
  at a usage limit, the session moves to claude-work, claude-home`), and its
  `--json` has `failover` (`on`, `from`, `accounts`, `max_context`,
  `no_sandbox`, and `models_not_known`: the listed accounts with no models
  list). The line names those accounts and the statements that set their lists,
  and so does a launch with failover on, once, on stderr. An always-sandboxed playbook is off as launched (`from`
  `'sandbox'`); `no_sandbox` (`on`, `from`, else null) and the line's
  "with --no-sandbox" part say what a `--no-sandbox` launch of it does.
  DEFAULTS' settings are stored in `<playbooks root>/.env-sets/.failover`
  (mode `0600`).

## ALTER PLAYBOOK

### Environment overrides (`[env]`)

A playbook's **environment overrides** are the `[env]` block of its `.playbook` manifest, applied to the child `claude` process by `run`, `start`, and launcher dispatch. Statements write them (`ALTER PLAYBOOK <name> SET VAR`, `BLOCK VAR`, `UNSET VAR`, `USE ENV`, `ADD ENV`, `DROP ENV`; see *Statement grammar*) and read them (`SHOW PLAYBOOK`, `EXPLAIN PLAYBOOK`, which shows the result at launch).

**Writes** parse and validate the whole statement before taking the registry lock and rewriting the manifest (bootstrapping one for a flat playbook). A key lives in exactly one of `set`, `refs` and `block`, so writing it into one removes it from the others (see *Where each clause writes*); `UNSET VAR` forgets it from whichever holds it. `ADD ENV` places a set after checking it exists (`LAST` by default, or `FIRST`, `BEFORE <env>`, `AFTER <env>`, moving an attached one), `USE ENV` replaces the list, and `DROP ENV` detaches. An emptied block is dropped from the file. A launch refuses a config directory whose manifest, or one on the way up, cannot be read: it may ask for an isolated login or a sandbox (`<error>. cpb does not launch over a manifest it cannot read: it may ask for an isolated login or a sandbox`). A playbook whose own manifest cannot be read is refused by name already (*Unreadable manifests*).

**Install-local.** `update` carries the live block forward and ignores the source's, assembling the final manifest in the staged tree *before* the overlay so a source-shipped block is never live, even transiently; `CREATE PLAYBOOK … FROM` drops a source-shipped block with a note, assembling the install in a dot-prefixed staging directory (invisible to discovery) and renaming it into the registry only once its manifest is sanitized. A local source directory is always staged into a private copy first (in the system temp dir, or the user cache dir when that lies inside the source), so neither command ever writes into the pilot's source. A published manifest must not be able to redirect an install's API endpoint or strip its authentication.

Linked playbooks: the manifest is the LINK TARGET's shared state, so mutations are refused — edit the target's manifest directly if you really mean it.

### Playbook properties

A property is a value the playbook keeps that can change after it is
created. Properties are `key = 'value'` pairs: `CREATE PLAYBOOK … SET` gives
the starting values, `ALTER PLAYBOOK … SET` changes them, and `RESET`
puts a key back to its default. What is fixed at creation (`FROM`,
`BRANCH`, `SUBDIR`, `LINK`) stays a keyword clause of `CREATE`.

```
CREATE PLAYBOOK <name> … SET launcher = 'w', login = 'isolated', global_instructions = 'inherited'
ALTER PLAYBOOK <name> SET global_instructions = 'excluded', model = 'opus'
ALTER PLAYBOOK <name> RESET login, global_instructions       -- back to the defaults
```

| Key | Values | Default (`RESET` restores) | What it is |
|---|---|---|---|
| `launcher` | a launcher name, or `''` for none | the playbook's name | The command that runs the playbook (see *Launchers*). It is recorded in the manifest's `launcher` only when it differs from the name |
| `login` | `'shared'`, `'isolated'` | `'shared'` | Whether the playbook shares the machine's login (the manifest's `isolated_login`) |
| `global_instructions` | `'excluded'`, `'inherited'` | `'excluded'` | Whether `~/.claude`'s `CLAUDE.md` and `rules/` load into it (one `claudeMdExcludes` entry in its `settings.json`) |
| `model` | a model id | none | The playbook's default model, `settings.json` `model` (see *Status line and model*) |
| `agent` | `<name>` or `<plugin>:<name>` | none | The agent the main session runs as, `settings.json` `agent` (see *Plugins and the agent*) |
| `sandbox.<key>` | per key (see *Sandbox*) | per key | The `[sandbox]` table, key for key; `RESET sandbox` resets it |
| `statusline.command` | a command | none | The status line, `settings.json` `statusLine.command` (see *Status line and model*); `RESET statusline` (or `statusline.command`) removes it, its refresh with it |
| `statusline.refresh` | whole seconds, at least 1 | none | `statusLine.refreshInterval` |
| `model_picker.mode` | `'append'`, `'only'` | none (Claude Code appends) | `modelPicker.replaceBuiltInOptions` (see *Model picker*); `RESET model_picker` is the mode too: the rows are a collection, which `DROP MODEL` empties |
| `failover` | `'inherited'`, `'on'`, `'off'` | `'inherited'` | Whether a launch moves its session to another account at a usage limit (see *Account failover*); `'inherited'` follows DEFAULTS' `failover`. The manifest's `failover`, written only when `'on'` or `'off'`. `CREATE … FROM` ignores a source manifest's, as it ignores `[env]`; `cpb update` keeps the installed one. A plain directory refuses it |
| `label_vars` | a list of environment variable names, `['TERM_PROGRAM', 'HC_TERMINAL_ID']` | none | The variables whose values a launch copies into launch labels, after DEFAULTS' (see *Session labels*). The manifest's `label_vars`. Install-local, as `failover` is: `CREATE … FROM` ignores a source manifest's, `cpb update` keeps the installed one, a played recipe may not set it. A plain directory refuses it |
| `model_picker_defaults` | `'inherited'`, `'excluded'` | `'inherited'` | Whether the playbook's launches offer the DEFAULTS model rows (see *Model picker*); the manifest's `model_picker_defaults`, written only when `'excluded'`. A key of its own: `RESET model_picker` stays the mode. A plain directory has no manifest and refuses it, as it refuses `login` |

`DEFAULTS` has the property `secret_helper` (`ALTER DEFAULTS SET
secret_helper = '<command>'`, `RESET secret_helper`; see *Secrets*), and
`failover` (`'off'` or `'on'`), `failover_accounts` (a list, `['a', 'b
(any provider)']`), `failover_max_context` (a whole number of tokens) and
`machine_models` (a list of model id patterns, the models of the machine's own
login), each removed by `RESET` (see *Account failover*), and `label_vars` (a list
of environment variable names; see *Session labels*).

- **The form.** A pair is one word (`global_instructions='inherited'`) or three
  (`global_instructions = 'inherited'`); pairs are separated by commas, which may be left
  out. A one-word value reads the same quoted or bare, in a playbook file,
  in a statement given as one quoted argument, and on the command line
  (`login = isolated`, `statusline.refresh = '10'`, `sandbox.always =
  'true'`); a value with a space or a comma is quoted, and `SHOW CREATE`
  writes every string quoted. A comma inside the quotes is the value's own
  (`'cmd a,b,'`); one after them separates the next pair.
- **Keys are lowercase**, and match exactly: a key in capitals is a
  variable's name, so `SET MODEL=glm-5.3` (a variable that lost its `VAR`)
  is refused with `a variable is SET VAR MODEL=<value>`, never read as the
  model. A `CREATE` has no `SET VAR`, so there a key in capitals is told
  its lowercase spelling when it is a property (`SET LOGIN = …`: `property
  keys are lowercase: login`), and otherwise that a variable is set by an
  `ALTER PLAYBOOK` after the `CREATE`. Under `ALTER DEFAULTS` no hint names
  a playbook form. A hint never names a form the statement at hand refuses; `Global_Instructions` is told `property keys are lowercase: global_instructions`. A key or
  value outside the table is refused with the allowed ones.
- **Lists** (`sandbox.mounts`, `sandbox.allow_net`) are written `['a', 'b']`,
  which may run over several words, or comma-joined in one word, `'a,b'`
  (on the command line too: `sandbox.mounts = ~/libs:ro,~/data` needs no
  `[ ]`, which zsh reads as a pattern). An item never holds a comma. A list
  is set whole; `SHOW CREATE` writes the `[ ]` form.
- **One statement names a key once.** `SET` and `RESET` may appear
  together and more than once (`SET login = 'isolated' RESET global_instructions`), each
  key in one of them.
- **Defaults.** `RESET` restores the default, in `ALTER` and in `CREATE OR
  ALTER` (`CREATE PLAYBOOK` and `IF NOT EXISTS` refuse it: a new playbook
  starts at the defaults). On a new playbook it is a no-op, except after
  `FROM`: an install brings the source's `settings.json`, so the `RESET`
  applies to the installed copy, and `SHOW CREATE`'s `… FROM … RESET model`
  re-applies to no model, then to `0 changed`. A
  new playbook gets every default its `SET` does not name, so a new
  playbook's global instructions are excluded. An existing playbook keeps what it has:
  nothing is migrated. `CREATE OR ALTER PLAYBOOK` on a playbook that exists
  applies its `SET` and `RESET` lists, each key only where it differs, and
  leaves every key they do not name as it is; `CREATE PLAYBOOK IF NOT EXISTS`
  changes nothing.
- **`SET IF UNSET`** takes the keys whose default is no value: `model`,
  `agent`, `statusline.command`, `statusline.refresh`, `model_picker.mode`,
  and the `sandbox.<key>`s without a default (`backend`, `host`, `workdir`,
  `mounts`, `allow_net`, `claude_version`). A key whose default is a value
  (`launcher`, `login`, `global_instructions`, `sandbox.always`,
  `sandbox.share_skills`, `sandbox.secrets`) is refused: it is never unset,
  so an explicit choice of the default would read as unset (`SET IF UNSET
  takes only keys whose default is no value …: login defaults to 'shared',
  so it is never unset; use SET`). It is accepted in `ALTER PLAYBOOK` and in
  `CREATE OR ALTER PLAYBOOK` (judged on the playbook as it is: on a new
  one, after the creation, so a key a `FROM` source's `settings.json` sets
  is set), not in `CREATE PLAYBOOK`, and not in `ALTER DEFAULTS`: a recipe,
  which is what offers values, may not change DEFAULTS at all, and what
  you set there yourself you set with `SET` (`SET IF UNSET is for playbook
  properties, not DEFAULTS: ALTER DEFAULTS SET <key> = '<value>'
  (secret_helper, failover, …)`, naming every key DEFAULTS takes). It
  applies whole or not at all: only when none of the keys it names is set.
  Otherwise it changes nothing and prints which key was set. A recipe uses it to offer values without
  replacing the ones a playbook has:

  ```
  ALTER PLAYBOOK reviewer SET IF UNSET model = 'opus', agent = 'reviewer'
  -- on a playbook with a model of its own:
  --   PLAYBOOK reviewer: model is set; SET IF UNSET changed nothing
  -- agent stays unset too: the list is one
  ```

  The condition goes right after `SET`, and each `SET IF UNSET` in a
  statement is judged on its own. `SHOW CREATE` writes the values a
  playbook has, never the condition.
- **Reads.** `SHOW PLAYBOOK` prints `Login` and `Global instructions` rows,
  the default marked `(default)`, and `EXPLAIN` a `Global instructions:`
  line (and a `Login:` line when it is isolated). Each key is its
  field: `SHOW PLAYBOOK --json` and `EXPLAIN --json` have `"login"` and
  `"global_instructions"`, and `SELECT`'s `PLAYBOOKS` has `login` and `global_instructions` columns.
  `SHOW PLAYBOOK --json` and `SELECT` have `model_picker_defaults` too, and
  the human `SHOW PLAYBOOK` prints a `Model picker defaults` row when it is
  `'excluded'`.
  `SHOW CREATE` writes the playbook's `CREATE` so that it converges
  exactly: the launcher (`SET launcher = '<alias>'`, `SET launcher = ''`
  for none, or `RESET launcher` for the default: a playbook's name may be a
  keyword, which is no launcher value), then a `SET` list with `login` and
  `global_instructions`, always, `model_picker_defaults = 'excluded'` when
  it is, and
  `sandbox.always` with the sandbox keys that are set; then a `RESET` list
  with every property that is not set (`RESET sandbox` when nothing in the
  table is, the model, the agent, the status line or only its refresh, the
  picker mode, and `model_picker_defaults` when it is `'inherited'`); then the whole env list, `USE ENV ''` for none. `model`,
  `agent`, the status line and the picker mode that are set follow in the
  `ALTER` that adds the plugins (an agent may be a plugin's). Applied to the
  playbook it describes, it changes nothing; applied after a key was set or
  an env set attached elsewhere, it puts the playbook back. Collections
  (plugins, MCP servers, tool rules, picker rows, skills) are additive: a
  member added elsewhere stays.
- **Refusals.** Of the properties, `LINK` takes only `launcher`, and only the
  target manifest's: the manifest and `settings.json` are the target's.
  `sandbox.always = true` does not combine with `login = 'shared'` (nor
  with `RESET login`), and needs `login = 'isolated'`, already or in the
  same statement. A launcher name is never a keyword. `RENAME TO` is not
  combined with other clauses, except the launcher; the launcher combines
  with any other key, and the statement stays whole or nothing: every check
  that can refuse the launcher (another playbook answers to the name, a
  file cpb did not write sits on it, a linked target's shared manifest)
  runs before any key is written, in `ALTER` and in `CREATE OR ALTER`. A
  `CREATE`'s `SET` list is checked whole before the directory exists (a
  value the follow-on step would refuse, such as `sandbox.backend =
  'bogus'`, refuses the `CREATE`), and should a later step still fail, the
  playbook the statement created is removed again. Under a
  `--playbooks-dir` root, where cpb manages no launchers (*Launchers*), a
  launcher change is recorded as the manifest's alias with a note, the same
  whether it stands alone or beside other keys, and `CREATE OR ALTER`
  converges that alias.
- **Words.** `RESET` is a reserved word. The keys and the values are read
  only after `SET` and `RESET` and are not reserved, though `model` is also
  spelled as a keyword elsewhere (`ADD MODEL`): a key followed by `=` is a
  property. The words of the removed clauses below (`LAUNCHER`, `NO`,
  `SANDBOX`, `AGENT`, `SECRET`, `HELPER`, `PICKER`, `ONLY`, `APPEND`,
  `REFRESH`) are not reserved either: where a clause starts they still give
  the hint, and anywhere else a name, a launcher or a value may be one.
- **Removed.** These v4.0.0-rc1 and rc2 forms are gone, each refused with a
  hint to the property: `ISOLATED LOGIN` and `SET ISOLATED LOGIN` (`SET
  login = 'isolated'`), `UNSET ISOLATED LOGIN` (`SET login = 'shared'`),
  `LAUNCHER <name>` (`SET launcher = '<name>'`), `NO LAUNCHER` (`SET
  launcher = ''`), `SET MODEL '<model>'` and `UNSET MODEL` (`SET model =
  '<model>'`, `RESET model`), `SET AGENT '<agent>'` and `UNSET AGENT`
  (`SET agent = '<agent>'`, `RESET agent`), the `SANDBOX` forms
  (`sandbox.<key>`), `SET STATUSLINE '<command>' [REFRESH <n>] [IF UNSET]`
  (`SET [IF UNSET] statusline.command = '<command>', statusline.refresh = <n>`),
  `SET STATUSLINE PREVIOUS` (gone with the status line history: set the
  command again), `UNSET STATUSLINE
  [REFRESH]` (`RESET statusline`, `RESET statusline.refresh`), `SET MODEL
  PICKER ONLY | APPEND` and `UNSET MODEL PICKER` (`SET model_picker.mode =
  …`, `RESET model_picker.mode` and `DROP MODEL`), and `SET` / `UNSET
  SECRET HELPER` (`SET secret_helper = …`, `RESET secret_helper`).

#### login

A playbook normally shares the machine's login: its `.credentials.json` is a
link to `~/.claude/.credentials.json`, and `/login` in any playbook logs in
all of them. An **isolated login** shares nothing. There is no link, no
machine-wide token, and no account record carried over from a shared past,
so the playbook is logged in only if it runs `/login` itself. It is the
manifest's `isolated_login = true` (see the authentication guide).

- **Use it** for a second Claude login, or for a throwaway or a third-party route
  where a `/login` must not land in the machine's shared store. In a shared
  playbook, `/login` writes through the link.
- **`login = 'isolated'`** records `isolated_login = true` and removes the
  link to the shared store at once, so `cpb auth status` reports
  `isolated-login` straight away. A `.credentials.json` that is a file, the
  playbook's own login, is kept.
- **`login = 'shared'`** removes it. The next launch links the shared store
  again. It is refused in two cases, each with its reason:
  - The playbook always runs in a sandbox (`sandbox.always = true`), which
    needs an isolated login.
  - The playbook holds a login of its own: a `.credentials.json` file
    carrying an account grant. A shared launch would take it out of use.
    A shared launch sets another account's login aside. The same account's
    login is copied over the machine's when it is newer. Run `/logout` in
    it first.
- **Not "own login".** A playbook that blocks the machine's token and uses
  the shared stored login is `shared-login` with `token_blocked: true` in
  `cpb auth status --json` (`shared-login (token blocked)` in the table). An
  isolated playbook is `isolated-login`.
- **Refusals.** It does not apply to a plain config directory, which has no
  manifest.
- **Reads.** `SHOW PLAYBOOK --json` has `"login": "isolated"` for a
  sandboxed playbook too, and so does `SELECT`'s `login` column.

#### global_instructions

Claude Code loads CLAUDE.md files from every ancestor of the working
directory, and `$HOME/.claude` is one, so `~/.claude/CLAUDE.md` and
`~/.claude/rules/*.md` (the machine's own configuration) load into a
playbook run anywhere under `$HOME`. `global_instructions = 'excluded'`
keeps them out. ("Global" means the machine-wide instructions in
`~/.claude`; the project's own `CLAUDE.md` loads either way.)

- **How.** One entry in the playbook's `settings.json`: `claudeMdExcludes`
  gains `<HOME>/.claude/**`, written with this machine's home as an absolute
  path (Claude Code does not expand a `~` there). Every launch path reads
  it: the launcher, `cpb run`, and a plain `CLAUDE_CONFIG_DIR=<dir> claude`.
  `'inherited'` removes that entry. Every other entry stays, and a list left
  empty is removed.
- **Read back, not recorded twice.** A playbook's are excluded exactly when its
  `claudeMdExcludes` holds this machine's entry. An entry for another
  home's `~/.claude` (a copy from another machine) excludes nothing here;
  `SHOW PLAYBOOK` says so, and `SET global_instructions = 'excluded'` writes
  this machine's.
- **Refusals.** Never on `~/.claude` itself or a directory inside it, where
  the exclude would hide that install's own instructions. `LINK`: the
  `settings.json` is the target's.
- **What it does not do.** It stops the automatic loading only: an agent can
  still read those files with its Read tool. Where that matters, add
  `DENY TOOL 'Read(<HOME>/.claude/**)'`; a sandbox is the real boundary.
  `$HOME/CLAUDE.md` is a home-level project CLAUDE.md and loads in every session,
  the bare install's too; a playbook that should not see it adds its own
  `claudeMdExcludes` entry.
- **A plain directory** (`APPLY … TO '<dir>'`) takes `global_instructions` too, since it
  is a key of its `settings.json`, except the machine's own `~/.claude`
  (decided by filesystem identity, so a symlink to it is it too): there the
  exclude would hide bare claude's own `CLAUDE.md` and rules. `SET` and
  `RESET global_instructions` are refused for it while `APPLY` validates the
  files, before anything is written.
- **Versions.** Measured on Claude Code 2.1.234 and 2.1.296: both honour the
  entry. An older Claude Code that does not know `claudeMdExcludes` ignores
  it.

### Sandbox (experimental)

Experimental: the sandbox works and is supported in v4, but its flags and `sandbox.*` keys may change or move to a separate runner without the usual notice.

A playbook's `[sandbox]` table says how its launches are sandboxed. Its keys
are the `sandbox.<key>` properties:

```
ALTER PLAYBOOK sre SET sandbox.always = true, login = 'isolated'   -- every launch sandboxed
ALTER PLAYBOOK sre SET sandbox.always = false                        -- not; the login stays isolated
ALTER PLAYBOOK sre SET sandbox.backend = 'sbx', sandbox.host = 'me@buildbox', sandbox.mounts = ['~/libs:ro', '~/data']
ALTER PLAYBOOK sre RESET sandbox.host, sandbox.mounts
ALTER PLAYBOOK sre RESET sandbox                                    -- the whole table
```

- **One key, one meaning.** Each `sandbox.<key>` sets only its key, and
  `always` is one key like the others: it changes nothing else. A sandbox
  shares nothing with `~/.claude`, so `sandbox.always = true` needs the login
  isolated, already or by `login = 'isolated'` in the same statement; it is
  refused otherwise ("a sandboxed playbook's login is isolated: SET
  sandbox.always = true, login = 'isolated'"). `sandbox.always = false`
  leaves the login isolated (`SET login = 'shared'` shares it again).
  `RESET sandbox.<key>` forgets a setting, and `RESET sandbox` every one.
- **The keys** are the table's own, each with its type:
  `sandbox.always` and `sandbox.share_skills` (`true` or `false`, bare);
  `sandbox.backend` (`'sbx'`); `sandbox.host` (`'user@host'`: the launch runs
  there, over ssh); `sandbox.workdir`; `sandbox.mounts` (a list, `:ro` for
  read-only); `sandbox.allow_net` (a list of hosts); `sandbox.secrets`
  (`'proxy'` or `'env'`); `sandbox.claude_version`. A list is `['a', 'b']`; on
  the command line, quote a statement that holds one, since zsh reads `[ ]`
  as a pattern. A value the table refuses is refused before anything is
  written.
- **Refusals.** A statement names a key once. A linked playbook's table is
  the target's, and a plain config directory has no manifest.
- **Reads.** `SHOW PLAYBOOK` prints `Sandbox: yes` or `no`, then the set keys
  in parentheses. `--json` has `"sandbox"`, the table key for key (`always`,
  then each setting, null or empty when unset), and `SELECT`'s `PLAYBOOKS`
  has it as a JSON column. `EXPLAIN` says when every launch is sandboxed.
  `SHOW CREATE` writes `SET sandbox.always = …` (always) with the table's
  other set keys, and applying it again changes nothing.
- A source's `[sandbox]` block is never adopted (`CREATE PLAYBOOK … FROM`
  drops it with a note). A launch's own flags (`--sandbox[=BACKEND]`,
  `--sandbox-host`, `--mount`, `--workdir`) apply on top, for that launch.

### Plugins and the agent

The goal they serve: a playbook built by stacking playbook files,
for example a reviewer agent from a plugin, on a bare playbook:

```
-- base.cpb
CREATE PLAYBOOK IF NOT EXISTS reviewer SET launcher = '';
ALTER PLAYBOOK reviewer USE ENV tracing;

-- agent.cpb
INCLUDE 'base.cpb';
ALTER PLAYBOOK reviewer
  ADD MARKETPLACE team FROM 'github:example/team-plugins'
  ADD PLUGIN reviewer@team
  SET agent = 'reviewer';

-- team.cpb
INCLUDE 'agent.cpb';
ALTER PLAYBOOK reviewer
  ADD MARKETPLACE team-rules FROM 'github:example/team-rules'
  ADD PLUGIN team@team-rules;
```

**How the clauses act: through Claude Code's own CLI.** A playbook is a Claude Code config directory, so with
`CLAUDE_CONFIG_DIR` set to it, Claude Code's *user* scope is that playbook.
The marketplace and plugin clauses run `claude plugin …` there, with
`--scope user`: the format of `settings.json` and of the plugin cache stays
Claude Code's to own, and cpb writes neither. The `agent` property has no
command in that CLI, so it is the one key cpb writes itself.

| Clause | What runs |
|---|---|
| `ADD MARKETPLACE m FROM '<source>'` | `claude plugin marketplace add <source> --scope user` |
| `DROP MARKETPLACE m` | `claude plugin marketplace remove m --scope user` |
| `ADD PLUGIN p@m` | `claude plugin install p@m --scope user --json` (also re-enables a disabled one) |
| `DROP PLUGIN p@m` | `claude plugin uninstall p@m --scope user --keep-data --json` |
| `SET agent = '<agent>'` | `settings.json`: `agent = "<agent>"`, as typed; the main session runs as that agent |
| `RESET agent` | `settings.json`: removes `agent` |

Every command runs with `CLAUDE_CONFIG_DIR` set to the playbook, from a
neutral working directory (so no project's settings join in), and never on
a terminal, so Claude Code never prompts.

**Sources**, as `marketplace add` takes them:

| `FROM` | passed as | recorded by Claude Code as |
|---|---|---|
| `'github:<owner>/<repo>'` | `<owner>/<repo>` | `{"source": "github", "repo": "<owner>/<repo>"}` |
| `'github:<owner>/<repo>#<ref>'` or `@<ref>`, a branch or tag | `<owner>/<repo>#<ref>` | `{"source": "github", "repo": "<owner>/<repo>", "ref": "<ref>"}`: repo and ref apart |
| `'https://…'`, `'git@…'` (a git URL) | the URL | `{"source": "git", "url": "…"}` |
| a git URL with `#<ref>` (`'https://…/repo.git#v1.2.0'`) | the URL with its ref | `{"source": "git", "url": "…", "ref": "<ref>"}`: url and ref apart |
| `'/abs/path'` or `'~/path'`, a local directory | the absolute path (`~/` expanded) | `{"source": "directory", "path": "/abs/path"}` |
| `'./path'` or `'../path'`, in a playbook file only | resolved against the file's directory | as above, absolute |

A directory source is the marketplace root, the directory that holds
`.claude-plugin/marketplace.json`. In a playbook file, a path starting with
`./` or `../` resolves against the directory of that file, exactly as
`INCLUDE` does, so a layer can ship its plugin beside
it; on the command line, and in a file read from a pipe, it is refused. Any
other relative path is refused, and so is a URL carrying credentials. This is how a plugin is used from a local checkout
before it is published. `--sparse` is not supported. A git URL's
`#<ref>` is compared as Claude Code records it, url and ref apart:
applying the same `url#ref` again changes nothing, another ref or none is
another source, and `SHOW CREATE` writes it back as `url#ref`. A `github:` source's ref works the same way: `#` and `@` spell one source,
`SHOW CREATE` writes it back with `#`, and writes a `github:<owner>/<repo>` without a ref back as it is. **A commit cannot be pinned:** Claude Code clones a
marketplace by branch or tag only, so a `github:` ref of 7 to 40 hex
characters is refused ("Claude Code clones marketplaces by branch or tag; a
commit cannot be pinned"), rather than written and broken at session start.
Tag the commit instead. A git URL's `#<ref>` that looks like a commit is accepted and warned about
(`marketplace_ref_not_cloneable`): "Claude Code clones marketplaces by branch
or tag; this ref looks like a commit and will not clone: use a tag at that
commit". The warning names the marketplace and the ref, never the URL.
A marketplace name follows the env-set name rule; a plugin id is
`<plugin>@<marketplace>`.

**A marketplace's name is its source's.** `marketplace add` takes no name:
the source's `marketplace.json` declares it. The statement names one anyway,
so a playbook file reads the same as the state it makes, and cpb checks that
they agree: before anything runs for a directory source (it reads the file),
after the command for a git or GitHub one. A source that declares another
name is removed again, and the statement fails naming both.

**Claude Code 2.1.268 or newer** runs the plugin clauses: they use
`claude plugin install --json` and `uninstall --json`, which Claude Code added in 2.1.268. A
statement whose plan installs or uninstalls a plugin reads `claude
--version` first and, on an older claude, is refused in one line before
any command that changes anything runs (the state reads, `plugin list
--json` and `marketplace list --json`, come first; they are older than
2.1.268): `the plugin clauses need Claude Code 2.1.268 or newer (they
run claude plugin install --json); this claude is 2.1.245: update Claude
Code`. A dry run says the same. A version that cannot be read is let
through, and the command then reports what is wrong.

**State first, so repeats run nothing.** Before a statement runs anything,
cpb reads the playbook's state (`claude plugin marketplace list --json`,
`claude plugin list --json`) and plans the commands: a marketplace already
declared from the same source, a plugin already installed and enabled, runs
nothing, and a statement whose clauses all hold reports `unchanged`. A
marketplace declared under the same name from another source is refused:
`DROP MARKETPLACE` it first. `APPLY --dry-run` reads the state and reports
the commands it would run, and runs none.

**Rules**

- `ADD PLUGIN p@m` is refused unless `m` is declared in this playbook, by
  its state or by an earlier clause. There is no exception for a
  marketplace Claude Code knows by default: a plugin id
  always names its marketplace, so a playbook that uses the official one
  declares it
  (`ADD MARKETPLACE claude-plugins-official FROM 'github:anthropics/claude-plugins-official'`).
- `DROP MARKETPLACE m` is refused while installed plugins come from `m`; the
  error lists them. (`marketplace remove` would uninstall them silently.)
- `DROP PLUGIN` keeps the plugin's saved data (`--keep-data`): dropping
  detaches it, as `DROP ENV` detaches a set. Purging the data is not supported.
- **A marketplace-declared command is never accepted for you.** A
  plugin installed by running a command its marketplace declares (or whose
  archive is fetched through one) needs a confirmation. cpb never passes `-y`
  or `--accept-command`: the statement fails, shows the command and its
  `sha256`, and gives the line you run by hand after reviewing it
  (`CLAUDE_CONFIG_DIR=<playbook> claude plugin install p@m --accept-command <sha256>`).
  It is a supply-chain guard.
- **Network.** `ADD MARKETPLACE` from git or GitHub, and `ADD PLUGIN`, fetch
  from the network; so does an `APPLY` of a file that holds them. A
  directory source is read in place.
- A linked playbook's `settings.json` belongs to the target, so these
  clauses are refused on it, as the environment clauses are.
- A statement's commands run in the order its clauses are written, after its
  manifest write and before its agent write. The first failure stops the
  statement and names the commands that already ran; there is no rollback.
  Every clause is safe to repeat, so running the statement (or the file)
  again finishes it, as with `APPLY`.
- `claude` must be on `PATH` for these clauses; the reads (`SHOW`,
  `EXPLAIN`, `SHOW CREATE`) do not run it.
- Plugin entries set to `false` (a plugin disabled by hand) are shown, not
  changed: the grammar adds and drops, it does not disable. `SHOW CREATE`
  does not reproduce such an entry: it writes a comment line
  (`-- PLUGIN p@m is false in settings.json; not written`).
- A playbook file never runs a shell command: there is no `RUN` statement,
  and none is planned. It would end dry runs,
  validation before writing, `SHOW CREATE` and every safety rule above.

**The agent.** A plugin can
name an agent in its own `settings.json`, and two plugins that both do are
resolved by load order, the last one winning. The `agent` of the user
scope overrides every plugin, and a playbook's `settings.json` *is* its user
scope, so `SET agent` is the deterministic pin. It accepts an agent's bare
name (`reviewer`) or its namespaced id (`reviewer:reviewer`); both
resolve, and cpb stores what was typed. A layer above does not need `SET
agent`: its plugin's SessionStart context stacks on top of the agent's.
The agent's prompt replaces Claude Code's default system prompt; that is
the plugin's concern, not cpb's.

**Visible where state is visible.** `SHOW PLAYBOOK --json` has
`"marketplaces": [{"name", "source"}]`, `"plugins": [{"id", "enabled"}]` and
`"agent"` (null when unset); the human form has `Marketplaces:`, `Plugins:`
and `Agent:` lines when the playbook has any. These reads take the
playbook's `settings.json` as Claude Code wrote it and run nothing.
`EXPLAIN PLAYBOOK` names the enabled plugins a launch starts with and the
agent the playbook pins, `Agent: reviewer (playbook settings)`; with no pin
and plugins enabled, it says that a plugin may name one (cpb does not read
the plugins' own files). `SHOW CREATE` writes the clauses, so a
playbook's plugins and agent travel in its playbook file. The fields are in
`SHOW PLAYBOOK --json`, so the SQL recipe sees them.

**INCLUDE** is specified in its own section; with it, the stacked files above run with one `cpb APPLY team.cpb`.

These clauses exist on `ALTER PLAYBOOK` only; there is no `ALTER DEFAULTS` form.

### An agent's configuration

A playbook file describes a Claude Code
agent completely, from its route to its tools. Four clause groups, on `ALTER PLAYBOOK` only:

```
ALTER PLAYBOOK reviewer-agent
  ADD MCP SERVER sentry URL 'https://mcp.sentry.dev/mcp' HEADER 'Authorization' FROM 'keychain:sentry-auth'
  ADD MCP SERVER files COMMAND 'npx' ARGS '-y' '@modelcontextprotocol/server-filesystem' '/srv/data'
  ALLOW TOOL 'Bash(git diff *)'
  DENY TOOL 'Bash(rm -rf *)'
  SET statusline.command = '~/.claude-playbooks/reviewer-agent/bin/statusline.sh'
  SET model = 'opus'
  ADD SKILL release-notes FROM '~/src/skills/release-notes';
```

**One rule for all of them.** The grammar has named clauses and never raw
settings JSON. Where Claude Code has a CLI for a setting, cpb runs it with the
playbook as `CLAUDE_CONFIG_DIR` (its user scope), as the plugin clauses do;
where it has none, cpb writes that one key of the playbook's `settings.json`,
keeping every other key. A linked playbook's configuration belongs to its
target, so these clauses are refused on it. Like the plugin clauses, a clause
that already holds runs and writes nothing, and `APPLY --dry-run` reports what
would change and runs nothing.

### MCP servers

`ADD MCP SERVER <name>` declares one server, stdio (`COMMAND … [ARGS …]`) or
remote (`URL …`, HTTP unless `TRANSPORT SSE`), with its environment (`VAR`)
and, for a remote server, its request headers (`HEADER`). `DROP MCP SERVER
<name>` removes it.

- **Delegated.** cpb runs `claude mcp add-json <name> '<config>' --scope user`
  and `claude mcp remove <name> --scope user` (verified on Claude Code
  2.1.283). The JSON is built from the clauses; it is never part of the
  grammar. `add` refuses an existing name, so a server whose declaration
  changed is removed and added again. That replacement is not atomic: if the
  add fails after the remove, the old server is gone until the statement is
  run again, which finishes it; the error says so. It is the same ordered,
  stop-at-first-failure rule the plugin clauses follow.
- **State.** User-scope servers live under `mcpServers` in the playbook's
  `.claude.json`. cpb reads them from there to decide what already holds;
  `claude mcp list` is not used, because it connects to every server to
  check its health.
- **Secrets never enter Claude's config.** `VAR K FROM '<ref>'` and
  `HEADER '<name>' FROM '<ref>'` store the reference in the playbook's own
  layer (`[env.refs]`) under a derived variable and write only `${<variable>}`
  into the server's config. The variable is
  `CPB_MCP_<SERVER>_<E|H>_<KEY>_<h8>`: the server name and the key upper-cased
  with other characters as `_` (for reading), `E` for an env entry or `H` for
  a header, and `<h8>` the first 8 hex digits of the SHA-256 of the exact
  server name, kind and key (for uniqueness). An env entry and a header of the
  same name, or two names that normalize alike, never share a variable, and
  cpb records which variables each server derived, so dropping one server
  forgets exactly its own. At launch the
  secret helper resolves the variable into claude's environment, and Claude
  Code expands `${…}` in an MCP server's `env` and `headers` when it starts
  the server (verified for both, in user scope). The value is therefore in
  the session's environment, as every `SET … FROM` value is, and in no file.
  A header's reference resolves to the whole value: store
  `Bearer <token>`, not the bare token.
- **Credentials take a reference, always.** A `VAR` or a `HEADER` whose name
  looks like a credential's (the variable rule; for a header also
  `Authorization`, `Proxy-Authorization` and `Cookie`), or whose value has a
  known credential's shape ([Redaction](#redaction)), must use
  `FROM '<ref>'`. A header's value is one too when it is `Bearer ` or
  `Basic ` and 20 or more token characters, whatever they are; `Basic
  authentication is required` and `Bearer ${TOKEN}` are written as given.
  A literal is refused, and `AS
  PLAINTEXT` is not accepted on an MCP server, because the literal would be
  written into Claude's config. `COMMAND`, `ARGS` and `URL` are not judged
  this way (a `URL` with `user:password@` is refused): they are written and
  shown as given, so a credential does not belong there.
- `DROP MCP SERVER` also forgets the references it derived.
- **Visible.** `SHOW PLAYBOOK --json` has `"mcp_servers"`: name, transport,
  command and args or URL, and env and headers as variable objects (a
  reference shown as the reference, a credential-looking literal redacted).
  `SHOW CREATE` writes the clauses, turning a derived placeholder back into
  its `FROM '<ref>'`. `EXPLAIN PLAYBOOK` lists the servers and the derived
  variables the launch supplies.
- Not supported: OAuth (`--client-id`, `--client-secret`, `claude mcp
  login`: interactive, yours to run), WebSocket servers, and the
  `local` and `project` scopes.

### Tool permissions

`ALLOW TOOL '<rule>'` and `DENY TOOL '<rule>'` add rules to the playbook's
`settings.json` `permissions.allow` / `permissions.deny`; `UNSET TOOL
'<rule>'` removes a rule from either. A rule is Claude Code's own permission
syntax, stored as typed (`'Bash(git diff *)'`, `'Read(~/secrets/**)'`,
`'mcp__sentry'`). Adding a rule to one list removes it from the other, so a
rule is in at most one. Order and every rule cpb did not write are kept.
Claude Code has no CLI for permissions, so cpb writes the key.
`permissions.ask`, `defaultMode` and `additionalDirectories` have no clause.

`SHOW CREATE` writes every rule; `EXPLAIN PLAYBOOK` shows
`Tools: allow …; deny …`. An agent that runs a tool without asking needs
one, as example 08's `ALLOW TOOL 'Bash(git diff *)'`.

### Status line and model

The status line is a table of two properties, `statusline.command` and
`statusline.refresh`; `RESET statusline` resets it.

- `SET statusline.command = '<command>'` writes `statusLine = {"type": "command",
  "command": "<command>"}`, keeping any other field of an existing
  `statusLine` (such as `padding`); `RESET statusline` (or `RESET
  statusline.command`) removes it, its refresh with it. It always applies,
  whatever command the slot holds.
- **`SET IF UNSET`**: `SET IF UNSET statusline.command = '<command>'[,
  statusline.refresh = <n>]` applies only where neither is set yet, and
  otherwise changes nothing and says which key was set. A recipe that offers
  a status line uses it, so applying the recipe leaves a status line you
  chose in place. `SHOW CREATE` writes the status line as it is, never the
  condition ([example 17](examples/17-statusline-if-unset/)). `SET IF UNSET`
  takes every key whose default is no value (*Playbook properties*).
- **`statusline.refresh`** sets `statusLine.refreshInterval`, in whole
  seconds:
  - `SET statusline.command = '<command>', statusline.refresh = <n>` sets both the
    command and the interval; in one statement they are one `statusLine`.
  - `SET statusline.refresh = <n>` alone sets only the interval, and is
    refused when there is no command status line ("statusline.refresh needs
    a status line"), since an interval alone means nothing to Claude Code.
  - `RESET statusline.refresh` removes only the interval; `RESET
    statusline` still removes the whole status line.
  - `<n>` is a whole number, at least 1, with no unit (`10`, not `10s`);
    `SHOW CREATE` writes it bare.
  - **`SET statusline.command = '<command>'` without `statusline.refresh` keeps an
    existing `refreshInterval`**, as it keeps `padding`. `SHOW CREATE` writes
    it back as `SET statusline.command = '<command>', statusline.refresh = <n>`, so it
    round-trips.
  - Why it matters: without `refreshInterval`, Claude Code (verified on
    2.1.283) does not re-render the status line while a session is idle.
    Anything that rides on renders stops, a heartbeat for example.
  - `SHOW PLAYBOOK --json` has `"statusline": {"command": <command> | null,
    "refresh": <n> | null}`, each property its field, and
    `SELECT`'s `PLAYBOOKS` has a `statusline` JSON column. `SHOW` and
    `EXPLAIN` print `Status line: <command> (refreshes every <n> s)`. It is
    valid on a plain config directory too.
- **No history.** cpb writes the setting and keeps no record of what it
  replaced: a status line another tool or `/statusline` wrote is that
  tool's to restore. A status line program that composes several (any
  program) is simply the command:
  `SET statusline.command = 'my-statusline render', statusline.refresh = 10`.
- `SET model = '<model>'` writes `model`; `RESET model` removes it. It is the
  playbook's default model: a launch's `--model` and `/model` in a session
  win over it, and it wins over the account's `model`. Since v4.2.0 an
  `ANTHROPIC_MODEL` set in an env set or by `SET VAR` refuses the launch: a
  provider's model names are its account's (*CREATE / ALTER / DROP
  ACCOUNT*). `EXPLAIN PLAYBOOK` says which one decides.

Both are settings keys with no CLI.

#### The usage step

(Since v4.8.0.) A launch puts a step of cpb's in front of the playbook's own
status line, to record what Claude Code's status line input says about
usage (*SHOW USAGE*). The playbook changes nothing.

- **Which launches.** A host launch (`cpb run`, a launcher, `cpb start`)
  whose config directory's `settings.json` has a `statusLine` of type
  `command`. None when:
  - the launch passes its own `--settings` (Claude Code takes one);
  - any folder-level file Claude Code reads sets `statusLine`: the working
    folder's `.claude/settings.json` and `.claude/settings.local.json`, the
    same at its repository's root, and at the main checkout of a worktree
    (its `.git` file's `gitdir`, read relative to the worktree when it is
    relative). Claude Code runs a folder's status line only once the folder
    is trusted, so cpb never copies it into a `--settings` of its own, where
    it would run at once; those files are read for the key alone, and one
    that cannot be read, or is not a regular file (never waited on), means
    no step. A `.claude` that is a file holds no settings, as for Claude
    Code;
  - managed settings set a status line: the managed settings file, a
    `managed-settings.d/*.json` drop-in beside it, or server-managed
    settings cached in the config directory (`remote-settings.json`). A
    status line set through a macOS managed-preferences profile (the
    `com.anthropic.claudecode` domain) is not checked: there `EXPLAIN` says
    recorded while the profile's status line runs instead;
  - the playbook has no status line: the launch adds none.
  `EXPLAIN PLAYBOOK` says which (`Usage at launch: recorded by cpb's status
  line step`, or `not recorded (<reason>)`; `--json` `usage_at_launch`).
  Sandboxed launches have none.
- **How.** The launch-only `--settings` (the one that carries an account's
  `apiKeyHelper` and the DEFAULTS model rows) holds the playbook's
  `statusLine` with its `padding` and `refreshInterval`, and the command
  `if [ -x '<cpb>' ]; then exec '<cpb>' __statusline --root '<root>' --launch
  <launch id> -- '<original command>'; fi; exec /bin/sh -c '<original
  command>'`, the root absolute: with cpb's binary gone (removed while the
  session runs), the original runs as it is. The status line is fixed for
  the session's life: an edit to the playbook's status line applies from
  its next launch. The step reads the input, records it, adds
  one key, `cpb`, and execs `/bin/sh -c '<original command>'` with the
  result on its standard input (a pipe, or an unlinked temporary file above
  8 KiB): the original is the same process from then on, its output, exit
  code and timeout as without the step. When neither can hold the input
  (no usable temporary folder), the original runs as the step's child, fed
  the same input, and the step ends with its exit code (128 plus the
  signal for one a signal ended; a SIGTERM, SIGINT or SIGHUP to the step
  goes on to it). On that path the original runs in a process group of its
  own, so every command of it gets the signal; a command of it that reads
  the terminal or changes the terminal's settings is stopped there, as a
  background job is. The account, its usage key and the rest come from the
  launch record the id names, never from argv or the session's
  environment. The step reads no login's identity; it reads stored
  accounts' `identity` labels, to merge their entries in the `cpb` key.
- **What it adds: the `cpb` key**, version 1. Names only: never an
  identity, never a credential.

```
"cpb": {"v": 1, "account": {"name": "claude-work"},
  "usage": [{"account": "claude-work", "self": true, "state": "reported",
             "five_hour": {"used_percentage": 26, "resets_at": 1794511200},
             "seven_day": {"used_percentage": 5, "resets_at": 1795089600},
             "seen_at": 1794509234},
            {"account": "router", "self": false, "state": "not_reported",
             "five_hour": null, "seven_day": null, "seen_at": null}]}
```

  - `account.name` is the name of the session's own usage entry (null when
    cpb has none); `usage` has one entry per usage key, except that
    stored accounts sharing an `identity` label are one entry. The step
    reads no login's identity, so `machine` and each `playbook:<name>` are
    entries of their own even where *SHOW USAGE* shows them as one row.
    The session's own entry comes first, then the others by name, at most
    16.
  - A name is lower case `a-z`, digits and `._:@-`, at most 64 characters:
    a stored account's name, `machine` (the machine's login),
    `playbook:<name>` (an isolated playbook's own login), a layer route's
    name; any other character becomes `-` (`flags:[::1]:8080` is
    `flags:-::1-:8080`).
  - `state` is `reported`, `not_seen` or `not_reported`, as in *SHOW
    USAGE*; `five_hour` and `seven_day` are `{used_percentage, resets_at}`
    in epoch seconds, `used_percentage` as Claude Code reported it (normally
    0 to 100, not clamped); a window that has reset keeps its last figure,
    and null means cpb never had one. `seen_at` is epoch seconds.
  - `labels` (since v4.9.0): `{"launch": {...}, "session": {...}}`, the
    session's labels (*Session labels*), each left out when it has none,
    and `labels` left out when both are. A session label set during the
    session shows from the next render.
  - A new optional key does not change `v`; a change a reader would notice
    does. Input that is not one JSON object, or holds a `cpb` key, or any
    failure, passes through as it came.
- **When it writes.** No timer: the step runs when Claude Code renders the
  status line, after replies and on its own refresh. A line is written when
  the figures, the model, the effort, fast mode, the session's name or its
  labels differ from the session's last line; cost or context alone, at most once a
  minute. An account's figure is as fresh as the last reply any of its
  sessions got.
- **Limits.** The record's lock is taken without waiting (a busy render is
  skipped), nothing goes over the network, and nothing the step does is
  printed. A session that moves to another project with `/cd` keeps the
  playbook's status line, wrapped as at launch. A Claude Code session id
  of any other shape than its own is recorded nowhere.

### Model picker

The `/model` picker of a playbook, or of a plain config
directory (it is user scope), from settings.json `modelPicker` =
`{options: [{model, label, description, behavesAs}], replaceBuiltInOptions}`:

```
ALTER PLAYBOOK router-agent
  ADD MODEL 'glm-5.3' LABEL 'GLM 5.3' DESCRIPTION 'via the router'
  ADD MODEL 'glm-5.3-flash' LABEL 'GLM 5.3 Flash' BEHAVES AS 'claude-sonnet-5'
  SET model_picker.mode = 'only';
```

- `ADD MODEL '<id>' [LABEL '<text>'] [DESCRIPTION '<text>'] [BEHAVES AS '<id>']` adds a row, or updates the row with that model id in place.
  - A field left out keeps what the row has.
  - A field given is written: `label`, `description`, `behavesAs`.
- `DROP MODEL '<id>'` removes that row, and is refused when there is no such row. Dropping the last row removes `options`.
- `SET model_picker.mode = 'only'` shows these rows only (`replaceBuiltInOptions: true`), and `'append'` adds them after the built-in ones (`false`). `RESET model_picker.mode` removes the key, and Claude Code appends.
- `RESET model_picker` is `RESET model_picker.mode`: the rows are a collection, which `DROP MODEL` empties. A picker left with neither rows nor a mode is removed.
- **Rows no clause names are kept**, whatever wrote them, and so is a field cpb does not know. A key is written only when a clause gives it, so a playbook with only `ADD MODEL` rows has a `settings.json` holding just `modelPicker`.
- **Reads:**
  - `SHOW PLAYBOOK --json` has `"model_picker": null | {"mode": "only" | "append", "options": [{"model", "label", "description", "behaves_as"}]}`, with `mode` "append" unless `replaceBuiltInOptions` is true.
  - `EXPLAIN PLAYBOOK` and the human `SHOW` print a `Model picker:` line.
  - `SHOW CREATE` writes the clauses back.
  - `SELECT`'s `PLAYBOOKS` has a `model_picker` column.
- **Claude Code versions:** `modelPicker` is read from Claude Code 2.1.242, and `behavesAs` from 2.1.257. cpb writes the key either way and does not check the version.
- `SET model = '<model>'` (the `model` key, above) is a separate property from `model_picker.mode`; a model id is quoted.

#### DEFAULTS model rows: offered at every launch

Since v4.6.0, `ALTER DEFAULTS ADD MODEL '<id>' [LABEL '<text>'] [DESCRIPTION '<text>'] [BEHAVES AS '<id>']` and
`ALTER DEFAULTS DROP MODEL '<id>'` keep model picker rows for every playbook, existing and future:

```
ALTER DEFAULTS
  ADD MODEL 'opus' LABEL 'Opus (newest)'
  ADD MODEL 'sonnet' LABEL 'Sonnet (newest)'
  ADD MODEL 'haiku' LABEL 'Haiku (newest)'
  ADD MODEL 'fable' LABEL 'Fable (newest)';
```

- **The clauses are the playbook's.** A row is keyed by its model id, `ADD` changes a row in place, and `DROP` of a row that is not there is refused.
- **Storage.** The rows are kept in `<playbooks root>/.model-picker`, the object a `modelPicker` is (`{"options": [...]}`), mode `0600`. Dropping the last row removes the file.
- **Applied at launch, never written.** Every launch of a playbook or a `start` directory, sandboxed or not, passes `claude` one `--settings` before its own arguments. Its `modelPicker` holds:
  - the playbook's own `settings.json` picker, unchanged: its rows in order, every field of them, and its other keys;
  - then each DEFAULTS row whose model id (trimmed) no row of the playbook already has.

  No file of the playbook changes. A DEFAULTS change or an opt-out takes effect at the next launch of every playbook.
- **Why the whole picker is passed.** Claude Code takes `modelPicker` from the highest of managed settings, `--settings` and user settings that defines it, and does not merge them. A `--settings` picker that held only the DEFAULTS rows would hide the playbook's own.
- **Skipped.** The launch is exactly as it would be without DEFAULTS rows when:
  - DEFAULTS has no model rows;
  - the playbook has `model_picker_defaults = 'excluded'` (*Playbook properties*), read from the manifest that governs the config directory;
  - the launch does not go to Anthropic's own API: the account's provider is not `anthropic`, or the route it renders sends requests anywhere but `https://api.anthropic.com` (the route `EXPLAIN PLAYBOOK` reports). A gateway, a router, Bedrock, Vertex and Foundry get none. An env set that reaches Anthropic's API, with no base URL or with that one, does;
  - the picker is mode `only` (`replaceBuiltInOptions: true`): the playbook's own, or its account's when the playbook states no mode (*Account model rows*). It shows exactly its rows;
  - `claude`'s own arguments carry `--settings`. Claude Code takes one `--settings`, and the launch's stays the launch's;
  - the playbook's `settings.json` cannot be read, or its `modelPicker` is not an object;
  - the playbook's own picker, with its account's rows, already has every DEFAULTS row.

  Anything cpb cannot read is a skip, never a refusal.
- **One `--settings`.** An account that authenticates with a helper already makes the launch pass `{"apiKeyHelper": …}`. The picker goes into that same object.
- **Which launches.** A resumed session (`--resume`, `--continue`) is a launch like any other. A sandboxed launch passes the same `--settings` to the `claude` it starts inside the sandbox. A launch forwarded to another host (`--sandbox-host`, `[sandbox] host`) is that host's `cpb`'s, which applies its own DEFAULTS; `EXPLAIN PLAYBOOK` of a playbook whose manifest forwards every launch says so instead of naming local rows.
  - A session that does not start through cpb gets none: bare `claude`, or `claude` with `CLAUDE_CONFIG_DIR` set by hand. For `~/.claude`, `APPLY` a recipe of `ADD MODEL` rows `TO '~/.claude'`, which writes them into its `settings.json`.
- **Why aliases.** The recommended rows are Claude Code's own aliases.
  - An alias resolves to the newest model of its family that the installed Claude Code knows, so the rows follow every release with no further statement.
  - When the menu already has a row for the same model, Claude Code shows it once.
  - The `/model` menu can carry a row the Anthropic server sends at start-up for one release. With Claude Code 2.1.322, a server-sent Fable row named the previous Fable, and while such a row was present Claude Code added no Fable row of its own. The alias row then offers the newest one beside it.
- **Reads.**
  - `SHOW DEFAULTS` prints a `Model picker:` line, and its `--json` has `"model_picker": null | {"options": [{"model", "label", "description", "behaves_as"}]}`.
  - `SHOW CREATE ALL` writes the rows as `ADD MODEL` clauses of `ALTER DEFAULTS`.
  - `SELECT`'s `DEFAULTS` has a `model_picker` column.
  - `EXPLAIN PLAYBOOK` prints `Model picker at launch: adds <models> from DEFAULTS`, or `adds nothing (<why>)`, whenever DEFAULTS has rows. Its `--json` has `"model_picker_at_launch": null | {"added": [<model>, ...], "skipped": null | "<why>"}`. The launch and EXPLAIN make the decision with the same function.

#### Account model rows: offered on every launch on the account

Since v4.10.0 an account keeps model picker rows of its own: the models its
provider serves, under the names the provider gives them. Every launch on the
account offers them, whichever playbook runs and however the account was
chosen (`--account`, the playbook's `USE ACCOUNT` list, `DEFAULTS`):

```
ALTER ACCOUNT open-models
  ADD MODEL 'kimi-k3' LABEL 'Kimi K3' DESCRIPTION 'Open weights, long context'
  ADD MODEL 'deepseek-v4-pro' LABEL 'DeepSeek V4 Pro'
  ADD MODEL 'glm-5.3' LABEL 'GLM 5.3' BEHAVES AS 'claude-sonnet-5-5'
  SET model_picker.mode = 'only';
```

- **The clauses are the playbook's.** `ADD MODEL '<id>' [LABEL '<text>'] [DESCRIPTION '<text>'] [BEHAVES AS '<id>']` and `DROP MODEL '<id>'` inside `CREATE ACCOUNT` (`ADD MODEL` only: a `CREATE` states the account whole) and `ALTER ACCOUNT`. A row is keyed by its model id, `ADD` changes a row in place (a field left out keeps what the row has), and `DROP` of a row that is not there is refused. `CREATE OR REPLACE ACCOUNT` replaces the rows with the ones it states.
- **The mode** is an account key: `SET model_picker.mode = 'only' | 'append'`, `RESET model_picker.mode`. `'append'` is the default, so the account keeps `'only'` or nothing.
- **Storage.** In the account's file: `[model_picker]` with `mode = "only"`, then one `[[model_picker.options]]` table per row (`model`, `label`, `description`, `behaves_as`), in order. A file holding rows is refused by a cpb older than v4.10.0 (an unknown key).
- **Applied at launch, never written.** The launch passes one `--settings` (*DEFAULTS model rows*), whose `modelPicker` holds:
  - the playbook's own `settings.json` picker, unchanged;
  - then each row of the account whose model id no row before it has;
  - then the DEFAULTS rows, as above, whose model id no row before them has.

  The first row that names a model id wins, so a playbook's own row for a model keeps its label over the account's.
- **The mode at launch** is the playbook's own when its picker states one (`replaceBuiltInOptions`, true or false). When it states none, the account's mode `'only'` decides: the launch passes `replaceBuiltInOptions: true`, and the DEFAULTS rows stay out.
- **A playbook's mode `'only'` keeps the account's rows.** `'only'` hides Claude Code's built-in rows and the DEFAULTS rows. The account's rows are the route's own models, the ones its requests can reach, so they are always offered.
- **The slots get their names.** For each of `opus_model`, `sonnet_model`, `haiku_model` and `fable_model` whose model has a row on the account, the launch sets `ANTHROPIC_DEFAULT_<TIER>_MODEL_NAME` from the row's label and `ANTHROPIC_DEFAULT_<TIER>_MODEL_DESCRIPTION` from its description, each only when the row has it; an empty one (`LABEL ''`) is set empty, which clears a name a lower layer set. The `/model` picker then shows the slot as `Kimi K3`, not as the model id with a generic "Custom Opus model" line, and folds the row for that model into the slot's row (Claude Code 2.1.352). These variables are not reserved (*Derived at launch*): a layer may still set them, and the account's value, in the last layer, wins where the account has a row.
- **Skipped.** The launch offers none of the account's rows when `claude`'s own arguments carry `--settings`, or when the playbook's `settings.json` or its `modelPicker` cannot be read. The slot names are set either way. A launch forwarded to another host is that host's `cpb`'s, with that host's accounts.
- **Reads.**
  - `SHOW ACCOUNT` prints a `Model picker:` line, and its `Models:` line names a slot whose model has a labelled row: `opus_model = kimi-k3 (Kimi K3)`. `SHOW ACCOUNT --json` and each record of `SHOW ACCOUNTS --json` have `"model_picker": null | {"mode": "only" | "append", "options": [{"model", "label", "description", "behaves_as"}]}`.
  - `SHOW CREATE ACCOUNT` (and `SHOW CREATE ALL`) writes the mode as `model_picker.mode = 'only'` in the `SET` list and each row as an `ADD MODEL` clause of the `CREATE OR REPLACE ACCOUNT`. `APPLY` of that statement changes nothing.
  - `EXPLAIN PLAYBOOK` prints `Model picker at launch: adds <models> from account <name>`, with `; mode 'only' from account <name>` when the account's mode decides, or `adds nothing from account <name> (<why>)`, whenever the account its launch runs on has rows or a mode. A list of more than eight models is shown as a count with the first eight. Its `--json` has `"account_model_picker_at_launch": null | {"account": "<name>", "added": [<model>, ...], "mode": null | "only", "mode_applied": true | false, "skipped": null | "<why>"}`.

#### Pinned model ids

A first-party Claude release id names one release and stays on it when a newer model ships, where its family's alias follows the newest one. Examples: `claude-fable-5-1[1m]`, `claude-haiku-4-5-20251001`.

- **What counts as pinned.** `claude-<…>` with a digit in it, an optional `[1m]`, and no provider prefix or `/`. Aliases (`fable`, `opus[1m]`), gateway ids (`cc/claude-…`, `glm-5.3`) and provider ids (`anthropic.claude-…`) are never pinned.
- **The note.** `SET model = '<id>'`, `ADD MODEL '<id>'` (a playbook's, a directory's, or DEFAULTS') and their `IF UNSET` forms print one note on stderr after the result when the id is pinned:

  ```
  Note: 'claude-fable-5-1[1m]' names one release; 'fable[1m]' follows the newest the installed Claude Code knows.
  ```

  The family's alias keeps the id's `[1m]`. For a family without an alias the note says the id stays on its model. Nothing is refused and stdout and the exit status do not change: pinning can be the point.
- **The marks.** The human `SHOW PLAYBOOK` and `SHOW DEFAULTS` mark a pinned id where they print a model or a picker row, as do `EXPLAIN PLAYBOOK`'s and `SHOW`'s `Model picker:` lines: `claude-fable-5-1[1m] (pinned; fable[1m] follows releases)`. `EXPLAIN PLAYBOOK`'s `Model:` line says it last, after what it said before: `Model: claude-fable-5-1[1m] (playbook settings); a launch's --model and /model still win; pinned; fable[1m] follows releases`.

### Skills

A git source may also be `file://…` (a local repository).

`ADD SKILL <name> FROM <source>` puts a skill directory (one that holds
`SKILL.md`) at `<playbook>/skills/<name>`; `DROP SKILL <name>` removes it.
How depends on the source, and that is deliberate:

- **A directory is linked.** `FROM '/abs/dir'`, `'~/dir'`, or in a playbook
  file `'./dir'`: `skills/<name>` becomes a symlink to it. A local directory
  is a skill under development, so edits there reach the next session
  without another `APPLY`, as `LINK` does for a playbook.
- **A git source is copied.** `FROM <url> [BRANCH <ref>] [SUBDIR <dir>]`:
  cpb clones it and copies the skill directory (the repository root, or
  `SUBDIR`) into `skills/<name>`. A published skill is a pinned artifact: the
  copy survives the source moving or disappearing, and `cpb update` refreshes
  it from the recorded source (`cpb update <playbook>`; `cpb self-update`
  updates cpb itself).

The source is recorded in the manifest, `[skills.<name>]` (`source`, `branch`,
`subdir`, `mode = "link" | "copy"`). The record is what makes the skill cpb's:

- `DROP SKILL` removes only a skill cpb recorded, and refuses a
  `skills/<name>` it did not put there.
- Each skill is recorded as soon as it is in place, so a statement that
  stops at a failed skill leaves the finished ones recorded, and running it
  again finishes the rest. A skill whose record cannot be written is taken
  away again, so the disk never holds a skill cpb has no record of.
- Skill clauses run in clause order with the plugin and MCP commands: a
  failed `ADD SKILL` stops the statement before a later clause's command.
- A skill name in the manifest is held to the grammar's rule when the
  manifest is read: a record cannot name a path outside `skills/`.
- `cpb update <playbook>` overlays the entries the playbook's source ships,
  which can replace `skills/` as a whole; it restores every recorded skill afterwards,
  and a recorded skill wins over a skill of the same name the source ships
  (re-links it, or re-copies it from its source).
- `SHOW CREATE` writes the recorded skills, and `SHOW PLAYBOOK --json` has
  `"skills"`.

Claude Code has no CLI that installs an existing skill (`claude plugin init`
scaffolds a new, empty skills-dir plugin under `skills/`), so cpb manages the
directory. A skill that ships inside a
plugin stays the plugin's: `ADD PLUGIN` brings it.

## SHOW and EXPLAIN

### SHOW PLAYBOOK

**`SHOW PLAYBOOK <name>`**, human form (one `Label:` per line; labels
aligned):

```
Name:       work
Version:    1.2.0
Path:       /Users/me/.claude-playbooks/work
Source:     https://github.com/example/work-playbook (branch v1.2.0)
Launcher:   w
Env sets:   tracing, proxy
Variables:  MAX_THINKING_TOKENS=8000
            SENTRY_DSN <from keychain:sentry-dsn>
            HTTP_PROXY (blocked)
Sandbox:    no
```

`Source:` reads `(linked) <dir>` for a linked playbook and `(none)` for one
created empty; `Launcher:` reads `(none)` without one. `Description:`,
`Homepage:` and `Author:` follow `Version:` when the manifest has them.

`--json`, one object:

```
{"name": "work", "version": "1.2.0",
 "description": null, "homepage": null, "author": null,
 "path": "/Users/me/.claude-playbooks/work",
 "last_used": "2026-10-02T09:41:12.000Z",
 "migrate": null,
 "source": {"url": "https://github.com/example/work-playbook", "branch": "v1.2.0", "subdir": null},
 "linked": null,
 "launcher": "w",
 "envs": ["tracing", "proxy"],
 "vars": [<variable>, ...],
 "sandbox": {"always": false, "backend": null, "host": null, "workdir": null, "mounts": [],
             "allow_net": [], "secrets": null, "claude_version": null, "share_skills": false}}
```

`description`, `homepage` and `author` are the manifest's, null when it has
none; `last_used` is when the playbook's config directory last changed
(RFC 3339, UTC); `migrate` is the declared migrate step (`[update] migrate`)
that `cpb update` runs, null without one, and the human form has a
`Migrate:` line for it. `source` is null for a playbook without one; `linked` is the
target directory of a linked playbook, else null. `launcher` is the command
that runs the playbook, the one you type: the launcher its manifest
records, or its name when the default launcher `CREATE PLAYBOOK` writes is
in place. It is null under `SET launcher = ''`. The default launcher's only record
is the link itself, so it is null too when that link was removed, and under
a custom playbooks root, where cpb writes no launchers; a recorded
launcher is reported wherever it is. `version` is the manifest's, null when it has none: cpb never
writes a version nobody gave.

**`play`** is the `[play]` record of a
playbook `cpb play --keep` built, and `null` for every other:
`{"ref", "url", "sha256", "played_at"}`. `ref` is what `cpb update <name>`
fetches again (a template name, a URL, a `github:` ref, or a local file's
absolute path); `url` is empty for a local file; `played_at` is RFC 3339,
UTC. The human form has a `Played from:` line.

**`apply`** is the `[apply]` record of a
playbook an `APPLY` gave name-less statements, and `null` for every other:
`{"files", "to", "sha256", "applied_at"}` (see *The `[apply]` record*). The
human form has an `Applied from:` line.

**The account fields** (since v4.2.0) come last: which Claude credential a
launch with no flags uses and where it comes from, then the playbook's
accounts. States and names only, never a credential character, and no
Keychain probe. `EXPLAIN PLAYBOOK --json` carries the first four after
`global_instructions` (the account is `route.account`), and the human
`EXPLAIN` has an `Account:` line, plus a `Claude token:` line on `machine`
when a token is used or blocked.

- `auth_mode`: `isolated-login`, `token`, `playbook-token` (a
  `claude_token` account), `shared-login` (also on an `auth =
  'claude_login'` account, with `token_blocked`), `account` (the account's
  own credential, no Claude login), or `error` (the launch would be
  refused: an env set or account that cannot be resolved, a layer that sets
  an account's variable, a shared playbook on an account with no Claude
  login), as `cpb auth status` decides it.
- `token_source`: `none`; `account` (a `claude_token` account); `file` (the
  machine's token file); or `unknown` (the launch would be refused). A
  token exported where cpb runs never counts.
- `token_kind`: `value` or `reference`; `null` without a token.
- `token_blocked`: the playbook blocks `CLAUDE_CODE_OAUTH_TOKEN` (or sets it
  empty), so a launch takes a stored login wherever a token is active.
- `accounts`: the playbook's `USE ACCOUNT` list, the first by default; `[]`
  for none.
- `account`: the account a launch with no flags runs on, `machine` for the
  implicit one; `null` when the account it names cannot be resolved
  (`EXPLAIN` says why).

### SHOW PLAYBOOKS

**`SHOW PLAYBOOKS`** (also a bare `SHOW`, and `SHOW --json`): human form, one header line and then one line per
playbook sorted by name, columns `NAME VERSION LAUNCHER ENV SETS SOURCE`
(`-` for none). `--json`: an array of the `SHOW PLAYBOOK` objects.

### SHOW ENV and SHOW ENVS

**`SHOW ENV <name>`**: human form, `Name:`, `Description:`, `Used by:`,
`Default:` (yes/no), then `Variables:` as above. `--json`:

```
{"name": "tracing", "description": "error reporting for every session",
 "vars": [<variable>, ...], "used_by": ["work"], "default": false}
```

**`SHOW ENVS`**: human form, one line per set, columns
`NAME SET BLOCKED USED BY DESCRIPTION`, a `*` after the name of each set in
`DEFAULTS`. `--json`: an array of the `SHOW ENV` objects.

### SHOW DEFAULTS

**`SHOW DEFAULTS`**: human form, `Env sets:` in order, `Account:` (the
`DEFAULTS` account, or `machine (none set)`), `Secret helper:` with the
command and where it came from (`setting` or `CPB_SECRET_HELPER`), or
`(none)`, `Model picker:` with the DEFAULTS model rows, `<model> (<label>)`
each, pinned ids marked, or `(none)`, and `Failover:` (`off`, or `on; accounts
a, b`, with `at most <n> tokens of context` when capped), and
`Machine models:` (`machine_models`, `none usable` for an empty list, or
`not known`). `--json`:

```
{"envs": ["claude-default", "corp-proxy"], "account": "mine",
 "secret_helper": "my-keychain-helper", "secret_helper_from": "setting",
 "model_picker": {"options": [{"model": "fable", "label": "Fable (newest)", "description": null, "behaves_as": null}]},
 "failover": "on", "failover_accounts": ["claude-work", "claude-home"], "failover_max_context": null,
 "label_vars": ["TERM_PROGRAM"], "machine_models": null}
```

(`machine_models` is null when no list is set, `[]` for an empty one;
`account` is null when `DEFAULTS` names none; `secret_helper` and
`secret_helper_from` are null when none is configured; `model_picker` is null
when there are no model rows. Each key is its field: `SET secret_helper` is
`secret_helper`, `USE ACCOUNT` is `account`, `ADD MODEL` a row of
`model_picker`.)

### SHOW ACCOUNTS and SHOW ACCOUNT

Never a credential: a reference is shown, a literal only as `(plaintext)`.

**`SHOW ACCOUNT <name>`**: human form, `Name:`, `Description:` (or
`(none)`), `Provider:`, `Address:` (or `(the provider's own)`), `Identity:`
(or `(none)`), `Credential:` (`<kind> from <ref>`, `<kind> (plaintext)`,
`helper <command>`, or the kind alone: `claude_login`, `cloud`, `none`),
`Access:` (`any` or `listed`), `Claude login trusted:` (`true`/`false`),
`Models:` (`<key> = <model>`, comma-separated, or `(none)`; a slot whose model
has a labelled picker row adds the label, `opus_model = kimi-k3 (Kimi K3)`),
`Usable models:` (the `models` list, `none usable` for an empty one, or
`not known`), `Model picker:` (`<mode>: <model> (<label>), ...`, or `(none)`), `Used by:`, and
`Default:` (yes/no). `--json`:

```
{"name": "glm", "description": null, "provider": "gateway",
 "base_url": "http://localhost:4000/v1", "identity": null,
 "auth": "auth_token", "auth_ref": "keychain:router-key", "auth_plaintext": false,
 "helper": null, "access": "any", "claude_login_trusted": false,
 "models": {"model": "glm-5.3"}, "usable_models": ["glm-*"], "used_by": ["reviewer"], "default": false}
```

`auth` is the credential kind (`auth_token`, `api_key`, `claude_token`,
`helper`, `claude_login`, `cloud`, `none`); `auth_ref` is its reference or
null; `auth_plaintext` is true for a value stored `AS PLAINTEXT` (never
printed); `helper` is the command or null; `models` holds only the model keys
that are set; `usable_models` is the `models` property, null when no list is set
and `[]` for an empty one; `model_picker` is null, or the account's rows and mode as
`SHOW PLAYBOOK --json` gives a playbook's (`{"mode": "only" | "append",
"options": [{"model", "label", "description", "behaves_as"}]}`, since
v4.10.0); `used_by` lists the playbooks whose `USE ACCOUNT` names it, in
name order; `default` is true for the `DEFAULTS` account. An unknown name
refuses (exit 1).

**`SHOW ACCOUNTS`**: human form, one line per account, columns
`NAME PROVIDER ADDRESS CREDENTIAL ACCESS USED BY`, a `*` after the name of the
`DEFAULTS` account, `-` for no address or no user. `--json`: an array of the
`SHOW ACCOUNT` objects, in name order. A playbook whose manifest cannot be
read is left out of `used_by` and named on stderr, as for `SHOW ENVS`.

### EXPLAIN PLAYBOOK

**`EXPLAIN PLAYBOOK <name>`**: human form as in *Layers at launch*.
`--json`:

```
{"playbook": "work",
 "vars": [{<variable>, "layer": {"kind": "env", "name": "tracing"}}, ...],
 "secret_helper": {"command": "...", "from": "setting"} | null,
 ...,
 "model_picker_at_launch": null | {"added": ["opus", ...], "skipped": null | "<why>"},
 "account_model_picker_at_launch": null | {"account": "open-models", "added": ["kimi-k3", ...],
                                           "mode": null | "only", "mode_applied": false, "skipped": null | "<why>"},
 "route": {"base_url": "http://localhost:8080/v1" | null, "host": "localhost:8080" | null,
           "models": {"default": "glm-5.3", "opus": "glm-5.3-pro"},
           "auth": "none" | "token-set" | "key-helper" | "oauth-login" | "unknown",
           "egress": "anthropic" | "unknown",
           "account": {"name": "router", "why": "the playbook's first", "provider": "gateway"},
           "refused": null | "<reason>"},
 "auth_mode": "...", "token_source": "...", "token_kind": null, "token_blocked": false}
```

`layer.kind` is `defaults` (with `name` the env set), `env` or `playbook`.

**`model_picker_at_launch`** is what a launch with no flags does with the
DEFAULTS model rows (*Model picker*): the models it adds after the playbook's
own picker, or, with `added` empty, why it adds none. It is null when
DEFAULTS has no model rows. The human form prints it as one line,
`Model picker at launch: adds <models> from DEFAULTS` or `Model picker at
launch: adds nothing (<why>)`, and nothing when DEFAULTS has no rows.

**`account_model_picker_at_launch`** (v4.10.0) is what that launch does with
the model picker of the account it runs on (*Account model rows*): the
account's name, the models it adds after the playbook's own rows, its mode
(`"only"`, or null when it states none) and whether that mode decides the
picker (`mode_applied`: false when the playbook states a mode of its own), or
why it adds nothing. It is null when the account has no rows and no mode, and
when the launch runs on no stored account. The human form prints one line
before the DEFAULTS one, `Model picker at launch: adds <models> from account
<name>`, and nothing when the account has none.

**`route`** (v4.0.0) says where a launch from this environment sends its
requests and how it authenticates. It carries non-secret values and states
only: no reference is resolved, no secret helper runs, and no value or part
of one is printed. The login is judged by the same in-process reading of the
stores that `auth status` does, so the two agree.
- **The account decides it** (since v4.2.0). Every variable an account owns
  is removed from the environment a launch starts with, and no layer may set
  one, so neither the environment EXPLAIN runs in nor an env set changes the
  route: it is what the launch's account renders. On `machine`, the token is
  the machine's token file, as at launch; a token exported in the shell never
  counts.
- **`base_url` and `host`:** the address the account renders
  (`ANTHROPIC_BASE_URL`), its userinfo removed (absent, not masked). Both are
  `null` for Anthropic's own endpoint.
- **`models`:** `default` is the playbook's own model (its settings), else
  the account's `model`; plus one entry per model tier the account names
  (`ANTHROPIC_DEFAULT_<NAME>_MODEL`), lowercased. The top-level `model`
  describes the playbook's own choice.
- **`auth`:**
  - `token-set` when the account renders `ANTHROPIC_API_KEY`,
    `ANTHROPIC_AUTH_TOKEN` or `CLAUDE_CODE_OAUTH_TOKEN` (a value or a
    reference), or, on `machine`, the machine's token file is in effect;
  - `key-helper` when the account's credential is a `helper`;
  - `none` when the account uses no Claude login and renders no key
    (`auth = 'cloud'` or `auth = 'none'`);
  - otherwise `oauth-login` when the login `auth status` reports is in the
    store or in the Keychain. An isolated playbook's store that is still a
    link to the shared one is detached at its next launch, so a grant reached
    through that link does not count;
  - `unknown` when the Keychain could not be asked, or the store exists but
    cannot be read or parsed (the launch keeps such a store, which may hold a
    login). Never `none`;
  - `none` otherwise.
- **`egress`:** `anthropic` for `https://api.anthropic.com`, or no base URL
  with none of Bedrock, Vertex and Foundry switched on and no
  `ANTHROPIC_FOUNDRY_BASE_URL`. `unknown` otherwise; cpb names no other class.
- **`account`** (since v4.2.0): the account a launch with no flags runs on,
  `{name, why, provider}` (`machine`, why `none named`, for the implicit
  one); the route above is what it renders. **`refused`**: why that launch
  would be refused before anything changes (a variable an account owns set
  elsewhere, a login it cannot keep out, an account it may not use), null
  when it would run; the route then says nothing more. The human `EXPLAIN`
  prints `Account: <name> (<provider> <address>, <credential>; <why>)`, or
  `Account: a launch would be refused: <reason>`.

An unreadable env set or manifest makes `EXPLAIN` fail with that error rather
than answer.

### Redaction

A `set` entry whose key or value looks like a credential
prints a masked value instead of the resolved one, everywhere a `set` entry
is shown: `SHOW PLAYBOOK`, `SHOW ENV`, `EXPLAIN PLAYBOOK` and the TUI. There is no separate per-field
secret marker in an env set's TOML (its `set` is a plain
`map[string]string`), so two heuristics decide: the key's name, and the
value's shape (below). The name rule (case-insensitive) is three rules, each as wide as it can be without swallowing an obvious
non-secret:

| Rule | Matches | Because | Cost |
|---|---|---|---|
| substring anywhere | `TOKEN`, `SECRET`, `PASSWORD`, `PASSWD`, `PASSPHRASE`, `CREDENTIAL` | `GITHUBTOKEN` has no underscore to split on | over-matches `TOKENIZER_PATH` |
| whole `_`-separated segment | `AUTH`, `PWD`, `PASS`, `PAT` | `MYSQL_PWD` is the standard MySQL password variable; as substrings these would redact `AUTHOR_NAME`, `COMPASS_URL` and `PATH` | over-matches a bare `PWD` |
| end of a `_`-separated segment | `KEY`, `KEYS` | `API_KEY`, `MY_APIKEY` and `GPG_SIGNKEY` are all keys | spares `KEYBOARD_LAYOUT` |
| exemption | a `PUBLIC` or `PUB` segment defeats the `KEY`/`KEYS` rule only | `PUBLIC_KEY` is meant to be read and compared | a `PUBLIC_SECRET` is still masked |

Over-matching is deliberate throughout: a missed credential is a silent leak,
an over-redacted ordinary key costs one masked value. A bare `PWD` is masked on
those terms -- it usually names the working directory, but it could name a
password, and guessing "directory" is the assumption that leaks.

**A value with a known credential's shape is masked whatever its key**
(`OPENAI=sk-…`), wherever in the value it stands
(`OTEL_EXPORTER_OTLP_HEADERS='Authorization=Bearer …'`). Each shape is a start
and what must follow it:

| Shape | Starts with |
|---|---|
| Anthropic key | `sk-ant-api03-` and its other kinds (`admin`, `oat`, `ort`, `sid`); any other `sk-ant-`, then a random part |
| API key | `sk-`, `rk-`, then a random part |
| GitHub, GitLab token | `ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_`, `github_pat_`; `glpat-` |
| Slack token | `xoxb-`, `xoxp-` and the other `xox?-` kinds |
| AWS access key, Google API key | `AKIA`, `ASIA`; `AIza` |
| Hugging Face, npm token | `hf_`, `npm_` |
| JSON web token | `eyJ`, three parts with dots |
| `Authorization` value | `Bearer `, then a random part; `Basic `, then the base64 of `user:password` |

A random part is what no one types as a word: 8 or more letters and digits
in a row with a capital, a small letter and a digit among them, or 24 or
more with a digit. So `sk-data-pipeline-configuration-v2` is a name.

This rule is narrow where the name rule is wide: a long run of letters and
digits alone is as often a commit, a digest or an id, so it is shown. A
credential of no known shape under a plain name is therefore shown too;
name the variable for what it holds, or store a reference.

**A credential inside a connection URL is masked from the value**, since
neither rule above can see it: `DATABASE_URL`, `REDIS_URL`, `AMQP_URL` and
`MONGODB_URI` name nothing secret while carrying a password. Only the URL's
userinfo is masked, not the whole value -- the scheme, host and database stay
legible, because a wholly masked `DATABASE_URL` would train the pilot to read
the file instead, which is how a feature like this stops being used.

**Both userinfo fields are masked**, because a colon says only that there are
two fields, never which one holds the secret:

| Shape | Where the credential is |
|---|---|
| `postgres://user:pw@host` | the password, on the right |
| `https://TOKEN:x-oauth-basic@host` | the username -- GitHub's documented form, beside a fixed dummy |
| `https://TOKEN:@host` | the username -- what `git credential` writes, beside an empty password |
| `https://TOKEN@host` | the whole userinfo, no colon at all |

Nothing in the structure distinguishes them, so masking one side leaks the
other half the time; the username is the cheaper thing to lose. An empty
field stays empty rather than becoming `<redacted, 0 chars>`, which would
be noise that also advertises which shape the URL is.

The authority ends at the first `/`, `?` or `#`, none of which may appear in
userinfo -- otherwise the `@` in
`https://service.test?email=a@example.com` reads as a userinfo delimiter and
an ordinary callback URL is mangled as though it carried a credential.

```
  set    DATABASE_URL=postgres://<redacted, 4 chars>:<redacted, 11 chars>@db.internal:5432/app
```

A credential in a URL **query parameter** (`?password=`, a presigned
signature) is **not** covered, unless its value has a known shape:
recognising one needs per-scheme parameter
knowledge, and a list of parameter names would go stale the way a list of key
names does.

**No character of a credential is printed**, at any length: only its
length, stated outright (`<redacted, N chars>`). A stored plaintext credential
reads `<plaintext, N chars>` in `SHOW` and `EXPLAIN`. Up to v4.0.0-rc2 the
first and last 4 characters were shown (`sk-a...7f2c (43 chars)`) to tell
keys apart, but those are part of the secret in every scroll-back and
transcript they land in; a key is told apart by its reference or its layer:

```
Variables:    SENTRY_AUTH_TOKEN=<plaintext, 43 chars>
              SENTRY_URL=https://sentry.example/api
```

The JSON forms (`SHOW … --json`, `EXPLAIN … --json`, `SELECT … --json`)
carry no value for such a variable, only `redacted` and `plaintext`, and
`SHOW CREATE` writes `<withheld>`. No form prints the resolved value. A key that
does not match the name rule (`SENTRY_URL` above) is shown as it is,
except for a value with a credential's shape, and for a credential in a
URL's userinfo, both masked as above.

## SELECT

`SELECT` queries the same state `SHOW`
prints, as tables, with two engines:

```
select := [EXPLAIN] SELECT … FROM <table> …        [--json]
cpb "SELECT name, version FROM PLAYBOOKS"                              built in
cpb "SELECT name FROM PLAYBOOKS WHERE version_tuple > [3, 10] ORDER BY name"   clickhouse-local
```

- **Built in, always:** exactly `SELECT <col>[, <col> …] FROM <table>`: plain
  column names, spelled exactly (ClickHouse identifiers are case-sensitive:
  `name`, not `NAME`), no `*`, no functions, no `WHERE`. It is a strict subset
  of ClickHouse SQL, so a query means the same on both paths. The output is
  described under "What a terminal and a pipe get"; `--json` prints the
  selected fields, an array of one object per row. Each object's keys come in
  the order the query names the columns, as `clickhouse local` writes them. A column named twice is one key, at
  its first position; that rule is cpb's own. A nested object's keys are as `SHOW … --json`
  prints them.
- **Anything else goes to ClickHouse** when it is installed: `clickhouse` or
  `ch` on `PATH`, or the command `CPB_CLICKHOUSE` names. cpb pipes the
  table's rows to `clickhouse local --input-format JSONEachRow --structure
  '<typed columns>' -q "<query>"`, with `FROM <table>` rewritten to read
  stdin (`FROM table`; for `PLAYBOOKS`, a subquery over it that adds
  `version_tuple`). The `FROM` is found as ClickHouse reads the query, so
  `'FROM VARS'` in a string or a comment is not a table. One statement per query: text after a `;` is refused. Without ClickHouse the query is refused in one line: "this
  query needs ClickHouse (clickhouse local); install it, or pick columns
  only". One table per query.
- **What a terminal and a pipe get:** with no `FORMAT` in the query, cpb
  prints the result itself, the same way on both engines. For ClickHouse it
  asks `clickhouse local` for `JSONCompact` (64-bit integers as numbers) and
  reads the names and values from that. An object that ClickHouse reads
  through its `JSON` type keeps only its non-null keys.
  - **On a terminal,** cpb renders the result:
    - Up to 6 columns print as a table.
    - More print one block per row (`Row 1`, then `NAME:  value` lines), so
      a wide result such as `SELECT *` does not wrap.
    - Headers are the column names in capitals, as `SHOW` prints them.
    - An object, or an array of objects, prints as compact JSON, `/`
      unescaped. Other arrays print as `a, b`.
    - `NULL`, an empty array and an empty object print as `-`, as in `SHOW`.
  - **In a pipe,** TSV: a header row of the column names, then one line per
    row, each cell as the terminal shows it (`-` for `NULL`, an empty array
    or object; `a, b` for an array; compact JSON for an object), with a tab,
    a line break or a backslash escaped as `\t`, `\n`, `\\`.
  - **With `--json`,** an array of one object per row, keys in the query's
    column order, on both engines.
  - **A `FORMAT` in the query always wins,** on a terminal too
    (`… FORMAT PrettyCompact`, `… FORMAT JSONEachRow`), and cpb adds no
    `--output-format`. A `FORMAT` inside a string or a comment is not the
    query's. A `FORMAT` and `--json` cannot be combined.
  - `EXPLAIN SELECT` shows the command as it runs.
- **Only what `--json` already shows is handed over:** the rows are exactly
  the `SHOW … --json` objects (a credential redacted, a reference shown as the
  reference), one per line, and nothing else. A test pins those bytes.
- **`EXPLAIN SELECT …`** prints which engine would run it and the exact
  clickhouse command, and runs nothing.
- **On the command line** a statement can be one quoted argument (the shell
  would glob `*` and split `(`): `cpb "SELECT …"`. It is read with the
  playbook-file lexer and the command line's rules; any statement works this
  way, flags inside the quotes (`cpb "SELECT name FROM PLAYBOOKS --json"`). An unknown column's error says "If you typed * unquoted, the shell
  expanded it: quote the statement."

**Tables.** Their columns are the `--json` fields, and ClickHouse reads each
with a typed structure (a nested object or list as `JSON` / `Array(JSON)`,
so `source.url` and `vars[1].key` work). Each column, with its type and
what it means, is listed under *DESCRIBE* below.

| Table | One row per | Columns |
|---|---|---|
| `PLAYBOOKS` | playbook | the `SHOW PLAYBOOK` object, plus the computed `version_tuple` (`play` is the last column) |
| `ENVS` | env set | the `SHOW ENV` object |
| `VARS` | variable, per layer, per playbook | one variable of one layer, with its `playbook`, `layer` and `effective` |
| `SESSIONS` | live Claude Code session | the `SHOW SESSIONS --json` object (`tty`, then `account`, `at_limit`, `account_at_limit`, `labels` and `worktree`, are the last columns) |
| `USAGE` | allowance (*SHOW USAGE*) | the `SHOW USAGE --json` object |
| `DEFAULTS` | (one row) | the `SHOW DEFAULTS` object |

`version_tuple` is `Array(UInt32)`, the numbers of the version's leading
numeric part (`"v3.12.3-rc1"` → `[3, 12, 3]`; no version → `[]`): compare
and sort versions with it, because strings sort `"v3.9.0"` after
`"v3.12.3"`. It is computed, not handed over: cpb computes it for the
built-in form, the query computes it for ClickHouse. A `VARS` row is one entry of one layer
(`DEFAULTS` sets, the playbook's sets, its own block), `effective` when it is
the one a launch uses. The manual form, piping `SHOW … --json` yourself, is in
[Query with SQL](docs/guides/query-with-sql.md).

### DESCRIBE

`DESCRIBE [TABLE] <table>`, or `DESC`, lists a `SELECT` table's columns
as ClickHouse's `DESC` does. Each column is one row of three fields:

- `name`;
- `type`: the typed structure `clickhouse local` reads the rows with, or
  `Array(UInt32)` for the computed `version_tuple`;
- `comment`: one line saying what the column means.

A table name is case-insensitive, as in `SELECT`. The output takes
`SELECT`'s three forms: a table on a terminal, TSV with a header row in a
pipe, and with `--json` an array of `{"name", "type", "comment"}` objects.

```
cpb DESCRIBE playbooks          # NAME / TYPE / COMMENT, one row per column
cpb "DESC TABLE vars --json"    # [{"name": "playbook", "type": "String", "comment": "The playbook …"}, …]
```

- An unknown table is refused, and the refusal names the five tables.
- `DESCRIBE` with no table, or with more than one, is refused too.
- It reads no playbook: the columns are the same on every machine.

The columns, as `DESCRIBE` prints them (a test holds these tables and the
code to the same lines):

**`PLAYBOOKS`**

| Column | Type | Comment |
|---|---|---|
| `name` | `String` | The playbook's name. |
| `version` | `Nullable(String)` | The manifest's version; null when it has none. |
| `version_tuple` | `Array(UInt32)` | The numbers of the version's leading numeric part ([3, 12, 3] for v3.12.3-rc1), to compare and sort versions; computed. |
| `description` | `Nullable(String)` | The manifest's description; null when it has none. |
| `homepage` | `Nullable(String)` | The manifest's homepage; null when it has none. |
| `author` | `Nullable(String)` | The manifest's author; null when it has none. |
| `path` | `String` | The playbook's directory under the playbooks root: its config directory. |
| `last_used` | `Nullable(DateTime64(3, 'UTC'))` | When the playbook's config directory last changed (UTC). |
| `source` | `JSON` | Where the playbook was installed from: url, branch, subdir; null for a playbook without one. |
| `migrate` | `Nullable(String)` | The declared migrate step ([update] migrate) that cpb update runs; null without one. |
| `linked` | `Nullable(String)` | The target directory of a linked playbook; null otherwise. |
| `launcher` | `Nullable(String)` | The command that runs the playbook, the one you type; null when no launcher is in place, as under SET launcher = ''. |
| `envs` | `Array(String)` | The env sets the playbook uses, in order. |
| `vars` | `Array(JSON)` | The playbook's own variables, each a value, a reference, a redacted credential or a block. |
| `sandbox` | `JSON` | The [sandbox] table, key for key: always, backend, host, workdir, mounts, allow_net, secrets, claude_version, share_skills. |
| `login` | `String` | The login property: isolated when the playbook shares no login with the machine (a sandboxed playbook too), else shared. |
| `global_instructions` | `String` | The global_instructions property: excluded when ~/.claude's CLAUDE.md and rules do not load into the playbook, else inherited. |
| `model_picker_defaults` | `String` | The model_picker_defaults property: excluded when the playbook's launches offer no DEFAULTS model row, else inherited. |
| `marketplaces` | `Array(JSON)` | The plugin marketplaces in the playbook's settings: name, source. |
| `plugins` | `Array(JSON)` | The plugins in the playbook's settings: id, enabled. |
| `agent` | `Nullable(String)` | The agent the playbook pins (SET agent); null when unset. |
| `mcp_servers` | `Array(JSON)` | The MCP servers: name, transport, command and args or url, env and headers as variables. |
| `tools` | `JSON` | The tool permission rules: allow, deny. |
| `skills` | `Array(JSON)` | The skills cpb recorded: name, source, branch, subdir, mode. |
| `statusline` | `JSON` | The status line: command (null for none), refresh in whole seconds (null when unset). |
| `model` | `Nullable(String)` | The playbook's default model (SET model); null when unset. |
| `model_picker` | `JSON` | The model picker: mode (only or append) and options; null when unset. |
| `play` | `JSON` | The [play] record of a playbook cpb play --keep built: ref, url, sha256, played_at; null for every other. |
| `apply` | `JSON` | The [apply] record of a playbook an APPLY gave name-less statements: files, to, sha256, applied_at; null for every other. |
| `auth_mode` | `String` | How a launch authenticates: isolated-login, token, playbook-token, shared-login, account (the account's own credential, no Claude login), or error. |
| `token_source` | `String` | Where the Claude token comes from: none, account (the launch's account), file (the machine's token file), or unknown. |
| `token_kind` | `Nullable(String)` | value or reference; null when the launch uses no token. |
| `token_blocked` | `Bool` | True when the playbook blocks the Claude token (BLOCK VAR CLAUDE_CODE_OAUTH_TOKEN), so a launch uses a stored login. |
| `accounts` | `Array(String)` | The accounts the playbook may run on (USE ACCOUNT), the first by default; empty: any account open to every playbook. |
| `account` | `Nullable(String)` | The account a launch with no flags runs on, machine for the implicit one; null when the account it names cannot be resolved (EXPLAIN says why). |
| `failover` | `String` | The failover property: inherited (DEFAULTS' failover decides), on or off. |
| `label_vars` | `Array(String)` | The label_vars property: environment variables whose values a launch copies into launch labels (env.<name>), after DEFAULTS'. |

**`ENVS`**

| Column | Type | Comment |
|---|---|---|
| `name` | `String` | The env set's name. |
| `description` | `String` | The env set's description. |
| `vars` | `Array(JSON)` | The env set's variables, each a value, a reference, a redacted credential or a block. |
| `used_by` | `Array(String)` | The playbooks that use the env set. |
| `default` | `Bool` | True when the env set is in DEFAULTS. |

**`VARS`**

| Column | Type | Comment |
|---|---|---|
| `playbook` | `String` | The playbook a launch gives the variable to. |
| `key` | `String` | The variable's name. |
| `value` | `Nullable(String)` | The literal value; null for a reference, a redacted credential or a block. |
| `ref` | `Nullable(String)` | The secret reference the value is read from at launch; null otherwise. |
| `redacted` | `Bool` | True when the value is withheld from output, as for a credential-looking literal. |
| `plaintext` | `Bool` | True when a credential-looking value is stored as a literal rather than a reference. |
| `blocked` | `Bool` | True when the layer blocks the variable (BLOCK). |
| `layer` | `JSON` | Where the entry comes from: kind (defaults, env or playbook) and, for an env set, its name. |
| `effective` | `Bool` | True for the entry a launch uses. |

**`SESSIONS`**

| Column | Type | Comment |
|---|---|---|
| `playbook` | `String` | The playbook's name; a plain directory's path. |
| `pid` | `UInt32` | The Claude Code process's id. |
| `session_id` | `String` | The session's id. |
| `cwd` | `String` | The session's working directory. |
| `kind` | `String` | interactive or bg. |
| `status` | `Nullable(String)` | The session's status, as Claude Code records it; null when it records none. |
| `name` | `Nullable(String)` | The session's name, as Claude Code records it; null when it records none. |
| `claude_version` | `Nullable(String)` | The Claude Code version the session runs; null when it records none. |
| `started_at` | `DateTime64(3, 'UTC')` | When the session started (UTC). |
| `last_active` | `Nullable(DateTime64(3, 'UTC'))` | When the transcript last changed (UTC); null before the first message. |
| `model` | `Nullable(String)` | The model of the transcript's last assistant message; null before one. |
| `launcher` | `Nullable(String)` | The playbook's launcher, as SHOW PLAYBOOK reports it; null for a plain directory. |
| `config_dir` | `String` | The config directory the session runs under. |
| `resume` | `String` | The command that resumes this session from any folder once it ends. |
| `tty` | `Nullable(String)` | The process's controlling terminal (pts/3, ttys012); null for none, as for a bg session. |
| `account` | `Nullable(String)` | The account cpb launched the session on, from its launch record; null for a session cpb did not launch. |
| `at_limit` | `JSON` | The usage limit the session is stopped at, from its transcript: window and resets_at; null when it is not stopped. |
| `account_at_limit` | `JSON` | The usage limit the session's account is at, from the latest figure its sessions reported: window and resets_at; null when it is not. |
| `labels` | `JSON` | The session's labels: launch (from --label at launch) and session (set from inside it with cpb session label); null when it has none. |
| `worktree` | `JSON` | The linked git worktree the session works in: path, and branch, null when HEAD names none; null when cpb knows of no worktree. |

**`USAGE`**

| Column | Type | Comment |
|---|---|---|
| `account` | `String` | The allowance's name: an account, machine (the machine's login) or playbook:<name> (a playbook's own login). |
| `accounts` | `Array(String)` | Every account whose sessions draw on it. |
| `identity` | `Nullable(String)` | Who the allowance belongs to: the account's identity label, or the e-mail a login records; null when unknown. |
| `playbooks` | `Array(String)` | The playbooks of the live sessions drawing on it. |
| `live_sessions` | `UInt32` | The live sessions cpb launched on it. |
| `sessions_at_limit` | `UInt32` | Those of them whose own turn was refused at a usage limit. |
| `state` | `String` | reported (a figure is on hand), not_seen (a Claude login or token no session has reported for yet) or not_reported (a credential whose provider reports none). |
| `five_hour` | `JSON` | The 5-hour window: used_percentage, left_percentage, resets_at, reset; null when no figure was seen. |
| `seven_day` | `JSON` | The weekly window, as five_hour. |
| `spend_limit` | `JSON` | A gateway's spend limit, as Claude Code reports it; null when none. |
| `seen_at` | `Nullable(DateTime64(3, 'UTC'))` | When the figure was seen (UTC); null when none was. |
| `seen_by` | `JSON` | The session that saw it: session_id and playbook; null when none. |

**`DEFAULTS`**

| Column | Type | Comment |
|---|---|---|
| `envs` | `Array(String)` | The env sets every launch applies first, in order. |
| `account` | `Nullable(String)` | The DEFAULTS account (USE ACCOUNT), for playbooks that name none; null when none is set (they run on machine). |
| `secret_helper` | `Nullable(String)` | The command that resolves secret references (SET secret_helper); null when none is configured. |
| `secret_helper_from` | `Nullable(String)` | Where the secret helper is set: setting or CPB_SECRET_HELPER; null when none is configured. |
| `model_picker` | `JSON` | The DEFAULTS model rows (ADD MODEL), offered by every launch on Anthropic's own API after the playbook's own rows: options; null when there are none. |
| `failover` | `String` | Account failover for every playbook whose failover is inherited: off or on. |
| `failover_accounts` | `Array(String)` | The accounts a session at a usage limit moves to, in order; an entry marked (any provider) may take a session from another kind of account. |
| `failover_max_context` | `Nullable(Int64)` | The largest context, in tokens, a session may have to be moved; null for no cap. |
| `label_vars` | `Array(String)` | Environment variables whose values every launch copies into launch labels (env.<name>), before a playbook's own. |
| `machine_models` | `Array(String)` | The models usable on the machine's own login, as id patterns; empty both when no list is set and when the list is empty (SHOW DEFAULTS tells them apart). |

## SHOW SESSIONS

cpb lists the live Claude Code sessions of its playbooks. A session is
resumed through its playbook, with Claude Code's own `--resume` or
`--continue` on the launcher or `cpb run <name>`, and cpb guards that
launch.

```
SHOW SESSIONS [FOR PLAYBOOK <name>] [--json]
SELECT … FROM SESSIONS
```

**Where it comes from.** Claude Code keeps a file for each of its live
processes, `<config dir>/sessions/<pid>.json`, and removes it on exit.
- **Which dirs.** cpb reads those files in the config dirs it knows: every
  playbook, and every plain directory in `.state/dirs.toml`. If that
  registry cannot be read, the statement fails rather than answer without
  its directories. A playbook whose manifest cannot be read is left out
  and named on stderr, with exit 1 (*Unreadable manifests*).
- **Live.** A session is live when its pid is alive **and** the process
  started when the file says. On Linux that is `/proc/<pid>/stat`'s
  starttime; elsewhere, `ps`'s lstart read in UTC. So a pid that was reused
  since does not count. A live pid whose file records no start time cannot
  be confirmed: it is listed, and a `--resume` of it is refused.
- **Kinds.** Kinds other than `interactive` and `bg` are not listed; a
  daemon's spare workers write no file.
- **Nothing else is read**, except cpb's own launch records (below). cpb
  reads no process's environment, runs no daemon, and never writes, deletes
  or renames anything under `sessions/`: a stale file is Claude Code's
  business.
- **The format is Claude Code's.** It is undocumented, observed on 2.1.233
  (Linux) and 2.1.282–2.1.283 (macOS), and read defensively: a file that
  does not decode is skipped, and a dir without `sessions/` has no live
  session.

**Which account** (since v4.8.0). Claude Code's session file does not say
which account a session runs on, so a host launch (`cpb run`, a launcher,
`cpb start`) writes it down itself: once the process it starts is running,
cpb writes `<playbooks root>/.state/launches/<launch id>.json` (mode `0600`,
in a directory of mode `0700`; a random id made before claude starts, which
the usage step is given) and removes it when the launch returns.
- **The record.** One JSON object: `v` (1), `pid` and `proc_start` (the
  process cpb started and its start time, read as for *Live*), `playbook`
  (a directory for `cpb start`), `config_dir`, `account` (the account the
  launch runs on: a stored account's name, `machine`, or a layer route's
  `env:<set>`, `block:<playbook>` or `flags:<host>`), `why` (the reason
  EXPLAIN gives), `key` (whose allowance it draws on: the account, or `machine`, or
  `playbook:<name>` for an isolated playbook's own login), `launch_id`,
  `launched_at`, `labels` (the launch labels, since v4.9.0), and after an
  account failover, `switches` (each `from`, `to`, `at`, `window`,
  `resets_at`, `context_tokens`, `outcome`). No credential, no reference,
  nothing from the environment. A record whose labels cpb would refuse is
  not read.
- **Matching.** A session gets the account of the record of its own pid,
  or else of its parent's pid (a secret helper that starts claude as its
  child), and only when that process started when the record says, so a
  reused pid never borrows another launch's account. The parent's pid is
  read in the same pass as the start time (`/proc/<pid>/stat` on Linux,
  `ps` elsewhere). A session whose file records no start time is not
  confirmed to be the process now on its pid (*Live*), so it has none
  either. A session cpb did not launch (plain `claude`, a cpb before
  v4.8.0, a sandbox, whose sessions are not listed anyway) has none.
- **Clean-up.** A record that cannot be written costs the launch a warning
  on stderr, never the session. A launch removes the records of processes
  no longer alive (a launch killed outright cannot remove its own); a reader
  skips any record it cannot read, of another version, or whose pid differs
  from its file's name.

**Stopped at a limit** (since v4.8.0). When a session hits a usage limit,
Claude Code writes an assistant line in its transcript with
`isApiErrorMessage: true`, `error: "rate_limit"` and `quotaLimits`
(`status: "rejected"`, `rateLimitType`: `five_hour`, `seven_day` or
another window, `resetsAt` in epoch seconds). A session is at a limit while
the last assistant line of its transcript's last 256 KiB is that line and
`resetsAt` has not passed; an answer after it, or any other assistant line
whatever its shape, ends it. The line is undocumented (observed on 2.1.240 to 2.1.322) and read
defensively: a missing part, a value of another type, a window that is not
a lowercase name, or a time in milliseconds is no limit, never an error.
- **What it marks.** `at_limit` marks a session whose own turn was refused.
  A session that has not tried since its account hit the limit is not
  marked: Claude Code then writes nothing in its transcript (seen on 2.1.322:
  a session that sent nothing already knows its account is at the limit,
  and a request made outside the conversation leaves no assistant line), so
  its status stays Claude Code's own even when its screen shows the limit.

**`SHOW SESSIONS`** prints the live sessions, newest first: one line each
(`PLAYBOOK ACCOUNT PID TTY KIND STATUS AGE ACTIVE MODEL SESSION CWD LABELS`).
`ACCOUNT` is `-` for none; `STATUS` reads `limit 5h`, `limit 7d` (or
`limit <window>`) while the session is at a limit, and Claude Code's own
status otherwise. `SESSION` is the session's id. `LABELS`, last, is its
labels (*Session labels*): `launch k=v, …; session k=v, …`, each source left
out when it has none, `-` for none.
- `FOR PLAYBOOK` limits it to one playbook, and an unknown name is refused.
- **`--json`** is an array of objects:

| Field | Type | From |
|---|---|---|
| `playbook` | string | the playbook's name; a plain directory's path |
| `config_dir` | string | the config dir |
| `pid` | number | the session file |
| `session_id` | string | the session file |
| `cwd` | string | the session file |
| `kind` | `"interactive"` or `"bg"` | the session file |
| `status`, `name`, `claude_version` | string or null | the session file, passed through |
| `started_at` | RFC 3339, UTC | the session file |
| `last_active` | RFC 3339, UTC, or null | the transcript's modification time; null before the first message |
| `model` | string or null | the transcript's last assistant message, read from its last 256 KiB |
| `launcher` | string or null | the playbook's launcher, as SHOW PLAYBOOK reports it (null for a plain directory) |
| `resume` | string | `cd '<cwd>' && <launcher> --resume <id>`: the command that resumes this session from any folder once it ends (see below) |
| `tty` | string or null | the process's controlling terminal (`pts/3`, `ttys012`), null for none (a `bg` session). It is read in the same pass as the start time: `/proc/<pid>/stat`'s tty_nr on Linux, `ps`'s tty elsewhere |
| `account` | string or null | the launch record (since v4.8.0); null for a session cpb did not launch |
| `at_limit` | object or null | the transcript (since v4.8.0): `{"window": "seven_day", "resets_at": "<RFC 3339, UTC>"}` while the session is at a limit, else null |
| `account_at_limit` | object or null | the latest figure of the session's allowance (since v4.8.0, *SHOW USAGE*): the same shape, while a window of it is at 100 or more and has not reset; set even when the session itself has not tried since. `STATUS` reads `account limit 7d` when only this is set |
| `labels` | object or null | the launch record and the session's labels file (since v4.9.0, *Session labels*): `{"launch": {...}, "session": {...}}`, each left out when it has none; null when both are empty |
| `worktree` | object or null | `{"path": "<folder>", "branch": "<branch>"}` (since v4.13.0): the linked git worktree the session works in, `branch` null when its HEAD names none. It is the first in a worktree of the folders the transcript's last 256 KiB name, the latest first, then `cwd`: a session started in the main checkout often works in a worktree. Read from git's `.git` and `HEAD` files; cpb runs no git. A worktree the session reaches only by paths, never as its folder, is not known (null) |

A session's transcript is
`<config dir>/projects/<cwd, each character outside [A-Za-z0-9] as ->/<id>.jsonl`,
counted as Claude Code counts them: one `-` per character, two for one
outside the Basic Multilingual Plane.
If that path is missing, cpb looks under every project directory.

**`SELECT … FROM SESSIONS`** has the same rows. ClickHouse reads
`started_at` and `last_active` as `DateTime64(3, 'UTC')`, and `at_limit`,
`account_at_limit`, `labels` and `worktree` as `JSON`.

**Resuming.** There is no resume statement. `<launcher> --resume <id>`,
`--continue`, or `cpb run <name> --resume …` hand Claude Code's own flags to
claude under the playbook's config dir, with everything a launch has: env
sets, variables, secret references, the login and the exit line. Before
claude starts, cpb checks:
- **`--resume <id>`** (`-r <id>`, `--resume=<id>`) is refused when `<id>`
  is live in any config dir cpb knows, and nothing is launched. Two
  processes on one session id corrupt it, which is the `claude --continue`
  hazard. A session cpb cannot confirm is refused too: one recorded in
  another pid domain (a sandbox, a container, another host), or a live pid
  with no recorded start time. On Linux a session is this machine's when its
  file names this machine's id and pid namespace, as Claude Code writes them
  (`linux:<machine id>:pid:[<n>]`; since v4.13.0), or `linux` alone, as
  older versions did. A machine with no `/etc/machine-id` (many containers)
  names itself in none: another one like it writes the same, so its sessions
  cannot be told apart and are refused as another machine's. There is no `--force`. The refusal names the
  playbook, the pid, the folder the session runs in and its name, so the
  terminal running it can be found, and the ways on: close that one; open
  a copy of it under a new id, `<launcher> --resume <id> --fork-session`
  (with `cd '<folder>' &&` in front from another folder; none is offered
  for a session in another pid domain, whose folder is that machine's); or
  pick another session, `<launcher> --resume`.
- **The playbook** (since v4.4.0). When the playbook holds no transcript of `<id>` and
  another config dir cpb knows does, the launch is refused, naming the
  one that holds it and the command that resumes it there, with the `cd`
  in front when the session ran in another folder: `session <id> is not
  playbook <a>'s: it is playbook <b>'s, … Resume it there: <command>`.
  Claude Code would only say it found no conversation.
- **The account.** Every command these refusals and the exit line name
  keeps the launch's `--account`: `cpb run --account <account> <playbook>
  --resume <id>`, or `<launcher> --account <account> --resume <id>`. A
  command for another playbook than the launch's keeps it only when that
  playbook may run on the account (its `USE ACCOUNT` list, the account's
  `access`); otherwise the command goes without it, followed by `(without
  --account <account>, which playbook <name> cannot run on: <reason>)`. A
  plain directory's command never has one.
- **The folder.** Claude Code looks a session up by the folder it ran in.
  When `<id>`'s transcript sits under another folder's project directory,
  the launch is refused with the command that resumes it, `cd '<folder>' &&
  <launcher> --resume <id>`. The folder is the transcript's last `cwd`, or
  its first when the tail holds none. A transcript that records neither is
  left to claude.
- **`--continue`** (`-c`) is refused when the newest transcript of this
  folder, in this playbook, belongs to a live session.
- **Not checked.** `--fork-session` beside either flag starts a new id.
  `--resume` with no id, or with a search term (a value that is not a
  UUID), opens Claude Code's picker; of several `--resume`, the last counts.
  An id cpb finds no transcript of, in any config dir it knows, is left to
  claude, which says so.
- **Sandboxed launches** hand the flags to the claude inside the sandbox.
  Its sessions live there, out of cpb's sight, so the launch prints a note
  instead of checking, and `SHOW SESSIONS` lists only what the host's
  config dirs hold.
- **A plain directory's session** resumes with `CLAUDE_CONFIG_DIR='<dir>'
  claude --resume <id>` from its folder. `SHOW SESSIONS` prints it with the
  `cd` in front, as for a playbook.

**The exit line.** After `claude` exits under `cpb run` or a launcher, cpb
prints one line on stderr:
```
Resume this playbook's session with: kd --resume bfb2d226-403f-46da-8216-e39b2a71dae9
```
- **When.** Only when stderr is a terminal, the launch was local, and
  claude was interactive (no `-p` / `--print`).
- **Which session.** The id is the newest transcript written during the
  launch that no other live process holds.
- **Why.** Claude Code's own `claude --resume` line still prints. It would
  open the session under `~/.claude`, not the playbook's config dir, which
  is why this line exists.
- The exit code is claude's.

No word is reserved: `SESSIONS` and `FOR` still name playbooks and env
sets.

## Session labels

(Since v4.9.0.) A session carries short `key=value` labels, from two
sources kept apart:

- **Launch labels** are the user's own, fixed at launch: `--label KEY=VALUE`
  on `cpb run`, a launcher or `cpb start` (repeatable; a later one for a key
  wins). They go in the launch record, and every launch cpb rebuilds from
  that launch carries them, like `--env`: the failover relaunch and the way
  back, the by-hand line, a sandbox host. They are checked, each and
  together, before anything starts, and before a launch is forwarded to a
  sandbox host, so a refused one is neither printed nor handed to ssh. A
  launch in a local sandbox takes them and records nothing, as it records
  no account.
- **Launch labels from the environment** (`label_vars`): the exact names of
  environment variables whose values a launch copies into launch labels,
  each as `env.<name in lower case>`:

```
cpb "ALTER DEFAULTS SET label_vars = ['TERM_PROGRAM']"          # every launch
cpb "ALTER PLAYBOOK reviewer SET label_vars = ['HC_TERMINAL_ID']" # this playbook's, after DEFAULTS'
```

  - **Only names listed.** A name is a variable's exact name (letters,
    digits and `_`, not starting with a digit, at most 28 characters): no
    pattern, no prefix, no "all". At most 8 in each list, none twice in any
    case. Each entry is taken as written: one with spaces around it, or an
    empty one, is refused, never trimmed or dropped. Refused when the list
    is set, whatever the value:
    - cpb's own (`CPB_*`, `CLAUDE_CONFIG_DIR`) and an account's variables;
    - a name that may hold a credential: one *Secrets* masks (`TOKEN`,
      `SECRET`, `PASSWORD`, `AUTH`, a `*KEY` segment and the rest), any name
      holding `KEY`, `COOKIE`, `WEBHOOK`, `DSN`, `SALT` or `SIGNING`, or
      with a `SESSION` segment, and a name shaped like a credential (a key
      id);
    - a name whose value says who or where someone is, whatever the value:
      `USER`, `LOGNAME`, `USERNAME`, `HOSTNAME`, `HOST`, `GIT_AUTHOR_NAME`,
      `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_COMMITTER_EMAIL`,
      `GITHUB_ACTOR`.
    An entry that is not a variable's name, or is shaped like a credential,
    is named by its length only, in a refusal and wherever a stored list is
    shown (a file edited by hand): `<an entry of 29 characters>`. Another
    name a statement would refuse, in a file edited by hand, is shown as
    left out where `SHOW PLAYBOOK` and `SHOW DEFAULTS` list the labels
    (`USER (refused name, left out)`), as `EXPLAIN` shows it: a launch
    gives it no label.
  - **Read once per run,** where the launch runs, from the environment cpb
    itself was started with, before any layer: DEFAULTS' names, then the
    playbook's that DEFAULTS does not list. A `--label` of the same key
    wins. A plain directory (`cpb start`) takes DEFAULTS' only. The failover
    relaunch and the way back carry the launch's labels: they read neither
    `label_vars` nor the environment again.
  - **Each value is checked as any label is,** with its key `env.<name>`,
    and more, since nobody typed it: a URL of any scheme, a path (a word
    starting with `/`, `~` or `\` anywhere in the value, the words split at
    spaces and at `=:,;"'()[]<>|`: `/home/user`, `dir=/srv/app`,
    `C:\Users\…`; `feature/x` and `HEAD~1` are not paths) and an IPv4 or
    IPv6 address are refused too. A label typed with `--label` keeps the
    label rules alone. A variable that is
    unset or empty is left out and says nothing. A refused value, a label
    over the caps and a name no statement would set (a file edited by
    hand) are left out, and the launch says so in one line on stderr, by
    key and the kind of refusal, never a value:
    `cpb: label_vars left out: env.hc_terminal_id (the value is a URL)`.
  - **Install-local,** as `failover` is: `CREATE … FROM` ignores a source
    manifest's `label_vars` with a note, `cpb update` keeps the installed
    one, and a played recipe may not set it.
  - `SHOW PLAYBOOK` and `SHOW DEFAULTS` show it (`label_vars` in `--json`),
    `SHOW CREATE` writes it back, and `SELECT` has a `label_vars` column in
    `PLAYBOOKS` and `DEFAULTS`. `EXPLAIN PLAYBOOK` says what a launch from
    here would do with each name, read from this environment (`Labels from
    the environment: TERM_PROGRAM as env.term_program, GIT_BRANCH as
    env.git_branch (unset, left out)`; `--json` `label_vars`, one object
    per name: `name`, `label`, `state` (`copied`, `unset`, `empty`,
    `refused name`, `refused value`, `over the caps`) and, for a refused
    value, `why`, its kind), never a value.
- **Session labels** are claims made from inside a live session, by a hook
  (a `SessionStart` hook setting `task=<name>`) or a tool:

```
cpb session label task=review-auth 'name=fixing ci'
cpb session label --unset name
cpb session label --list [--json]          # key=value lines; --json: {"session_id", "labels"}
cpb session label --session <id> task=x    # outside any session: a live session by its id
```

  - **Which session.** The first ancestor of the calling process, at most 8
    up, whose Claude Code session file, in a config directory cpb knows,
    names it and records the start time that process has (*Live*). A claude
    started without cpb in a playbook's directory (`CLAUDE_CONFIG_DIR` set
    to it) counts too, as `SHOW SESSIONS` lists it. The ancestry is read
    from one process table per call.
    Inside a session cpb launched, `--session` may name only that session:
    another is refused. Outside any session, `--session <id>` names a live
    session, one confirmed live: not one recorded in another pid domain, nor
    one whose file records no start time.
  - **Exit codes.** 0 done; 1 refused, an unknown or unconfirmed
    `--session` id included; 3 not in a session of a playbook (a registry
    cpb cannot read included), so a hook can ignore exactly that.
  - **Kept** in `<playbooks root>/.state/usage/labels/<session id>.json`
    (mode `0600`), written whole under the session's lock, which a writer
    waits at most 400 ms for before it is refused (another label write of
    the session is in progress). The file goes when its last label does,
    and is swept with the usage files nobody wrote for 30 days, unless its
    session is still running. A session counts as running unless it is
    known to be over: its process is alive and started when its session
    file says, or cpb cannot tell (a session file with no start time on a
    live pid, a session in another process domain such as a sandbox), so
    a label is never swept from a session that may still run.
  - **Not a boundary.** Labels are not a boundary between processes of
    one user: any of them can write a session's labels file, and outside a
    session `cpb session label --session <id>` labels any live session.
    They say what a session is for; they decide nothing.
  - **The playbooks root.** A launch whose root came from `--playbooks-dir`
    sets `CPB_PLAYBOOKS_DIR` (absolute) in the session, replacing one it
    inherited (the flag outranks it), so a cpb inside it reads and writes
    the same root. With the root from the environment or the default,
    nothing is added.

**What a label is.** A key is `a-z`, `0-9`, `.`, `_` and `-`, starting with
a letter or a digit, at most 32 characters. A value is one line of plain
visible text: valid UTF-8, not empty (`k=` is refused; `--unset k` removes
a label), at most 200 bytes. At most 16 labels per source, 4 KiB together
(launch labels over the caps refuse the launch before anything starts).
Refused, with a message that names a valid key and never a value (an
invalid key is not echoed either, only its length: a value may stand where
the key goes):
- a character that is not plain visible text: a control or format
  character (Unicode Cc and Cf: zero-width spaces and joiners, the soft
  hyphen, the byte-order mark, direction marks and isolates, the tag
  characters U+E0000 to U+E007F), a line or paragraph separator (Zl, Zp),
  a private-use character (Co), a variation selector (U+FE00 to U+FE0F,
  U+E0100 to U+E01EF), the combining grapheme joiner (U+034F), the Hangul
  fillers (U+115F, U+1160, U+3164, U+FFA0) and U+180B to U+180F. So an
  emoji joined into a sequence, or one with a variation selector, is
  refused; a single emoji is plain text;
- a value shaped like an e-mail address;
- a credential, judged on key and value together as `cpb ask` judges a
  request: a key that names a secret with any value other than a number,
  `true`, `false`, a reference (`keychain:x`) or a placeholder (`...`,
  `<x>`) (`password=…`, `token=…`, `api_key=…`,
  `secret=…`, `auth=Bearer …`; also `key=main`, since `key` names one), a
  value shaped like a token, a URL with a password, or a long key-shaped
  word. A long run after a key that names a hash is a hash, so
  `commit=<40 hex>` is accepted.

A label is printed on shared screens and written to the usage log, so
nothing goes in one that does not belong there: no secret, no login
identity, no home path, host name, address or repository URL with a
credential, no prompt text. cpb refuses what it can recognise (above); the
rest is for whoever sets the label. A label is taken from the environment
only through `label_vars`, for the names listed there. A labels file or a launch record holding a label cpb would
refuse, or of another shape, is not read.

**Where they show.** The status line's `cpb` key (`labels`; *The usage
step*), SHOW SESSIONS (`labels` in `--json`, the last `LABELS` column of
the table, a `labels` column in `SELECT … FROM SESSIONS`), and the usage
log (`launch_labels`, `session_labels`).

## SHOW USAGE

(Since v4.8.0.) How much of each allowance is used, from what the usage step
(*The usage step*) recorded: one row per real login, so nobody is surprised
by a usage limit.

```
SHOW USAGE [FOR ACCOUNT <name>] [--json]
SELECT … FROM USAGE
```

- **Rows.** One per allowance: every stored account with a credential of
  its own, the machine's login (`machine`) and an isolated playbook's own
  login (`playbook:<name>`) once a session used them, and a layer route a
  session reported for. Allowances of one identity are one row: an
  account's `identity` label, or for a login the e-mail its `.claude.json`
  records, read when the statement runs. The row lists every account and
  playbook that draws on it. `FOR ACCOUNT` keeps the rows an account feeds.
- **Figures.** The newest figure any session of the row reported:
  `five_hour` and `seven_day` with `used_percentage`, `left_percentage`
  (100 minus used), `resets_at`, and `reset` once that time has passed (the
  figure stays); `spend_limit` behind a gateway, as Claude Code reports it.
- **State.** `reported`, `not_seen` (a Claude login or token no session has
  reported for yet), or `not_reported` (a credential whose provider reports
  none: a gateway, an API key, a cloud). The table prints `not seen` and
  `not reported`, never 0.
- **Sessions.** `live_sessions`, and `sessions_at_limit` (their own turn
  refused; *SHOW SESSIONS*).
- **Human form**: `ACCOUNT SESSIONS AT LIMIT 5H USED 5H RESETS 7D USED 7D
  RESETS SEEN`, an account's other names in parentheses.
- **`--json`**: an array of `{account, accounts, identity, playbooks,
  live_sessions, sessions_at_limit, state, five_hour, seven_day,
  spend_limit, seen_at, seen_by: {session_id, playbook}}`.

**Files.** `<playbooks root>/.state/usage/` (mode `0700`, files `0600`):
- `sessions/<YYYY-MM>/<session id>.jsonl`, one per session under the month
  of its first line, append-only: one JSON object per line, version 1, each
  describing itself: `v`, `at`, `session_id`, `config_dir`, `playbook`,
  `account`, `key`, `claude_version`, `session_name`, `model`,
  `effort`, `fast_mode`, `thinking`, `rate_limits` (whole), `cost` (whole),
  `context_window` (its sizes, totals and percentages), `prompt_cache` (its
  counts), `project_dir`, `repo`, `git_worktree`, `agent`, and
  `launch_labels` and `session_labels` (since v4.9.0) when the session has
  them. Left out: paths
  the others make redundant, the prompt id, UI state, cache diagnostics.
  A string is cut at 512 bytes; an object over 2 KiB is left out.
  No identity: SHOW USAGE reads it when it runs (*Rows*).
- At 1 MiB a session's file becomes `<id>.1.jsonl` (one older generation).
- `accounts/<hash of the key>.json`: the latest figure per allowance,
  replaced whole, written only when a session's figures differ from its
  own line before (a session re-rendering an old figure never replaces a
  newer one). A stored window is kept over the new figure's only when the
  new window had already reset when it was seen and the stored one resets
  later, or, for a session's first figures (which may be ones Claude Code
  had from before the session's first answer), when both reset at the
  same time and the stored use is higher; a session's later figures stand
  as they are. A session moved to another allowance (account failover
  keeps its id) starts over there: its first line on the new allowance
  holds first figures, unless they are the very figures of its line
  before, on the old allowance, which Claude Code shows until its first
  answer on the new one: those are no figures for either allowance, and
  the figures that follow them are the session's later figures on the new
  allowance, which stand as they are. It is read only from the file its
  key's hash names, never
  one seen later than now, with each name checked as a launch writes it,
  use bounded to 0-1000% and a reset to its seen time plus the window's
  length. A stored figure that claims a seen time more than a minute
  later than now is replaced by the next real one. `DROP
  ACCOUNT`, and a change of an account's provider, address or credential,
  remove the account's figure.
- `labels/<session id>.json`: a session's labels (*Session labels*).
- A launch removes files nobody wrote for 30 days. cpb neither writes nor
  sweeps through a symbolic link under `.state/usage/`.

## playbook.cpb: SHOW CREATE and APPLY

Two senses of "playbook", kept apart:

- **`PLAYBOOK`**, an *installed playbook*: a Claude Code config directory cpb manages.
- **a playbook file**, also *a playbook script* or *the agent's playbook*: a `.cpb` file of statements, conventionally `playbook.cpb`, that `APPLY` runs. `APPLY` accepts any file name.

A **playbook file** (conventionally `playbook.cpb`) is plain text holding cpb
statements: the same grammar as the command line, without the `cpb` prefix.
It describes a machine's setup: env sets, accounts, DEFAULTS, playbooks and
their wiring. It is the script beside the database, never inside it: the manifest holds state, the file holds the recipe. It belongs in dotfiles or a
devbox project, and moving a setup to another machine is one command.

```
-- playbook.cpb, from: cpb SHOW CREATE ALL > playbook.cpb

CREATE OR REPLACE ENV claude-default
  BLOCK HTTP_PROXY;

CREATE OR REPLACE ENV tracing
  DESCRIPTION 'Error reporting'
  SET SENTRY_DSN FROM 'keychain:sentry-dsn';

CREATE OR REPLACE ACCOUNT router
  SET provider = 'gateway', base_url = 'http://localhost:8080/v1', auth_token FROM 'keychain:router-token', model = 'glm-5.3', description = 'GLM via a local router';

ALTER DEFAULTS
  USE ENV claude-default;

CREATE OR ALTER PLAYBOOK work
  FROM https://github.com/example/work-playbook
  BRANCH v1.2.0
  SET launcher = 'w', login = 'isolated', global_instructions = 'excluded'
  RESET sandbox, model, agent, statusline, model_picker.mode, model_picker_defaults, failover, label_vars
  USE ENV tracing
  USE ACCOUNT router;

ALTER PLAYBOOK work
  SET VAR MAX_THINKING_TOKENS=8000;
```

File rules:

- **Only write statements** (`CREATE`, `ALTER`, `DROP`), and the directives
  `INCLUDE` and `USE PLAYBOOK` (see "Targets"). A read is refused.
- **`;` ends a statement**, newlines are whitespace, and `-- ` (two dashes
  and a space, or at the end of a line, as in MySQL) starts a comment, so a
  word such as `--dry-run` stays a word.
  On the command line no `;` is needed.
- **No secret values.** Secrets appear only as `FROM '<ref>'`. `SHOW CREATE`
  never prints a credential-looking literal: it writes it as a commented-out
  line with the value masked, `-- SET VAR K=<masked> AS PLAINTEXT`, followed
  by the statement that fixes it (`ALTER ENV <set> SET K FROM '<ref>'`, or
  `ALTER PLAYBOOK <name> SET VAR K FROM '<ref>'`), and exits
  non-zero, unless `--skip-secrets` is given. Plain text never travels in a
  playbook file.
- **Idempotent and exact.** `SHOW CREATE` emits only idempotent forms
  (`CREATE OR REPLACE ENV`, `CREATE OR ALTER PLAYBOOK … SET … RESET …`,
  which converges, `USE ENV` with the full list, `''` for none), so applying
  a file twice changes nothing the second time, and a playbook's properties
  and env list come back exactly as written. Collections stay additive.
  One exception keeps a value safe: an env set with a withheld literal is
  written as `CREATE ENV IF NOT EXISTS <set>;` and `ALTER ENV <set> …;`
  (the clauses it has; none, no `ALTER`), with a comment saying so, because
  `CREATE OR REPLACE` would rebuild the set without the withheld value and
  delete it. Applying such a file keeps the stored value and adds the
  clauses; a key added to the set since is not removed, and on a machine
  without the set the withheld key is simply absent.
- **Machine-specific parts stay explicit.** `LINK <dir>` and the sandbox are
  emitted as they are; a `LINK` path missing on the target fails validation.
- `SHOW CREATE ALL` orders statements: the secret helper first (`APPLY`
  checks each reference against the helper an earlier statement sets), env
  sets by name, accounts by name, `DEFAULTS` (its env sets and its account),
  playbooks by name. An account whose credential is plain text is withheld
  as a comment, like an env set's literal.

`cpb APPLY <file> [<file> ...]`:

1. Parses **every** file and validates every statement: syntax, names, the
   secret helper's check of each reference (against the helper the files
   will have set by then: a file may set the helper and use it in one run),
   and the `DROP PLAYBOOK` confirmation below. If anything in any file fails, nothing is written.
   (A source is fetched only when its `CREATE PLAYBOOK` runs.)
2. Runs the files in the order given, and their statements in order, each
   statement atomic, reporting each as `created`, `changed`, `unchanged` or
   `dropped`, located as `file:line`.
3. **Stops at the first failure** and reports the failing `file:line` and
   how many statements of each file were applied (`a.cpb 3 of 3, b.cpb 1 of
   4`). There is no whole-file rollback: a clone cannot be undone cheaply.
   Because every statement `SHOW CREATE` emits is idempotent, running the
   fixed files again is the recovery.

`--dry-run` does step 1 and reports what step 2 would do, judging each
statement against the files as they are plus what earlier statements, in
any of the files, would have created, set, renamed or dropped.
The dry run refuses what the run would refuse about names: a `RENAME TO`
onto an existing playbook, a launcher another playbook answers to, and a
launcher that cannot be created (see *Launchers*). Names are judged against
the registry the earlier statements leave: a playbook they drop or rename
away claims nothing, and one they create claims its name and launcher. A
dry run reserves nothing; the run checks the names again under the
registry lock.

**A setting set more than once is written once.** A stack of files often
sets one key of one target again: a base recipe, then the child that
overrides it. Before step 2, `APPLY` drops each clause whose key a later
statement for the same target replaces outright, so only the last value is
written. For a list clause (variables, tool rules, sandbox settings), it
drops only the replaced entries.

| Key | Replaced outright by |
|---|---|
| a variable `K` | `SET VAR K=…`, `SET VAR K FROM …`, `BLOCK VAR K`, `UNSET VAR K` |
| a tool rule `R` | `ALLOW TOOL R`, `DENY TOOL R`, `UNSET TOOL R` |
| the model; the agent | `SET` / `RESET model`; `SET` / `RESET agent` |
| the status line; its refresh | `SET statusline.command = '<command>'`, `RESET statusline`; `SET` / `RESET statusline.refresh`, and `statusline.refresh` beside `statusline.command` |
| a sandbox setting `k` (`always` included) | `SET sandbox.k = …`, `RESET sandbox.k`, `RESET sandbox` |
| a property `k` (`login`, `global_instructions`) | `SET k = …`, `RESET k` in an `ALTER`, or in the `SET` list of a `CREATE OR ALTER PLAYBOOK` whose playbook exists before the run (it applies as an `ALTER` would); a `CREATE` that creates is never dropped from |
| the env sets | `USE ENV` |

- **A clause that depends on what it finds** replaces nothing: `SET IF
  UNSET …`, `ADD ENV` and `DROP ENV`. A `SET IF UNSET` is one clause, and is
  dropped only when every key it names is written again later.
- **`CREATE`, `DROP` and `RENAME TO`** of a playbook start its keys afresh,
  except a `CREATE OR ALTER PLAYBOOK` on a playbook that exists before
  the run: its `SET` list folds as an `ALTER`'s.
- **Every other clause is never dropped:** marketplaces, plugins, MCP
  servers, skills, the model picker.
- **The report.** A statement left with nothing to write is reported
  `unchanged`. The run and the plan name what was dropped and where it is set
  again (`overridden: SET model (set again at dev.cpb:3)`). `--dry-run
  --json` lists the same in the statement's `overridden`. Values are never
  shown.
- **The effect:** a stack converges. Applying it again reports `0 changed`,
  and the live configuration never holds a value that a later file replaces.

**Source drift is a warning, never an error**. When
`CREATE PLAYBOOK IF NOT EXISTS x FROM <source> [BRANCH b] [SUBDIR d]` (or
`CREATE OR ALTER PLAYBOOK x FROM …`) meets an existing `x` whose recorded
source, branch or subdirectory differs, `APPLY` reports `PLAYBOOK x exists;
source differs (installed <…>, file says <…>)` and changes no source (an
`OR ALTER`'s `SET` list still applies); `--dry-run` shows it
too, and the summary counts the warnings. The exit code stays 0 when that is the only issue: moving an
install to another source is `DROP PLAYBOOK` and `CREATE PLAYBOOK`, a
deliberate step.

**A file never consents to `DROP PLAYBOOK`**. It is the
one irreversible statement: it deletes the install directory, with
everything the playbook keeps there (its `data/`, for one that has some). So `APPLY <file>`
refuses at validation, writing nothing, when any of its files contains a
`DROP PLAYBOOK`, and lists each one as `file:line`, unless `--yes` is given;
`--yes` covers the drops in all of them.
`--dry-run` shows the drops, and what each would delete, without `--yes`.
`SHOW CREATE` never emits `DROP PLAYBOOK`, so a drop in a file is always
hand-written, which is exactly when a second confirmation is worth it.
`DROP ENV` and the `DROP ENV` clause only detach or delete an env set file
and need no `--yes`.

### APPLY --dry-run --json

`cpb APPLY <file> … [TO <target>] --dry-run
--json` prints the plan as **one JSON object on stdout**, in every case,
refusals included. It carries `schema: 1`; the release notes name every
change to this shape, and a consumer refuses a schema it does not know. The
verdicts, action types and warning codes are the ones listed below.

`--json` needs `--dry-run`: the JSON form is a plan, and there is no real `APPLY --json`. The human lines of the dry run go to
stderr.

A dry run **creates nothing**: not the store (`CPB_PLAYBOOKS_DIR`),
nothing under it, and no lock file. A store that does not exist yet is
planned as empty.

```
{
  "schema": 1,
  "cpb_version": "v4.0.0",
  "files": ["/abs/main.cpb", "/abs/base.cpb"],
  "target": {"kind": "playbook", "name": "fresh"},
  "ok": true,
  "error": null,
  "warnings": [{"code": "use_playbook_overridden", "file": "/abs/main.cpb", "line": 2,
                "message": "USE PLAYBOOK other is ignored: TO fresh sets the target"}],
  "statements": [
    {"file": "/abs/main.cpb", "line": 3, "statement": "ALTER PLAYBOOK fresh",
     "verb": "ALTER", "object": "PLAYBOOK", "target": {"kind": "playbook", "name": "fresh"},
     "recipe": true, "implicit": false, "verdict": "changed", "reason": null, "warnings": [],
     "actions": [
       {"type": "command", "argv": ["claude", "plugin", "marketplace", "add", "/abs/mkt", "--scope", "user"],
        "env": {"CLAUDE_CONFIG_DIR": "/abs/.claude-playbooks/fresh"}, "network": false}
     ]}
  ],
  "summary": {"created": 0, "changed": 1, "unchanged": 0, "dropped": 0, "refused": 0, "warnings": 1}
}
```

- **`files`**: the files run, resolved (symlinks followed), in load order, included files too.
- **`target`**: `TO`'s target, or `null` without `TO`.
- **`statements[]`**: one per statement run, in order.
  - `file` is the resolved path of the file the statement is in (an included file's own path), and `line` is in that file.
  - `target` is resolved on every statement: `{"kind": "playbook", "name"}`, `{"kind": "dir", "path"}` (TO a plain config directory), `{"kind": "env", "name"}` or `{"kind": "defaults"}`.
  - `recipe` is true when TO or USE PLAYBOOK supplied the name.
  - `implicit` is true for the bare `CREATE PLAYBOOK` a missing target gets; its `file` and `line` are the recipe statement's.
  - `warnings` lists every warning the statement raised, each a warning object (below); empty when there is none.
  - `overridden`, present only when something was dropped from the statement (see *A setting set more than once*), lists each part: `{"clause": "SET model", "by": {"file", "line"}}`. `clause` names the clause and its key, never a value, and `by` locates the statement that sets the key again.
- **Verdicts:** `created`, `changed`, `unchanged`, `dropped`, `refused`.
- **Actions**: what a real run would do beyond the playbook's own manifest and env files, which the verdict covers.
  - Paths are absolute. A `./` source is resolved against its file.
  - `network` is true on an action that fetches.

  | `type` | Fields | |
  |---|---|---|
  | `command` | `argv`, `env`, `refs` (MCP) | a `claude plugin …` or `claude mcp …` run. `env` holds only non-secret variables (`CLAUDE_CONFIG_DIR`). An MCP config carries `${CPB_MCP_…}` placeholders only, and `refs` maps each to its reference. `network` is true for `marketplace add` from git or GitHub, and for `plugin install`. |
  | `skill` | `op` (`link` or `copy`), `name`, `path`, `source` | a skill put in place. `network` is true for a copy from a remote git source. |
  | `fetch` | `source`, `branch`, `subdir`, `to` | `CREATE PLAYBOOK … FROM`: what a real run installs. `network` is false for a local directory. |
  | `backup` | `path`, `to` | TO a plain directory: a file backed up before its first write. |
  | `write` | `path` | TO a plain directory: its `settings.json`. |
  | `delete` | `what` (`playbook` or `skill`), `path`, `bytes` | what a real run removes, with its size on disk. Symlinks are not followed. A replaced skill is a `delete` then a `skill`. |

- **Warning codes:** `use_playbook_overridden` (TO ignores a file's `USE PLAYBOOK`), `source_drift` (an existing playbook's recorded source differs), `marketplace_ref_not_cloneable` (an `ADD MARKETPLACE` git source whose `#<ref>` looks like a commit, 7 to 40 hex characters, which Claude Code will not clone; see "Plugins and the agent"), and `shared_login_link_kept` (`login = 'isolated'` is recorded, but the link to the shared login could not be removed at once; the next launch removes it). A warning is `{"code", "file", "line", "message"}`. The top-level `warnings` are the files' own; each statement's `warnings` lists every warning it raised, one entry each. `summary.warnings` counts them all.
- **No secret value** appears anywhere: references stay references, and a literal credential a file sets is not in the plan.

**Exit codes:**

- `0`: every statement was planned.
- `1`: the files are refused.
  - A statement the dry run refuses ends the list with `"verdict": "refused"` and its `reason`, and later statements are absent.
  - A refusal before any statement runs (a parse error, a missing reference, a refused clause on a plain directory) leaves `statements` empty, with `error: {"file", "line", "message"}`.
- `2`: a usage or internal error: `--json` without `--dry-run`, a missing file, a `TO` that cannot be resolved, an unreadable registry. `error.file` and `error.line` are `null` when no file is at fault.

`ok` is true exactly when the exit code is 0.

### INCLUDE

A playbook file can pull in another, so one machine's file can share a base
with the next:

```
-- playbook.cpb
INCLUDE 'base.cpb';
INCLUDE 'accounts/routers.cpb';
ALTER PLAYBOOK work USE ACCOUNT glm;
```

```
statement := … | INCLUDE '<path>'
```

- **A directive, not a statement about state.** The playbook-file rule "only
  write statements" admits `INCLUDE` besides `CREATE`, `ALTER` and `DROP`;
  every other read stays refused.
- **Local regular files only.** A path is absolute, or relative to the
  directory of the file that includes it. It must name a regular file: a
  URL, a pipe, a device (`/dev/stdin`, `/dev/fd/…`) or a directory is
  refused. A playbook file runs with your authority, so what it pulls
  in must be a file on this machine. A root file that is not itself a
  regular file (a pipe given to `APPLY`) may be applied, but may not
  `INCLUDE` a relative path, which would have nothing to resolve against.
- **Only in playbook files.** `INCLUDE` on the command line is refused;
  `APPLY <file> [<file> ...]` is the command-line form of the same thing.
- **Expanded before anything runs.** Includes are expanded first, and the
  checks `APPLY` makes before writing (parsing, secret references, the
  `DROP PLAYBOOK` confirmation) run over the whole expanded set: an error
  they find anywhere means nothing is written. Execution then follows
  `APPLY`'s rule unchanged (a setting set more than once is written once,
  see *A setting set more than once*): statements in order, each atomic, stopping at
  the first failure with what was applied reported; there is no rollback of
  what ran before. Reports locate each statement as `file:line`.
- **File identity** is the fully resolved path (symlinks resolved, made
  absolute). Two spellings of one file are the same file.
- **A cycle is refused**, naming its chain (`a.cpb -> b.cpb -> a.cpb`).
- **A file reached twice runs once**, at its first occurrence, so a shared
  base included by two files is applied a single time.
- `INCLUDE` is a reserved word. An object whose name is a keyword stays reachable: `SHOW CREATE` quotes such a name, and a quoted keyword is accepted as a new name, so its output applies.

**Secret references and a helper set in the same run.** A playbook file may
set the secret helper and use it: the reference check that runs before
anything is written uses, for each `SET … FROM`, the helper an earlier
`ALTER DEFAULTS SET secret_helper` of the expanded set would configure, and
the configured one otherwise. (The same rule applies to `APPLY` without
`INCLUDE`.)

**Not planned** in playbook files: variables, loops and conditionals. A
playbook file stays a flat list of statements that reads the same every
time; anything more needs your explicit approval first.

### Targets: recipes, USE PLAYBOOK and APPLY … TO

A playbook file can be a **recipe**,
written once and applied to any playbook, or to a plain Claude Code config
directory such as `~/.claude`.

```
-- agent.cpb, a recipe: no playbook named in its statements
INCLUDE 'base.cpb';
ALTER PLAYBOOK
  ADD MARKETPLACE team FROM './team-plugins'
  ADD PLUGIN reviewer@team
  SET agent = 'reviewer'
  ALLOW TOOL 'Bash(git diff *)';
```

```
cpb APPLY agent.cpb TO reviewer-agent          # a playbook (created bare if missing)
cpb APPLY agent.cpb TO '~/.claude'             # a plain config directory
```

### The name is optional

`ALTER PLAYBOOK [<name>] <clause> ...`: when the word after `PLAYBOOK` is a
clause keyword, the statement names no playbook and its **target** is decided
when the file is applied. No new keyword is needed, and nothing is
ambiguous: a name cannot be an unquoted keyword, and a quoted word is always
a name. Only `ALTER PLAYBOOK` may leave the name out; `CREATE` and `DROP`
always name what they create or drop. On the command line a statement always
names its playbook.

### USE PLAYBOOK

`USE PLAYBOOK <name>;` in a playbook file sets the target of the name-less
statements after it, as `USE <db>` does in SQL. It is a directive, like
`INCLUDE`, and appears only in playbook files.

- A later `USE PLAYBOOK` changes the target for the statements after it.
- An included file starts with the including file's target at the point of
  the `INCLUDE`, and a `USE PLAYBOOK` inside it applies to that file and the
  files it includes; the including file's target resumes after the `INCLUDE`.
- **"A file reached twice runs once" is per target, for the statements that
  depend on it.** A file's name-less statements run once per target it is
  reached under; everything else in it (statements that name their object,
  env sets, `DEFAULTS`) runs at its first occurrence only. So a shared file
  that creates an env set and then alters "the" playbook, included for two
  targets, creates the env set once and applies its recipe to both. The
  directives are not statements that run: an `INCLUDE` is followed at every
  occurrence and a `USE PLAYBOOK` takes effect at every occurrence, so a
  shared file reached again for a second target still includes its files and
  switches its target.

### Which target a name-less statement gets

1. `cpb APPLY <file> TO <playbook|dir>`: every name-less statement in the
   files goes to that target, and the files' `USE PLAYBOOK` lines are
   ignored, each named in a warning.
2. Otherwise the `USE PLAYBOOK` in effect at the statement.
3. Otherwise the file is refused when it is validated, before anything is
   written: "this file has name-less statements and no target: add
   `TO <playbook|dir>` or a `USE PLAYBOOK` line".

There is no implicit target: not the current directory, not a default
playbook. `TO .` names the current directory, explicitly. A playbook named by
`TO` or `USE PLAYBOOK` that does not exist is created bare first, as
`CREATE PLAYBOOK <name>` would (its launcher is its name), and the dry run
lists that creation.

**Explicit names are literal.** A statement that names its playbook applies
to that playbook, whatever `TO` says; `TO` only fills the name-less ones. A
reusable recipe therefore names no playbook; a machine's setup
(`SHOW CREATE`'s output) names every one. `SHOW CREATE` writes names.

### TO a plain config directory

`TO '<dir>'` targets a Claude Code config directory, typically one that is
not a playbook, for example `~/.claude`. A target is a directory when it contains `/` or
starts with `~` or `.`; a playbook name never does. The directory must exist;
cpb creates nothing but what the clauses write. **A directory that is a
registered playbook is that playbook:** cpb resolves the path (symlinks
followed) and, when it is a playbook's directory or config directory, applies
with that playbook's semantics and safeguards (its manifest, its launcher,
the refusals on a linked playbook), never the plain-directory rules below.
When the path belongs to more than one registered playbook (several
registrations linked to one directory), the target is refused and the
playbooks are named: `TO <name>` picks one. The rules below are for a
directory no playbook claims.

Only the clauses that are Claude Code's own configuration apply, because
nothing of cpb runs at that directory's launches:

| Allowed | How |
|---|---|
| `ADD / DROP MARKETPLACE`, `ADD / DROP PLUGIN` | `claude plugin …` with `CLAUDE_CONFIG_DIR=<dir>`, as for a playbook |
| `SET / RESET agent`, `ALLOW / DENY / UNSET TOOL`, `SET / RESET statusline`, `SET / RESET model` | the directory's `settings.json`, as for a playbook |
| `ADD / DROP MCP SERVER` without credentials | `claude mcp … --scope user` with `CLAUDE_CONFIG_DIR=<dir>`; a credential needs a reference, which a plain directory cannot resolve, so a server that needs one is refused there |
| `ADD / DROP SKILL` | `<dir>/skills/<name>`; the record lives in cpb's own state, `<playbooks root>/.state/dirs.toml`, keyed by the directory's absolute path, never inside the directory |
| `SET VAR K=V ...` / `UNSET VAR K ...` | the `env` map of the directory's `settings.json` (Claude Code's own per-install variables); a credential-looking literal still needs `AS PLAINTEXT` |

Refused, each with its reason:

- `SET VAR K FROM '<ref>'`, and `VAR` / `HEADER … FROM` on an MCP server: a
  reference is resolved by cpb's launcher, which never runs for that
  directory.
- `BLOCK VAR`: removing a variable at launch is the launcher's job.
- `USE / ADD / DROP ENV`, and `ALTER DEFAULTS`: env sets and `DEFAULTS` are
  layered by the launcher.
- `RENAME TO`, `SET launcher` / `RESET launcher`, `sandbox.<key>`: the directory is not in the
  registry and has no launcher.
- `SET login` / `RESET login`: `isolated_login` is recorded in a
  playbook's manifest, which the directory does not have. `global_instructions` applies:
  it is a key of the directory's `settings.json` (never `~/.claude` itself).

**Safety.** Before its first write to a directory in a run, cpb copies that
directory's `settings.json` to `settings.json.cpb-backup-<YYYY-MM-DD-HH_MM_SS>`
beside it, and `.claude.json` the same way before an MCP change; a skill
change is a write too. Each file is backed up once per run, and a dry run
plans the same single backup. A file that
does not exist yet has nothing to back up: the clause creates it, and the dry
run says which files would be created rather than backed up. Applying to a
directory that is not a playbook asks for confirmation on a terminal, and
`--yes` gives it (as for `DROP PLAYBOOK`); without a terminal and without
`--yes` it is refused before anything is written. `--dry-run` works as it does for a playbook and names the backups it would make.

### The `[apply]` record

An `APPLY` that gives a playbook name-less statements, by `TO` or by `USE
PLAYBOOK`, records it in that playbook, so `cpb update <name>` can apply the
files again and remove what they no longer set (see *`cpb update <name>`*):

- `<playbook>/.apply/recipe.cpb` (mode 0600) holds what those statements
  wrote: the playbook's name-less statements after the fold (*A setting set
  more than once*), name-less again. **It holds references only.** A
  credential-looking literal is kept as `<withheld>`, with its key, and a
  URL's credential as `withheld@`, by the test `SHOW CREATE` withholds with.
- The manifest gains:

  ```toml
  [apply]
  files = ["/home/me/agents/reviewer.cpb"]   # the files named on the command line, fully resolved
  to = true                                   # applied with TO this playbook; absent when USE PLAYBOOK named it
  sha256 = "9c0e…41"                          # of .apply/recipe.cpb
  applied_at = "2026-10-07T12:00:00Z"
  ```

Each such `APPLY` replaces the record. When it names other files, the run
says so: `Note: cpb update <name> now applies <files> again (it applied
<old files>).` Nothing is recorded:

- by `--dry-run`;
- for a statement that names its playbook (a machine's setup, `SHOW
  CREATE`'s output): only a target's name-less statements are recorded;
- for a directory target, which has no manifest;
- for a linked playbook (`CREATE PLAYBOOK … LINK`), whose manifest belongs
  to its target. The run says so;
- for a playbook that updates from a `[play]` or `[source]` record. The run
  says so: `Note: <name> updates from its [source], so this APPLY is not
  recorded for cpb update.`;
- when a file named on the command line is not a regular file (a pipe),
  which cannot be read again. The run says so;
- when the run fails part-way. The record stays as it was.

`SHOW PLAYBOOK` shows the record: `Applied from:`, and `apply` in `--json`.

## Commands

### Authentication preparation

Every launch (`run`, `start`, launcher dispatch) prepares the config directory's authentication before exec, in `auth.PrepareLaunchEnv`. "The config directory" is whatever the launch bound: the playbook's install directory, `start`'s path argument, or a caller-supplied `CPB_CONFIG_DIR` (see *Caller-supplied config directory*). The decision below is identical in every case -- a supplied directory is judged, synced and quarantined exactly as a playbook's own would be, which is what makes it usable as a private state directory. The decision, in order:

1. **Isolation wins.** If the nearest manifest walking up from the config directory has `isolated_login = true`, or `CPB_ISOLATED_LOGIN=true` is set: detach a symlinked `.credentials.json` (the target file survives), sync no account metadata, strip `CLAUDE_CODE_OAUTH_TOKEN` and the plan descriptors (`CLAUDE_CODE_SUBSCRIPTION_TYPE`, `CLAUDE_CODE_RATE_LIMIT_TIER`) from the child environment. A Claude token the launch's account supplies (`claude_token`, a value or a reference) is honoured as the playbook's own token: injected, with the playbook's own login kept out of the run; so is an account that uses no Claude login at all, without a token. **On macOS** (the login lives in the Keychain) a launch whose isolated playbook holds a login of its own -- a grant in its store file (a link to the shared store is not its own; isolation detaches it), a grant set aside, or its Keychain item; a store or Keychain that cannot be read counts as holding one -- stays in place with Claude Code 2.1.225 or newer (since v4.3.2): the token outranks any stored login, and that claude keeps it on a 401 instead of adopting the login, so nothing is set aside. With an older claude, or one whose version cannot be told, the launch is refused before anything changes, and again after the credential sync, so a login that arrives in between is refused too, never stripped, naming where the login is, the version, and the fixes (`claude update`, `cpb run --account <account> <name>` with an account it lists that uses its login, or `/logout` in it). **Elsewhere** the `claudeAiOauth` grant is moved from the store into `.credentials.json.cpb-aside` (mode `0600`) for the run, other keys staying. The launch is refused, never warned about, when the grant cannot be set aside, when the store cannot be read (it may hold one), or when a login is still reachable once it is (a store that is a link to another login, or the machine's own store, which is never moved). Every token run holds `.credentials.json.cpb-run.lock` shared until it returns and records its session's pid in `.credentials.json.cpb-run.pids`, so a session whose cpb was killed alone keeps its run live. The grant goes back into the store when the last such run ends (no lock held, no recorded session alive), merged with whatever the store holds then; each launch of the isolated playbook first puts back a grant no live run holds (one a killed run left). A store holding a grant again by then keeps it, and the one aside is kept as `.credentials.json.cpb-aside-<YYYY-MM-DD-HH_MM_SS>` (with `-<n>` when that name is taken; an archive is never replaced), with one stderr line. Moves are serialised by `.credentials.json.cpb-aside.lock`. A grant set aside counts as the playbook's own login (`SET login = 'shared'` stays refused), and its account state is not purged while it is aside. When the isolated playbook holds no login of its own (no grant in its store) and its block sets no token, the Anthropic account state in its `.claude.json` is removed as well: `oauthAccount`, `cachedGrowthBookFeatures`, `cachedGrowthBookFeaturesAt`, `cachedExperimentFeatures`, `cachedExperimentData`, `passesEligibilityCache`, `cachedExtraUsageDisabledReason`. Rationale: Claude Code enables its claude.ai-hosted tools (Artifact and friends) from those cached flags regardless of `ANTHROPIC_BASE_URL`, so a playbook routed to another backend that once ran as the global account keeps sending them; since Claude Code 2.1.265 the Artifact tool's schema is rejected by at least one such backend (GLM, `400` code `1210`) and every interactive turn fails. A playbook that logs in on its own regenerates the state, so nothing of value is lost; an unreadable `.claude.json` leaves it in place and is reported as an advisory warning. `auth status` shows the pending removal as `no login; stale account state, purged at launch`, judged as the launch will see it: a grant reached only through a symlinked shared store does not count, since isolation detaches that link first (`stale account state, purged at launch (the shared login is detached at launch)`). A store that cannot be read or parsed leaves the state in place with an advisory warning, since it may hold a login. The rewrite keeps the file's owner permissions masked to `0600`, never widening a read-only state file.
2. **Token active?** True when the flattened layers (the launch's account included, last) set `CLAUDE_CODE_OAUTH_TOKEN` to a non-empty value or a reference, else when `~/.config/claude-code/oauth-token` (overridable via `CPB_OAUTH_TOKEN_FILE`) is non-empty; false when the flattened layers block it, regardless of the rest. A token the process environment carries never counts (since v4.2.0): every launch removes it, as it does every variable an account owns.
3. **Token path.** The plan descriptors (`CLAUDE_CODE_SUBSCRIPTION_TYPE`, `CLAUDE_CODE_RATE_LIMIT_TIER`) are appended from the global account's store only when the token IS the machine-global one, read from the token file by this launch, and only for the descriptors the shell did not already export: an explicit export is the pilot's deliberate act and outranks what is inferred from disk (a Team seat needs exactly that, its real `subscriptionType` is not a value the picker accepts). A token the launch's account supplies (`claude_token`, reported as `playbook-token`) belongs to some other account, so the global descriptors are neither appended nor inherited. A token exported in the shell is removed before any of this (step 2) and never decides anything. Then: keep a regular-file store's grant before the quarantine strips it: the machine's own account's grant goes over the machine store when it is newer (as on the no-token path), and any other login, one not confirmed as the machine's account, one with no machine store to compare with, or one that cannot be ordered against the machine store's is copied to `.credentials.json.cpb-own-<YYYY-MM-DD-HH_MM_SS>` with one stderr line (its account state backed up and removed, as on the no-token path); then quarantine the playbook's stored `claudeAiOauth` grant (other keys such as `mcpOAuth` survive; a symlinked store is detached, never written through; the global store is never quarantined — identity is decided with symlinks resolved and `os.SameFile` for the directory and for the credentials file itself, so `start <symlink-to-~/.claude>`, a linked registration of it, or a config directory whose store is the target of a symlinked `~/.claude/.credentials.json` are all recognised as the global store), sync non-secret account metadata into `.claude.json` (whole, by a temporary file renamed over it, or over the file it links to, at its owner permissions) so an interactive start presents as logged in, and inject the token (replacing any inherited entry); the descriptor rule above then applies. Rationale: under token auth Claude Code never refreshes a stored grant, and its 401-recovery path adopts a differing stored `accessToken` over the environment token; an expired stored grant would replace a working token with a dead one.
4. **No-token path.** `SyncCredentials`: the playbook's `.credentials.json` becomes a symlink to the global `~/.claude/.credentials.json`. Where the login lives in that plaintext file (Linux), `/login` in any playbook is visible to all, and Claude Code refreshes the shared grant itself; it writes its store by rename, so a refresh or `/login` in a shared playbook leaves a regular file in place of the link. **On macOS it is different**; each statement below names its source. *Documented* (Claude Code docs, *Credential management*): with `CLAUDE_CONFIG_DIR` set, the macOS Keychain entry is keyed to that directory, and the directory's `.credentials.json` is a fallback used when the Keychain rejects a write. *Issue-level* (public issue [anthropics/claude-code#93051](https://github.com/anthropics/claude-code/issues/93051), Claude Code 2.1.261-2.1.263): the Keychain is read first, and the file only when that read returns nothing; so a shared playbook reads its own item first, and the linked file only seeds a playbook that has no item yet. *Implied, not stated* (the Claude Code docs' troubleshooting page and the 2.1.136 changelog): OAuth refresh tokens rotate, and parallel sessions coordinate renewal only within one config directory. *Observed* (macOS, Claude Code 2.1.322, 2026-11-10): a shared playbook's refresh lands in its own Keychain item, named `Claude Code-credentials-` plus 8 hex digits derived from its config directory, and leaves no file; its `.credentials.json` stays the link. Sync never reads that item. *Not established*: whether rotation invalidates a copy in another directory in every case. A target that is the global directory by identity, or whose store is the global file itself, is left untouched. A regular file in place of the link is judged before the link replaces it. A file with no account grant never overwrites the global store. A grant-bearing file becomes the machine's login when there is none, and is copied over it when it is the machine's own account and newer. Before anything is written, sync compares every candidate for the shared store (on macOS the machine's Keychain item `Claude Code-credentials`, the shared store itself, and such a file of the machine's own account) and writes the one whose grant expires last (`claudeAiOauth.expiresAt`), only when its bytes differ from the store's, through a temporary file in the same directory that is renamed over the store. When it cannot tell which is newest (a value with no expiry, one that does not parse, or two different values with the same expiry), it writes nothing, leaves the playbook's file and account state as they are, and prints one stderr line naming the sources and the reason; when the shared store itself does not parse, the line also says to remove it and what writes it again (the next sync, from the machine's Keychain item when it holds a login). Whatever it decides, a shared store whose mode grants group or others any permission is made `0600` in place: only the mode changes, never the bytes, the file or its time (a store already owner-only is not touched), and a mode that cannot be changed is reported in one stderr line. Sync never writes the Keychain, never truncates the shared store in place, and never replaces a newer login with an older one. The machine's account is the one its state names: `~/.claude.json` (what a raw `claude` keeps) whenever it exists, `~/.claude/.claude.json` (what a launch with `CLAUDE_CONFIG_DIR=~/.claude` keeps) only when it does not; an unreadable `~/.claude.json` is an error, never a fallback, and when both files name an account and the accounts differ, the machine's account is unconfirmed, since either may be stale. Any other login, or one that cannot be confirmed as the machine's account, is set aside: renamed to `.credentials.json.cpb-own-<YYYY-MM-DD-HH_MM_SS>`, its account state backed up to `.claude.json.cpb-backup-<…>` and removed, with one stderr line naming the kept file and `ALTER PLAYBOOK <name> SET login = 'isolated'` as the way to keep that account there. Nothing is deleted.

**The account** (since v4.2.0) is decided before all of this, so a refused launch changes nothing: which account the launch runs on, that no other layer or settings file sets one of its variables, and that a login it does not use can be kept out (see *CREATE / ALTER / DROP ACCOUNT*). Its variables are the launch's last layer, so the steps above see them as they see any layer: a `claude_token` account is the playbook's own token, and an account that uses no Claude login runs the isolated path with the playbook's own login kept out.

**A first start on an account** (since v4.13.0). Claude Code asks questions at an interactive start although the launch brings a credential, and cpb deals with two; `-p`/`--print` runs are never asked and are left alone. On a `claude_token` account it asks for a login method until its onboarding is marked done, so the launch sets `hasCompletedOnboarding` in the config directory's `.claude.json` when the file has no such key; a value that is there stays, and a file that cannot be read or written is a warning. On an `api_key` account it asks once whether to use the key and recommends No, which ends at the login. That answer is the person's, so an unsandboxed launch only prints one line on stderr right before claude starts: which answer runs on the account, or, when only refusals are recorded (`customApiKeyResponses.rejected`), how to be asked again.

Before any of this, a launch refuses while a manifest on the config directory's way up cannot be read, sandboxed or not: it may ask for an isolated login or a sandbox (`<error>. cpb does not launch over a manifest it cannot read: it may ask for an isolated login or a sandbox`). Every preparation failure is advisory (a warning, then launch) except an env set that cannot be resolved, which refuses the launch before step 1, and a login that must be kept out of the run and cannot be (step 1), which refuses it too. Raw `claude` invocations bypass this entirely.

### Caller-supplied config directory

A playbook directory serves two roles at once: it is the playbook's **content** (`CLAUDE.md`, `settings.json`, `hooks/`, `skills/`) and the sink for Claude Code's **state** (`.claude.json`, `sessions/`, `projects/`, `history.jsonl`, `cache/`).

Several sessions that share one playbook's content while each keeps its own state are **already expressible without this**, two ways: run the same playbook from different working directories, which partitions transcripts into `projects/<cwd>/` while sharing settings and login; or install the playbook more than once, which separates everything at the cost of a copy per install. Either is the ordinary answer.

What this variable adds is narrower: a caller may supply a config directory **it built itself**, without registering a playbook for it. That is the case neither of the above covers — a supervisor that composes its own directory (playbook content reached however it likes, state real and local) and wants a playbook launch to bind it. It is a seam for such a consumer, with none in this repository; unset, which is the default, nothing about a launch changes.

```bash
CPB_CONFIG_DIR=/path/to/record  cpb run <name>
CPB_CONFIG_DIR=/path/to/record  <launcher>
```

`run` and launcher dispatch then bind the child's `CLAUDE_CONFIG_DIR` from that value instead of from the install directory. Everything downstream operates on it uniformly -- the authentication decision, credential sync and quarantine, the governing-manifest lookup -- with no special case for where the directory came from. The value is expanded (a leading `~`) and must be **absolute**: the child resolves `CLAUDE_CONFIG_DIR` against its own working directory, so a relative request would name different directories from different places, and resolving it here would hide that (`CPB_CONFIG_DIR "<value>" must be an absolute or ~-prefixed path`). An empty value means unset. Existence is not checked and the directory is **not created**: provisioning it, and any playbook content it must expose, belongs to the caller; cpb binds what it is given and has no opinion about what is inside. A `settings.json` hook command spelled `$CLAUDE_CONFIG_DIR/hooks/...` therefore errors at startup if the supplied directory has no `hooks/` -- the caller's seeding problem, not cpb's.

A **bare inherited `CLAUDE_CONFIG_DIR` is discarded**. The opt-in is deliberately its own variable: a value left exported in a shell would otherwise silently redirect every launcher on the machine, running a playbook's content against an unrelated directory. Keeping the names separate also keeps the two halves distinct -- `CPB_CONFIG_DIR` is what the caller *requests*, `CLAUDE_CONFIG_DIR` is what the child *receives*.

`start` **names its own config directory**, so an override has nothing to override and the path argument wins: the command line outranks the environment. It says so, because the variable is consumed either way and silence would be indistinguishable from having been honoured: `CPB_CONFIG_DIR ignored: start uses the directory you named, <path>` on stderr — printed before a `--sandbox-host` forward as well, since the remote never receives the variable and names the path as given there (resolving it locally would print a directory that is not the one being used) — omitted when the override names that same directory, since then nothing was ignored. A **malformed** override is reported there too (`Warning: <the refusal> (start uses the directory you named, <path>)`) rather than passed over: a caller whose value is wrong should hear about it even on the one launch shape that would not have used it. Both are warnings, not refusals — `start`'s own path is valid and the session runs.

`CPB_CONFIG_DIR` is a **reserved key**, like `CLAUDE_CONFIG_DIR`: a manifest `[env]` block, an env set, `--env` and `--env-file` all refuse it (`CPB_CONFIG_DIR is managed by cpb and cannot be overridden`). Declaring it could never redirect the launch that declares it — the request is read from the process environment before any layer is applied — but it would place the variable in the child's environment, from where it *would* redirect a further launch made inside the session. A key that cannot do the thing it names, yet silently affects the next launch, is refused outright.

**Every name that starts with `CPB_` is a reserved key**, for the same reason, whether cpb reads it today or not: it is a setting of cpb itself, taken from the environment of the person who runs it (`CPB_UPDATE_REPO`, `CPB_CLICKHOUSE`, `CPB_ASK_MODEL`), and never from a layer. A layer that declares one is refused with `<key> is cpb's own, as every name that starts with CPB_, and cannot be declared in a playbook, a recipe or an env set: set it in your own shell`. What your own environment holds reaches the session, unless a layer blocks it: `BLOCK VAR`, an env set's `BLOCK`, `--block` and a stored block list declare nothing, they only leave a variable out, so they may name a `CPB_` variable. The names they refuse are `CLAUDE_CONFIG_DIR`, `CPB_CONFIG_DIR`, `CPB_PLAYBOOKS_DIR`, `CPB_SECRET_HELPER`, `CPB_SECRET_FILE_STORE` and `CPB_SECRET_STORE_*`, whose place in a launch cpb decides. The one `CPB_` family a layer may set is `CPB_MCP_*`, the names `ADD MCP SERVER … FROM '<ref>'` derives and stores in the playbook's own layer. These keys have more to them:

`CPB_SECRET_FILE_STORE` and every `CPB_SECRET_STORE_*` (since v4.7.0) are refused with `<key> is cpb's own secret-store setting and cannot be declared: set CPB_SECRET_FILE_STORE=1 in the environment of the one machine that needs it, never in a playbook`. A launch drops both from the environment of every helper and every launched program, whatever set them, so the file-store opt-in is not passed into a session: a cpb started inside one has none. `CPB_SECRET_HELPER` is reserved too (since v4.7.0), refused with `CPB_SECRET_HELPER is yours to set and cannot be declared in a playbook, a recipe or an env set: set it in your own shell, or use ALTER DEFAULTS SET secret_helper`. It is not dropped: what your own environment holds reaches the session. A settings file's `env` (the playbook's `settings.json`, the working folder's `.claude/settings.json` and `settings.local.json`, `--settings`) that sets a reserved key refuses the launch. A launch never applies a layer's value for a reserved key, nor its block for one of the names a block list refuses (above). `CPB_PLAYBOOKS_DIR` is reserved too (since v4.7.0), refused with `CPB_PLAYBOOKS_DIR is yours to set and cannot be declared in a playbook, a recipe or an env set: set it in your own shell`; like `CPB_SECRET_HELPER` it is not dropped, so what your own environment holds reaches the session. A `.playbook` or env set that already holds a reserved `CPB_` key other than `CPB_CONFIG_DIR` (an earlier release let a layer declare them) still reads, so it can be shown, changed and dropped: in a block list, one of the names a block list refuses has no effect, is not shown, and is gone on the next write, and any other is a block like the rest; as a value or a reference it refuses a launch that would use it, naming the file and the statement that removes it (`ALTER PLAYBOOK <name> UNSET VAR <key>`, `ALTER ENV <name> UNSET <key>`), which takes these names. A file holding `CLAUDE_CONFIG_DIR` or `CPB_CONFIG_DIR` is refused when read, as before.

An MCP server's own variables (`ADD MCP SERVER … VAR`) are not under this rule, `CLAUDE_CONFIG_DIR`, `CPB_CONFIG_DIR` and `CPB_PLAYBOOKS_DIR` included: under their own names they are in that server's entry in Claude Code's config, not in a layer, and reach that server's process only, never the launch or the session's other programs. (A `FROM` reference is kept in the playbook's layer under its derived `CPB_MCP_*` name.)

The override is **consumed**: the same step that binds `CLAUDE_CONFIG_DIR` removes `CPB_CONFIG_DIR`, on every path and whether or not this launch used it. It happens **after** the authentication branch and after every override layer, so a layer that names the key cannot reintroduce it; the reservation above and this binding are the same two-layer arrangement `CLAUDE_CONFIG_DIR` already has, where the binding is what makes the refusal unnecessary to trust. Every other subprocess the tool starts with an explicitly chosen `CLAUDE_CONFIG_DIR` — the declared `[update] migrate` step, the `claude auth status` probe — drops the variable too: that choice is authoritative, and a migration script that called `cpb run` would otherwise be redirected. Left in place it would reach `claude` and every process below, so an agent inside the session running `cpb run <other>` would have that launch redirected into this one's directory -- the wrong playbook writing into the wrong state. Stripping is an omission while building the child's environment array, not a mutation with a matching restore: a process environment is copied at spawn, is private to that process, and dies with it, so no signal, kill or crash can leave it half-done, and the tool cannot alter its parent's environment at all. One consequence worth stating: an override `export`ed interactively persists in that shell for later commands, since nothing can un-export a parent's variable, so every launch from that shell honours it -- the user's explicit request, not a leak.

A **sandboxed launch with an override is refused** (`CPB_CONFIG_DIR and a sandboxed launch together are not supported: a sandbox mounts the config directory, and content reached through symlinks dangles inside it. Launch on the host, or unset CPB_CONFIG_DIR`), for `--sandbox`, `--sandbox-host`, and a manifest's `[sandbox] always = true` alike. The backend mounts directories, so a supplied directory whose playbook content is reached through symlinks -- the shape a caller provisioning its own necessarily produces -- dangles inside, the same failure a shared login's symlinked credentials have. The refusal precedes every backend call.

**A manifest cannot redirect it**: `[env.set] CLAUDE_CONFIG_DIR` is a hard error. A shared playbook repository must never be able to redirect a config directory; only the caller's own environment has that power, which is a different trust model.

### `cpb run [launch-flags] <name> [launch-flags] [claude-flags...]`

Runs Claude Code using the named playbook. Any flags after the name are forwarded to `claude` unchanged, except a leading run of **launch flags**, which add one-off environment layers for this launch only.

```bash
cpb run experiment
cpb run sre
cpb run sre --model claude-opus-5
cpb run --env-set work sre                       # one launch with an env set
cpb run sre --env MAX_THINKING_TOKENS=8000           # flags may also follow the name
cpb run --account work sre                           # one launch on another account it may use
cpb run --env-file ./work.env sre -p "..."
```

**Launch flags** (each repeatable; value as the next argument or after `=`):

| Flag | Layer |
|------|-------|
| `--account NAME` | not a layer: the account this launch runs on (see *Which account a launch runs on*); the last one wins |
| `--failover`, `--no-failover` | not a layer: account failover on or off for this launch, whatever the playbook and DEFAULTS say (see *Account failover*); not both |
| `--label KEY=VALUE` | not a layer: a launch label (see *Session labels*); a later one for a key wins |
| `--env-set NAME` | an existing env set (`<playbooks root>/.env-sets/NAME.toml`); a missing or invalid one refuses the launch |
| `--env KEY=VALUE` | set one variable |
| `--block KEY` | remove one variable |
| `--env-file PATH` | a dotenv-style file: `KEY=VALUE` per line, blank and `#` lines skipped, a leading `export ` tolerated, one pair of matching surrounding quotes stripped, later lines win; every line validated like a manifest entry |

Scanning: launch flags are recognised only as a **leading run**, before the name and again immediately after it; the first argument that is not a launch flag ends the scan and everything from there on is `claude`'s. Through a launcher (`sre --env K=V -p hi`) the same rule applies to the arguments after the command name. Keys and values follow the manifest rules (`CLAUDE_CONFIG_DIR` reserved, valid UTF-8, no NUL). The layers apply on top of the playbook's flattened `[env]` block in command-line order, are resolved against the same env sets, drive the token decision exactly as the block would (on the `machine` account, a one-off `--block CLAUDE_CODE_OAUTH_TOKEN` takes the stored-credentials path for this launch), and are never written to disk. A layer that sets an account's variable refuses the launch (see *Derived at launch*). A malformed launch flag (a `--env` without `=`, a `--block` with one, an invalid key) is refused without echoing what follows the key: it may be a credential.

Equivalent to:
```bash
CLAUDE_CONFIG_DIR=~/.claude-playbooks/<name> claude [claude-flags...]
```

(For a linked playbook, `CLAUDE_CONFIG_DIR` is the directory its link names; see `CREATE PLAYBOOK <name> LINK <dir>`.)

Flag parsing is disabled so arbitrary `claude` flags pass through, with one check: a `--settings` among them (`--settings <file>`, `--settings=<file>`, or inline JSON) that sets an account's variable in its `env` or names an `apiKeyHelper` refuses the launch, as the settings files do (see *Derived at launch*). The global flags `--playbooks-dir` and `--launcher-dir` are extracted from the argument list before forwarding, wherever they stand before a literal `--`, here and for `start`; launch flags are extracted from the leading positions described above.

**Resume guard.** There is no resume command: `--resume` and `--continue` are `claude`'s flags and pass through. Before `claude` starts, a local launch refuses to resume a session that is live, or one that ran in another folder; the rules and messages are in *SHOW SESSIONS*.

**Sandboxed launch (experimental).** Experimental: the sandbox works and is supported in v4, but its flags and `sandbox.*` keys may change or move to a separate runner without the usual notice. With `--sandbox`, the playbook's Claude Code runs inside a Docker Sandbox: a microVM with its own kernel, filesystem, Docker daemon and network stack, driven through the `sbx` CLI (v0.38.0 or newer, installed and logged in by the pilot; `run` refuses with an install hint when it is not on PATH, and surfaces `sbx`'s own "not authenticated" failure). Only what is mounted crosses the boundary: the working directory, the playbook's own root directory (its `CLAUDE_CONFIG_DIR`, so the sandboxed Claude Code reads and writes the same playbook state), the manifest's `[sandbox].mounts`, and `--mount` entries, all at their host absolute paths. The host's `~/.claude`, the rest of the home directory, the shell environment and every other playbook stay outside.

```bash
cpb run --sandbox sre                                  # cwd is the workdir
cpb run --sandbox --workdir ~/proj sre -p "..."
cpb run --sandbox --sandbox-fresh --clone --workdir ~/untrusted-repo sre   # new sandbox on a private clone; host tree untouched
cpb run --sandbox --mount ~/shared-libs:ro sre
cpb run --sandbox --sandbox-fresh sre                  # recreate the sandbox first
```

| Flag | Effect |
|------|--------|
| `--sandbox`, `--sandbox=BACKEND` | launch inside the playbook's sandbox `cpb-<name>` (characters `sbx` does not accept folded to `-`), created on first use (without the shared skills store) and reused afterwards, so tools installed inside and the sandbox's own state persist between launches. `--sandbox=BACKEND` names the backend (`sbx`, the only one; anything else refuses the launch) |
| `--sandbox-host USER@HOST` | run the sandboxed launch on that machine (below); implies `--sandbox` |
| `--no-sandbox` | launch on the host although the manifest says `[sandbox] always = true`; prints `Sandbox off for this launch: playbook "<name>" is always sandboxed by its manifest` on stderr so the override never passes silently. Together with `--sandbox` it is an error. Without `always` there is nothing to override: the flag is accepted, nothing is printed, the launch is an ordinary host launch |
| `--sandbox-fresh` | remove the existing sandbox and create it again before launching |
| `--clone` | at creation, mount the working directory read-only and let the agent work on a private git clone inside the sandbox (`sbx --clone`; its commits are reachable from the host through the `sandbox-cpb-<name>` remote). Creation-time only, as in `sbx`: an existing sandbox is reused as it was created, so switching an existing one to clone mode takes `--sandbox-fresh` |
| `--workdir PATH` | the directory mounted and entered; default `[sandbox].workdir`, else the invocation directory. Must exist |
| `--mount PATH[:ro]` | one more host path to mount (repeatable), on top of `[sandbox].mounts` |

The flags belong to the same leading runs as the launch flags, in any order among them; `--sandbox-fresh`, `--clone`, `--workdir` and `--mount` without a sandbox (no flag and no `always`, or `--no-sandbox`) refuse the launch. `--workdir` and `--mount` values may be `~`-prefixed.

**Always sandboxed.** A manifest with `[sandbox] always = true` sandboxes every launch of the playbook without a flag: `run`, and launcher dispatch (`sre -p "..."`). `--no-sandbox` overrides it for one launch, loudly (above); there is no environment variable or setting that overrides it silently. `SET sandbox.always = true` needs `isolated_login = true` (`login = 'isolated'`), because the machine login cannot follow a playbook into its sandbox (below). The backend comes from `--sandbox=BACKEND`, else `[sandbox].backend`, else `sbx`; the launch logic talks to it through one seam (list, create, allow network, shell, attach, remove), so a further backend is an implementation, not a redesign. `[sandbox]` is install-local, like `[env]`: `CREATE PLAYBOOK … FROM` never adopts a source-shipped block (it would mount host paths or widen the network), dropping it with a note, and `update` preserves the live one.

Procedure: resolve the environment exactly as an unsandboxed launch would (DEFAULTS, the env sets, the block, launch flags, the account and its refusals, with the sandbox's own rules for an account that uses no Claude login (*CREATE / ALTER / DROP ACCOUNT*, *Sandboxed launches*), the authentication decision including quarantine and identity purge of the playbook's own store, which the sandbox then reads through the mount; the config directory is made absolute first, so a relative `--playbooks-dir` cannot leak a relative `CLAUDE_CONFIG_DIR`), then reduce it to the variables the sandbox receives: the keys the effective block and launch flags **set**, plus `CLAUDE_CODE_OAUTH_TOKEN`, `CLAUDE_CODE_SUBSCRIPTION_TYPE`, `CLAUDE_CODE_RATE_LIMIT_TIER` and `CLAUDE_CONFIG_DIR` when the launch decided them. Nothing else of the host environment enters the sandbox. **A shared login does not enter it either:** when the store is still a symlink after preparation and the environment carries no `CLAUDE_CODE_OAUTH_TOKEN` (the shared-login path; a token launch authenticates with the token, and the link it may leave behind, one to a grantless store, holds nothing to adopt), its target `~/.claude` is not mounted and `sbx` mounts directories only, so the link would dangle inside and Claude Code would be logged out. A missing store on a non-isolated target (a fresh directory or playbook on a machine without a login) is the same shape with nothing to link to yet, and is treated the same way. The link is re-pointed (or created) instead, at a **sandbox-local** file: `<sandbox home>/.cpb-logins/<sandbox name>/.credentials.json` (`/home/agent/...` under `sbx`), whose directory the attach command creates inside before `claude` starts. `/login` inside writes through the link into the sandbox, where the grant persists with the sandbox (and goes with `--sandbox-fresh`) and never reaches the host. The account state the host sync copied in (`oauthAccount`, cached flags) is purged as for an isolated playbook, and `Shared login stays on the host: playbook "<name>" authenticates on its own inside the sandbox (run /login once there; the login lives in the sandbox)` is printed on stderr. When the session returns, or the launch is refused anywhere before the attach (a mount check, a failed create, a key the proxy could not register), the launch runs the credential sync again, which replaces any link that is not the shared one with the shared one and copies nothing, so the host sees the shared link as before; the next sandboxed launch re-points it again and the sandbox login is still there. While a sandboxed session is live (or after a launch that never returned) the host store link dangles, which every host command tolerates: `update` preserves it as it is, `DROP PLAYBOOK` removes it, `auth status` shows `shared-login` with the sandbox target and `no login`, and the next host launch repairs it. A sandboxed **token** launch that finds the store linked to a sandbox login detaches the link first (on the host the quarantine saw a dangling link and nothing to detach, but inside it would resolve to the earlier grant, which a Claude Code before 2.1.225 adopted over a token on a 401), exactly as the quarantine detaches a shared link with a grant. The machine's own config directory (`~/.claude`, by identity) is never sandboxed: it holds the machine login as a regular store, and mounting it would hand that login to the sandbox; `start --sandbox ~/.claude` is refused before any preparation. Nor may any mount contain it: the working directory, the root, and every extra mount (read-only or not) are refused when the machine config directory, the machine credentials store at its resolved location (the store may be a symlink into another directory), the long-lived token file, the registry's env sets directory (`<playbooks root>/.env-sets`, the secret store proxy injection keeps out of the sandbox), or its accounts directory (`<playbooks root>/.accounts`, whose credentials may be stored `AS PLAINTEXT` and which records each sandbox's account; never mounted) exists below them (the two registry directories count whether or not they exist yet: one made later would land inside the mount), decided by filesystem identity along the credential's ancestors (so `/`, a differently cased spelling, or any alias of the directory counts), so `--workdir ~`, `start --sandbox ~`, `--mount ~:ro` and `--mount /:ro` all refuse (`sandbox mount <path> contains the machine's Claude config directory <dir>: the machine login would enter the sandbox. Mount a narrower directory`). Every refusal happens before the backend is called. The login must never land as a regular file on the mount: the host sync promotes a newer regular grant-bearing store into the machine store, which is exactly what a sandbox login must not do. The machine login is never read, copied or moved. Every path that crosses into the sandbox is absolute and symlink-resolved (the target is what exists at that path inside): the working directory, the playbook root, the extra mounts (a missing one refuses the launch), and `CLAUDE_CONFIG_DIR` itself, which inside the sandbox names the resolved config directory, so a linked registry entry (`CREATE PLAYBOOK … LINK`) mounts and addresses its target. The root is not mounted again when it lies inside the working directory, and a config directory outside the mounted root is mounted on its own. `sbx ls -q` decides whether `cpb-<name>` exists; `--sandbox-fresh` removes it (`sbx rm -f`); a sandbox is bound to the account it was created for, recorded on the host outside any mount (a sandbox from before v4.2.0 counts as created for `machine`), and reusing it on another account refuses the launch, naming `--sandbox-fresh`, which recreates it for the new one; a sandbox that is reused is inspected first (`sbx ls --json`, its `workspaces`): mounts are creation-time, so the existing mounts must cover every path this launch needs, by containment (a working directory below an existing mount is covered; a different one would not exist inside) and pass the same guards as new mounts (the machine-login and env-sets guard, and in proxy mode the manifest-key guard over the existing, possibly wider, mounts), else the launch refuses and names `--sandbox-fresh` (`sandbox cpb-<name> was created with mounts ...; this launch also needs ..., which a reused sandbox cannot add. Recreate it with --sandbox-fresh` / `sandbox cpb-<name> mounts <path>, which contains <what>: the machine login would be inside. Recreate it with --sandbox-fresh`); a missing sandbox is created with `sbx create --name cpb-<name> [--clone] claude <workdir> <playbook root> <extra mounts...>`. A service on this machine is a special case: inside the sandbox `localhost` is the sandbox itself, so an `ANTHROPIC_BASE_URL` at `localhost`, `127.0.0.1` or `::1` is rewritten for the sandbox to the backend's host alias (`host.docker.internal` under `sbx`), scheme, port and path kept, with `ANTHROPIC_BASE_URL names this machine: inside the sandbox it is <url>` on stderr; and the backend's policy and secret store know that service as `localhost` whatever name the sandbox used (verified on `sbx` 0.38.0: an allow rule or a secret for `host.docker.internal` never matches, one for `localhost` does), so allow rules and secret registrations for the host alias, `localhost`, `127.0.0.1` or `::1` are spelled `localhost`, in `[sandbox].allow_net` too. After creation, and only then, every host in `[sandbox].allow_net` and the host of `ANTHROPIC_BASE_URL` (when the effective environment sets one) is allowed for that sandbox (`sbx policy allow network --sandbox cpb-<name> <host>`; a failure is a warning, the launch continues), and a `[sandbox].claude_version` pin installs that Claude Code inside the sandbox through the official installer (a failure is a warning; the image's own version runs). **Remote sandbox host.** `sbx` drives only the machine it runs on, so "the host the sandbox runs on" is the host where `cpb` runs. With `--sandbox-host USER@HOST` (or the manifest's `[sandbox] host`, used whenever the launch is sandboxed) the whole launch is forwarded there over ssh, as the same subcommand rebuilt from what the launch parser consumed (never from the raw text, so `claude`'s own arguments travel verbatim and nothing in them is mistaken for a flag): `ssh [-t] -- USER@HOST 'env CPB_CMD=<base64> sh -c '"'"'eval "$(printf %s "$CPB_CMD" | base64 --decode)"'"'"''`, where the decoded text is `PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH" exec cpb run [--playbooks-dir=D] --sandbox[=BACKEND] [--sandbox-fresh] [--clone] [--workdir=W] [--mount=M]... [--account=A | --env-set=P | --env=K=V | --block=K]... NAME [claude args...]` (`start` likewise, with `--delete` before the path). The transport exists because ssh hands the text to the remote user's login shell, whose family is unknown (tcsh breaks POSIX single quotes on a newline and expands `!`) and whose non-interactive PATH lacks `~/.local/bin`: the outer text is plain words every shell family passes through untouched, only POSIX `sh` parses the command, `sh`'s stdin is the ssh channel and its exit status is `cpb`'s (`exec`), and the PATH is widened inside with the installer's and the package managers' directories. `base64 --decode` is GNU and BSD alike, every value flag in its inline form so a value that looks like a flag stays a value there too (a value that is exactly `--` travels as two words, since a standalone `--` is where the registry scan stops on both sides; every `--workdir` occurrence is forwarded in order, the last winning there as here), every argument single-quoted into the one command string ssh hands the remote shell, the launch flags forwarded as typed and unevaluated (no env file is read for a remote launch, whether the host comes from the flag or from the manifest: the flags are evaluated only once the launch is known to be local), `-t` only when this process has a terminal on both ends, ssh's own options ended by `--` before the destination. The host is validated like the manifest key (no whitespace, no slash, no leading dash: `--sandbox-host "<value>" must be an ssh destination such as user@host`). `--sandbox` is always present, so the remote launch is sandboxed there whatever its manifest says; the remote host's own registry, env sets, manifest and secrets apply, and the sandbox, its login and its proxy mappings live there. Requirements on the remote: `cpb` in `~/.local/bin` (the installer's default), `/opt/homebrew/bin`, `/usr/local/bin`, or on the PATH an ssh session gets, a credential store `sbx` can read from a non-interactive ssh session (a Linux host with a headless keyring unlocked at boot; a macOS host keeps the Hub session in the login Keychain, which an ssh session cannot read until `security unlock-keychain` runs, so `sbx` fails there with `cannot prompt the user for password`), the playbook installed there (for `start`, the path is a path there; a directory manifest naming a host forwards a sandboxed `start` the same way, and `--delete` then acts there), `sbx` logged in. With the flag, the playbook need not be registered here at all. A `--playbooks-dir` travels as given, a path on that host. Refused: `--env-file` (a local file, refused by name; it is never opened), and `--sandbox-host` together with `--no-sandbox`; `--no-sandbox` on a playbook whose manifest names a host runs it here, on this host. Printed first: `Sandbox on USER@HOST: cpb run ...`, names and no value that may hold a credential: each `--env` value is left out and its name kept (`--env=K=<your value>`), as in the by-hand line, and so are what follows a `=` in the target and, among `claude`'s arguments, everything but the flags' names (`--settings '<your value>' -p '<your value>'`); the command sent carries the values. Before that line, every launch flag but `--env-file` is checked here as a local launch checks it, and a wrong one is refused in the same words: nothing is printed or sent. So is a `NAME` that begins with `-`, a mistyped flag. The exit status is the remote launch's.

**Secrets stay on the host.** Before attaching, every backend API key the environment carries (`ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_API_KEY`; since v4.2.0 only the launch's account sets one), and the Claude Code login token (`CLAUDE_CODE_OAUTH_TOKEN`, a bearer token to the same host), is registered with the backend as a proxy-injected secret scoped to the sandbox, for the endpoint host (the host of `ANTHROPIC_BASE_URL`, else `api.anthropic.com`): `sbx secret set-custom --host <host> --env <KEY> --value <value> --placeholder <sandbox>-<KEY> --sandbox <sandbox>`. Inside, the variable holds the placeholder; every request from the sandbox passes through the host-side proxy, which swaps the real value into the request headers only on its way to that host (verified on sbx 0.38.0 for `Authorization: Bearer` and `x-api-key`; a request to any other host carries the placeholder). The key never enters the sandbox's filesystem or environment. That holds only for keys that live outside the mounts, which is where accounts live (`<playbooks root>/.accounts/`, never mounted); a key set in the target's own `[env.set]` sits in a `.playbook` on the mounted root (the config directory's, or one above a `start` directory that the working-directory mount carries; every manifest walking up from the config directory whose directory lies under one of this launch's mounts is checked, and one that cannot be read refuses too, `cannot check <path> for keys the sandbox would mount: <error> ...`, since it may hold a key), so a proxy-mode launch refuses it before any backend call (`<KEY> is set in <path>/.playbook, which the sandbox mounts: the key would be readable inside. Move it to an account, which lives outside the mount (cpb CREATE ACCOUNT <account> SET provider = '<provider>', <key> FROM '<ref>'; cpb ALTER PLAYBOOK <playbook> USE ACCOUNT <account> UNSET VAR <KEY>), or set [sandbox] secrets = "env" to accept the exposure`, `<key>` being `auth_token`, `api_key` or `claude_token`). Since v4.2.0 a key in the governing manifest refuses the launch earlier (*Derived at launch*); this check still covers a manifest above it. Files the pilot places on a mount themselves (`--env-file` under the working directory, a `settings.json` `env`) are the pilot's own exposure. The placeholder is deterministic, so registering it again on the next launch updates the value in place (rotation follows the account). A mapping registered by an earlier launch for a key the environment no longer carries is **revoked** on the next launch (`sbx secret ls --sandbox` lists what is registered; the placeholder is re-registered as its own value for the current endpoint host, so the proxy substitutes it with itself, `Secret <KEY> revoked at the proxy: it is no longer in the environment`), since anyone inside could otherwise keep sending the predictable placeholder. One mapping exists per key per sandbox: two sessions of one sandbox launched with different one-off keys share it, and the later launch's key serves both (a known limitation; the placeholder must not change, or rotation would not work). `sbx` 0.38.0 cannot delete a custom secret; it persists in the backend's store after the sandbox or the playbook is gone, and the next launch of a sandbox of that name overwrites it. The value travels on `sbx`'s argument list for the moment of the call. A registration that fails **refuses the launch**: `<KEY> could not be registered at the sandbox proxy for <host> (<the backend's error, the value replaced by <redacted>>), so the launch stops: the key would otherwise enter the sandbox as a plain value. Retry, or set [sandbox] secrets = "env" to pass keys into the sandbox as plain variables`. Nothing is attached. `[sandbox] secrets = "env"` is the only way a key enters as a plain value. The scrub replaces the value exactly as it is; a backend error that echoed it transformed (encoded, truncated) would pass through, so a backend must never echo a secret. Claude Code takes the login token's value as given, so the placeholder starts a session like the token would. It also calls `api.anthropic.com` with the token for account details: with `ANTHROPIC_BASE_URL` naming another host, those calls carry the placeholder and fail, and the session goes on. The fixed values that hold no secret (`cpb-no-credential` in `ANTHROPIC_AUTH_TOKEN` for an account that sends no key, `cpb-no-claude-login` in `CLAUDE_CODE_OAUTH_TOKEN` for one that uses no Claude login) enter as they are, and a mapping an earlier launch registered for that variable is revoked. Sandboxes are created with `--no-share-skills` unless `[sandbox] share_skills = true`: `sbx` otherwise mounts its shared skills store read-write into every sandbox, and a sandbox could plant a skill a later sandbox runs. Creation-time choices cannot be read back from `sbx`, so creation writes a marker inside (`~/.cpb-sandbox`, `skills=private` or `skills=shared`) and a reused sandbox must present the marker this launch expects. One without a marker is never attached to, since cpb cannot prove it made it (`a sandbox named <name> exists but has no cpb marker: remove it (sbx rm -f <name>) or launch with --sandbox-fresh`); one with another value was created under a different `share_skills` (`sandbox <name> was created with other creation-time settings (found "...", this launch needs "..."): share_skills changed. Recreate it with --sandbox-fresh`).

The launch then attaches with `sbx exec -i [-t] -e KEY=VALUE... cpb-<name> env -u BASH_ENV -u ENV bash -c 'cd <workdir> && p=<the login shell's PATH> && exec env -u <each reserved variable not passed> PATH="$p" claude <args>'` (every step joined with `&&`: a workdir it cannot enter starts nothing) (the login shell runs in a subshell with no input, for its `PATH` only; see *Derived at launch*); `-t` (a pty) is requested only when cpb's own stdin and stdout are terminals (a real terminal test; `/dev/null` is a character device but not a terminal), since `sbx exec -t` without one produces no output and exits 0, which would make a piped `-p` launch silently do nothing. The environment and the arguments travel as exec arguments (each argument single-quoted), never through a file inside the sandbox. `claude`'s exit status is preserved. The sandbox's network policy (deny-by-default with the pilot's preset) applies to everything not allowed explicitly; a sandboxed playbook that cannot reach a service is a policy question first (`sbx policy log`).

Launcher dispatch forwards to `run`, so `sre --sandbox -p "..."` launches inside `cpb-sre`, and a playbook with `always` is sandboxed through its launcher. `start` sandboxes a directory the same way (below).

**Errors:**
- Playbook not found → `unknown playbook "experiment". `cpb SHOW PLAYBOOKS` lists them`
- Launch flag without a value → `flag needs an argument: --env`
- `--env` without `=` → `--env expects KEY=VALUE; the argument has no '='`; with no variable name before it → `--env expects KEY=VALUE; what stands before the '=' is not a variable name (letters, digits, underscores)`; `--block` with `=` → `--block expects a variable name alone; the argument has a '='`, with anything else that is no name → `--block expects a variable name (letters, digits, underscores); the argument is not one`; `--env-set` with what cannot name a set → `--env-set expects the name of an env set (letters, digits, dots, dashes, underscores); the argument is not one`. None quotes the argument, which may be a value; a launch on a sandbox host and a launch `cpb ask` proposes are refused the same way
- Reserved key or bad value → the manifest's `[env]` errors (`CLAUDE_CONFIG_DIR is managed by cpb and cannot be overridden`, ...)
- `--env-file` problems → `--env-file: <path>:<line>: expected KEY=VALUE` or `<path>:<line>: invalid environment variable name (not shown; the line may hold a secret)`: neither the line nor a rejected key is echoed, since a secret containing `=` splits into a bogus key; the reserved-key and value errors are the manifest's, prefixed with `<path>:<line>`
- `--env-set` missing or broken → the launch refusal (`env set "x" not found in <dir> ...`)
- `claude` not on PATH → `'claude' command not found. Install Claude Code first: https://claude.ai/download`. **Reported after every input error above it in this list**: the pilot's own input is validated before the machine is inspected, so a mistyped flag names itself instead of sending someone to install an agent they may already have. Launch-flag values, a reserved or malformed key, an `--env-file`, and an env set that does not resolve are all decided first. Everything that MUTATES stays after this check — credential quarantine and sync — so a machine with no agent is never written to; the env-set resolution done here is a read-only pre-pass, the same resolution the authentication preparation performs again when the launch proceeds.  `start` has the same order.
- Sandbox flag without a sandbox → `--sandbox-fresh, --clone, --workdir and --mount apply to a sandboxed launch: add --sandbox`
- `--sandbox` with `--no-sandbox` → `--sandbox and --no-sandbox together: pick one`; `--sandbox-host` with `--no-sandbox` → `--sandbox-host and --no-sandbox together: pick one`
- `--sandbox-host` with `--env-file` → `--env-file names a local file: a launch on <host> cannot read it. Use an env set on that host, or --env KEY=VALUE`; `ssh` missing → `'ssh' not found; a sandbox on <host> is reached over ssh`
- Unknown backend (flag or manifest) → `unknown sandbox backend "tart" (available: sbx)`; `--sandbox=` → `flag needs a non-empty argument: --sandbox=BACKEND`
- The machine config directory → `<path> is the machine's Claude config directory: a sandbox would mount the machine login. Sandbox a playbook or another directory`
- A mount above the machine login → `sandbox mount <path> contains the machine's Claude config directory <dir>: the machine login would enter the sandbox. Mount a narrower directory` (or `... the machine's long-lived token file <file> ...`)
- `--workdir`/`--mount` without a value → `flag needs an argument: --workdir`; empty → `flag needs a non-empty argument: --mount`
- `sbx` not on PATH → `'sbx' (Docker Sandboxes) not found; install it (macOS: brew trust docker/tap && brew install docker/tap/sbx) and run 'sbx login' once, or launch without --sandbox`
- `sbx ls` fails (not logged in, daemon down) → `sbx is not ready (run 'sbx login' if it reports not authenticated): <sbx error>`
- Working directory missing → `sandbox working directory <path> is not a directory`
- A `[sandbox].mounts` or `--mount` path missing → `sandbox mount <path>: <error>`
- Sandbox creation or removal fails → `could not create sandbox cpb-<name>: <sbx error>` / `could not remove sandbox cpb-<name>: <sbx error>`

### `cpb start [launch-flags] <path> [claude-flags...]`

Starts an ad-hoc Claude Code session at any directory. Creates the directory if it doesn't exist. No playbook registration, no `.playbook` file, no discovery — just set `CLAUDE_CONFIG_DIR` and run. The throwaway-experiment command. It never appears in `SHOW PLAYBOOKS`; `CREATE PLAYBOOK … LINK` registers a directory that should.

**Sandboxed start (experimental).** `start` takes the same sandbox flags as `run` (`--sandbox[=BACKEND]`, `--no-sandbox`, `--sandbox-fresh`, `--clone`, `--workdir`, `--mount`), in the same leading positions as `--delete` and the launch flags. The sandbox is `cpbstart-<directory basename>` (the prefix differs from a registered playbook's `cpb-` before the first hyphen, so no playbook name can produce it; `cpb-start-<x>` would collide with playbooks `start-x` and `start_x`); the directory is the mounted config root; a `.playbook` in the directory supplies `[sandbox]` (`always` and the defaults). Everything else is as under `run`, the shared-login detach included. With `--sandbox`, `--delete` removes the sandbox when the session ends (a failure is a warning), then the directory; a launch refused before a session attached (the machine config directory, a mount carrying the machine login, a missing backend) removes nothing.

```bash
cpb start --sandbox --workdir ~/proj /tmp/scratch -p "..."
cpb start --sandbox --delete /tmp/scratch          # sandbox and directory gone afterwards
```

```bash
cpb start /tmp/scratch
cpb start /tmp/scratch --model claude-opus-5
cpb start /tmp/scratch --delete
cpb start --env-set tracing /tmp/scratch         # launch flags go before the path
```

The launch flags of `run` (`--env-set`, `--env`, `--block`, `--env-file`) are accepted before the path, with the same semantics; env sets resolve from the root named by `--playbooks-dir` or `CPB_PLAYBOOKS_DIR`.

Equivalent to:
```bash
CLAUDE_CONFIG_DIR=/tmp/scratch claude [claude-flags...]
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--delete` | Delete the directory when the session ends |
| `--env-set`, `--env`, `--block`, `--env-file` | One-off environment layers; see `run` |

All wrapper flags, `--delete` included, are recognised only as a **leading run** before the path and again immediately after it; the first other argument, or a literal `--`, ends the run and everything from there on is `claude`'s verbatim. A `--delete` that appears later -- after another `claude` argument, as the value of a `claude` flag such as `-p --delete`, or after `--` -- is forwarded, never treated as permission to remove the directory. `--` is never accepted as the path itself (`path required`), nor is a path that begins with `-`: it is a mistyped or misplaced flag, and a directory of that name is written `./-name`.

`--delete` runs after `claude` exits regardless of exit code. If deletion fails, a warning is printed to stderr but the tool preserves `claude`'s exit code.

**Errors:**
- Path exists and is a file → `"/tmp/foo" is not a directory`
- Cannot create directory → `could not create "/tmp/foo": <reason>`
- No path given → `path required`
- Path begins with `-` → `start takes no path that begins with "-" ("--flag"). For a directory of that name, write ./-name` (nothing after an `=` is shown)
- `claude` not on PATH → same as `run`

### Launchers

Per-playbook commands are **launchers**: symlinks to the `cpb` binary placed in a PATH directory. `CREATE PLAYBOOK` registers one.

- **Multicall dispatch.** Invoked through a launcher, the binary sees the link's name in argv[0] and dispatches as `run <name>` (the busybox/git pattern). The launcher carries no state: the name resolves at invocation time against the live registry — playbook directory names first, then manifest `launcher` fields — so nothing goes stale on rename or move.
- **Launcher directory.** `--launcher-dir` / `CPB_LAUNCHER_DIR`, else the directory the binary was invoked from (on PATH by construction), falling back to `~/.local/bin` when that is unwritable.
- **Default root only.** Launcher mutations happen only when operating on the default playbooks root (`~/.claude-playbooks`). A symlink carries no root identity, so managing links on behalf of a custom `--playbooks-dir` root would corrupt the default registry's commands; under a custom root the tool prints a note and the `cpb --playbooks-dir <root> run <name>` form instead.
- **Reserved name.** `cpb` always means the CLI itself; it never dispatches and may never name a launcher.
- **Names a new launcher may not take.** Creating a launcher (`CREATE PLAYBOOK`, with `FROM`, `LINK` or neither, `RENAME TO`, `SET launcher`, `RESET launcher`, a playbook's default launcher, `play --keep`) is refused, before anything is registered, when the name is `claude` in any case (the command cpb launches), a keyword in any case, starts with `-`, holds a control character, or is a name that already exists as a command: an executable of that name in an absolute PATH directory, or any file in the launcher directory, that is not a cpb launcher (`launcher name "git" is taken: /usr/bin/git is not a cpb launcher, and a launcher of that name would hide it or be hidden by it`). On a case-insensitive filesystem the lookup folds case. The refusal suggests `SET launcher = '<another name>'` or `SET launcher = ''`. A launcher cpb already wrote under such a name keeps working and can be removed, and a `RENAME TO` that keeps its name keeps it; only a name new to the playbook is refused. The PATH and launcher-directory checks run where cpb writes launchers (the default playbooks root).
- **Collisions and locking.** The registry is the ownership authority: a command name that already addresses another playbook (by directory name or manifest launcher) is a hard error before any mutation. Preflight-through-registration is serialized across concurrent processes by a flock in the user cache dir (`<cache>/cpb/registry.lock`). A cpb that finds it held prints one line on stderr (`Waiting for another cpb to finish.`) and waits, with no timeout.
- **A rename carries the launcher.** `RENAME TO` without `SET launcher` keeps the launcher the playbook has. The default launcher (its name) follows the new name, which is checked as a new launcher and refuses the rename when it cannot be one. A custom launcher stays (checked only for still being cpb's), and the new name gets a launcher beside it, unless the new name cannot be a launcher: then the rename goes ahead with a note, and the custom launcher is the command. A playbook without a launcher gets none. `SET launcher` in the same statement replaces it.
- **Retirement rule.** `DROP PLAYBOOK` and `RENAME TO` remove a launcher named for the playbook going away (its name, its manifest launcher, or a name a rename leaves behind), receipt line included, printing `Removed launcher "x"`, unless another playbook still claims the name: by spelling in the registry, or by directory-entry identity on a case-insensitive filesystem (`cpb CREATE PLAYBOOK one SET launcher = 'Foo'` and `cpb CREATE PLAYBOOK two SET launcher = 'foo'` share one entry). A claimed launcher is kept outright (`Kept launcher "x" (still addresses playbook "y")`); when the registry cannot be scanned the launcher is kept with a warning, since ownership could not be verified. The rule rests on the launcher gate: the tool only ever writes launchers for the default registry root, so a name nobody in that registry claims serves nothing the tool made. A hand-made link named for the playbook goes with it; it would only fail loudly as stale afterwards.
- **Stale launchers fail loudly.** Invoking a launcher whose name no longer resolves errors with `unknown playbook "<name>" — this launcher no longer matches any playbook` and exit code 1, never a silent fall-through to the CLI overview.
- **Foreign files are never touched.** A file occupying a launcher name that is not a symlink to this binary is left alone; attempting to write over it degrades to a warning with manual instructions.

A playbook's launcher name is one alternate command name, stored as the `launcher` field of its `.playbook` manifest — no rc files, no separate registry. Dispatch resolves directory names first, then manifest launcher names; the name is materialized as a launcher command like the playbook's own name. `CREATE PLAYBOOK … SET launcher`, `RENAME TO … SET launcher` and `ALTER PLAYBOOK <name> SET launcher` all write the same field.

### `cpb play`

`cpb play <ref>` tries someone else's playbook: it fetches a recipe once,
checks it, shows exactly what it would do, asks, and runs it as a throwaway
playbook that is removed when the session ends; sandboxed where a sandbox is
available. `--keep` keeps it as a playbook of your own instead. The guide is
[Try someone else's playbook](docs/guides/play.md).

```
cpb play <ref> [--yes] [--trust-endpoint <host>|TLS]... [--trust-secret <ref>]... [--env-set <set>]... [--account <account>]
               [--sandbox[=sbx] | --no-sandbox] [--sha256 <hex>] [-- <claude arguments>]
                                                       preview, confirm, run, remove
cpb play <ref> --check [--json] [--sha256 <hex>]      fetch and check: refusals and risks
cpb play <ref> --dry-run [--json] [--sha256 <hex>]    the plan against a throwaway playbook
cpb play <ref> --keep [--as <name>] [--dry-run [--json]] [the run's confirmation flags]
                                                       keep it as a playbook in your store; no session
cpb update <name> [--dry-run [--json]] [--yes] [--trust-…] [--sha256 <hex>]
                                                       fetch a kept playbook's recipe again
cpb play <dir> --check                                 a template directory, as the website's CI runs it
```

**`<ref>`:**

| Form | Fetched from | Pinned |
|---|---|---|
| a template name (`[a-z0-9][a-z0-9-]*`), e.g. `reviewer` | `https://raw.githubusercontent.com/ramazanpolat/claude-playbooks/<this cpb's tag>/site/p/<name>.cpb`; a dev build reads `main`, and says so | by the release |
| `https://…` | that URL | only by `--sha256` |
| `github:<owner>/<repo>/<path>.cpb@<ref>` | `https://raw.githubusercontent.com/<owner>/<repo>/<ref>/<path>.cpb`. The `@<ref>` is required. A branch is allowed and flagged ("not a release tag: this may change"); a tag or a commit is pinned. | a tag or commit |
| `./x.cpb`, `/abs/x.cpb`, `~/x.cpb`, and, with no `:`, a name ending in `.cpb` or holding a `/` (`x.cpb`, `dir/x`) | a local file, with every check | |

A template name that is not there fetches `index.txt` beside it, only then,
and suggests close names.

**The fetch:**
- https only, and at most 3 redirects, each https.
- No credentials in a URL, no cookies, the system proxy.
- 10 s to connect and 30 s in all.
- At most 64 KiB, as UTF-8 text with no NUL byte.
- `User-Agent: cpb/<version> (play)`.

The recipe is read **once**. Its sha256 is shown, and everything after uses
those bytes. `--sha256 <hex>` refuses any other recipe before anything is
shown.

**What a played recipe may hold.** A played recipe is name-less `ALTER
PLAYBOOK` statements: a recipe. These clauses are allowed:
- `ADD MARKETPLACE`, `ADD PLUGIN`, `SET agent`;
- `ADD MCP SERVER`;
- `ALLOW TOOL`, `DENY TOOL`;
- `SET statusline`;
- `SET model`, `ADD MODEL`, `SET model_picker.mode`;
- `ADD SKILL` from a git source;
- `SET VAR` (not a credential), `SET VAR … FROM '<ref>'`, `BLOCK VAR`;
- `SET login = 'isolated'`, `SET global_instructions = 'excluded'`, `SET launcher = ''`.

Refused, each with its line and reason:
- **anything outside the one playbook `play` makes:** `INCLUDE`, `USE
  PLAYBOOK`, an env set or `DEFAULTS` statement, a named or created playbook;
- **`USE ENV`, `ADD ENV` and `REPLACE ENV`:** they would attach your env
  sets, and your keys; **`USE ACCOUNT`**, and an account statement;
- **an account's variable** (see *Derived at launch*: the address, the
  credentials, the models): where requests go is your account's, picked
  with `--account`;
- **a credential-looking literal, even `AS PLAINTEXT`:** a shared recipe
  carries no secret, only a reference. This is the grammar's own rule, by the
  key's name or the value's shape (see [Redaction](#redaction)), so under
  such a name a value that cannot be a secret passes: empty, an
  integer of at most 18 digits, `true` or `false` (`MAX_THINKING_TOKENS=8000`);
- **an MCP server URL carrying credentials** (`https://user:token@…`);
- **a local directory source** for a marketplace or a skill, and a skill from
  `http://` or `file://`;
- **`SET login = 'shared'`, `SET global_instructions = 'inherited'`, `RENAME TO`, `SET launcher = '<name>'`:** play
  decides these; a recipe may isolate more, never less;
- **`DROP …`, `UNSET …` and `RESET …`:** nothing to undo on a new playbook.

**Risks.** The preview marks each risky clause with a code. The codes are a
closed set: `runs_program`, `third_party_code`, `sends_data`,
`acts_without_asking`, `fetches_code`, `tls_or_proxy`,
`telemetry_export`, `uses_secret`, `no_sandbox`.

Three kinds need a **typed confirmation** before a recipe runs (`!!` in the
preview, `confirm` in JSON):
- **a proxy** (`HTTP(S)_PROXY`, `ALL_PROXY`, any case): its host is typed;
  **a TLS change** (`NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `SSL_CERT_DIR`,
  `NODE_TLS_REJECT_UNAUTHORIZED`): the word `TLS` is typed;
- **each secret reference**: the reference is typed, and the preview shows
  where its value goes, the destination host included.

Any other `*_URL`, `*_HOST`, `*_ENDPOINT` or `*_BASE_URL` is flagged
`sends_data`, not typed.

A recipe never moves the model endpoint itself (it may not set an
account's variables). A play on `--account <account>` whose address is not
Anthropic's, or whose credential is not a Claude login or token, is planned
with `SET login = 'isolated'`; when the address moves, also with a `BLOCK
VAR` of your other credentials: `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`,
`AWS_SESSION_TOKEN`, `AWS_PROFILE`, `GOOGLE_APPLICATION_CREDENTIALS`, and
every credential-looking variable the shell exports, by name (the account's
own variables are removed at every launch anyway).

**A wide `ALLOW TOOL`** is flagged `acts_without_asking`, erring toward
flagging:
- `*`;
- `Bash`, `Bash(*)`;
- an interpreter or launcher with a wildcard, or alone: `sh`, `bash`,
  `zsh`, `fish`, `dash`, `python`, `python3`, `node`, `deno`, `bun`, `ruby`,
  `perl`, `php`, `lua`, `eval`, `exec`, `sudo`, `su`, `env`, `xargs`,
  `npx`, `uvx`. A path counts too (`/bin/sh *`);
- a tool alone or with a bare wildcard: `curl`, `wget`, `ssh`, `scp`,
  `rsync`, `nc`, `ncat`, `rm`, `docker`, `kubectl`, `pip`, `npm`
  (`Bash(kubectl *)`). With a subcommand it is narrow (`Bash(kubectl get *)`);
- `git push`;
- `Write`, `Edit`, `MultiEdit`, `NotebookEdit` or `Read` on everything,
  `/**`, `~/**`, `/*`, `~/*`, `/` or `~`;
- `WebFetch` with no domain, or `domain:*`.

An exact command line such as `Bash(npm test)` is narrow.

**The plan.** `--dry-run` plans the exact bytes against a **throwaway
store**, a fresh temp directory with only your secret helper setting copied.
So your `DEFAULTS` and env sets never layer into a played recipe, and
nothing is written to your store. The plan is `APPLY`'s, for two files:
- a setup file: `CREATE PLAYBOOK IF NOT EXISTS play-<name>-<6 hex> SET
  launcher = ''`, with `login = 'isolated'` and the `BLOCK VAR` above when
  the endpoint moves;
- the recipe.

**`--json`** prints the `APPLY --dry-run --json` object with a `"play"`
block added. It is a top-level field that `APPLY`'s own report does not have:

```
"play": {"ref", "kind", "url", "path", "sha256", "bytes", "pinned", "note",
         "header": {"title", "description", "needs", "create_with", "min_cpb"},
         "playbook", "endpoint", "refused": [{"line", "what", "reason"}],
         "risks": [{"code", "line", "clause", "detail", "confirm"}],
         "not_stored": [<ref>, ...],
         "secrets": [{"ref", "stored", "store", "path", "helper", "note"}],
         "sandbox": {"backend", "note"},
         "keep": true, "update": {"from_sha256", "unchanged", "tag_moved"}}
```

`not_stored` is present only when a reference does not resolve yet (the
store step, *Secrets*). `secrets` (since v4.7.0; `--check` and `--dry-run`)
lists each secret reference: `stored` is `true` or `false` from the
helper's `--check`, or `null` with a `note` when it cannot say; `store` is
where the value is, or would be kept: `keychain`, `secret-service` or
`file` for cpb's default helper (with the file's `path` for `file`, and
`note` `no keyring: <why>` when no keyring can keep it), `unknown` when the
default helper's store cannot answer now (the `note` says why), `helper`
for a configured one (named in `helper`), or `none` when no helper can take
it (with a `note`). A `note` for a check that could not say carries the
first line the helper printed, which never holds a value. No value is read for it, so an agent that runs
only these checks can tell the person where their secret will be kept
before the person runs the store step. `--check --json` is the same object with no statements, and `sandbox`
`null`. `sandbox.backend` is `""` when the play runs on this machine. `keep`
and `update` are present only for `--keep` and `cpb update`.

**The header.** A recipe may open with `-- key: value` lines, one per line,
then a blank line. The keys:
- `title`, `description` and `needs`, shown in the preview;
- `create-with`: advisory create-time flags. `SANDBOX` makes the play
  sandboxed: refused where no backend is available, unless `--no-sandbox`;
  a kept playbook is created with `sandbox.always = true, login = 'isolated'`;
- `min-cpb`, as `X.Y.Z`: an older cpb refuses ("this recipe needs cpb X.Y.Z
  or later").

**A template directory.** `cpb play <dir> --check` checks every
`<name>.cpb`. Each needs a `title` and a `description`, no unknown header
key, and a valid `min-cpb`. It also checks that `index.txt` lists exactly
those names, sorted, one per line.

**Running.** `cpb play <ref>` follows these steps:

1. It shows the preview: the recipe, its risks, and the plan of the exact
   bytes.
2. It asks `Run this playbook? [y/N]`.
3. It asks for each typed confirmation in turn:
   - `Type the proxy …`, or `Type TLS …` (a recipe never moves the model
     endpoint: that is an account's, `--account`);
   - `Type the reference of the secret this playbook may read, on this machine, as you (<ref>):`.

   An exact match goes on; anything else stops with nothing written. A
   reference that is not stored yet is then asked for: the store step
   (*Secrets*), on your own terminal only.
4. It applies the same bytes to the throwaway playbook (its report is shown
   only if it fails), runs the session (arguments after `--` go to
   `claude`), and removes everything afterwards.

**The sandbox.** A play runs sandboxed by default:
- **the backend:** `sbx` where it is installed. `--sandbox=sbx` names it, and
  refuses if it is not available;
- **`--no-sandbox`** runs it on this machine. The preview says "Sandbox off
  (--no-sandbox): this agent runs on your machine, as you.", and the plan
  carries the `no_sandbox` risk;
- **no backend here:** the preview says "No sandbox available here (sbx):
  this agent will run on your machine, as you.", with
  the same risk;
- **`create-with: SANDBOX`** is refused where no backend is available,
  unless `--no-sandbox` (and then the preview names the override);
- **a secret reference** cannot be resolved by a sandboxed launch, so a
  recipe with one is refused where a sandbox is available, unless
  `--no-sandbox`. With no backend at all it runs on this machine like any
  recipe.

The sandbox is created only after every confirmation, so a proxy that is
not confirmed never reaches a sandbox, and it is removed with the throwaway
playbook.

**Without a terminal**, `--yes` answers the yes. It **never** confirms what
must be typed: each proxy host needs `--trust-endpoint
<host>` (`TLS` for a TLS change), and each secret reference needs
`--trust-secret <ref>`. A missing one refuses, naming the flags. Without
`--yes`, a run off a terminal is refused.

**`--env-set <set>`** copies one of your env sets into the throwaway store and
attaches it (`USE ENV`, in the order given): the keys it sets are left out
of the credential `BLOCK`, and nothing else of yours follows.

**`--account <account>`** runs the played playbook on one of your accounts
(copied into the throwaway store, with `--keep` named by the kept
playbook's list). An account that uses no Claude login gets the played
playbook a login of its own. An account with `access = 'listed'` is refused:
it runs only for a playbook you list it on, so keep the recipe, then
`ALTER PLAYBOOK <name> USE ACCOUNT <account>`.

**Clean-up on every way out.**
- **`^C`** reaches Claude Code from the terminal, so cpb waits for it to
  exit.
- **A closed terminal (`SIGHUP`) or `kill <cpb>` (`SIGTERM`)** is passed on
  to the session. cpb itself stays alive until the throwaway store is
  removed.
- **A panic** still removes it.
- **A shared login that Claude Code refreshed** during the session is handed
  back to your machine login first, so a rotated refresh token is not lost
  with the directory.
- **A cpb killed outright (`SIGKILL`)** leaves its store, with a marker
  naming its pid. The next `play` sweeps it once that pid is gone and the
  marker is more than 24 hours old.

The resume line a session usually ends with is not printed, because its
playbook is gone.

**`--keep [--as <name>]`** shows the same preview and asks the same
confirmations, then builds the recipe as a playbook in **your** store, and
runs no session:
- `CREATE PLAYBOOK <name>`, with a launcher; `SET login = 'isolated'` when
  the endpoint moves; `sandbox.always = true` with it when the header asks for it or
  `--sandbox` is given (`--no-sandbox` overrides the header). A recipe with a
  secret reference cannot be kept sandboxed;
- `<name>` is `--as`, or the template's or file's name. A name that exists
  is refused;
- your `DEFAULTS` apply to it like to any playbook, and the preview names
  them. When the endpoint moves, every key they carry is blocked in it ("will
  NOT follow it to <host>"), except those of an `--env-set` set (attached with
  `USE ENV`) and those the recipe sets itself;
- the exact bytes are kept as `<playbook>/.play/recipe.cpb`, and the
  manifest gains:

  ```toml
  [play]
  ref = "github:acme/agents/reviewer.cpb@v1.2.0"   # what cpb update resolves again; a local file's absolute path
  url = "https://raw.githubusercontent.com/acme/agents/v1.2.0/reviewer.cpb"   # absent for a local file
  sha256 = "3f1a…c9"
  played_at = "2026-10-01T18:58:00Z"
  ```

  `SHOW PLAYBOOK --json` shows it as `play` (see Output);
- if applying fails part-way, the playbook it created is dropped.

**Exit codes:** 0 when checked, planned, kept, updated or unchanged; 1 when
refused (a check, the header, `--sha256`, or a confirmation); 2 on a usage
error. A session's own exit code passes through.

### `cpb tui`

`cpb tui` is a terminal UI over this grammar: a board of the live sessions
and the accounts they run on, everything else cpb manages, and the changes to
it, each made by a statement.

**A front-end, not a second engine.** cpb runs its own binary for each read
and each change.
- **Reads.** Everything on screen is a statement's `--json` output, and
  nothing else. The statement behind a screen is named at the right of its
  last line, for example `cpb SHOW SESSIONS`, so anything seen can be
  scripted.
- **Changes.** Each is one statement of this grammar, which the TUI writes
  from a menu, a list or a form, or the user types. Its plan is shown before
  it runs (below). What the grammar refuses, the TUI cannot do.
- **Its other writes** are the `.cpb` file `e` exports and the clipboard.

**Views** (`1`–`6`, `tab`):

| View | Reads | Shows |
|---|---|---|
| Sessions | `SHOW SESSIONS`, `SHOW USAGE` | a gauge per account in use, then the live sessions by state, with their playbook, account, folder and worktree |
| Playbooks | `SHOW PLAYBOOKS`, `SHOW SESSIONS` | account, model, env sets, live sessions by state; the most used first |
| Accounts | `SHOW ACCOUNTS`, `SHOW USAGE` | the stored accounts, and the logins sessions run on without one (`machine`, `playbook:<name>`): used of each window, live sessions |
| Env sets | `SHOW ENVS` | variables, `used_by`, default |
| Defaults | `SHOW DEFAULTS` | env sets, account, secret helper, failover |
| Log | none | what this run of the TUI changed, copied and exported |

- **The detail** of the selection is beside the list from 104 columns on, and
  in four lines under it below that.
- **A session row's columns** have headings and are as wide as what is in
  them while there is room; what is cut is cut in the middle. A narrow list drops the folder first, then the worktree, the playbook
  and last the account. The worktree is the session's label `worktree`
  (*Session labels*) when it has one, else `worktree`'s branch, else its
  folder's name.
- **`o`** opens all of it on a page of its own; a playbook's adds
  `EXPLAIN PLAYBOOK`: the variables a launch gets, with the layer each comes
  from.
- **An account's `identity` label is not shown**: it may be an e-mail address.
  The `SHOW CREATE ACCOUNT` text leaves it out too, with a comment that says so.
  The file `e` exports has it, since it must make the same account.
- **The selection stays on its object** when the rows are sorted again.

**Session states**, the ones that need a look first:

| Mark | State | When |
|---|---|---|
| `■` | Stopped at a limit | `at_limit` is set |
| `●` | Working | `status` is not `idle` |
| `○` | Idle under an hour; Idle today | `last_active` (or `started_at`) is under 1 h, under 24 h ago |
| `·` | Quiet for a day or more | longer; folded at first |
| `□` | in place of an idle mark | `account_at_limit` is set: it could not go on if asked |

`g` groups by account, playbook or folder instead. **"Runs out in ~…"** beside a
gauge is an estimate: the window's use so far, continued at the same rate,
reaches 100% before the window resets. It is left out in a window's first
twentieth.

**Changing something.** `enter` lists what can be done with the selection,
`n` makes a new object, and `:` takes any `CREATE`, `ALTER` or `DROP` as typed.
- **The plan comes first.** The statement goes to `APPLY /dev/stdin --dry-run
  --json`. The box shows the statement, the value now and after, what is
  created, changed or deleted, what would be fetched or run, cpb's notes, and
  how many live sessions keep the old settings until relaunched.
- **`enter` there applies it**, through `APPLY /dev/stdin`: the same text, byte
  for byte. Nothing else applies anything. `esc` goes back a step, and a
  form keeps what was typed.
- **A plan longer than the box** scrolls, and `enter` shows the rest of it before
  it applies anything.
- **`INCLUDE` is refused**: the file is read again by the apply, so it could do
  what the plan did not show.
- **What cpb refuses** shows cpb's reason and cannot be applied. A statement
  that fails stays on screen with its error.
- **Deleting a playbook** takes its name, typed; only then is `--yes` passed.
- **While a statement is applied** no key interrupts it; Ctrl-C quits after it.

| Object | Actions |
|---|---|
| a session | copy its resume command, go to its playbook or account, change its playbook's accounts |
| a playbook | accounts (in order), model, env sets (in order), variables, settings (launcher, login, global instructions, failover, agent, status line), rename, drop |
| an account | give it to a playbook, make it the default, settings (access, description, models), drop |
| an env set | variables, attach it to a playbook, description, drop |
| the defaults | env sets, account, failover |

**Keys:** `↑↓`/`jk` move, `/` filters the list, `space` folds a group, `r` reads
again, `?` is help, `q` quits.
- `f` opens the finder: one line that sessions, playbooks, accounts, env sets
  and actions answer. `is:limit`, `is:working`, `is:idle`, `is:quiet`,
  `@<account>`, `cwd:<text>` (in the folder's path) and `wt:<text>` (in the
  worktree's name or path; `wt:` alone is every session with one) narrow it
  to sessions. A path matches as shown, with `~`, and in full when the text
  starts with `/`. `enter` goes to the object, or starts the action.
- `c` shows `SHOW CREATE … --skip-secrets` of the selection.
- `y` copies with OSC 52, the terminal's own clipboard
  (`tea.SetClipboard`): a session's `resume` command (`cd '<cwd>' && <launcher>
  --resume <id>`), another object's `SHOW` statement, the whole SHOW CREATE
  text, or the statement of a plan, its credentials masked.
- `e` writes `<name>.cpb` in the current folder: the same SHOW CREATE text.
  - If the file exists, the TUI asks first: `Replace <name>.cpb? Type y to
    replace; any other key keeps it.` The question comes before the folder,
    so a deep folder never hides it. Only a typed `y` replaces the file.
  - Both writes are atomic. The content goes to a temporary file in the
    same folder, then is linked to a new name, or renamed over an existing
    one.
  - So a failed write leaves the old file, and a symlink with that name is
    replaced rather than written through.

**Secrets.**
- **Stored values** are never displayed, since cpb's `--json` has already
  withheld them: a reference shows as `FROM '<ref>'`, a plaintext credential
  as `(redacted, plaintext)`. The TUI has no reveal key, and `SHOW CREATE`
  always runs with `--skip-secrets`.
- **Typed ones** are masked as they are typed, by the name rule of
  [Redaction](#redaction) or a credential's known shape, on every screen, in
  the log and on the clipboard. A form refuses one and asks for a reference;
  the forms offer no `AS PLAINTEXT`.
- **Statements go to cpb on stdin**, never in arguments, which other processes
  can read, nor in a file.
- **Control characters** in a name or a description are shown as spaces.

**No resume in the TUI.** Sessions shows the live ones, and a live
session is not resumed. `y` copies the command that resumes one once it
ends. Past sessions open in Claude Code's picker: `<launcher> --resume`.

**Refresh.** `SHOW SESSIONS` and `SHOW USAGE` are read again every 5 s while a
screen that shows them is up. Everything is read again on `r` and after a
change.

**The terminal.**
- **Start.** `cpb tui` needs a terminal on stdin and stdout. Off one, it
  exits 1 with `cpb tui needs a terminal; use cpb SHOW … --json for
  scripts`.
- **Given back as found.** It takes raw mode and the alternate screen, and
  restores both however it ends: bubbletea does so on `q`, a panic, SIGINT
  and SIGTERM. SIGHUP, which bubbletea leaves to the default action, is
  handled as a quit, so a closed terminal window restores it too. A
  statement being applied then runs to its end first.
- **Resize.** It redraws on SIGWINCH.
- **Colour.** It asks the terminal for its background (OSC 11) and picks
  colours that read on it; until there is an answer, the selection is reverse
  video. Colour only repeats what a mark or a word says, so `NO_COLOR`, which
  takes the colours out, loses nothing.
- **Width.** It is laid out for 80x24 and up; a narrow list drops its least
  useful columns first. Text is measured in cells, so CJK names line up.
- **No startup cost for other commands.** The TUI is a
  [bubbletea v2](https://github.com/charmbracelet/bubbletea) program,
  pinned exactly: `charm.land/bubbletea/v2` v2.0.10, `charm.land/bubbles/v2`
  v2.1.1 and `charm.land/lipgloss/v2` v2.0.6. Linking them costs other
  commands nothing, and two permanent tests keep it that way:
  - **No terminal I/O at startup** (`TestNoTerminalQueryAtStartup` and the
    arena check `tui-ok`). Under a pty that answers nothing, `SHOW
    PLAYBOOKS`, `SHOW SESSIONS`, a launcher-style `run` and bare `cpb` must write
    no terminal query (`ESC]`, `ESC[6n`, `ESC[c`, `ESC[>`), and must not
    stall. bubbletea v1 fails it: its package `init` queries the terminal's background colour in every command and waits up to 5 s for a reply.
  - **No slow package initializer** (`TestNoSlowPackageInit`). Under
    `GODEBUG=inittrace=1`, no package may take more than 5 ms to
    initialize.
  - **bubbles is held at v2.1.1 for that reason.** bubbles v2.2 and later
    require go-runewidth v0.0.27, whose `init` precomputes a width table
    for all 65,536 BMP runes: about 48 ms of CPU in **every** cpb process
    and launcher. v2.1.1 resolves go-runewidth to v0.0.24, whose init
    takes 0.2 ms. Bump bubbles only when its go-runewidth no longer does
    that; the test fails otherwise.

### `cpb ask [<playbook>] [--json] [--no-history] [--model <model>] [--account <account>] [--allow-other-provider] "<request>"`

`cpb ask` answers a request in plain words with the cpb command or commands
that do it. A model proposes the plan; cpb checks every step and shows it.
It never runs a step: the user copies what they decide to run. The guide is
[Ask in plain words](docs/guides/assistant.md).

```
$ cpb ask "list the env profiles"
Your env sets.

  cpb SHOW ENVS
      Lists the env sets (v3 called them env profiles).
```

The request is the arguments joined with spaces, so quoting is optional
until a word starts with `-`. Words of cpb v3 (`env profile`, `alias`,
`install`, `--env-profile`) are understood and answered in v4 terms.

**Addressing a playbook.** `cpb ask work "how many of your sessions are
live?"`: with more than one argument, a first one that names a playbook
(its directory name first, then a manifest launcher, as a launcher command
resolves) addresses the question to it, and the rest is the request; "you"
in the request means that playbook. Quote the request in this form. A
single argument is always the request. The question then signs in the way
a launch of that playbook would, decided from its manifest and stores
without preparing a launch (nothing in the playbook changes):

| The playbook | Signs in with |
|---|---|
| uses the machine's token (`auth status`: `token`) | the machine token, as `CPB_ASK_LOGIN=token` does |
| shares the machine's login (`shared-login`, on `machine` or an `auth = 'claude_login'` account) | Claude Code's own login on this machine |
| has its own login (`isolated-login`, a grant in its store or Keychain) | that login: its directory is Claude Code's config directory for the call, and no other credential is passed |
| runs on an Anthropic account that signs in with a Claude token (`claude_token`) | that token, as `--account` signs in (below) |
| has no login of its own, runs on an account that signs in with a key or a token of another kind (`playbook-token`, `api_key`, `auth_token`, a helper), or cannot be launched | refused, nothing sent |
| routes away from Anthropic | refused, nothing sent: `<name> sends its requests away from Anthropic (route away), and cpb ask asks Anthropic only`; on a gateway account the refusal names it and `--allow-other-provider`, which asks there ([below](#asking-another-provider)) |

**Signing in on an account** (since v4.4.0). `cpb ask --account <account> "<request>"`
signs the question in on one of your accounts instead, as a launch on it
would. With a playbook named (`cpb ask <playbook> --account <account> …`)
it signs in as `cpb run --account <account> <playbook>` would: the account
must be one that playbook may run on, and the table above is read for a
launch on that account, not on the one the playbook picks by itself. It is
how to keep asking when your Claude login has hit its limit. An empty
`--account` (an unset variable) is a usage error, exit 2, never the default
login. The account:

- must be an Anthropic one (`provider = 'anthropic'`) with no request
  headers of its own: another provider is refused (`account <a> sends its
  requests away from Anthropic (provider gateway), and cpb ask asks
  Anthropic only: nothing was sent`, followed, for a gateway account, by
  how to ask there anyway with `--allow-other-provider`,
  [below](#asking-another-provider)), as are headers, which cpb ask does
  not send. cpb ask sets no base URL, so the question goes to Anthropic's
  API as every question does;
- signs in with a Claude token (`claude_token`) or a Claude login
  (`claude_login`). A Claude token goes into the child's environment as
  `CLAUDE_CODE_OAUTH_TOKEN`, the one credential, with a new, empty
  `CLAUDE_CONFIG_DIR` removed afterwards, as `CPB_ASK_LOGIN=token` does. A
  reference is resolved by your secret helper, which execs claude with the
  token set, as at launch, and runs with the child's allowlisted
  environment; cpb never reads the value, and with no helper configured
  the call is refused before anything is sent. A Claude login is the
  playbook's own when it is isolated, else Claude Code's own on this
  machine (also for a question addressed to no playbook), and an Anthropic
  key or token in the environment is dropped, as a launch on the account
  blocks it. Any other kind (`api_key`, `auth_token`, a helper, `cloud`,
  `none`) is refused, nothing sent;
- is `access = 'listed'` only with a playbook that lists it named.

`--account machine` is the implicit account, as for `cpb run --account
machine`: with no playbook named, the way a question signs in without
`--account`; with one, a launch of it on `machine` (allowed only when it
lists no account, or lists `machine`), whatever `DEFAULTS` names.

#### Asking another provider

(since v4.5.0) `--allow-other-provider` lets a question leave Anthropic:
`cpb ask --account <account> --allow-other-provider "<request>"`, or `cpb
ask <playbook> --allow-other-provider "…"` for a playbook whose account is
a gateway one. Without the flag such an account is refused, and the
refusal says how to ask there anyway and what goes:

```
$ cpb ask --account glm "list my env sets"
Error: account glm sends its requests away from Anthropic (provider gateway), and cpb ask asks Anthropic only: nothing was sent. To ask there anyway, add --allow-other-provider. Then account glm's gateway at https://gw.example.net receives, signed in with the account's own credential: the request; the names of your playbooks, launchers, env sets, defaults and accounts, each playbook's route, account and login class, and each account's provider and login class; the cpb version and the playbooks root (with ~ for your home, in full when it is outside it); what the model reads through cpb's tool (versions, plugin, MCP server and skill names, and session counts, kinds, statuses, times and models); and what Claude Code itself sends, the platform and OS version among them. It neither reads nor writes your ask history and does not send .ask/CLAUDE.md, with or without --no-history, so a follow-up that leans on an earlier answer does not work there.
```

With the flag:

- **The account** is a gateway one (`provider = 'gateway'`) that signs in
  with its own credential: `auth_token` or `api_key` (by reference or
  stored AS PLAINTEXT), `helper`, or `auth = 'none'`. A Bedrock, Vertex or
  Foundry account is refused (`--allow-other-provider asks a gateway
  account only`), and so is one that would send your Claude login or token
  to the gateway (`claude_login_trusted`): a Claude credential stays on
  Anthropic, with the flag or without. The flag lifts a playbook's refusal
  only when its account alone sends it away: a launch of it on that account
  must plan cleanly, with no layer, settings file or reserved variable
  routing or signing it in beside the account, and the account must be a
  named one, not one derived from a layer's route. A playbook routed by
  more than its account, or whose route does not resolve, is refused as
  before, with `--account` as without.
- **The child's environment** is the allowlist below, without any
  Anthropic key or Claude token, plus what a launch on the account sets:
  `ANTHROPIC_BASE_URL`, its model variables and its credential, with a new,
  empty `CLAUDE_CONFIG_DIR`, removed afterwards, so no stored login can be
  reached, and an empty `ANTHROPIC_CONFIG_DIR` inside it. A keyless account
  (`auth = 'none'`) gets `ANTHROPIC_AUTH_TOKEN=cpb-no-credential`, the
  fixed, non-secret placeholder a launch on it gets, since Claude Code does
  not start with no credential at all. A credential or a
  header by reference is set by your secret helper, the headers joined by
  cpb's header step, and an `apiKeyHelper` is passed as a call-only
  `--settings`, as at launch. No value is on an argument list.
- **The model** is `--model`, else the account's `model`, else
  `CPB_ASK_MODEL`, else `sonnet` (the account's `sonnet_model` names it).
- **A notice** on stderr says where the question goes before it is sent:
  `cpb ask: --allow-other-provider: asking account glm's gateway at
  https://gw.example.net, not Anthropic, without your ask history or
  .ask/CLAUDE.md.` It names the scheme and host only: `http://` says the
  credential goes unencrypted. A failure ends with the same place.
- **The gate** below allows the account's `ANTHROPIC_BASE_URL` and nothing
  else; the proxy refusal stands.

**What goes there:** the request; the names of your playbooks, launchers,
env sets, defaults and accounts, with each playbook's route, account and
login class and each account's provider and login class; the cpb version
and the playbooks root (spelled with `~` below your home, in full outside
it); whatever the model reads through cpb's tool (versions, plugin, MCP
server and skill names, session counts, kinds, statuses, times and models);
and what Claude Code itself sends, the platform and OS version among them.

**What does not:** the ask store. Such an ask neither reads nor writes it,
with or without `--no-history`: no history and no `.ask/CLAUDE.md` in the
prompt, a tool that offers and runs no `SHOW ASK`, and nothing recorded, so
`history.md` is left byte for byte as it was and another provider's answer
never reaches a later ask. The cost: a follow-up that leans on an earlier
answer ("I meant accounts") does not work on these asks.

The flag changes nothing for an Anthropic account.

Only the playbook's login is used: its `CLAUDE.md`, settings, hooks, plugins
and MCP servers stay out (`--setting-sources project`, as below), and its
env sets and variables are not applied. `CPB_ASK_LOGIN` applies only to a
question addressed to no playbook. Claude Code itself updates the
directory's own state files (`.claude.json`), as any run of the playbook
does.

**Who answers.** Claude, through this machine's Claude Code: one `claude -p`
call, to Anthropic's API, directly, unless `--allow-other-provider` sends it
to a gateway account ([above](#asking-another-provider)). By default it signs in with
Claude Code's own login on this machine, and cpb reads no credential and
holds no key. The child process is built so that nothing else can join in:

- **Its environment is an allowlist:** `PATH`, `HOME`, `USER`, `LOGNAME`,
  `SHELL`, `TERM`, `LANG`, `LC_*`, `TMPDIR`, `XDG_RUNTIME_DIR` and
  `DBUS_SESSION_BUS_ADDRESS`, plus `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`.
  `ANTHROPIC_API_KEY` and `CLAUDE_CODE_OAUTH_TOKEN` are kept only when the
  environment routes to Anthropic by EXPLAIN's egress rule: a key that came
  with another endpoint belongs to it. Every other variable is dropped:
  `ANTHROPIC_BASE_URL`, `CLAUDE_CONFIG_DIR`, the proxy variables, the CA
  variables, and any future route variable. No env set, `DEFAULTS` or
  playbook layer applies.
- **Its flags:** `-p --setting-sources project --strict-mcp-config
  --mcp-config <cpb's tool> --allowedTools mcp__cpb__query --tools ""
  --disable-slash-commands --no-session-persistence --max-turns 8
  --system-prompt <the reference> --json-schema <the plan> --output-format
  json --model <model>`.
  No user settings (their `env`, hooks, plugins, `apiKeyHelper`), no user
  memory (`~/.claude/CLAUDE.md`), no MCP server, no tool: the model can read
  nothing beyond what cpb sends. Managed (enterprise) settings apply, as to
  every Claude Code run.
- **Its working directory** is a new directory, removed afterwards, outside
  home and outside every instruction tree: under the system temp directory,
  else under `/tmp`, else the call is refused (`no temporary directory
  outside your home and outside every CLAUDE.md tree: set TMPDIR to one`). A
  base is passed over when a `CLAUDE.md`, a `CLAUDE.local.md` or a `.claude/`
  sits in it or in any directory above it, symlinks resolved: Claude Code
  takes the `CLAUDE.md` files of a session's working directory and of every
  directory above it, so none can join.
- **The model:** `--model`, else `CPB_ASK_MODEL`, else `sonnet` (on a
  gateway account, its own `model` comes before `CPB_ASK_MODEL`).
- **Signing in, `CPB_ASK_LOGIN`:**
  - `claude`, the default: Claude Code's own login on this machine. cpb
    reads no credential and sets no `CLAUDE_CONFIG_DIR`.
  - `token`: cpb's machine token, the long-lived token every launch injects
    (`~/.config/claude-code/oauth-token`, or `CPB_OAUTH_TOKEN_FILE`), read at
    the call. It goes into the child's environment as
    `CLAUDE_CODE_OAUTH_TOKEN`, replacing any Anthropic key or token the
    environment carried, and nowhere else: not its arguments, its input, a
    file, a log or cpb's output. The child gets a new, empty
    `CLAUDE_CONFIG_DIR` beside its working directory, removed afterwards, so
    a refused token cannot fall back to a stored login. Without a machine
    token, `token` refuses before anything is sent.
  - Any other value is a usage error. Neither mode falls back to the other.
- **One Anthropic-only gate**, on the child's final environment, whatever the
  mode: any `ANTHROPIC_*_BASE_URL`, `ANTHROPIC_UNIX_SOCKET`, the Bedrock,
  Vertex or Foundry switch, a proxy variable (`HTTP_PROXY`, `HTTPS_PROXY`,
  `ALL_PROXY`, `NO_PROXY`, either case) or a trust-store variable
  (`NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `SSL_CERT_DIR`,
  `NODE_TLS_REJECT_UNAUTHORIZED`) in it refuses the call, naming the
  variable and never its value, and nothing is sent. On a gateway account
  with `--allow-other-provider`, the account's `ANTHROPIC_BASE_URL` is the
  one route variable allowed.
- **No proxy:** a proxy and an added certificate authority together could
  read the question and the credential, so cpb ask does not run through
  one. When the caller's environment sets `HTTP_PROXY`, `HTTPS_PROXY` or
  `ALL_PROXY` (either case), it refuses before anything is sent, with exit 1:
  `cpb ask does not run through a proxy yet, and HTTPS_PROXY is set here:
  nothing was sent. If Anthropic's API is reachable without it, run: env -u
  HTTPS_PROXY cpb ask ...`. (Started without the proxy, Claude Code would
  only retry an unreachable API for minutes.) `NO_PROXY` alone is no proxy.
- **A time limit:** a call that has not answered after 3 minutes is
  stopped: `Claude Code did not answer within 3m0s`, exit 1.
- **No login, or an error:** one line naming Claude Code's own message and
  `run claude and /login, or set ANTHROPIC_API_KEY` (on `--account`, the
  account it signed in on), then, when you have Claude token accounts open
  to any playbook, `or ask on another account: cpb ask --account <account>
  "<request>" (yours: <names>)`, never the one that failed; exit 1. A hit
  usage limit is such an error. It never falls back to another route.

**Its one tool.** The model's only tool is cpb itself, read-only:
`cpb --playbooks-dir <root> ask-tool`, an MCP server over stdio that Claude
Code starts for that call and that is granted alone (`--allowedTools
mcp__cpb__query`; Claude Code's own tools are off). It is a hidden command.
- **It reads, and nothing else.** Its one tool, `query`, takes a statement and
  accepts only `SHOW PLAYBOOKS`, `SHOW PLAYBOOK <name>`, `SHOW ENVS`,
  `SHOW ENV <name>`, `SHOW DEFAULTS`, `SHOW SESSIONS [FOR PLAYBOOK <name>]`,
  `EXPLAIN PLAYBOOK <name>`, `SHOW ASK HISTORY [FOR PLAYBOOK <name>] [BEFORE
  <id>] [LIMIT <n>]` and `SHOW ASK RECORD <id>`; anything else is refused
  with that list.
  A `SHOW` runs in that process, as its `--json` form. `EXPLAIN` is built by
  the tool itself (below), since EXPLAIN's own login check reads credentials.
- **It returns a cut-down view**, never the `--json` as it is:

  | View | Returns |
  |---|---|
  | a playbook | `name`, `version`, `launcher`, `envs`, `login`, `global_instructions`, `agent`, `model`, `always_sandboxed`, plugin ids with `enabled`, marketplace, MCP server and skill names |
  | an env set | `name`, `used_by`, `default`, and `route` as below |
  | `DEFAULTS` | `envs` |
  | sessions | `count`, and per session `playbook`, `launcher`, `kind`, `status`, `started_at`, `last_active`, `model`, `claude_version` |
  | `EXPLAIN` | `playbook`, `route` (`anthropic` or `away`, judged as cpb ask judges a playbook's route), `login` and `global_instructions` as the manifest sets them |

  Never a variable, a value or reference, a description, a path, a source,
  a session's folder, id, title or resume command, or a credential. An
  error comes back as its first line, home spelled `~`.
- **It touches no credential.** The tool process never reads, opens or
  checks for the token file, a login store (`.credentials.json`) or a
  Keychain item, not even to see whether one is there. So it reports no auth
  class (a token, a stored login): only the `login` setting, `shared` or
  `isolated`, as the manifest says.
  A test runs every view with a trip on each of those and fails if one fires.
- **It starts with a clean environment.** Claude Code hands a stdio MCP
  server its whole environment, the token included, so the MCP config starts
  the server through `env -i`, with only `HOME`, `PATH`, `USER`, `LOGNAME`,
  `LANG` and `TMPDIR` from cpb ask's own environment, what reading the
  registry needs: the server never holds a credential, not even
  in its initial environment (`/proc/<pid>/environ` on Linux). It also drops
  any credential-looking variable it finds, a second guard.
- **The protocol:** one JSON-RPC object per line; `initialize`, `ping`,
  `tools/list`, `tools/call`; any other method is "method not found".

**What it sends.** The request, and one object describing what is installed,
by name: cpb's version, the playbooks root spelled with
`~`, each playbook's name, launcher, attached env set names and whether it
is always sandboxed, each env set's name and whether it is in `DEFAULTS`,
the `DEFAULTS` names, the names of playbooks whose manifest cannot be read, the playbook the question is addressed to (`addressed`), and for each playbook and env set its `route`:
`anthropic`, `away` (another endpoint, or one set by a reference) or
`unknown` (a layer that does not resolve), computed on this machine: a
playbook's from the account a launch of it runs on, as a launch step's
(below), an env set's as EXPLAIN's `route.egress` is. Never a variable's value, a reference, a
description, the secret helper or a credential. What the model reads with
its tool is the cut-down views above. Claude Code adds its own
environment block (the working directory, platform and OS version). The
reference cpb sends as the system prompt is built into the binary, with
this specification's grammar block.

**The plan** the model returns is `{"answer", "steps": [{"args", "why"}],
"notes"}`; `args` is a step's argument vector after `cpb`. cpb decides each
step:

| Status | When | Shown |
|---|---|---|
| `ok` | a statement that parses, or `run`, `start`, `play`, `update`, `auth status` or `tui` whose flags and names check out | the command, its line, its `!` lines and notes |
| `placeholder` | an argument holds `<…>` | the command and `fill in <…> first` |
| `rejected` | anything else: another program, a global flag, `self-update`, `self-uninstall`, `completion`, a statement that does not parse, a launch or `update` naming an unknown playbook or env set, a launch naming its own `--playbooks-dir` or `--launcher-dir`, a launch over a manifest that cannot be read | `not proposed: <reason>` |

**What to know before running a step** (`!` lines), decided by cpb from the
parsed step, never by the model:

- **destructive:** `DROP PLAYBOOK`, `DROP ENV`, `CREATE OR REPLACE ENV`,
  `APPLY` without `--dry-run`; the clauses `UNSET`, `BLOCK`, `RESET`, `DROP …`,
  `RENAME TO`, `SET launcher = ''`; `start --delete`; `--sandbox-fresh`;
- **credential:** a credential-looking key set or removed (the redaction
  rules), `SET … FROM` a reference, `login`, `secret_helper`,
  `CLAUDE_CODE_OAUTH_TOKEN`, `--env-file`;
- **fetch:** `CREATE PLAYBOOK … FROM`, `ADD MARKETPLACE`, `ADD PLUGIN`,
  `ADD SKILL`, `ADD MCP SERVER`, `play`, `update`. The line shows the source
  as written.

**A launch that routes away.** A `run` or `start` step's route is the
account it runs on, resolved as the launch resolves it (*Which account a
launch runs on*): the step's `--account`, else the first account of the
governing manifest of the config directory the launch binds (the
playbook's, or the caller's `CPB_CONFIG_DIR` for `run`; the directory's own
for `start`), else the `DEFAULTS` account, else `machine`. `machine` and an
`anthropic` account route to Anthropic; any other account, and a launch that
would be refused (a layer that sets a variable an account owns, an account
the playbook may not use), count as away. The caller's environment does not
count: every launch removes its routing variables. A step with `--env-file`
is not read and counts as away. A step whose route is not Anthropic's is shown
as `(cd /tmp && cpb …)`: run from outside home, no `CLAUDE.md` of the
caller's directory or of home goes to that endpoint. When the caller's
directory has such files, the plan names them. A launch that comes after a
step changing the registry (a write statement, an `APPLY`, `play`,
`update`) is shown as routing away too, with a note: cpb ask judges each
step against the registry as it is now. A `start` without a
sandbox notes that its directory shares the machine's login, so a `/login`
in it replaces the machine's.

**Nothing runs.** cpb ask shows the plan and stops; it has no way to run a
step. `--json` prints the checked plan instead: each step's `args`, `why`,
`command`, `status`, `reason`, `guards` as `{"kind", "what"}`, `route_away`
and `cpb_notes`.

**The request is checked first.** Before anything is sent, a request that
holds a credential-shaped value is refused, exit 1, naming what was found
and never the value: `the request looks like it holds a credential
(ANTHROPIC_AUTH_TOKEN=...): nothing was sent. Leave the value out and name it
instead, e.g. <token>`. It looks for `KEY=value` or `KEY: value` whose key the
redaction rules call a credential and whose value is not a reference, a
placeholder or a plain setting; a URL with a password; words with a known
credential's shape ([Redaction](#redaction)); and, since a request is prose
and not a setting, long key-shaped runs, except a hash that follows `sha256`, `commit` and the like.

**The ask store** (since v4.5.0). `<root>/.ask/` holds what cpb ask carries
from one ask to the next; nothing else in cpb reads it.

- `CLAUDE.md`: your standing context, in your own words ("my router account
  is the one I call the box"). cpb only reads it. Its text goes with every ask,
  after the installed state and labelled as yours, up to 8 KB (past that, cut
  and marked). It is checked like a request: one that holds a credential
  refuses the ask before anything is sent, naming the file and the key.
- `history.md`: one markdown record per answered ask, appended and never
  rewritten: delete the file to forget, and cpb starts a new one. The
  directory is made `0700` and the file `0600`; one readable by others gets a
  warning. A record's heading is its index line, `## <time> · <playbook> ·
  <id>`: the time in RFC 3339, the playbook the ask was addressed to (`-` for
  none), and an id `r-<YYYYMMDD-HHMMSS>-<4 hex>`. Below it: `**Asked:**`, the
  answer, the steps as shown (a rejected one with cpb's reason, a step's `!`
  lines kept) and the notes. Every part after `**Asked:**`, a step's `!` lines
  and the reason it was not proposed among them, that looks like it holds a
  credential is written as `<withheld: it looked like it held a credential>`.
  A line of the record that starts with `#` is written as `\#`, so nothing in
  an answer can start a record or end one; a record runs from its heading to
  the next line that parses as one. A write cut off before its last newline
  leaves that record short, and the next write starts on a line of its own.
  Nothing is written for an ask that is refused or gets no answer.

Every ask hands the model, after the installed state, the index lines of the
last 20 records (newest first, each with what was asked, on one line)
and the last record in full, the last addressed to the same playbook when the
ask names one. The model's tool reads further back with `SHOW ASK` (below),
so the model decides how far. History is the past: the installed state is the
present, and the reference tells the model so. `--no-history` keeps one ask out: it
neither reads the history nor adds to it, and the model's tool offers no `SHOW ASK` and
refuses one. With `--json` the plan carries
`record`, the id it was written as. A `CLAUDE.md` or `history.md` that is not
a regular file (a link), or a `.ask` that is not a directory (a link), is refused,
naming it: what is read is sent. The files are opened without following a link. A record
that cannot be written is a warning; the plan is still shown.

**Reading it: `SHOW ASK`.** The same two statements read the history from the
command line and through the model's tool:

```
SHOW ASK HISTORY [FOR PLAYBOOK <name>] [BEFORE <id>] [LIMIT <n>] [--json]
SHOW ASK RECORD <id> [--json]
```

- **`SHOW ASK HISTORY`** lists index lines, newest first: `TIME PLAYBOOK ID
  ASKED`, what was asked, on one line. `FOR PLAYBOOK` keeps the asks
  addressed to that playbook (one that is gone too: history is the past);
  `BEFORE <id>` starts after that record; `LIMIT` is 20 by default, a whole
  number from 1 to 200. When older records match, a last line names the
  statement that lists them, `<n> older: cpb SHOW ASK HISTORY … BEFORE <id>`.
  No history prints `No asks are recorded (<path>).` `--json` is an array of
  `{time, playbook, id, asked}`, `-` as the playbook of an ask addressed to
  none.
- **`SHOW ASK RECORD <id>`** prints one record as it is in `history.md`;
  `--json` is the object above with `text`, the record.
- An `<id>` that is not the shape `r-<YYYYMMDD-HHMMSS>-<4 hex>` is a parse
  error, never quoted back; one that is not in the history is refused, `no
  record <id> in the ask history`. They read `<root>/.ask/history.md` and
  nothing else, the same file checks as an ask (a link is refused). The
  tool returns their `--json`. A record holds what was asked and answered, as
  it was recorded: a step's command as it was shown, a path in it among them.
  It holds nothing of the installed state that the tool's cut-down views would
  have withheld unless the user or the model wrote it, and a part that looked
  like a credential was withheld when it was written.
- Like `SHOW SESSIONS`, `SHOW ASK` reserves no word: `ask`, `history`,
  `record` and `limit` can still name a playbook. A playbook file cannot
  hold it (it only reads).

**Exit codes:** 0 shown; 1 refused (a credential in the request or in `.ask/CLAUDE.md`, a link in the ask store, a proxy, `CPB_ASK_LOGIN=token` without a
machine token, the gate, an addressed playbook it cannot sign in as) or no
plan from Claude; 2 a usage error (no request, an unknown `CPB_ASK_LOGIN`).

`cpb "<plain words>"` is read as a quoted statement; when it does not parse
and its first word is not a statement keyword, the error adds `Not a
statement? Ask in plain words: cpb ask '<plain words>'`, unless they say
"secret" or hold a reference: a misspelt `CREATE SECRET` may hold the value.

### `cpb auth status [name...]`

Read-only view of how each playbook authenticates and what its stored login looks like. Nothing is written, no credential value is read into the output, no network call is made, no process is spawned unless `--claude` is given.

```bash
cpb auth status                 # every playbook, ~/.claude first
cpb auth status sre router      # named ones
cpb auth status --json
cpb auth status --claude        # add 'claude auth status --json' per directory
```

**Columns:**

| Column | Meaning |
|--------|---------|
| `MODE` | How a launch would authenticate, on the account it runs on, decided exactly as `run` decides it: `token` (the machine account, its token file injected), `playbook-token` (a `claude_token` account), `shared-login` (stored login, shared store; `shared-login (token blocked)` when the playbook blocks the machine's token or runs on an `auth = 'claude_login'` account, `token_blocked` in `--json`), `isolated-login` (`isolated_login`), `account` (the account's own credential, no Claude login), `error` (the launch would be refused, reason in `NOTE`: a layer that sets an account's variable, an account that cannot be resolved, a shared playbook on an account with no Claude login). An isolated playbook on a `claude_token` account is `playbook-token (isolated)`, matching the launch, which injects that token; when it holds a login of its own on macOS the launch is refused, and the mode is `error` with the refusal in `NOTE`; the same holds for `account`. A token a layer sets (`DEFAULTS` included) is `error`, never a token mode. For `~/.claude`, which cpb does not launch, only an exported `CLAUDE_CODE_OAUTH_TOKEN` counts as `token`. |
| `STORE` | What sits at `.credentials.json`: `symlink -> <target>`, `file`, `file (no grant)`, or `absent`. |
| `EXPIRES` | The stored grant's `expiresAt` as `in 6h12m`, `expired`, `unknown`, or `-` when there is no grant. |
| `DAEMON` | Claude Code's `daemon-auth-status.json`: `auth_required` when its `since` is at or after the current grant's refresh instant (`expiresAt` minus 4 minutes, the daemon's proactive-refresh lead) and the row is a stored-login mode, `<status> (stale)` otherwise (the file is never cleared on recovery; under a token mode the stored login is quarantined and unused; for an isolated playbook whose store is still a symlink to the shared one, the marker concerns a login the launch detaches, so it never counts against that playbook), `-` when absent. |
| `NOTE` | `launch refused` (with a sanitized reason: no file content is ever echoed), `re-auth required`, `no login; stale account state, purged at launch` (an isolated playbook without a login of its own still carrying `oauthAccount` or cached feature flags; `--json` lists them under `stale_identity`), `stale account state, purged at launch (the shared login is detached at launch)` (the same, for an isolated playbook whose store is still a symlink to the shared one), `login in the Keychain (used at launch)` (no grant in the store, but Claude Code's Keychain item for this login exists: on macOS a login lives in the Keychain, under `Claude Code-credentials` for the machine and `Claude Code-credentials-<first 8 hex of sha256(CLAUDE_CONFIG_DIR)>` for a playbook, probed for presence only, never read), `login unknown (Keychain not readable)` (the probe could not answer), `login unknown (.credentials.json not readable)` (the store exists but cannot be read or parsed; the launch keeps it, and it may hold a login), `no login`, `grant expired (refreshes at launch if the refresh token is still valid)`, or empty. Token modes have no stored login to judge and show nothing. An explicitly empty token set by the manifest or an env set is `shared-login (token blocked)`, matching the launch decision. |
| `CLAUDE` | With `--claude`: `logged in, <subscription>`, `not logged in`, or `error: <reason>`. |

When a long-lived token file exists, a trailing line names it and notes that its own expiry is not recorded anywhere.

`--json` emits one object per row with the raw fields (`name`, `dir`, `mode`, `mode_error`, `token_blocked`, `isolated_login`, `store`, `store_target`, `has_grant`, `expires_at`, `expired`, `daemon_status`, `daemon_since`, `reauth_required`, `stale_identity` (when non-empty), `token_file`, `keychain` (`present` or `unknown`, set only for a stored-login mode whose store holds no grant of its own; absent from the row when the item does not exist), and `claude` when requested: `logged_in`, `subscription_type`, `auth_method`, or `error`). Times are RFC 3339 in UTC. `reauth_required` is only ever true for a stored-login mode with a grant present whose `expiresAt` is known and a marker whose `since` is known; a marker that cannot be ordered against the grant is reported as stale.

**Errors:**
- Named playbook not found → `unknown playbook "x". `cpb SHOW PLAYBOOKS` lists them`

### `cpb update <name>`

Updates a playbook from where it came from: a playbook kept by `cpb play` (a `[play]` record) fetches its recorded recipe again (see *`cpb play`*); one with `[source]` metadata in its `.playbook` updates from that source; one an `APPLY` gave name-less statements (an `[apply]` record) gets those files applied again. The CLI owns the update end to end.

```bash
cpb update sre --dry-run   # versions, what it would replace, the migrate step; changes nothing
cpb update sre             # asks about a migrate step on a terminal
cpb update sre --yes       # off a terminal: runs a declared migrate step
```

`--sha256`, `--trust-endpoint` and `--trust-secret` apply to a played playbook only, as for `cpb play`. `--json`, with `--dry-run`, applies to a played or an applied one.

**`cpb update <name>`** fetches a kept playbook's recorded ref again:
- the same sha256: "`<name>` is unchanged", and nothing runs;
- new bytes: the line diff from the kept bytes, a note when a pinned ref now
  serves other bytes ("the tag moved"), the plan, and every confirmation
  again. Then one `ALTER PLAYBOOK` undoes what the old recipe set and the new
  one no longer sets the same way (`UNSET VAR`, `UNSET TOOL`, `DROP PLUGIN`,
  `DROP MCP SERVER`, `DROP SKILL`, `DROP MODEL`, `RESET sandbox.<key>`
  (`always` included), `DROP ENV` for an env set it attached,
  `RESET agent` and `RESET model`, `RESET model_picker`, `RESET statusline`, which takes its refresh with
  it; plugins before their marketplace;
  a login is never unset, not even the one a sandbox needed; a
  played recipe holds neither env sets nor sandbox settings, so for it those
  two never arise), the new bytes are applied, and the record is updated;
- a playbook with none of a `[play]`, a `[source]` and an `[apply]` record
  has nothing to update.

**`cpb update <name>` with an `[apply]` record** reads the recorded files
again as `APPLY` would (`TO <name>` when the record has `to`), and runs only
the name-less statements they give `<name>`. Statements for other
playbooks, and those that name their playbook, are not run:
- first the line diff from the record (`Changes since the last APPLY (sha256
  <old> to <new>):`), or a line saying the files give it the statements they
  gave it at the last `APPLY`. A record that holds a literal the grammar
  now refuses (written before cpb knew the value's shape) stops the update
  with nothing changed, naming the key: give the value a reference or `AS
  PLAINTEXT` in the file and `APPLY` it, which writes the record anew;
- then one `ALTER PLAYBOOK <name>`, listed as `undo`, removes what the record
  says the files wrote and they no longer write the same way: the clauses
  the update of a played playbook undoes, above. So a clause a base file
  dropped is removed from every playbook built on it, at that playbook's
  update: a dropped `USE ENV` stops routing that playbook through the set,
  and a dropped sandbox setting stops widening what its sessions reach. Only
  whether an env set is attached counts: where it sits in the list is the
  files' to say. A removal of a key the files still set is folded away (*A
  setting set more than once*);
- then the statements run, and the record is rewritten;
- `--dry-run` shows the diff and the plan and writes nothing. With `--json`
  the plan is `APPLY --dry-run --json`'s, the undo first, with the record's
  path as its `file` and `0` as its `line`. There is nothing to confirm, as
  for `APPLY`;
- files that no longer give `<name>` a name-less statement are refused
  (`the recorded files give <name> no name-less statements now …`), and so
  is a missing record file. Nothing is written.

**Behaviour (`[source]`):**
1. Resolve the named playbook and require `[source].repository` metadata.
2. Refuse linked playbooks.
3. Validate `[update].preserve` before touching anything, so an escaping path fails before the overlay starts.
4. Fetch `[source].repository` at the recorded branch and source subdirectory into a staging directory.
5. Read the staged source's migrate step, `[update] migrate`: it must resolve inside the staged tree (symlinks may not leave it) to an executable regular file, whose sha256 is taken. Nothing runs that the source does not declare.
6. With `--dry-run`, report the installed version (`version` from the live `.playbook`) against the available one (`version` from the staged `.playbook`, falling back to the staged `VERSION` file); what step 9 would replace. For that, all under the registry lock, which it holds until the comparison ends, it reads the live manifest again and stops as step 8 does when the install changed; writes the manifest into the staged tree as step 11 assembles it, with the mode it would have (the installed manifest's mode masked by the staged one's); and walks the staged tree as step 9 copies it, the same walk, copying nothing: a link to a file or folder inside the source becomes that file or folder, and each folder and file takes the source's mode. Each top-level entry the copy would make that the install lacks is `new`; one it holds otherwise is `changed`: a type, a file's bytes or mode, a folder's mode or entries (the install's own extra entries in it counting, since the folder is replaced whole), or a link's target. For a source that is a git URL the staged tree is a fresh clone, which writes its own bookkeeping, so its `.git` folder counts as changed only when its `HEAD` names another commit: read from regular files reached without a link and never waited on (`HEAD` and a loose ref within a small cap, `packed-refs` a line at a time, whatever its size), and git is not run; when that cannot be read the folder is compared as files. A local source's `.git` is compared as files, like any folder. What the update puts back after the overlay is left out on both sides: the preserved paths of step 10, matched as step 10 matches them (in the install also an entry that is the preserved file under another spelling, unless its folders list both names as written: on a filesystem that ignores case one entry answers to `Settings.json` and `settings.json` and its folder lists one of them, so a shipped `Settings.json` is the preserved `settings.json`; a hard link to a preserved file is listed under both names, a file of its own, which the update replaces); the folders a preserved path's restore creates when the source does not ship them, with nothing else in them; and `skills/<name>` for each `[skills]` record, which the update puts back over the source's `skills/`. A comparison never reads through a link (a link is compared by its target) and never opens a FIFO or a device (one differs from anything else). It says `up to date` only when the versions match and nothing would be replaced, and `same version, other files` when the versions match and something would; and it reports the migrate step with its sha256. Then it stops: the staging directory is removed, and nothing in the install is touched. When the files cannot be compared it says `replaces:  not known (…)` and exits 3; otherwise it exits 0.
7. A declared step is agreed to before anything changes, even one that will not run because a version is unknown: `--yes`, or a yes on a terminal to `Update <name> and run its migrate step (<path>)? [y/N]` (`Update <name> without running its migrate step (<path>)?` when it will not run); otherwise the update is refused (`… declares a migrate step (…); pass --yes to update and run the step, or --dry-run to see the update; nothing was changed`), and a no on a terminal cancels it.

   Until step 9 starts nothing in the install has changed: Ctrl-C (SIGINT) or SIGTERM up to there, or at any point of a dry run, removes the staging directory, says `Interrupted: the staged source was removed; nothing was changed.` on stderr and exits 128 plus the signal's number (130, 143). From step 9 on a signal is handled as before.

8. Take the registry lock and re-read the live manifest. If the install directory is no longer the same filesystem object, or any `[source]` field changed while staging ran, activate nothing.
9. Move every top-level entry the staged source also provides into a timestamped `.<name>.bak.<stamp>` beside the install, then copy the staged source over the install **in place**. Entries the source does not ship — `data/`, `projects/`, `sessions/`, `history.jsonl` and the like — are never read, moved, or copied, so concurrent writes to them cannot be lost. The live root directory keeps its own mode; only entries below it take the source's. A failure at any point rolls back: entries the source **introduced** are removed and moved entries are restored from the backup; if any restoration fails the backup is kept and named in the error rather than deleted. After a successful overlay the backup keeps only the replaced files: the old `.playbook` and the top-level preserved files, which went live again and hold values (`[env]` sets, a login, settings), are removed from it, an empty backup is removed, and the backups of earlier updates are removed, so one backup, the last update's, is kept. A nested preserved path is removed from the backup only when it lies physically inside its entry there. What cannot be removed is a warning naming it. A backup kept by an incomplete rollback is renamed `.<name>.bak.<stamp>.incomplete` (or, when the rename fails, marked by a `.cpb-rollback-incomplete` file inside): no later update removes it, and `DROP PLAYBOOK` keeps it and names it on stderr.
10. Restore the preserved files over the incoming copies: `settings.json`, `settings.local.json`, `.credentials.json`, `.claude.json`, plus every path in `[update].preserve`. A preserved file the source ships but the install did not have is removed rather than adopted, whether it arrived under a moved entry or a newly introduced one. Preserved paths under an entry the overlay never touched are left alone. Whether a preserved path's top-level entry was touched is decided by filesystem identity, not spelling, so on a case-insensitive filesystem a source-shipped `SETTINGS.JSON` is the preserved `settings.json`. Before anything is removed or written, every ancestor between a nested preserved path and its top-level entry is checked for **physical** containment inside that entry (symlinks evaluated, nearest existing ancestor; the final component itself is never followed, so a preserved entry that is a symlink such as the shared `.credentials.json` is recreated as a link). A source that turned a directory on the path into a symlink — pointing outside the install, or into a sibling entry the overlay never backed up — makes the update fail and roll back: `<rel> resolves outside <top>/ after the update (a symlinked ancestor); refusing to restore through it`.
11. Assemble the manifest that goes live in the staged tree before the overlay. What is the install's own comes from the live manifest: the launcher, the login isolation, the `model_picker_defaults` opt-out, `failover`, `label_vars`, the `[source]` record, the `[env]` overrides, the `[sandbox]` block, the `[mcp]` and `[skills]` records statements keep, and the `[play]` and `[apply]` records. A source-shipped `[env]` or `[sandbox]` block is never adopted, not even transiently. The install's `name` is always reset to its directory name. The staged manifest takes the live one's mode masked by its own, so the update never loosens it.
12. Check, still under the registry lock, that the installed step resolves inside the install and has the sha256 agreed to; release the lock; then run it: as `<script> <from-version> <to-version> <install-dir>` with working directory the install and `CLAUDE_CONFIG_DIR`, `CPB_PLAYBOOK_NAME`, `CPB_PLAYBOOK_DIR` in the environment. It may run cpb statements, which take the lock themselves. Steps are expected to be idempotent; the CLI does not track which have run. A declared step is not run, with a warning, when either side has no `version`.

**Errors:**
- No name → `update takes one playbook name: cpb update <name> (cpb self-update updates cpb itself)`
- Target not found → `unknown playbook "sre". `cpb SHOW PLAYBOOKS` lists them`
- No record → `"sre" has no [source], [play] or [apply] record in .playbook; nothing to update from`
- Linked install → `"sre" is linked; native update is disabled to avoid replacing its external source`
- Subdir-selected install → `"sre" uses manifest subdir "...": native update requires a flat playbook`
- A played-playbook flag on a `[source]` one → `--json applies to a playbook kept by cpb play; sre updates from its [source]`
- Install changed while staging → `playbook "sre" changed while the update was staging (deleted, re-created, or re-sourced); nothing activated -- re-run update`
- Migrate step outside the playbook → `the source's migrate step: update.migrate "<path>" resolves outside <root>`
- Migrate step changed after the preview → `"sre" is at code version <v>, but its migrate step was not run: <path> changed between the preview and the run (…)`
- Migrate step exits non-zero → `"sre" is at code version <v>, but its migrate step failed: <err>`

### `cpb self-update`

Updates the running `cpb` binary in place to the newest GitHub release **of its own major version**. A new major version is never installed on its own.

```bash
cpb self-update            # the newest release of this major version
cpb self-update --check    # report the newest of this major and the newest overall; install nothing
cpb self-update --major    # allow a new major version (read its release notes first)
cpb self-update --force    # reinstall even if already on the newest
cpb self-update --allow-unverified  # install it even when no checksum vouches for it
```

**Which release.** With `CPB_UPDATE_VERSION=<tag>` set, that release, and nothing is looked up (it must be a release tag; `--major` for another major; never a downgrade). Otherwise it asks as little as it can:
1. **github.com's redirect first.** `https://github.com/<repo>/releases/latest` redirects to `.../releases/tag/<tag>`, read and not followed, with no token; it is not under the GitHub API's per-IP limit, which a shared address (an office, a company VPN, a CI fleet) exhausts. The release workflow marks Latest only the highest release, so that tag is the newest of all. It is the one chosen when it is in the running version's major, or with `--major`, or when the running build has no major: then GitHub's API is not asked.
2. **Otherwise the release list** from the GitHub API (`/repos/<repo>/releases?per_page=100`, following the `Link` header's `rel="next"`, at most 10 pages): when Latest is of another major (the newest of the running major may be older), or when the redirect names no release.
- **Only releases count:** a release that is a draft or a pre-release is skipped, and so is any tag that is not exactly `vMAJOR.MINOR.PATCH` (`v4.0.0-rc1` is never installed, flagged or not).
- **By number, not by date:** the highest release in the running version's major is installed. A hotfix to an older major published after a newer one is still found.
- **The running version's major** comes from its own version, `vMAJOR.MINOR.PATCH` with an optional pre-release suffix: `v4.0.0-rc2` is major 4, and moves to `v4.0.0` once that is released.
- **A higher major** is named in one line, and nothing more happens: ``v5.0.0 is available, a new major version: run `cpb self-update --major` (read its release notes first)``. `--major` installs the highest release of any major.
- **Never a downgrade:** a running version newer than every release of its major (a build of an unreleased version) stays, `--force` included.
- **A build that is not a release** (version `dev`) has no major version. It refuses without `--major`, saying so; `--check` says so and installs nothing.
- **Fails closed:** if the list is needed and cannot be fetched or read (a rate limit, the network, malformed JSON, a `next` link outside the API base, more than 10 pages), it says why, exits non-zero and installs nothing. The message names each cause (the API's 403 or 429 as a rate limit, `unauthenticated requests share your IP`), the releases page, and the line that needs no lookup, `CPB_UPDATE_VERSION=<tag> cpb self-update`; when Latest is a new major it also names `cpb self-update --major` for it.

It then downloads the asset for the running OS/architecture (`cpb-<goos>-<goarch>`), checks it against the release's `SHA256SUMS` (nothing is installed when that list cannot be had or does not list it, unless `--allow-unverified` is given: *Checksum policy*), makes it executable only then, verifies it by running `--version` against the downloaded file, and atomically replaces the current executable (it stages a temp file in the executable's own directory and `rename`s it into place, so the swap is atomic and never a partial write). Symlinks are resolved first, so a `cpb` reached through a link (a package manager's, say) updates the real binary and leaves the link intact.

```
Current version: v4.1.0
Newest v4 release: v4.3.1
Newest release:  v5.0.0
v5.0.0 is available, a new major version: run `cpb self-update --major` (read its release notes first)
Downloading cpb-darwin-arm64 v4.3.1 (darwin/arm64)...
Checksum verified (sha256).
Updated to v4.3.1 at /Users/you/.local/bin/cpb.
```

If already on the newest release, it prints `Already up to date.` and exits (pass `--force` to reinstall it). If the install directory is not writable (e.g. a root-owned `/usr/local/bin`), it reports that elevated privileges are needed. `GITHUB_TOKEN`, when set, is used for the GitHub API requests to avoid rate limits; it is sent only to `https://api.github.com`, never to another API base, and a request that carries it follows no redirect (an answer that is one counts as a list that cannot be fetched).

When a `CPB_UPDATE_*` variable points it at another repository, API, latest-release page or asset host, one line says so before anything is looked up, `--check` included: the repository, each host asked (the host alone, never the rest of an address), and the variables that set them.

```
Release source:  example/fork from github.com, api.github.com (set by CPB_UPDATE_REPO)
```

**A Nix-managed binary is never replaced.** When the resolved executable lies in
`/nix/store/` (installed through devbox, `nix profile` or the flake), the store
is read-only and content-addressed: replacing a file there would corrupt the
package, and the generic permission advice would suggest `sudo` against it. So
`self-update` and `self-update --force` exit non-zero **before any release lookup** (no
network, whatever the latest version is), telling the pilot to change the
tag in `devbox.json` and run `devbox install` (a `devbox add` with a different
ref appends a second package rather than replacing the first); an up-to-date store binary never answers *Already up to
date.* as if it could update itself. `self-update --check` still reports, and
prints the same hint instead of *Run 'cpb self-update'*. The decision uses the
symlink-resolved path, because under devbox `argv[0]` is the profile's symlink,
not the store.

### `cpb self-uninstall`

Removes `cpb` and everything it created: all playbooks, their launcher commands, any `source <(... completion ...)` lines in shell rc files, the playbooks root directory, and the binary itself. The complete undo for an install.

```bash
cpb self-uninstall               # prompts
cpb self-uninstall -y            # skip the prompt
cpb self-uninstall --dry-run     # show what would be removed
cpb self-uninstall --keep-data   # remove the binary but keep playbooks
cpb self-uninstall --binary-only # remove binary/launchers/completions, keep playbooks (what uninstall.sh runs)
```

**Steps:**
1. For each discovered playbook (unless `--keep-data` or `--binary-only`): remove its directory.
2. Unless `--keep-data` or `--binary-only`, remove the playbooks root directory.
3. Unless `--keep-binary`, sweep **all** launcher symlinks pointing at the binary — every one of them would dangle once the binary is gone, whichever registry root it served. The sweep unions two sources: a resolution scan of the standard launcher directories (the resolved launcher dir plus the `~/.local/bin` fallback), and the launcher receipt file (`~/.local/state/cpb/launchers`, one absolute launcher path per line) in which every launcher the tool creates is recorded — covering custom `--launcher-dir` locations the scan cannot know about. Every candidate is verified to still be a symlink resolving to this binary (or dangling); a link the pilot renamed or repointed resolves elsewhere and is left alone. The reserved name `cpb` is owned by the binary-removal step. Once the launchers are gone, the receipt is removed too. With `--keep-binary`, no launchers are touched: a same-named command may be serving another registry root, and a removed default-root playbook's launcher fails loudly as stale rather than being silently deleted.
4. Unless `--keep-binary`, remove any `source <(cpb completion bash|zsh)` lines from `~/.bashrc` and `~/.zshrc` — after the binary is gone they would error on every new shell.
5. Unless `--keep-binary`, remove the running binary. If removal is denied by permissions, print the `sudo rm <path>` command to run manually rather than failing.
6. Print a summary of what was removed. When completion lines were removed from rc files, remind the pilot that already-open shells still hold the stale completion functions until reloaded. In `--binary-only` mode, state explicitly that the playbooks directory was not touched.

**Flags:**

| Flag | Description |
|------|-------------|
| `-y`, `--yes` | Skip the confirmation prompt |
| `--keep-data` | Preserve the playbooks directory and its playbooks |
| `--keep-binary` | Leave the binary in place |
| `--binary-only` | Remove only the binary, launchers, and completion lines — playbooks stay untouched (the mode `uninstall.sh` delegates to) |
| `--dry-run` | Print what would be removed without changing anything |

`--dry-run` never prompts and never modifies anything. Without `--dry-run` or `-y`, the command prints what will be removed and asks for confirmation.

### `cpb completion [bash|zsh|fish|powershell]`

Generates a shell completion script. Auto-generated by cobra and includes completion for subcommands, flags, and playbook names.

```bash
# zsh
cpb completion zsh > "${fpath[1]}/_cpb"

# bash
cpb completion bash > /etc/bash_completion.d/cpb

# fish
cpb completion fish > ~/.config/fish/completions/cpb.fish
```

Playbook name completion is wired for the commands that take a name: `run`, `auth status` and `update`. It completes the first argument only.

The bash script needs bash 4.2+ and the bash-completion package (it calls `_get_comp_words_by_ref`); the zsh script needs `compinit` to have run (it calls `compdef`). See `docs/guides/installation.md`.

**Planned:** statement completion. Every slot has a closed set, so TAB
could complete verbs, then objects, then existing names of that object, then
the clause keywords valid for it, then keys (from the object's current
entries). It is not built: only the playbook names above complete.

### `cpb` (no arguments)

Prints a one-line description and lists all discovered playbooks with how to run each. The parenthetical shows the playbook's registered command (its launcher, by directory name or manifest launcher); a playbook with none shows `(no launcher)`.

```
cpb (Claude PlayBooks) -- manage isolated Claude Code instances

Playbooks directory: ~/.claude-playbooks

Available playbooks:

  experiment    cpb run experiment    (or: experiment)
  sre           cpb run sre           (or: sre)
  dba           cpb run dba           (no launcher)

Run 'cpb --help' for all commands.
```

Empty state:
```
cpb (Claude PlayBooks) -- manage isolated Claude Code instances

Playbooks directory: ~/.claude-playbooks
No playbooks installed yet. Get started with one of:

  # Your own, from scratch:
  cpb CREATE PLAYBOOK <name>

  # Install one from a source, a Git repository or a directory (SUBDIR picks one out of a monorepo):
  cpb CREATE PLAYBOOK <name> FROM <git-url-or-dir>

Run 'cpb --help' for all commands.
```

**Bare `cpb`** on a terminal ends with one more line, `Browse and manage
them: cpb tui`. Off a terminal, the output is the listing above, without that line.

## Files and state

### The filesystem is the source of truth

There is no index of playbooks and no database. The state cpb reads and writes is: the playbooks root (each playbook directory with its optional `.playbook` manifest, where its launcher is recorded; `.env-sets/`, the shared env sets and DEFAULTS; and `.state/`, cpb's own records about what it does not own: `dirs.toml` for the plain config directories statements target, and `launches/`, one record per live host launch, which SHOW SESSIONS reads for each session's account), the launcher directory (symlinks to the binary that serve as per-playbook commands), the launcher receipt (`<state>/cpb/launchers`, `$XDG_STATE_HOME` or `~/.local/state`: one line per launcher cpb wrote), and a flock lock file in the user cache dir (`<cache>/cpb/registry.lock`, falling back to `<tmp>/cpb-registry-<uid>.lock` when no cache directory can be resolved or created; used only to serialize concurrent mutations — it holds no data). Discovery reads the directories themselves, so a change the pilot makes with `mv`, `rm`, or a text editor is what cpb sees on its next invocation.

### Playbook manifest

The `.playbook` manifest is **optional** and holds **metadata only**. It never affects discovery, and it never declares other playbooks. A directory without a `.playbook` is a perfectly valid playbook.

**Format:**

```toml
version = "1.0.0"
name = "sre"
launcher = "sre"
description = "Site Reliability Engineering assistant"
homepage = "https://github.com/user/repo"
author = "Ramazan Polat"

[source]
repository = "https://github.com/example/playbooks"
branch = "main"
subdir = "playbooks/sre"

[update]
preserve = ["settings.json"]
```

**Fields:**

| Field | Meaning |
|-------|---------|
| `version` | Version of the playbook itself (free-form semver string). Shown by `SHOW PLAYBOOK`. Not enforced by the tool. |
| `name` | Informational. A playbook's name is always its directory name, the one `CREATE PLAYBOOK <name>` gives. |
| `launcher` | The launcher `CREATE PLAYBOOK … FROM` registers when the statement names none. |
| `description` | Human-readable description, shown by `SHOW PLAYBOOK`. |
| `homepage` | Optional URL, shown by `SHOW PLAYBOOK`. |
| `author` | Optional author name or contact, shown by `SHOW PLAYBOOK`. |
| `isolated_login` | When true, detach shared credentials and do not copy global credentials or account metadata into this playbook; while it has no login of its own, account state left from a non-isolated past (`oauthAccount`, cached feature flags) is removed at launch. The machine-global long-lived token and plan descriptors never reach it; a `CLAUDE_CODE_OAUTH_TOKEN` this playbook's own `env.set` (or an env set it uses, never `DEFAULTS`) supplies is honoured as its own token; a token launch over a login of its own is refused instead, never quarantined. The manifest governing a config directory is the nearest valid one walking up from it; an unreadable manifest on the way is reported but does not switch isolation off. |
| `env.sets` | Optional list of env set names (files under `<playbooks root>/.env-sets/<name>.toml`) layered under `env.set`/`env.block` at launch, in list order. A set that is missing, unreadable, or invalid refuses the launch. Install-local. |
| `env.set` | Optional table of environment variables applied to the child `claude` process on every launch, overriding inherited values. Install-local: never adopted from a source. A manifest carrying any `env.set` value is written owner-only (its existing mode masked to `0600`; values may be tokens); otherwise an existing file keeps its mode exactly, and a new one is `0644`. A rewrite never loosens a file. |
| `env.block` | Optional list of environment variable names removed from the child's environment on every launch, even when the shell exports them. Install-local. Blocking `CLAUDE_CODE_OAUTH_TOKEN` makes the long-lived token inactive for this playbook on the `machine` account (stored-credentials path: no injection, no quarantine). The other variables an account owns are removed at every launch whether blocked or not. |
| `env.refs` | Optional table of variable names to secret references, written by `SET VAR <key> FROM '<ref>'`. The configured secret helper resolves each at launch; the value is never stored (see *Secrets (optional)*). A key lives in exactly one of `env.set`, `env.refs` and `env.block`. Install-local. |
| `env.accounts` | Optional list of account names (`<playbooks root>/.accounts/<name>.toml`), written by `USE ACCOUNT`: the accounts the playbook may run on, the first by default (see *CREATE / ALTER / DROP ACCOUNT*). Install-local: `CREATE … FROM` ignores a source's, `update` keeps the installed one. Since v4.2.0. |
| `mcp.<server>.vars` | Written by `ADD MCP SERVER … FROM '<ref>'`: the derived `CPB_MCP_…` variables under which that server's references live in `env.refs`, so `DROP MCP SERVER` forgets them (see *MCP servers*). |
| `skills.<name>.source`, `.branch`, `.subdir`, `.mode` | Written by `ADD SKILL`: where the skill came from, and whether it is a link to a directory (`mode = "link"`) or a copy of a git source (`"copy"`). `DROP SKILL` removes the record with the skill (see *Skills*). |
| `source.repository` | Git URL or local source used by native update. Git installs populate this automatically. |
| `source.branch` | Optional Git branch or tag used by native update. |
| `source.subdir` | Optional source-relative directory selected during native update. Must remain physically below the fetched source, including through symlinks. |
| `update.preserve` | Optional list of install-local paths that survive an update even when the source ships its own copy. Each must be relative to and physically below the playbook root. `settings.json`, `settings.local.json`, `.credentials.json` and `.claude.json` are always preserved and need not be listed. |
| `update.migrate` | Optional migrate step: a script, relative to and physically below the playbook root, that `update` runs after the new files are in place (`<script> <from-version> <to-version> <install-dir>`), once agreed to (`--yes`, or a yes on a terminal). Without it no migration runs. Read from the source being updated to. |
| `sandbox.always` | When true, every launch of this playbook is sandboxed (`run`, launcher dispatch; `start` for a directory carrying the manifest); `--no-sandbox` overrides one launch, loudly. Install-local: `SET sandbox.always = true` writes it, with `isolated_login = true` (`login = 'isolated'`) beside it; never adopted from a source; preserved by `update`. |
| `sandbox.host` | Optional ssh destination (`user@host`; ports and jump hosts through `~/.ssh/config`) where sandboxed launches of this playbook run, with `cpb` and the playbook installed there. `--sandbox-host` overrides it for one launch. Install-local. |
| `sandbox.backend` | Optional sandbox implementation name; `sbx` (Docker Sandboxes), the only one. `--sandbox=BACKEND` overrides it for one launch. Install-local. |
| `sandbox.share_skills` | When true, the backend's shared skills store is mounted into the sandbox (what `sbx` does on its own). Default false: `sbx create` gets `--no-share-skills`, so a sandbox cannot plant a skill a later sandbox runs. Creation-time. |
| `sandbox.secrets` | How backend API keys reach the sandbox: `"proxy"` (default; an empty string is the same as omitting the key) registers them as proxy-injected secrets and hands the sandbox a placeholder; `"env"` passes the values as plain variables. Under `"proxy"`, a key set in the playbook's own `[env.set]` refuses the launch (the manifest is on the mount); keep such keys in env sets. |
| `sandbox.workdir` | Optional default working directory for `run --sandbox`, absolute or `~`-prefixed; `--workdir` overrides it, the invocation directory is used when neither is given. |
| `sandbox.mounts` | Optional list of extra host paths mounted into the sandbox at the same absolute path, each absolute or `~`-prefixed, with `:ro` as the only accepted option (read-only). Nothing else of the host is visible inside. |
| `sandbox.allow_net` | Optional list of hosts (domains, wildcards, CIDR ranges, no whitespace) allowed for this playbook's sandbox on top of the active sandbox policy, applied once when the sandbox is created. The host of an `ANTHROPIC_BASE_URL` the effective environment sets is allowed automatically. |
| `sandbox.claude_version` | Optional Claude Code version (`2.1.263`) installed inside the sandbox at creation; empty runs the sandbox image's own. A playbook routed to a backend that rejects a newer Claude Code's tool schemas pins the last version that works. |
| `play.ref`, `play.url`, `play.sha256`, `play.played_at` | Written by `cpb play --keep`: where the playbook's recipe came from. `ref` is what `cpb update <name>` resolves again (a template name, an https URL, a `github:` ref, or a local file's absolute path); `url` the address the bytes were read from (absent for a local file); `sha256` the recipe's; `played_at` when, in RFC 3339, UTC. The bytes themselves are kept as `.play/recipe.cpb` in the playbook. `cpb update <name>` rewrites both when it applies new bytes. See *`cpb play`*. |
| `apply.files`, `apply.to`, `apply.sha256`, `apply.applied_at` | Written by `APPLY` for a playbook it gave name-less statements: the files named on the command line, fully resolved; `to` when they were applied with `TO` this playbook; `sha256` of `.apply/recipe.cpb`, which holds what the statements wrote, references only; `applied_at` when, in RFC 3339, UTC. `cpb update <name>` applies the files again and rewrites both. See *The `[apply]` record*. |

**Unknown keys are refused.** A key the manifest does not define is an error naming it and its line, `unknown key "<key>" in <path>:<line>`, one per key. The playbook does not launch, and every statement that names it is refused with that error; the other playbooks are not affected (*Unreadable manifests*, below). A manifest written for another version of cpb fails loudly instead of being read in part.

**Errors:**
- Invalid TOML → `invalid .playbook at <path>: TOML syntax error at line <n> (content not shown)`. The parser's own message is never echoed: a manifest may hold credential values under `[env.set]`, and this error reaches the terminal wherever the playbook is named or left out of a list.
- `source.subdir`, `update.migrate` or any `update.preserve` entry escapes its root → `invalid .playbook at <path>: <field> must be a relative path below the playbook root`. One helper validates them all, so the field name is the only difference between them.
- `source.subdir` names a path that does not exist, or is not a directory → `<field> "<value>" not found below <root>: <stat error>` / `<field> "<value>" is not a directory below <root>`. Raised when the path is resolved, so it carries the root it was resolved against rather than the manifest path.
- An `env` key is not a valid variable name → `invalid .playbook at <path>: env.set: invalid environment variable name "<key>"`
- An `env` key is `CLAUDE_CONFIG_DIR` or `CPB_CONFIG_DIR` (any other reserved key is read, and refuses the launch) → `invalid .playbook at <path>: env.set: <key> is managed by cpb and cannot be overridden`
- A key appears in both `env.set` and `env.block` → `invalid .playbook at <path>: env: <key> is both set and blocked`
- An `env.set` value is not valid UTF-8 → `invalid .playbook at <path>: env.set: value of <key> is not valid UTF-8 and cannot be stored in a manifest`.
- A `sandbox.mounts` entry is relative, carries another option than `:ro`, or contains a colon or line break → `invalid .playbook at <path>: sandbox.mounts entry "<entry>" must be an absolute or ~-prefixed path, optionally suffixed :ro`
- A `sandbox.allow_net` entry is empty or contains whitespace → `invalid .playbook at <path>: sandbox.allow_net entry "<entry>" must be a host, wildcard or CIDR without whitespace`
- `sandbox.claude_version` is not `MAJOR.MINOR.PATCH` → `invalid .playbook at <path>: sandbox.claude_version "<value>" must look like 2.1.263`
- `sandbox.workdir` is relative → `invalid .playbook at <path>: sandbox.workdir "<value>" must be an absolute or ~-prefixed path`
- `sandbox.backend` unknown → `invalid .playbook at <path>: sandbox.backend "<value>" is not a known backend (sbx)`
- `sandbox.host` with whitespace, a slash, or a leading `-` → `invalid .playbook at <path>: sandbox.host "<value>" must be an ssh destination such as user@host`
- `sandbox.secrets` not `proxy` or `env` → `invalid .playbook at <path>: sandbox.secrets "<value>" must be "proxy" or "env"`
- An `env.set` value contains a NUL byte → `invalid .playbook at <path>: env.set: value of <key> contains a NUL byte, which cannot be passed in an environment` (refused on write and on read; a NUL in an environment fails every launch). Any other value round-trips: control characters are written as TOML `\uXXXX` escapes.
- An `env.sets` entry is not a valid env set name → `invalid .playbook at <path>: env.sets: invalid env set name "<name>": use letters, digits, dots, dashes, underscores`

### Unreadable manifests

A playbook whose `.playbook` cannot be read (an unknown key, invalid TOML, a
value out of range, as above) is contained: the other playbooks work as if
it were not there. Its read error names the file and the line, and is
printed as it is.

| Statement | With a playbook whose manifest cannot be read |
|---|---|
| One that names a readable playbook: `SHOW` / `EXPLAIN` / `SHOW CREATE PLAYBOOK`, `cpb run`, its launcher, `cpb update`, `ALTER PLAYBOOK` except a launcher change, `DROP PLAYBOOK` | runs as usual |
| The same, naming the unreadable playbook; its launcher; `CREATE PLAYBOOK` of its name | refused with its read error |
| A list: `SHOW PLAYBOOKS`, bare `cpb`, `SELECT` from `PLAYBOOKS`, `VARS`, `ENVS` or `SESSIONS`, `SHOW ENV` / `SHOW ENVS` (their `used_by`), `SHOW SESSIONS`, `cpb auth status` | prints what it can read, then one stderr line per playbook it left out, `playbook "<name>" is left out: <read error>`, and exits 1. `--json` keeps its shape: the readable rows only. The TUI shows the rows, with that line in its status bar. Shell completion offers the readable names. |
| `SHOW CREATE ALL` | refused, naming the file: it promises every playbook, for `APPLY` to replay |
| One that claims a launcher name: `CREATE PLAYBOOK` (with `FROM`, `LINK` or neither), `RENAME TO`, `SET launcher`, `cpb play --keep` | refused, naming the file: the unreadable manifest may record that name, and a second claim would reroute a command. `APPLY` refuses a file holding such a statement before anything is written. |
| `DROP ENV` | refused, naming the file: the unreadable playbook may use the set. `APPLY` refuses a file that drops a set before anything is written. |
| `CREATE` / `ALTER ENV`, `ALTER DEFAULTS` | runs as usual |
| `cpb self-uninstall` | refused, and nothing is removed: it deletes the playbooks root as a whole, and never one it could not read and show first. With `--keep-data` or `--binary-only` the playbooks stay, and it runs. |

- **A launcher** resolves among the playbooks that read: a directory name
  first, then a recorded launcher.
- **The unreadable playbook's own launcher** is refused with its read error.
- **A name no readable playbook claims**, while a manifest cannot be read, is
  refused with that file's error, never reported as a stale launcher.
- **Dropping a readable playbook** removes its launcher. A claim on the same
  name in a manifest that cannot be read could only come from a hand edit.
- **The guard on resuming a live session** still reads the unreadable
  playbook's sessions.

To recover, fix the file (the error gives the line) or remove the playbook.
The next statement reads it again.

## Global flags and environment variables

These flags work on every command.

| Flag | Description |
|------|-------------|
| `--playbooks-dir <path>` | Override the playbooks root directory. Default: `~/.claude-playbooks` |
| `--launcher-dir <path>` | Override the launcher directory. Default: the directory of the binary as invoked, falling back to `~/.local/bin` when unwritable |
| `--version` | Print the version of `cpb` |
| `--help`, `-h` | Show help for the command or subcommand |

### Environment variables

| Variable | Flag equivalent |
|----------|----------------|
| `CPB_PLAYBOOKS_DIR` | `--playbooks-dir` |
| `CPB_LAUNCHER_DIR` | `--launcher-dir` |

**Resolution precedence:** CLI flag → environment variable → default.

These have no flag equivalent:

| Variable | Effect |
|----------|--------|
| `CPB_ISOLATED_LOGIN=true` | Forces the isolation branch of the authentication decision for this launch, as `isolated_login = true` in the manifest does. |
| `CPB_OAUTH_TOKEN_FILE` | Overrides the long-lived token file read in step 2 of the authentication decision. Default `~/.config/claude-code/oauth-token`. |
| `CPB_CONFIG_DIR` | The config directory `run` and launcher dispatch bind, in place of the playbook's install directory. Absolute or `~`-prefixed; empty means unset; never created. Consumed -- stripped from the child's environment after every layer. A **reserved key**: a manifest, env set, `--env` or `--env-file` that declares it is refused. Refused together with a sandboxed launch. A bare inherited `CLAUDE_CONFIG_DIR` is discarded. See *Caller-supplied config directory*. |
| `CPB_SECRET_HELPER` | The secret helper command for this process, over the one `ALTER DEFAULTS SET secret_helper` stored (see *Secrets (optional)*). A **reserved key**: a playbook, a recipe, an env set, `--env`, `--env-file` and a settings file's `env` cannot declare it; from your own environment it reaches the session. |
| `CPB_ASK_LOGIN` | How `cpb ask` signs in: `claude` (the default, Claude Code's own login) or `token` (cpb's machine token, into the child's environment only, with a fresh config directory). See *`cpb ask`*. |
| `CPB_ASK_MODEL` | The model `cpb ask` asks when `--model` is not given. Default `sonnet`. |
| `CPB_CLICKHOUSE` | The `clickhouse` binary `SELECT` pipes a query to, instead of `clickhouse` or `ch` on `PATH` (see *SELECT*). |
| `XDG_STATE_HOME` | Parent of the launcher receipt directory (`<XDG_STATE_HOME>/cpb/launchers`). Default `~/.local/state`. |
| `CPB_LAUNCHER_RECEIPT` | Absolute path of the launcher receipt file, overriding the `XDG_STATE_HOME` computation. A test seam. |
| `GITHUB_TOKEN` | Sent as the bearer credential on the release-API requests `self-update` makes, and on `install.sh`'s API lookup, raising the anonymous rate limit. Only to GitHub's own API: never to an overridden API base, and never on the redirect lookup at github.com. |
| `CPB_UPDATE_VERSION` | The release `self-update` installs, with no lookup at all (a `vMAJOR.MINOR.PATCH` tag; `--major` for another major; never a downgrade). For a network whose GitHub API requests are rate-limited. |
| `CPB_UPDATE_REPO`, `CPB_UPDATE_API_BASE`, `CPB_UPDATE_LATEST_URL`, `CPB_UPDATE_DOWNLOAD_BASE` | Redirect self-update at another repository, API, latest-release page, or asset host. `self-update` then names the repository and the hosts in one line. Test seams. |
| `CPB_SECRET_FILE_STORE` | `1` in cpb's own environment lets the Linux file store keep `cpb:<name>` values where `secret-tool` is installed but fails outright (a bus cpb does not know); never where it is slow or holds the name locked. Set it in the environment of the one machine that needs it, never in a playbook: a **reserved key**, refused in a manifest, an env set, `--env` and `--env-file`, and dropped from every helper's and launched program's environment (*Secrets*, the file store). `CPB_SECRET_STORE_*` are reserved the same way: cpb's hand-over to its default helper. |

A variable marked *test seam* exists so the suites can run without network or a real release.

Every `CPB_` variable is read from your own environment only: the prefix is reserved, so a playbook, a recipe, an env set, `--env`, `--env-file` and a settings file's `env` cannot declare one. A layer may still block one (`BLOCK VAR`), except those cpb places in a launch itself (*Caller-supplied config directory* lists them).

## Distribution

The binary reaches a machine by one of four routes. All of them land the same
artifact: one `cpb` executable in one directory on `PATH`.

| Route | Entry point | Install directory |
|---|---|---|
| Install script | `install.sh`, piped from the raw repository URL or run from a clone | `$CPB_INSTALL_DIR`, else `/usr/local/bin` when writable, else `~/.local/bin` |
| npm / npx | the `cpb-cli` package, whose `bin` entry points at `bin/npx-shim.sh` | `~/.local/bin` only |
| Source | `build.sh`, then a manual `mv` | wherever the pilot puts it |
| devbox / Nix | `flake.nix`, as `git+https://github.com/ramazanpolat/claude-playbooks?ref=refs/tags/<tag>#cpb` | the Nix store, reached through the devbox (or `nix profile`) profile's `bin` |

Neither script edits a shell rc file. Completion lines are printed for the
pilot to add, never appended. A symlink to the binary under any name but
`cpb` is dispatched as a playbook launcher (see *Launchers*); another
name for the CLI is a shell alias or a hard link.

### The flake (devbox / Nix)

`flake.nix` builds `cpb` **from source** at the pinned ref with
`buildGoModule` (`CGO_ENABLED=0`, so a static binary whose runtime closure is
data only: tzdata, iana-etc, mailcap), for `x86_64`/`aarch64` × `linux`/`darwin`.
It never fetches release binaries: a tagged commit cannot carry the hashes of
binaries built after it was tagged. The version stamped in is `v` + the
`package.json` version, which `release.yml` requires to equal the tag, so a
**tag** is the ref to pin; a commit between releases reports the previous
release's version. `vendorHash` must be recomputed whenever `go.mod`/`go.sum`
change. The flake's `nixpkgs` input affects only the build, never a user's
profile. `.github/workflows/nix.yml` builds it on Linux and macOS and adds it to
a fresh devbox project by a real `git+https:` reference pinned to the commit.

The documented reference form is `git+https://…?ref=refs/tags/<tag>`, not
`github:…/<tag>`: a `github:` reference is resolved through GitHub's REST API,
which rate-limits unauthenticated callers per IP, and behind a shared IP both
`nix` and `devbox` then fail with HTTP 403 (devbox supplies no token for it).
`git+https` fetches over git, makes no API call, and devbox.lock records the
tag's exact `rev`.

Launchers written from a devbox-installed binary target the path as invoked (the
profile's stable `bin` entry), never the versioned store path, and an unwritable
binary directory falls back to `~/.local/bin` as for any read-only install.

### Release asset naming

Both downloading routes resolve the same asset name, `<prefix>-<os>-<arch>`,
with `os` from `uname -s` lowercased (`darwin` or `linux`; anything else is
refused, native Windows explicitly so in the shim, which names WSL) and `arch`
from `uname -m` mapped `x86_64`→`amd64`, `aarch64`/`arm64`→`arm64`. The asset is
fetched from `<download base>/<tag>/<asset>`.

Every asset is built with `CGO_ENABLED=0`, so a Linux one is a static binary and
needs no glibc (Alpine). The release workflow checks that both Linux assets are
static and runs the amd64 one before anything is published. Such a binary reads
`/etc/hosts` and DNS for a host's address, and `/etc/group` for the group name
shown in a file-store message (a group kept elsewhere is shown by its number);
other NSS modules, such as LDAP or mDNS, are not asked.

`install.sh` rides out a transient failure on each release download (the
asset, `SHA256SUMS`, `LICENSE`, `NOTICE`): an HTTP 408, 429 or 5xx, a timeout,
or a connection refused, reset or cut short (curl exit 7, 18, 28, 35, 52, 55,
56) is tried again, up to three attempts two seconds apart. Each download goes
to a file, and every attempt starts it empty, so nothing a cut-short attempt
received survives into the next; `SHA256SUMS` is read only once fetched whole.
A 404 is not retried: a release that does not exist fails at once. The
latest-release lookup is asked once and never retried, so a rate limit (403,
429) is reported at once.

### Checksum policy

Shared by `install.sh`, `cpb self-update` and the npx shim, which differ only in the last two points. After downloading the asset to
a temporary file, the release's `SHA256SUMS` is fetched from the same base URL
and the asset's line located by name (`hash  name` and `hash *name` both parsed,
comparison lowercased since sums files may carry uppercase hex). All three read
the list the same way: a line's first two fields, parted by spaces or tabs, are
the hash and the name, a further field is ignored, carriage returns are dropped
(a list with CRLF line ends says the same), and the name must be the asset's
whole name (`<asset>.sig` is another file).

- **A hash that is present, well-formed, and different aborts the install**, printing
  the expected and actual digests. The temporary file is removed by the trap.
- **Conflicting hashes for the asset abort as a mismatch**: two entries for
  its name with different hashes are conflicting evidence, even when one of
  them is right. The same hash listed twice (in either case, text or binary
  mode) verifies as one entry.
- **An entry for the asset that is not a hash aborts**: it names the asset and
  cannot vouch for it, so the binary is refused, never installed unverified.
- **A download nothing vouches for is refused**: no `SHA256SUMS` published for
  the tag, one that cannot be fetched or read (for `self-update` also one over
  64 KiB), the asset not listed in it, or, for the two scripts, no `sha256sum`
  or `shasum` on the machine. The message says which, that nothing was
  installed, and how to install it anyway: `cpb self-update --allow-unverified`,
  or `CPB_INSTALL_ALLOW_UNVERIFIED=1` for `install.sh` and the shim (exactly `1`). Asked for that way, it is installed with a
  warning. Neither overrides the three refusals above, and `self-update --force`
  is not that request: it only reinstalls the version already running.
- **One case warns and continues**: `install.sh` with a `CPB_INSTALL_URL`, which
  names an asset of no release, so there is no list to ask.

The two refusals differ on purpose: the sums travel
over the same channel as the binary, so they establish that what arrived is what
was published, not that the publisher is honest. They guard against corruption
and truncation, not a compromised host. A sums file that does not mention the
asset says nothing about it, which the person installing may accept; an entry
that does mention it but is not a single well-formed hash is evidence against
the binary, and no switch accepts it. A truncated download of the sums file never reaches this check: it
fails as a download, and is retried from an empty file.

The download is written to a `mktemp` file inside the destination directory (the
shim) or under `$TMPDIR` (`install.sh`), made executable, and moved into place
only after verification, so an aborted install never leaves a partial binary
where the previous one stood.

### `install.sh`

Resolves the release tag from `$CPB_INSTALL_VERSION` when set, with no lookup
at all. Otherwise:

1. **github.com's redirect first.** `https://github.com/<repo>/releases/latest`
   answers with a redirect to `.../releases/tag/<tag>`; the script reads the
   tag from it and does not follow it. That page is not under the GitHub API's
   limit for unauthenticated callers, which is per IP and which a shared
   address (an office, a company VPN, a campus, a CI fleet) exhausts soon. No
   token is sent there. The release workflow marks Latest only the highest
   release, so this is the newest one.
2. **GitHub's API only when the redirect names no release** (no answer, another
   status, a target that is not a release tag): the `tag_name` of
   `/repos/<repo>/releases/latest`.

Nothing is fetched before the tag is known. When both lookups fail, one
message names both causes, says nothing was installed, and gives the line that
needs neither: `curl -fsSL …/install.sh | CPB_INSTALL_VERSION=<tag> sh`, with
the releases page for the tags. The API's part of the cause:

- **HTTP 403 or 429**, GitHub's answer to an unauthenticated caller over its
  rate limit: `GitHub's API rate-limited the lookup (HTTP <code>;
  unauthenticated requests share your IP)`, never the network.
- **Any other status:** `HTTP <code> from <API base>`, with the hint to check
  the connection.
- **No complete answer** (no connection, or a transfer cut short, even after a
  status arrived): `no answer from <API base> either`, with the same hint,
  after curl's own reason.

With `GITHUB_TOKEN` set, the API lookup on `https://api.github.com` is
authenticated:

- The token reaches curl on its standard input as a config line, never on its
  command line where `ps` shows it.
- That request follows no redirect, so the token reaches no other host.
- It is not sent to an overridden API base.
- A value with characters a GitHub token does not have is not sent. A note says
  so without printing the value.

Chooses the install directory as in the table
above — the `/usr/local/bin` probe is a writability test, so an unprivileged run
falls back to `~/.local/bin` rather than failing or escalating; the script never
invokes `sudo`. It then reports the install path, warns when that directory is
not on `PATH` (printing the `export` line to add), and prints the optional
completion lines.

### npx shim

`bin/npx-shim.sh` is the `bin` entry for `cpb` in the
`cpb-cli` package. It has three modes.

1. **Delegate.** An installed `cpb` found on `PATH` is
   `exec`'d with the original arguments. Nothing is downloaded and no version is
   negotiated: the installed binary is the source of truth, updated with `self-update`.
   The search resolves symlinks on both sides and skips any candidate that is
   this script, because under npx the package's own `bin` directory sits first on
   `PATH` and a naive lookup would find the shim and loop forever.
2. **Bootstrap** (the default when nothing is installed). Downloads and verifies
   as above, installs `cpb` to `~/.local/bin` — never `/usr/local/bin`, never
   `sudo` — announces the install and the `self-uninstall --keep-data`
   command that reverses it, warns when the directory is not on
   `PATH`, and `exec`s the binary. Afterwards the machine holds an ordinary
   install and later npx invocations take route 1.
3. **Ephemeral** (`CPB_NPX_BOOTSTRAP=0`). Neither delegates nor installs:
   downloads to `${XDG_CACHE_HOME:-~/.cache}/cpb/npx/<tag>/` (reusing an existing copy) and
   runs from there, which is also how a pinned version is exercised beside an
   installed one.

Tag resolution, first match wins: `$CPB_NPX_VERSION`; else the package's own version
as `v<npm_package_version>` (so `npx github:<repo>#v4.0.0` runs that release, and
`package.json`'s `version` is bumped with the release tag); else the latest
release from the GitHub API. A tag that resolves to nothing is an error naming
`CPB_NPX_VERSION` as the escape hatch. A lookup that fails says why, as
`install.sh` does:
- a 403 or 429 is `GitHub rate-limited this request (HTTP <code>;
  unauthenticated requests share your IP)`, with the pin to set or a retry,
  never the network;
- another status gives its code;
- a curl that fails, even after a status, is no answer.

The error gives the same reason when the package's own version is not
published yet and the newest release, which would stand in for it, cannot be
looked up.

The binary is `exec`'d with `argv[0]` set to its own path, so multicall dispatch
behaves exactly as a direct invocation.

The package declares `os` `darwin`/`linux` and `cpu` `x64`/`arm64`, so npm
refuses to install it on native Windows.

### `uninstall.sh`

Delegates to `cpb self-uninstall --binary-only`, so one
implementation owns all removal (see that command). Playbooks are never touched
by it.

### Environment knobs

Read by the two shell scripts only; the Go binary reads none of them.

| Variable | Scripts | Effect |
|---|---|---|
| `CPB_INSTALL_VERSION` | `install.sh` | Release tag to install, skipping the latest-release lookup |
| `CPB_NPX_VERSION` | shim | Same, for the shim; highest-priority tag source |
| `CPB_NPX_BOOTSTRAP=0` | shim | Ephemeral mode: no delegation, no install |
| `CPB_NPX_CACHE` | shim | Ephemeral-mode cache root. Default `${XDG_CACHE_HOME:-~/.cache}/cpb/npx`, outside the playbooks root |
| `CPB_NPX_INSTALL_DIR` | shim | Bootstrap install directory. Default `~/.local/bin` |
| `CPB_INSTALL_DIR` | `install.sh` | Install directory, overriding the writability probe |
| `CPB_INSTALL_DEFAULT_DIR` | `install.sh` | The directory that probe tests. Default `/usr/local/bin` |
| `CPB_INSTALL_URL` | `install.sh` | Exact asset URL; suppresses checksum verification with a warning |
| `CPB_INSTALL_ALLOW_UNVERIFIED=1` | both | Install a download that no checksum vouches for, with a warning, instead of refusing it (*Checksum policy*) |
| `CPB_INSTALL_LATEST_URL` | `install.sh` | The page whose redirect names the latest release. Default `https://github.com/<repo>/releases/latest` |
| `CPB_INSTALL_API_BASE` | both | Where the latest release is looked up through the API (for `install.sh`, when the redirect names none). Default `https://api.github.com` |
| `CPB_INSTALL_REPO`, `CPB_INSTALL_ASSET_PREFIX`, `CPB_INSTALL_DOWNLOAD_BASE` | both | Redirect at another repository, asset name (default `cpb`), or asset host |

`CPB_INSTALL_REPO`, `CPB_INSTALL_ASSET_PREFIX`, `CPB_INSTALL_DOWNLOAD_BASE`,
`CPB_INSTALL_URL`, `CPB_INSTALL_LATEST_URL`, `CPB_INSTALL_API_BASE` and
`CPB_INSTALL_DEFAULT_DIR` exist so the install suites can run against a local
fixture server.

## Output

Every `SHOW` and `EXPLAIN` has two forms. The **human form** is for reading;
its layout may change between releases. The **`--json` form** is for
scripts; the release notes name every change to it. Nothing should grep the
human form.

A variable, wherever it appears, is one JSON object with exactly one of:

```
{"key": "MODEL",   "value": "glm-5.3"}                       literal
{"key": "TOKEN",   "ref": "keychain:router-token"}                secret by reference
{"key": "API_KEY", "redacted": true, "plaintext": true}      credential-looking literal: value never shown
{"key": "HTTP_PROXY", "blocked": true}                       BLOCK
```

## Exit codes and error conventions

- Exit code `0` on success, non-zero on failure. Cobra's default is `1` for user errors.
- A list that leaves out a playbook whose manifest cannot be read prints what it read, names each one left out on stderr, and exits `1` (*Unreadable manifests*).
- All errors go to stderr.
- Messages are plain English, one line, no stack traces. Always suggest the next action where possible.

**Examples:**
```
Error: playbook "myrepo" already exists (write CREATE PLAYBOOK IF NOT EXISTS to keep it)
Error: unknown playbook "typo". `cpb SHOW PLAYBOOKS` lists them
Error: 'claude' command not found. Install Claude Code first: https://claude.ai/download
Error: source.subdir "playbooks/sre" not found below /tmp/stage: lstat /tmp/stage/playbooks: no such file or directory
Error: "sre" has no [source], [play] or [apply] record in .playbook; nothing to update from
Error: invalid .playbook at ~/.claude-playbooks/foo/.playbook: TOML syntax error at line 3 (content not shown)
```
