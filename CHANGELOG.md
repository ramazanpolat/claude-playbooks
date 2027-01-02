# Changelog

## [Unreleased]

## [v4.13.1] -- 2027-01-02

v4.13.1 checks the launch flags of a launch on a sandbox host on your machine
first, and prints names only for it. It also names a locked macOS Keychain in a
desktop session, and a command that works for a route stated in an env set.

Nothing has to be done when you upgrade, and v4.13.0 reads everything v4.13.1
writes.

### Fixed

- **macOS: a locked Keychain is called locked in a desktop session too.** When
  macOS cannot show its unlock dialog there, `security` answers with exit 152
  instead of the 36 of an SSH session, and `CREATE SECRET` said only that the
  Keychain could not be asked. It now says that the Keychain is locked and how
  to unlock it, and so does a launch that needs the value. As before, cpb asks
  for nothing and stores nothing then.
- **A launch on a sandbox host checks its launch flags here first.** `--env`,
  `--block`, `--env-set` and `--account` are checked as for a local launch, and
  a wrong one is refused in the same words before anything is printed or sent.
  `cpb ask` checks the launches it proposes the same way. A refusal says what
  the flag expects and does not quote the argument.
- **The `Sandbox on <host>` line shows names, not values.** Besides the value of
  an `--env`, it leaves out what you pass to `claude`, all but the flags'
  names. The command that runs there is unchanged.
- **The last line of a launch whose secret cannot be resolved names a command
  that works when the route is stated in an env set:** `cpb SHOW ENV <set>`.

## [v4.13.0] -- 2026-12-31

v4.13.0 lets you store a secret with a statement of its own, and shows in
`cpb tui` the whole account name and the git worktree of each session. It mends
resuming a killed session on Linux and the first start on an account with a
`claude_token`, and says what to answer when Claude Code asks about an API key.

Nothing has to be done when you upgrade, and v4.12.0 reads everything v4.13.0
writes.

### Added

- **`cpb "CREATE SECRET 'cpb:<name>'"` stores a secret.** It asks for the value
  twice, unseen, at your own terminal, and puts it in your Keychain, keyring or
  secret helper. Before, only `cpb play` could ask. The value is never part of
  the statement, a stored one is never replaced, and `IF NOT EXISTS`,
  `--dry-run` and `--json` do what they say. A statement or a launch that meets
  a `cpb:` reference with no value names this command.

### Changed

- **`cpb tui`: the session list names its columns, and shows the account in
  full.** Playbook, account, folder and worktree have headings and are as wide
  as what is in them. Before, the account stood without a heading, cut to 12
  characters. A narrow list now drops the account last.
- **`cpb tui` shows the git worktree a session works in,** in the list and in
  its details. A label `worktree` (`cpb session label worktree=fix/login`)
  names it when cpb cannot tell.
- **The finder (`f`) searches the whole folder path and the worktree,** not
  only the folder's last name. `cwd:app` and `wt:login` narrow it to the
  sessions there, and `wt:` alone to every session with a worktree. The list's
  filter (`/`) finds a worktree too.
- `SHOW SESSIONS --json` and `SELECT … FROM SESSIONS` have a new last field,
  `worktree`: `{"path", "branch"}`, or null. cpb reads it from git's own files
  for the folders the session worked in, and runs no git.
- **A start on an account with an API key says what to answer.** Claude Code
  asks once whether to use the key and recommends No, which ends at the login
  screen. cpb now says so right before it starts Claude Code, and, after a No,
  how to be asked again. `docs/guides/accounts.md` shows the whole setup,
  `login = 'isolated'` included.
- "Not a secret reference" now names `'cpb:<name>'` too, and says when the word
  still has its quote marks on it.
- A value that begins `sk-ant-` and goes on with a random part is called an
  Anthropic key, whatever stands between. Kinds cpb does not know by name were
  masked and refused as before, but as "an API key (sk-...)".

### Fixed

- **Linux: a session that was killed can be resumed again.** Current Claude Code
  (seen on 2.1.358) names the machine and its pid namespace in a session's
  file. cpb took every such session for one of another machine: it listed it
  after its process was gone, refused `--resume`, and offered no copy. A
  machine with no `/etc/machine-id` (many containers) is still refused: nothing
  in the file tells its sessions from those of another machine without one.
- **An account with a `claude_token` starts at a terminal.** On a first start
  Claude Code showed "Select login method" although it had the token. cpb now
  marks its onboarding done in the playbook's `.claude.json` when the file does
  not say. `claude -p` was not affected.

## [v4.12.0] -- 2026-12-28

v4.12.0 closes gaps a review of v4.11.0 found, and makes account failover
careful. A credential is recognised by its value, not only by its name; a
download nothing vouches for is not installed; every `CPB_` name is cpb's own.
Failover moves a session only to an account you have said has its model, and
brings back one that cannot answer there. Some of this refuses what v4.11.0
took: read "When you upgrade" first, and what to reset before going back to an
older cpb.

### Changed

- **Every variable that starts with `CPB_` is reserved.** A playbook, a
  recipe, an env set, `--env`, `--env-file` and a settings file's `env` can no
  longer declare one: these are cpb's own settings, taken from your own
  environment. Before, only five names and the `CPB_SECRET_STORE_` family
  were. `CPB_MCP_*`, which `ADD MCP SERVER` writes, is unaffected, and so are
  the variables of an MCP server itself. Blocking one (`BLOCK VAR`, an env
  set's `BLOCK`, `--block`) sets nothing and still works, with the same
  exceptions as before.
- **`cpb self-update`, `install.sh` and the npx shim no longer install a
  download they could not verify.** When the release's `SHA256SUMS` is
  missing, cannot be fetched or read, or does not list the binary (or, for the
  two scripts, the machine has no sha256 tool), they stop and say why; before,
  they printed a warning and went on. To install it anyway:
  `cpb self-update --allow-unverified`, or `CPB_INSTALL_ALLOW_UNVERIFIED=1`
  for `install.sh` and the shim. A checksum that does not match is refused
  either way, and all three read the list alike: CRLF line ends or a third
  field on a line change nothing.
- **`cpb self-update` names an overridden source.** With a `CPB_UPDATE_*`
  variable that points it at another repository or host, a `Release source:`
  line gives the repository, the hosts and the variables.
- **A credential is recognised by its value too.** A value with a known
  credential's shape (an `sk-ant-api03-` key; `sk-` or `rk-` and a random
  part; a GitHub, GitLab, Slack, Hugging Face or npm token; an AWS or Google
  key; a JSON web token; a `Bearer` token or a `Basic` user and password) is
  a credential whatever its variable is called. A name such as
  `sk-data-pipeline-v2` is not. `SET VAR OPENAI=sk-…` now needs
  `FROM '<ref>'` or `AS PLAINTEXT`; on an MCP server such a variable or header
  takes a reference, and so does a header value of `Bearer ` or `Basic ` and
  20 or more token characters. `SHOW`, `EXPLAIN` and `SELECT` redact it;
  `SHOW CREATE` and the `APPLY` record withhold it. A long run of letters and
  digits alone (a commit, an id) stays a setting. `cpb ask` and the TUI use
  the same rule, so `cpb ask` also knows `rk-`, Hugging Face, npm and
  `Bearer` values now.
- An integer of more than 18 digits is no longer a plain setting: under a
  credential's name it is hidden, and needs a reference or `AS PLAINTEXT`.
- `cpb ask` asks before it stores such a value `AS PLAINTEXT` under a plain
  name.
- **`cpb play`** refuses a recipe that holds such a value, even
  `AS PLAINTEXT`, as it does for a variable named as a credential.
- **A cpb that waits for another one says so.** When another cpb holds the
  registry lock, a write prints `Waiting for another cpb to finish.` on stderr
  and waits, as before without a timeout. `--json` output is unchanged.
- **Account failover moves a session only to an account that has its
  model.** An account says which models it has with a new property,
  `models`, a closed list of model id patterns:
  `ALTER ACCOUNT <name> SET models = ['claude-opus-*', 'claude-sonnet-*']`.
  The machine's own login has its list in DEFAULTS:
  `ALTER DEFAULTS SET machine_models = ['claude-opus-*']`. `[]` says nothing
  is usable there; `RESET` goes back to "not known". cpb asks no provider.
  - The session's model is that of its last answer when the move is due. An
    account whose list does not hold it is passed over, and so is one with no
    list. When no account can take the session it stays, and one line names
    the model and, for each account, why not.
  - The session keeps its own model on every kind of account, also one listed
    as `(any provider)`, which used to go on with that account's own model.
  - `SHOW ACCOUNT` (`usable_models` in `--json`), `SHOW DEFAULTS`
    (`machine_models`), `SHOW CREATE`, `SELECT … FROM DEFAULTS`, `EXPLAIN`
    (`failover.models_not_known`) and `cpb tui` show it.

**When you upgrade:**

- **If you use account failover:** an account with no `models` list takes no
  session any more. State a list for each account in `failover_accounts`
  (for `machine`, `machine_models`). `EXPLAIN PLAYBOOK` and each launch name
  the ones without.
- **Before you go back to an older cpb:** v4.11.0 and older refuse an account
  file that holds `models` and DEFAULTS' failover settings with
  `machine_models` (`unknown key`). Run `ALTER ACCOUNT <name> RESET models`
  for each such account and `ALTER DEFAULTS RESET machine_models` first.

- A `.playbook` or env set that already declares a `CPB_` name still reads;
  its launch is refused with the `UNSET` that repairs it.
- A playbook or env set that already holds a value with a credential's shape
  launches as before. `SHOW CREATE` of it now exits non-zero without
  `--skip-secrets`. A playbook file that sets one without `AS PLAINTEXT` is
  refused, and `cpb update` of a playbook applied from such a file stops with
  nothing changed: give the value a reference or `AS PLAINTEXT` in the file
  and `APPLY` it once.

### Fixed

- **`--launcher-dir` before `run` or `start` is taken as the global flag it
  is**, in either form and wherever it stands before `--`, as
  `--playbooks-dir` already was. It was read as the playbook's name or the
  directory.
- **`cpb start` refuses a path that begins with `-`** instead of creating a
  directory of that name. For such a directory, write `./-name`.
- **`.claude.json` and a restored manifest are replaced whole.** The account
  metadata a launch syncs, and the manifest a failed launcher change puts
  back, go to a temporary file renamed into place, so a running session never
  reads a part of the file. The mode is kept, and a link stays a link.
- `APPLY --dry-run` judges `failover`, `label_vars` and
  `model_picker_defaults` by what earlier statements of the file would leave,
  through a `RENAME TO` and a `DROP` and `CREATE` too, and a renamed playbook
  keeps its `[sandbox]` table, so the plan's counts are the run's.
- **The Linux amd64 release binary is static**, as the arm64 one already was,
  so it starts on a system without glibc such as Alpine. It asks `/etc/hosts`
  and DNS for addresses, and no other NSS module.
- **`GITHUB_TOKEN` goes only to `https://api.github.com`** from
  `cpb self-update`, never to an API base set with `CPB_UPDATE_API_BASE`, and
  that request follows no redirect.
- **`cpb self-update` makes a download executable only after its checksum is
  checked.**
- **A session the new account cannot answer goes back.** When account
  failover moved a session to an account that does not have the session's
  model, or whose credential is refused, Claude Code answers every message
  there with an error; cpb recorded the move as made and left the session
  there. Now, when nothing has answered the session there and it has stopped
  at that error for two minutes, cpb resumes it on the account it came from,
  says which account and model it was and how to go on, and records the
  switch as failed. It never changes the session's model.
- **Turning failover off reaches running sessions.** `failover`,
  `failover_accounts`, `failover_max_context` and the model lists are read
  again when a move is due, not only at the launch. Off by then, the session
  stays and cpb says why. A launch with `--failover` still moves.
- `APPLY --dry-run` counts a DEFAULTS failover setting that an earlier
  statement of the same file already made as unchanged, as the run does.

## [v4.11.0] -- 2026-12-24

v4.11.0 is a new `cpb tui`. It opens on the live sessions, the ones that need a
look first, with each account's usage on top, and it changes things: pick an
object, pick what to do, read the plan, press `enter`. One line finds anything.
The number keys moved, and `enter` opens a menu where it opened the detail.
Nothing outside `cpb tui` changes.

### Added

- **`cpb tui` changes things.** `enter` on a playbook, an account, an env set or
  the defaults lists what can be done with it: accounts, model, env sets,
  variables, settings, rename, drop. `n` makes a new one, and `:` takes any
  statement. Each change is one statement of the grammar: the TUI shows it
  with the plan `APPLY --dry-run` gives, and applies it on `enter`. Deleting a
  playbook takes its name, typed. A credential typed by mistake is masked, and
  the forms ask for a reference instead.
- **A finder in `cpb tui`** (`f`): sessions, playbooks, accounts, env sets and
  actions from one line, with `is:working` and `@<account>` for sessions.
- **An Accounts view in `cpb tui`**, with each account's usage, how long it
  lasts at the pace so far, and its sessions. It replaces the Usage view.

### Changed

- **`cpb tui` opens on the live sessions**, sorted by what needs a look: stopped
  at a usage limit, working, idle, quiet. The accounts they run on are on top,
  with a gauge for each allowance. It uses colour, picked for the terminal's
  background; `NO_COLOR` takes it out and loses nothing. **The number keys
  moved:** `1` Sessions, `2` Playbooks, `3` Accounts, `4` Env sets, `5` Defaults,
  `6` Log. `enter` now opens the menu, and `o` the whole detail.

## [v4.10.0] -- 2026-12-19

v4.10.0 puts a provider's own models into `/model`. An account keeps model
picker rows (`ALTER ACCOUNT <name> ADD MODEL '<id>' LABEL '<text>'`), and
every launch on it offers them after the playbook's own rows, whichever
playbook runs and however the account was chosen. A row for a slot's model
names the slot, so `/model` shows "Kimi K3" where it showed `kimi-k3` with
"Custom Opus model". A sandboxed launch now keeps the Claude Code login token
on the host, behind the sandbox proxy, as it keeps an account's key. A linked
playbook finds its macOS Keychain login; checking a `cpb:` secret on Linux
never brings up the keyring's unlock prompt; `cpb update` removes its staged
source on Ctrl-C, and its dry run compares without a second copy. The
accounts guide shows an organization's playbook kept on its own accounts,
example 30 gains one command that starts the translator and the session
together, and smaller fixes cover table widths and large `packed-refs` files.

### Added

- **Model picker rows on an account.** `ALTER ACCOUNT <name> ADD MODEL
  '<id>' [LABEL '<text>'] [DESCRIPTION '<text>'] [BEHAVES AS '<id>']` and
  `DROP MODEL '<id>'`, as a playbook's picker takes them, and
  `SET model_picker.mode = 'only' | 'append'` as an account key. Every launch
  on the account offers its rows, whichever playbook runs and however the
  account was chosen (`--account`, `USE ACCOUNT`, `DEFAULTS`): a gateway's
  own models now show in `/model` under their names. The launch passes one
  `--settings` whose picker holds the playbook's own rows, then the
  account's, then the DEFAULTS rows (on Anthropic's own API only), a model id
  once; nothing is written into the playbook. A playbook's mode `'only'`
  keeps the account's rows, the models its requests can reach; the account's
  mode decides only when the playbook states none, and its `'only'` keeps the
  DEFAULTS rows out. A row for a slot's model (`opus_model`, `sonnet_model`,
  `haiku_model`, `fable_model`) names the slot: the launch sets
  `ANTHROPIC_DEFAULT_<TIER>_MODEL_NAME` and `_DESCRIPTION` from it, so
  `/model` shows "Kimi K3" where it showed `kimi-k3` with "Custom Opus
  model". These two variables stay unreserved; the account's value wins
  where it has a row. `SHOW ACCOUNT` lists the rows and the slot labels, its
  `--json` has `model_picker`, `SHOW CREATE ACCOUNT` writes the rows as
  `ADD MODEL` clauses (so `APPLY` handles them), and `EXPLAIN PLAYBOOK`
  prints what the launch adds from the account, with
  `account_model_picker_at_launch` in its `--json`. The rows are kept in the
  account's file (`[[model_picker.options]]`), which a cpb older than this
  release refuses. Example `31-account-model-picker` shows it.

- **An organization's playbook, kept on its own accounts** (docs and a
  test; no change to cpb). `docs/guides/accounts.md` shows the install
  recipe, a `CREATE OR ALTER PLAYBOOK` with `login = 'isolated'` and
  `USE ACCOUNT machine` (the playbook's own login) or the organization's
  accounts by name, so a playbook installed earlier gets both too. `--account`, a
  `DEFAULTS` account, failover, a stated route, `cpb update` and a played
  recipe then keep it on them, and `SHOW CREATE` writes the list. A new
  test checks that failover passes over an account the playbook does not
  list, and does not move when none of its own is left; another, that the
  recipe restricts a playbook installed before it and changes nothing when
  applied again.

- **One command for a translated provider, and the instruction files that go
  along** (docs and an example script, no change to cpb). Example
  `30-translated-gateway` gains `translator/session.sh`: it starts the
  translator when none runs, waits until it answers, and runs the playbook
  with every argument passed on. Sessions share the translator: the last one
  to end stops it, and one started by hand is never stopped. The guide
  `docs/guides/openai-compatible-provider.md` shows it, and lists the
  instruction files Claude Code puts into every session, which reach the
  provider too: `CLAUDE.md` and `CLAUDE.local.md` in the launch folder and the
  folders above it, `.claude/CLAUDE.md` and the `.claude/rules/` files without
  `paths` there, and the `AGENTS.md` files when none of those loads. A
  playbook leaves files out with `claudeMdExcludes` in its `settings.json`;
  cpb keeps the entries it did not write.

### Changed

- **A sandboxed launch keeps the Claude Code login token on the host.**
  `CLAUDE_CODE_OAUTH_TOKEN` used to enter an `sbx` sandbox as its real
  value. It is now registered at the sandbox proxy for the endpoint host,
  as `auth_token` and `api_key` are, and the sandbox sees a placeholder.
  Claude Code takes the placeholder as it would the token; the proxy puts
  the token into the request on its way to that host. With the playbook
  routed to another host, Claude Code's account-detail calls to
  `api.anthropic.com` carry the placeholder and fail, and the session goes
  on. A manifest under a mount that sets the token is refused, as one that
  sets a key is. `[sandbox] secrets = "env"` still passes it in as a plain
  value.

- **`cpb update --dry-run` compares without copying the source.** It walks
  the staged source as the update copies it, the same walk, so it no longer
  writes a second copy into the temp folder: about half the temp space and
  less time. It holds the registry lock until the comparison ends, so an
  update of the same playbook cannot change the install while it compares.
  When the files cannot be compared it still says `replaces:  not known`,
  and now exits 3, so a script can tell it from an answer.
- **A git source's `packed-refs` is read a line at a time**, whatever its
  size: a clone whose `packed-refs` is over 8 MiB no longer shows `.git/`
  as changed at the same commit.

### Fixed

- **On Linux, checking a `cpb:` secret never brings up the keyring's
  unlock prompt** (#285). Whether a name is stored is now asked of the
  Secret Service over the session bus (`SearchItems`), which tells a
  stored item, a locked one and a missing one apart without unlocking
  anything or reading a value. `secret-tool lookup` unlocked a locked item
  through the desktop's prompter, so a check run by a script, under
  `--dry-run` or `--json`, or from an unwatched session could bring up a
  dialog; and the check of a locked item used `secret-tool search`, which
  prints the values of unlocked matches. `secret-tool` now runs only to
  read and to store a value. "No keyring" is still two answers: no session
  bus, or no Secret Service on it; anything else is a store that cannot
  answer (exit 5), as before.

- **A linked playbook finds its macOS Keychain login.** Claude Code names a
  config directory's Keychain items by its `CLAUDE_CONFIG_DIR` string as
  given, without resolving a link. cpb launched a playbook linked into a
  root (`CREATE PLAYBOOK <name> LINK <dir>`) as `<root>/<name>`, so it never
  saw a login made where the directory lives, and the reverse. It is now
  launched as the directory its link names, so every root that links one
  directory finds one login. A login held only under the link's own path,
  from launches through the link before, is kept and still used.

- **Ctrl-C or SIGTERM during `cpb update` removes the staged source.** Up
  to the moment the update starts writing the install, and at any point of
  a dry run, an interrupt removes the staging folder, says nothing was
  changed, and exits 130 or 143. It used to leave the folder in the temp
  folder.

- **Table widths come from the Unicode data.** A table on a terminal used to
  measure some double-width characters as one cell (U+2329, U+232A,
  supplementary Kana such as U+1B000, Tangut marks), so a description made of
  them could overflow its column. Widths now come from the East_Asian_Width
  data, through `go-runewidth`, already part of the build. An Ambiguous
  character is one cell whatever the locale, so a table measures the same on
  every machine. Piped output was never truncated.

- **The context window for a model id Claude Code does not know**, in the
  guide `docs/guides/openai-compatible-provider.md` (docs only, no change to
  cpb): Claude Code assumes the window its warning names (1M tokens in Claude
  Code 2.1.325), not 200K as the guide said, and compacts only near it.
  `CLAUDE_CODE_MAX_CONTEXT_TOKENS`, set in the shell you launch from, gives
  it the smaller window of a model that has one.

## [v4.9.0] -- 2026-11-15

v4.9.0 lets each session say what it is. A session carries short
`key=value` labels: given at launch with `--label`, copied from the
environment variables `label_vars` lists (the terminal it runs in, a
branch), or set from inside the session by a hook with `cpb session
label`. The status line's `cpb` key, `SHOW SESSIONS` and the usage log show
them. Each value is checked: a credential or an e-mail address never becomes
a label, and a value copied from the environment is never a URL, a path or
an address either. `cpb update --dry-run` now lists what an update would
replace, entry by entry, and says `up to date` only when nothing would
change. A guide shows how to run Claude Code on a provider that speaks only
the OpenAI API, and fixes cover edges of v4.8.0's failover and usage step
and a settings file that is a FIFO.

### Added

- **Session labels.** A session carries short `key=value` labels from two
  sources, kept apart:
  - **launch labels**, given at launch with `--label KEY=VALUE` on `cpb run`,
    a launcher or `cpb start`. They are kept in the launch record, and every
    launch cpb rebuilds carries them like `--env`: the failover relaunch,
    the by-hand line, a sandbox host. They are checked, each and together,
    before anything starts and before a launch is forwarded to a sandbox
    host;
  - **session labels**, set from inside a live session by a hook or a tool
    with `cpb session label key=value` (`--unset`, `--list`, `--json`). It
    finds the session from its own process ancestry, and labels only that
    one; outside any session, `--session <id>` labels a live session by its
    id. It exits 3 when it does not run in a session cpb launched, so a hook
    can ignore exactly that. A write waits at most 400 ms for another
    writer of the same session.
  - Both reach the status line's `cpb` key (`labels`), `SHOW SESSIONS`
    (`labels` in `--json`, a last `LABELS` column in the table, a `labels`
    column in `SELECT … FROM SESSIONS`) and the usage log
    (`launch_labels`, `session_labels`).
  - A label value is one line of plain visible text, not empty. A
    character a screen does not show as written (control, format,
    separator, private-use, variation selector), a value that looks like
    an e-mail address, and a credential, judged on key and value together
    as `cpb ask` judges a request (`password=…`, `key=main`; a hash after
    `commit=` is fine), are refused, with a message naming a valid key and
    never a value. A label is taken from the environment only through
    `label_vars` (below), for the names listed.
  - A launch whose playbooks root came from `--playbooks-dir` sets
    `CPB_PLAYBOOKS_DIR` (absolute) in the session, replacing an inherited
    one, so a cpb inside it uses the same root.
  - Guide: `docs/guides/labels.md`; example `29-labels`.
- **`label_vars`**, a PLAYBOOK and a DEFAULTS property: the exact names of
  environment variables whose values a launch copies into launch labels,
  as `env.<name in lower case>` (DEFAULTS' names first, then the
  playbook's), read once per run: the failover relaunch keeps the
  launch's labels. At most 8 names in each list, no patterns. Refused when
  the list is set: a name that is cpb's own or an account's, one that may
  hold a credential (`TOKEN`, `KEY`, `SECRET`, `PASSWORD`, `WEBHOOK`,
  `DSN`, `SALT`, `SIGNING` and the rest, or shaped like a key), and one
  that says who or where someone is (`USER`, `HOSTNAME`, the git author
  and committer names, `GITHUB_ACTOR` and the like). Each value is checked
  as any label is, and a URL, a path (a word starting with `/`, `~` or
  `\` anywhere in the value) or an address is refused too. A refused value
  is left out and the launch says so in one line on stderr, by key and
  kind, never by value; an unset variable is left out quietly. An entry
  that is not a variable's name is shown by its length only, and a name a
  statement would refuse, in a file edited by hand, is shown as left out.
  Install-local: an install ignores a source's, `cpb update` keeps the
  installed one, and a played recipe may not set it. `SHOW PLAYBOOK`,
  `SHOW DEFAULTS`, `SHOW CREATE` and `SELECT` (`PLAYBOOKS`, `DEFAULTS`)
  show it, and `EXPLAIN` says for each name what a launch would do.
- **A provider that speaks only the OpenAI API** (docs only, no change to
  cpb): a guide and an example for running Claude Code on such a provider
  through a translator on your machine, with Venice.ai through LiteLLM as
  the worked case. The account is a `gateway` on the translator's local
  address; the provider's key is lent to the translator alone for its life,
  and the account sends a per-run token the translator makes. On request
  only: `access = 'listed'`, the playbook's `failover = 'off'`. Guide:
  `docs/guides/openai-compatible-provider.md`; example
  `30-translated-gateway`.
- **An account reference that does not resolve at launch is named.** When a
  launch through the secret helper ends with an error and a reference of the
  account's own cannot be resolved, cpb adds a last line, after the
  helper's own message: the account, the key (`auth_token`, `api_key`,
  `claude_token`, a header) and the reference's scheme, never a value. On an
  account whose address is on this machine it adds that the local server
  behind it may not be running, and that `SHOW ACCOUNT <name>` shows what
  the account points at. A launch that succeeds is not checked.

### Changed

- **The line printed before a launch on a sandbox host** (`Sandbox on
  USER@HOST: cpb run …`) leaves each `--env` value out and keeps its name
  (`--env=K=<your value>`), as the by-hand resume line does. The command
  sent over ssh carries the values.
- **`cpb update <name> --dry-run` compares the files.** Next to the
  versions it lists what the update would replace, each top-level entry
  the source ships that is new or differs from the install's, as the
  update would write it: a link inside the source as the file or folder
  it names, folder and file modes, the manifest assembled with its mode,
  and for a git URL a `.git` folder by the commit it holds. What the update
  puts back is left out: preserved files and recorded skills.
  It says `up to date` only when the versions match and nothing would be
  replaced; the same version with other files says so.
- **`ALTER DEFAULTS SET IF UNSET …`** is refused with a message that says
  `SET IF UNSET` is for playbook properties, not DEFAULTS, and names every
  key DEFAULTS takes. `SET IF UNSET` stays a playbook form: a recipe, which
  is what offers values, may not change DEFAULTS.

### Fixed

- **SHOW USAGE after a failover:** a session moved to another account
  starts over there, so its first figures on the new account no longer
  lower that account's stored use of the same window. When those are the
  figures it still shows from the old account until its first answer on
  the new one, they count for neither account, and the figures after them
  are its later figures on the new account, which stand as they are.
- **A worktree whose `.git` names its `gitdir` relative to the worktree**
  (git's `worktree.useRelativePaths`) has its main checkout's settings
  found from any folder below it.
- **A folder whose `.claude` is a file** holds no settings, as for Claude
  Code: the launch is no longer refused, and the usage step no longer
  dropped, over it.
- **A settings file that is a FIFO no longer hangs cpb.** A settings path
  that is not a regular file (a FIFO, a device, a folder) is refused at
  once, without waiting on it: the playbook's `settings.json` and the
  working folder's settings refuse the launch, as one that cannot be read
  does, and so does a `--settings` file; the usage step adds no step over
  it.
## [v4.8.0] -- 2026-11-13

v4.8.0 lets a session outlive a usage limit and shows how much of each
account is used. With failover on, a session that stops at a limit resumes
on the next listed account by itself, in the same terminal and folder. A
small step in front of a playbook's own status line records each account's
5-hour and weekly figures, which `SHOW USAGE`, the `cpb` key a status line
reads and the TUI's Usage view show, and `SHOW SESSIONS` shows each
session's account and who is stopped at a limit.

### Added

- **Account failover.** A session that stops at a usage limit can move to
  another account by itself.
  - The launch that started it ends that claude and resumes the same session
    on the next account of `failover_accounts`, in the same terminal, from
    the folder the session ran in, with Claude Code's own continue prompt.
    The prompt's first line says what moved.
  - It acts only on an interactive session that is idle (no turn, no
    background shell, agent or monitor), at a limit hit since the launch
    started that resets more than 30 minutes from now, with its transcript
    quiet for two minutes, and only when a resume would not be refused. It
    checks all of it again just before it ends claude, and ends only the
    launch's own process.
  - Each account is tried once, at most three switches in five hours, and
    only accounts the playbook may run on, of the same kind (provider and
    address) unless marked `(any provider)`.
  - A launch whose claude flags a resume would not keep is not moved, and
    says so. If the launch on the new account never runs the session, the
    session resumes on the account it came from and the switch is reported
    as not made; if that fails too, cpb says nothing runs the session and
    prints the command that resumes it by hand.
  - Off by default: `ALTER DEFAULTS SET failover = 'on', failover_accounts =
    [...]`, a playbook's own `failover = 'on' | 'off'`, or `cpb run
    --failover` / `--no-failover` for one launch.
  - `failover_max_context` caps the context a switch may read again
    uncached; there is no cap by default.
  - `EXPLAIN PLAYBOOK`, `SHOW DEFAULTS`, `SHOW PLAYBOOK` and `SELECT` show
    the settings; the launch record keeps the switches.
- **`SHOW USAGE`: how much of each account is used.** A launch puts a
  small step of cpb's in front of the playbook's own status line.
  - **What the step does.** It records what Claude Code's status line input
    says (the 5-hour and weekly figures, cost, context, model), adds one
    `cpb` key to the input, and runs the original command.
  - **The `cpb` key** carries the session's account and every account's
    latest figure, by name, never an e-mail.
  - **What SHOW USAGE shows.** One row per real login:
    - live sessions, and how many are at a limit;
    - used, left, and when each window resets;
    - how old the figure is.
    A gateway or API key shows `not reported`, and an account no session has
    reported for yet shows `not seen`; neither is ever 0. `SELECT … FROM
    USAGE` has the same rows.
  - **The TUI** has a Usage view (`6`).
  - **When there is no step.** Only the playbook's own status line is
    wrapped. A working folder's status line runs as it is, and a launch with
    its own `--settings`, a playbook with no status line, or one whose
    status line managed settings outrank (the managed file, its
    `managed-settings.d` drop-ins, server-managed settings), records
    nothing. A macOS managed-preferences profile is not checked.
  - **Where it is kept.** The log is `.state/usage/` under the playbooks
    root (mode 600): one append-only file per session per month, each line
    describing itself. A file rotates at 1 MiB and is swept after 30 days.
- **`SHOW SESSIONS` marks a session whose account is at its limit**
  (`account_at_limit`; STATUS `account limit 7d`), from the account's latest
  figure. This is kept apart from `at_limit`, since the session itself may
  not have tried since.

- **`SHOW SESSIONS` shows each session's account.** A launch through
  `cpb run`, a launcher or `cpb start` keeps a small record of the account
  it runs on while it runs (`.state/launches/<launch id>.json` under the
  playbooks root, mode 600, removed when the launch ends), since Claude Code's own
  session file does not say. The table has an `ACCOUNT` column and `--json`
  an `account` field; a session cpb did not launch shows none. A session
  started by a secret helper that runs claude as its child is matched
  through its parent, and a reused pid never borrows another launch's
  account.
- **`SHOW SESSIONS` shows who is stopped at a usage limit.** While a
  session's transcript ends at Claude Code's limit error and the limit has
  not reset, `STATUS` reads `limit 5h` or `limit 7d` and `--json` has
  `at_limit` (`window`, `resets_at`). No status line is needed. Only a
  session whose own request was refused is marked: one that has not sent
  anything since its account hit the limit is not, since Claude Code writes
  nothing in its transcript then.
- **`SELECT … FROM SESSIONS`** has the two new columns, `account` and
  `at_limit`, after `tty`; the TUI's Sessions view and a playbook's
  Sessions tab show both.

### Changed

- **`SHOW CREATE ACCOUNT` leaves out an identity label no statement could
  set** (a hand-edited one holding a control or invisible character), with
  a comment line saying so.

### Fixed

- **cpb names a folder's project directory as Claude Code does:** one `-`
  for each character outside ASCII letters and digits, two for one outside
  the Basic Multilingual Plane. A session that ran in a folder whose name
  has a non-ASCII character is found under its own folder, so `--resume
  <id>` and `--continue` from there are checked as they are anywhere
  else.

## [v4.7.0] -- 2026-11-12

v4.7.0 lets cpb keep your secrets itself. A `cpb:<name>` reference needs no
secret helper: the value lives in your macOS Keychain, your Linux keyring, or,
on a Linux machine with no keyring, a private file (plaintext at rest, and cpb
says so first). `cpb play` asks for a recipe's missing secret after you confirm
it, twice and with echo off, from your own terminal only, and never replaces a
stored one. `install.sh` and `cpb self-update` find the newest release without
GitHub's API, so a shared address that hits its rate limit still installs.
cpb's own variables (the secret helper, the registry, the secret-store names)
can no longer come from a playbook or a settings file; set them in your own
shell. A playbook that sets one refuses to launch and names the one-line fix.

### Changed

- **`CPB_PLAYBOOKS_DIR` is a reserved key.** A playbook, a recipe, an env
  set, `--env`, `--env-file` or a settings file's `env` that declares it is
  refused: set it in your own shell. What your own environment holds still
  reaches a session, so a cpb started inside it uses your registry. A
  `.playbook` or env set that already sets it still reads and refuses a
  launch, naming the file and the fix (`cpb ALTER PLAYBOOK <name> UNSET VAR
  CPB_PLAYBOOKS_DIR`, or `cpb ALTER ENV <name> UNSET CPB_PLAYBOOKS_DIR`); in
  a block list it has no effect.
- **`SHOW CREATE` leaves reserved keys out.** A playbook or env set that
  still sets or references a reserved key (written by hand, or by an earlier
  release) is exported without it, as a block-list entry already was, with a
  comment naming the statement that removes it from the stored file; the
  export applies, and for an env set applying it is the repair. A launch
  refused for reserved keys names every one and gives one statement that
  removes them all; for a playbook outside the registry (`cpb start <dir>`)
  it says to delete them from the file. `cpb auth` and `cpb ask` show that
  refusal as it is, instead of a generic "env set cannot be resolved".

### Fixed

- **Installing and updating behind a shared address.** `install.sh` and
  `cpb self-update` find the newest release from github.com's latest-release
  redirect, read and not followed, instead of GitHub's API, whose limit for
  unauthenticated callers is per IP and runs out behind an office network, a
  company VPN or a CI fleet (HTTP 403). The API is asked only when the
  redirect does not answer, or, for `self-update`, when Latest is of another
  major version than the running one. When every lookup fails, nothing is
  installed and one message names each cause and the line that needs no
  lookup: `CPB_INSTALL_VERSION=<tag>` for the script, and the new
  `CPB_UPDATE_VERSION=<tag> cpb self-update`. A token is never sent to the
  redirect. The release workflow now marks Latest only the highest release
  (it was GitHub's `legacy` rule), so a hotfix to an older version never
  becomes the release both read.

### Added

- **A default secret helper for `cpb:<name>` references.** With no secret
  helper configured, a `cpb:<name>` reference is resolved by cpb's own binary
  in a helper mode, run as a process of its own, in the operating system's
  store: the default macOS Keychain through `/usr/bin/security`, or the Secret
  Service through `secret-tool`. It keeps printable ASCII values only, reads
  each value back after writing it, and stores one name at a time. A
  configured helper always wins; any other scheme with no helper is refused as
  before. A machine with no store refuses a `cpb:` reference and names the
  fix, and a store that cannot answer (on Linux, a locked keyring or a
  `secret-tool` that does not answer in time; on macOS, a
  Keychain locked where it cannot show its unlock dialog) exits 5 with the
  reason, never "not stored". A presence check (`--check`) brings up no
  unlock dialog; the store step finds a locked Keychain before it asks for
  a value, through the default helper's own `--ready`
  (`security show-keychain-info`, which carries no value), saying so and
  with the terminal's echo off while it waits. On a Linux desktop a check
  of a locked keyring item may bring up the keyring's unlock prompt; over
  SSH and on servers it does not. Values are capped at what each store keeps
  whole, 1536 bytes in the Keychain and 4096 in the Secret Service, since
  their tools cut a longer value short without saying so. Each tool call is
  bounded to 60 seconds and the per-name lock to 30. `<name>` is a lowercase
  letter or digit, then up to 63 of `a-z`, `0-9`, `.`, `_` and `-`, checked
  in statements and in playbook, env-set and account files.
- **A file store on Linux machines with no keyring.** On a server, a
  container or a VM with no `secret-tool`, or with no keyring daemon or
  session bus, cpb's default helper keeps a `cpb:<name>` value in
  `$XDG_DATA_HOME/cpb/secrets/<name>` (default `~/.local/share/cpb/secrets/`),
  mode `0600` in a `0700` directory, up to 4096 bytes, written through a
  temporary file and a link, so it never replaces one. The value is plaintext at rest, readable by
  the user and root, and the store step's prompt says so. Links, other
  owners and open modes are refused, and so is a directory above it that
  someone else could change; the directory is opened once and every file
  reached through it. A read refuses a file that does not hold what the
  store would have written (empty, a trailing newline). Only `secret-tool`'s
  two messages for "no Secret Service" let the file answer: a keyring that
  fails in any other way is exit 5, never a quiet fall back to the file, and
  the write goes to the store the prompt named or nowhere.
  `CPB_SECRET_FILE_STORE=1` in your own shell is the deliberate way to the
  file where the keyring is installed but cannot be used. It belongs in the
  environment of the one machine that needs it: a playbook, an env set,
  `--env`, `--env-file` or a settings file's `env` that declares it, or any
  `CPB_SECRET_STORE_*`, is refused, and no helper or launched program gets
  either from anywhere but cpb, so the opt-in is not passed into a session.
  The store, its locks and the `secret-tool` it uses are always those
  of the cpb that runs the helper (a launch, `cpb ask`), whatever `HOME`,
  `XDG_DATA_HOME`, `XDG_CACHE_HOME`, `PATH` or session bus a playbook's
  launch sets; a helper process that cpb did not start takes no opt-in
  from its own environment. A configured secret helper that is cpb's own
  binary is refused, at `ALTER DEFAULTS SET`, at checks and at launch, with
  a line to unset it so the default helper is used. `CPB_SECRET_HELPER` is
  a reserved key too: no layer and no settings file's `env` can declare it.
  A `.playbook` or env set that already holds one of these names still
  reads: in a block list it has no effect; as a value or a reference it
  refuses a launch that would use it, naming the file and the `UNSET` that
  removes it. A cpb started inside a session runs in that session's
  environment, so store secrets from your own shell. A settings file whose
  `env` sets any reserved key (these names, `CLAUDE_CONFIG_DIR`,
  `CPB_CONFIG_DIR`) now refuses the launch: the playbook's `settings.json`,
  the working folder's `.claude/settings.json` and `settings.local.json`,
  and `--settings`. The fix is one line: remove that key from the file's
  `env`.
  `cpb ask` shows the
  line saying a token was read from the file, and `cpb play --dry-run`'s
  line on where a value would be kept comes from the same check as its
  report. When a keyring
  starts later, a value in
  the file is still found and new values go to the keyring; a name in both is
  the keyring's, and a locked keyring item is never written over or beside.
  `cpb play --check --json` and `--dry-run --json` list each
  secret (`secrets`): whether it is stored, and where it is or would be kept,
  with the file's path for the file store.
- **The store step in `cpb play`.** When a played recipe's secret reference is
  not stored yet (the helper's `--check` exits 4, a status the helper
  interface now names; a store that cannot answer is refused as before),
  `cpb play`, `--keep` and `cpb update` show it in the plan
  (`"not_stored"` in `--json`), and after you type the reference they ask for
  its value twice with echo off, from standard input, which must be a
  terminal, and hand it to the helper on stdin (`<helper> --store REF`, a new
  optional verb of the helper interface; cpb waits 90 seconds at most for a
  helper). Entries that differ, or a line typed with a key that sends an
  escape sequence or any other control key, or longer than the store keeps,
  store nothing and are asked for again, three attempts in all; Backspace
  removes whole characters. The read turns the terminal's bracketed paste
  on, so a paste is read to its end marker whatever its gaps, and a paste of
  more than one line is refused; Backspace, `^U` and `^D` inside a paste
  are refused too. After every read the terminal's waiting input is taken
  while echo is still off, until nothing has come for 300 ms, and a line
  followed by anything but line ends is refused, so a paste of several
  lines is refused without bracketed paste too; what was typed or pasted
  past the line is neither shown nor reaches the next prompt or the shell
  (on a terminal without bracketed paste, a paste that pauses for longer
  than that is the case left). Input that keeps arriving for 10 seconds is
  named and still taken until it stops; `^C` or a signal ends that sooner.
  The step guards itself against signals on every path, stops after a
  helper call a signal arrived during, and then says what one check shows:
  stored, an item of that name exists, not stored, or may be stored. A reference used twice is asked for once. It never
  runs with `--yes`, with `--trust-secret` for that reference, without a
  terminal, or when an agent's session is in the environment (a courtesy
  check, not a boundary). `^C`, an empty answer, a closed terminal, a signal
  or a failing helper store nothing, and cpb never replaces a stored value. It keeps the value out of command lines and cpb's output; it does
  not hide it from programs that run as you. See *Secrets* in SPEC.md and
  [the play guide](docs/guides/play.md).

## [v4.6.1] -- 2026-11-11

v4.6.1 fixes how cpb writes the shared login store,
`~/.claude/.credentials.json`. Before it, every shared launch on macOS
rewrote that file from the Keychain in place, so a reader at the same moment
could find it empty or partial, and a newer login a playbook held in a file
of its own could be replaced by an older one. Now the store is written only
when its value changes, atomically, and never with an older login. A store
open to group or others is made owner-only in place, and a store that does
not parse comes with what to do about it.

SPEC and the authentication guide now describe how a shared login behaves
on macOS, each statement marked by its source.

It does not change when a login expires or how Claude Code refreshes one,
and it does not bring back a login that has already expired: where Claude
Code asks for `/login`, it still needs one.

### Fixed

- **The shared login store is written only when it changes, atomically, and
  never with an older login.** On macOS every shared launch rewrote
  `~/.claude/.credentials.json` from the Keychain in place, even when nothing
  had changed, so a reader at that moment could see an empty or partial file.
  The rewrite also gave the store a new file time, so a newer login a shared
  playbook had left in a file of its own looked older and was replaced by the
  link. Sync now compares the Keychain value, the store and the playbook's
  file first and writes the one whose grant expires last
  (`claudeAiOauth.expiresAt`), only when its bytes differ, through a
  temporary file renamed over the store. When it cannot tell which is
  newest, it writes nothing and says so in one stderr line. The copy of a
  playbook's login over the machine store, on the sync and before a token
  launch, follows the same rule. The Keychain is only read.
- **The shared login store is kept owner-only without a rewrite.** A sync
  that finds `~/.claude/.credentials.json` open to group or others makes it
  `0600` in place, on every OS: only the mode changes, never the bytes, the
  file or its time, and a store already owner-only is not touched. Until
  the change above, macOS got that mode from the rewrite at every sync, and
  Linux never had it repaired.
- **A shared store that does not parse comes with what to do.** It is still
  left as it is, and the warning now says to remove it: the next sync then
  writes the Keychain value there, or, with no Keychain login, a login with
  `claude` outside any playbook writes a new one.
- **The cmd tests can no longer read a real Keychain item.** They stubbed
  the Keychain presence probe but not the secret lookup, so on macOS a sync
  a test ran could call `security find-generic-password -w` and copy the
  machine's login into the test's temporary HOME. A test-only hook in
  `internal/auth` now replaces that lookup in the cmd tests' `TestMain`,
  and a guard test fails when it is not in place. A direct test also covers
  the link step when two logins of the same account cannot be ordered: both
  files stay as they are and nothing is linked.

### Docs

- **SPEC's no-token path marks the macOS difference, each statement by its
  source.** That a refresh in a shared playbook refreshes the shared login,
  or leaves a regular file in place of the link, holds where the login is a
  plaintext file (Linux). On macOS: *documented*, the Keychain entry is
  keyed to `CLAUDE_CONFIG_DIR`, and `.credentials.json` is the fallback
  when the Keychain rejects a write; *issue-level*
  ([anthropics/claude-code#93051](https://github.com/anthropics/claude-code/issues/93051)),
  the Keychain is read first and the file only when that read returns
  nothing, so the linked file only seeds a playbook that has no item yet;
  *implied, not stated*, refresh tokens rotate, and parallel sessions
  coordinate renewal only within one config directory; *observed* with
  Claude Code 2.1.322, a shared playbook's refresh lands in its own
  Keychain item and its link stays, and sync never reads that item. *Not
  established*: whether rotation invalidates a copy in another directory in
  every case.
- **The authentication guide no longer says a shared `/login` or refresh
  reaches every playbook on macOS.** Its summary and its modes table say
  that holds on Linux, and point to the guide's existing macOS paragraph.

## [v4.6.0] -- 2026-11-10

v4.6.0 keeps every playbook's `/model` menu current when a new model ships.
One statement per machine, `ALTER DEFAULTS ADD MODEL` with Claude Code's
aliases (`opus`, `sonnet`, `haiku`, `fable`), gives every playbook a row per
family that follows each Claude Code release: the playbooks you have and
the ones you create later, with nothing written into them.

**Nothing changes until that statement is run.** With no DEFAULTS model
rows, a launch passes `claude` exactly the arguments it passed before. The
statement is in [the guide](docs/guides/new-model.md).

cpb also names a model id pinned to one release wherever it is set or shown.

### Added

- **DEFAULTS model rows, offered at every launch.** `ALTER DEFAULTS ADD
  MODEL '<id>' [LABEL …] [DESCRIPTION …] [BEHAVES AS …]` and `DROP MODEL`
  keep `/model` picker rows in the playbooks root. Every launch through cpb
  then passes `claude` one `--settings` holding the playbook's own picker,
  unchanged, followed by each DEFAULTS row it does not already have. That
  covers a launcher, `run`, `start`, a sandboxed launch and a resumed
  session. Nothing is written into any playbook, so existing and new
  playbooks get the rows alike.

  Written as aliases (`opus`, `sonnet`, `haiku`, `fable`), the rows follow
  every Claude Code release. They also offer the newest model when the
  `/model` menu carries a row the server sends at start-up that names an
  earlier release. See [the guide](docs/guides/new-model.md).

  A launch that does not go to Anthropic's own API gets no rows, and neither
  does a picker in mode `only`, a launch that passes its own `--settings`,
  or a playbook with `model_picker_defaults = 'excluded'`, a new playbook
  property.

  `SHOW DEFAULTS`, `SELECT … FROM DEFAULTS` and `SHOW CREATE ALL` show the
  rows. `EXPLAIN PLAYBOOK` says what a launch adds, or why it adds nothing
  (`model_picker_at_launch` in `--json`).
- **Pinned model ids are named.** `SET model = '<id>'` and `ADD MODEL
  '<id>'` with a first-party Claude release id (`claude-fable-5-1[1m]`)
  print a note on stderr naming the family's alias, which follows the
  newest release. `SHOW` and `EXPLAIN` mark such ids. Nothing is refused.

### Changed

- `SHOW CREATE` writes `model_picker_defaults`: `SET … = 'excluded'`, or
  `RESET model_picker_defaults` with the other properties at their
  defaults. The docs' and examples' `SET model` use aliases.

## [v4.5.0] -- 2026-11-10

v4.5.0 gives `cpb ask` a memory and a way to ask on a gateway account.
Each answered ask is kept in `~/.claude-playbooks/.ask/history.md`, so a
follow-up can revise the last answer, and `.ask/CLAUDE.md` is standing
context sent with every ask; `SHOW ASK HISTORY` and `SHOW ASK RECORD` read
the history back. `cpb ask --allow-other-provider` asks on a gateway
account with that account's own credential and models, and such an ask
neither reads nor writes the history. There is no upgrade step.

### Added

- **`cpb ask` remembers.** `~/.claude-playbooks/.ask/history.md` keeps one
  markdown record per answered ask, appended and never rewritten, each
  headed by its time, the playbook it was addressed to and an id. Every ask
  sends the last 20 headings and the last record, and the model reads
  further back through its tool when the request points there, so a
  follow-up such as "I was asking for accounts" revises the last answer.
  `.ask/CLAUDE.md` is your standing context, sent with every ask. Nothing
  is recorded for a refused ask, a part that looks like a credential is
  withheld, and `--no-history` keeps one ask out.
- **`SHOW ASK HISTORY` and `SHOW ASK RECORD <id>`.** Read the ask history
  from the command line: index lines newest first, `FOR PLAYBOOK <name>`,
  `BEFORE <id>` and `LIMIT <n>` (20 by default, at most 200), with the
  statement that lists older ones; one record in full; `--json` for both.
  The model reads the history through its tool with the same statements.
  They reserve no word.
- **`cpb ask --allow-other-provider`.** A question on a gateway account, by
  `--account` or by the account a named playbook runs on, was refused with
  no way past it. The refusal now says how to ask there anyway and what
  that sends, and the flag does it: the question goes to the account's
  address with its own credential and models, as a launch on it would, from
  a fresh config directory with no Anthropic key or Claude token. Such an
  ask neither reads nor writes the ask history or `.ask/CLAUDE.md`, so a
  follow-up that leans on an earlier answer does not work there. An
  account that would send your Claude credential to a gateway stays
  refused, as do Bedrock, Vertex and Foundry accounts and a playbook that
  more than its account routes.

## [v4.4.0] -- 2026-11-04

v4.4.0 makes a second account easy to use when the first has hit its
limit. `cpb ask --account <account>` asks on a Claude token or Claude login
account, and a failed question names your other accounts. A `--resume` of
another playbook's session names the playbook that holds it, a live
session's refusal says where it runs and offers a copy under a new id, and
the commands cpb suggests keep your `--account` where it can run.
`cpb update` names the migrate step it asks about, and `cpb ask` proposes
`SET` statements cpb accepts.

### Added

- **`cpb ask --account <account>`.** A question can sign in on one of your
  accounts, for when your Claude login has hit its limit: an Anthropic
  account that signs in with a Claude token (`claude_token`) or a Claude
  login. The token goes into that one `claude` call's environment, with a
  fresh config directory; a reference is resolved by the secret helper, as
  at launch. Another provider, request headers, or another kind of
  credential is refused before anything is sent. With a playbook named, it
  signs in as `cpb run --account` on that playbook would. An empty
  `--account` is a usage error.
- **A failed `cpb ask` names your other accounts.** A hit limit or another
  error from Claude Code now ends with `or ask on another account: cpb ask
  --account <account> "<request>"` and the Claude token accounts open to
  any playbook, never the one that failed.

### Changed

- **`cpb ask <playbook>` on a Claude token account asks with that token.**
  It was refused as "a token of its own"; it now signs in as a launch of the
  playbook would. Keys and other tokens are still refused.
- **A refused `--resume` of a live session says where it runs and how to go
  on.** It names the folder and the session's name beside the pid, and offers
  a copy under a new id (`<launcher> --resume <id> --fork-session`, with the
  `cd` in front from another folder) beside the picker.
- **The commands cpb names for a launch keep its `--account`.** The resume
  refusals and the exit line say `<launcher> --account <account> --resume
  <id>`, or `cpb run --account <account> <playbook> --resume <id>`. A command
  for another playbook keeps it only when that playbook may run on the
  account, and says so when it cannot.
- **`cpb update` names the migrate step it asks about.** The question before
  an update whose source declares a migrate step read "Update <name> and run
  it?", which reads as running the playbook. It is now "Update <name> and run
  its migrate step (<path>)?", or "... without running its migrate step" when
  a version is unknown and the step will not run; the refusal off a terminal
  says the same.

### Fixed

- **A `--resume` of another playbook's session names that playbook.** Given
  an id the playbook holds no transcript of while another config dir cpb
  knows does, the launch was left to Claude Code, which only said "No
  conversation found". It is now refused with the playbook that holds it and
  the command that resumes it there.
- **"1 minute ago", "1 hour ago".** Ages read "1 minutes ago".
- **`cpb ask` proposes `CREATE ACCOUNT` and other `SET` statements cpb
  accepts.** The model put `key = 'value'` into one argument, so a step
  such as creating an account was shown as not proposed. The reference it
  answers from now shows a `SET` clause split into arguments, and a test
  checks that every such example is what the shell passes and that cpb
  accepts it.

## [v4.3.2] -- 2026-11-02

v4.3.2 lets a playbook you are logged into on macOS run on a Claude token
account, so a session can be resumed on another Claude subscription. With
Claude Code 2.1.225 or newer the playbook's own Keychain login stays in
place and the account's token outranks it; an older claude is refused as
before. Nothing else changes.

### Fixed

- **On macOS a playbook you are logged into runs on a Claude token account.**
  `cpb run --account <claude-token-account> <playbook>` was refused when the
  playbook held its own login in the Keychain, which cpb cannot set aside.
  With Claude Code 2.1.225 or newer the login now stays in place: the
  account's token outranks any stored login, and that claude keeps the token
  on a 401 instead of adopting the login. So a session can be resumed on
  another Claude subscription. An older claude, or one whose version cannot
  be told, is refused as before, naming the version to update to.

## [v4.3.1] -- 2026-11-01

v4.3.1 fixes launches on accounts that use no Claude login. On macOS a
playbook you are logged into now runs on such an account, its login
shadowed for the run instead of refused. An account with `auth = 'none'`
runs at all: the launch gives Claude Code the fixed, non-secret credential
it needs to start. `cpb ask` proposes only launches cpb accepts. Nothing
else changes.

### Fixed

- **On macOS a playbook you are logged into runs on an account that uses no
  Claude login.** `cpb run --account <router> <playbook>` was refused when the
  playbook held its own login in the Keychain, which cpb cannot set aside.
  With Claude Code 2.1.225 or newer the run now shadows that login: its
  `CLAUDE_CODE_OAUTH_TOKEN` is the placeholder `cpb-no-claude-login`, which
  Claude Code uses before any stored login and keeps on a 401 instead of
  adopting one, so the login reaches neither the account's
  address as a fallback nor, on an account with `auth = 'none'`, as its only
  credential. Nothing is moved, so a live session of the playbook keeps its
  login and is not in the way. An older claude, or one whose version cannot
  be told, is refused as before, naming the version to update to.
- **An account with `auth = 'none'` runs.** Claude Code given an address and
  no credential does not start ("Not logged in"), so a launch on a router
  that takes no key ended there, except on macOS where a playbook's own
  login was shadowed. Every launch on such an account, sandboxed or not, now
  sets `ANTHROPIC_AUTH_TOKEN` to the fixed, non-secret `cpb-no-credential`.
  Claude Code ranks it above any stored login, so a `/login` inside the
  session never becomes the run's credential either. EXPLAIN and SHOW still
  report the account as sending no key.
- **`cpb ask` proposes launches cpb accepts.** It now knows your accounts
  (by name and class: provider, where they route, whether they use a Claude
  login) and each playbook's login and account, and plans every `run` or
  `start` it proposes as the launch would, the arguments it passes to claude
  included: one cpb would refuse is shown as rejected with cpb's reason. It suggests `--account` to switch where
  requests go for one launch and `--model` or `/model` to pick a model,
  never a routing env set.

## [v4.3.0] -- 2026-10-31

v4.3.0 lets a route stated in one place run again and lets an account carry
the headers a gateway asks for. A playbook that names no account may state
its address and key together in one env set, its own block or the launch's
flags, and runs on an account derived from them, with every account guard;
an address and key split across places, a route from DEFAULTS, a route in a
`.playbook` cpb does not keep, and a Claude token in a layer stay refused.
An account's headers are references, joined into `ANTHROPIC_CUSTOM_HEADERS`
for the launch through the secret helper; no value reaches an argument
list, a file or cpb's output. Nothing that ran on v4.2 changes; setups v4.2
refused for a route stated whole now run.

### Routing

- **A route stated in one place runs again.** A playbook that names no
  account (on a machine whose `DEFAULTS` names none) may state where its
  requests go in one env set, its own `SET VAR` block, or one launch's
  `--env` flags: `ANTHROPIC_BASE_URL` with exactly one key
  (`ANTHROPIC_AUTH_TOKEN` or `ANTHROPIC_API_KEY`), and optionally
  `ANTHROPIC_CUSTOM_HEADERS`. It runs as an account derived for the launch,
  so every account rule applies: the address rules, a playbook that shares
  your Claude login refused, an isolated one's login kept out, nothing the
  shell exports standing in. Model variables may come from any of the
  playbook's layers on such a route. Still refused: an address and its key
  from different layers, an address with no key, a route in `DEFAULTS`, a
  route beside a named account, and a Claude token or cloud variables in a
  layer. `EXPLAIN`, `auth status` and `SELECT` name the route
  (`env:<set>`, `block:<playbook>`, `flags:<host>`). A route stated in a
  `.playbook` cpb does not keep in its registry (a `cpb start` directory, a
  `LINK` target) is refused: such a file must not choose where this
  machine's prompts go. Custom headers in a layer route are a value with
  checked names (by reference they go on an account), and a sandboxed launch
  on a route that carries them is refused.
- **`EXPLAIN` says "inherited".** A launch on `machine` because nothing
  names an account gives the reason `inherited: the playbook names no
  account` (it was `none named`), in the text and in `EXPLAIN --json`'s
  `route.account.why`.
### Accounts

- **An account carries request headers, by reference.** `ALTER ACCOUNT
  <name> SET header.<Name> FROM '<ref>'` (and `RESET header.<Name>`), for a
  gateway behind an access proxy that asks every request for headers of its
  own. At launch the secret helper resolves each value into a variable of
  its own and cpb's header step joins them into `ANTHROPIC_CUSTOM_HEADERS`
  in claude's environment, as for the account's key: no value reaches an
  argument list, a file or cpb's output. At most 8, on an `anthropic` or `gateway` account; names that
  belong to the credential (`Authorization`, `X-Api-Key`,
  `Proxy-Authorization`), to Anthropic's API (`anthropic-*`) or to the
  request (`Host`, `Content-Length`, `Content-Type`, `Transfer-Encoding`,
  `Connection`) are refused, and a value with a line break stops the
  launch. Moving an account (`base_url`, `provider`) removes the headers the
  statement does not set again. `SHOW ACCOUNT` lists names and references,
  `SHOW ACCOUNT --json` the names (`headers`), `EXPLAIN` the names on its
  `Account:` line. A layer that sets `ANTHROPIC_CUSTOM_HEADERS` is still
  refused, and the refusal now points at the account's header key.

## [v4.2.1] -- 2026-10-29

v4.2.1 fixes what v4.2.0 reported for a playbook with no manifest, plays the
`router-glm` template on an account, and brings `--help`, the docs and the
website in line with accounts. Nothing changes at launch.

### Fixed

- **A playbook with no manifest reports its account.** v4.2.0 gave a playbook
  made by a plain `CREATE PLAYBOOK` an empty `auth_mode` and a null
  `account` in `SELECT ... FROM PLAYBOOKS`, `SHOW PLAYBOOK --json` and
  `EXPLAIN --json`, while `cpb auth status` and `EXPLAIN` said
  `shared-login` on `machine`. All of them say that now.
- **`cpb play router-glm` runs, on your router's account:** `cpb play
  router-glm --account <name>`. The template sets no routing variable any
  more (v4.2.0's copy did, so v4.2.0 refuses it; with v4.2.0, play it by
  address: `cpb play https://cpb.ramazanpolat.com/p/router-glm.cpb --account
  <name>`).
- **`--help` names accounts.** The grammar summary lists `ACCOUNT`,
  `ACCOUNTS` and `SHOW CREATE ACCOUNT`; `run` and `start` list `--account`;
  `auth status` lists MODE `account` and says what `playbook-token` means;
  `play` and `update` no longer offer to confirm a model endpoint (since
  v4.2.0 only a proxy or a TLS change is typed). A sandboxed launch refused
  for a key in a mounted `.playbook` points at an account instead of an env
  set.

### Docs

- The README, the guides, SPEC and the example READMEs describe routing
  through accounts; isolated login is "a Claude login", so it no longer reads
  as the `ACCOUNT` object.

### Website

- **The website documents v4.2.x.** The tour routes a playbook through an
  account (`CREATE ACCOUNT`, `USE ACCOUNT`, `SHOW ACCOUNTS`, `EXPLAIN`'s
  `Account:` line), the home page's `glm` notebook runs on one, and the
  template customizer writes an account for a router instead of routing
  variables (a playbook file creates it; a recipe asks for one).

## [v4.2.0] -- 2026-10-29

v4.2.0 adds accounts. An account is one record that says where a playbook's
requests go and how they authenticate: the provider, its address, who you are
there, exactly one credential and that provider's model names. A playbook
lists the accounts it may run on, and every launch derives its routing,
credential and model variables from one of them. What it guarantees:

- **One source.** Those variables come from the account and nowhere else: an
  env set, a playbook variable, a launch flag, a settings file or a
  `--settings` that sets one refuses the launch, and anything your shell
  exports for them is removed.
- **Moving an account moves its key.** A new address must state its
  credential in the same statement.
- **Your Claude login never goes to another provider.** An account that uses
  no Claude login keeps every Claude login out of its runs, sandboxed launches
  included; a gateway you trust with it says so (`claude_login_trusted`,
  https only).

**This release is breaking.** A playbook that routes through an env set or its
own variables is refused at launch until it runs on an account: `cpb auth
status` shows it with MODE `error`, and the refusal prints the `CREATE
ACCOUNT` statement that replaces it where it can. See *Breaking changes*
below and the [accounts guide](docs/guides/accounts.md), "Coming from v4.1".

### Breaking changes

- **Where a launch's requests go, and how they authenticate, is an
  account's.** A launch whose layers set `ANTHROPIC_BASE_URL`, an
  `ANTHROPIC_*` key, `CLAUDE_CODE_OAUTH_TOKEN`, a Bedrock, Vertex or Foundry
  variable, `ANTHROPIC_CUSTOM_HEADERS` or a model variable (in an env set,
  `DEFAULTS`, a playbook's `SET VAR`, `--env` or `--env-file`) is refused
  before anything changes, naming the variable and the layer, and for an env
  set holding an address and its key, the `CREATE ACCOUNT` statement that
  replaces it. So is a launch whose playbook `settings.json`, or the working
  folder's `.claude/settings.json` or `settings.local.json`, sets one of them
  or names an `apiKeyHelper`, or whose `--settings` passed through to
  `claude` (a file or inline JSON; inline only for a sandboxed launch)
  does. The files stay readable, and `SHOW
  CREATE` stays exact. Fix: `cpb CREATE ACCOUNT <name> SET …`, `cpb ALTER PLAYBOOK
  <playbook> USE ACCOUNT <name>`, then unset the variables where they are
  set. To find the playbooks this refuses: `cpb auth status` (MODE `error`),
  `cpb "SELECT name, auth_mode FROM PLAYBOOKS"`, or `cpb EXPLAIN PLAYBOOK
  <name> --json` (`route.refused`). A model-only layer (`ANTHROPIC_MODEL`)
  moves to the playbook's `SET model`; some variables have no account key
  yet and are refused with nothing to move to (client certificates, custom
  headers, a Unix socket, the `CLAUDE_CODE_SKIP_*_AUTH` switches and more:
  [Accounts, Coming from v4.1](docs/guides/accounts.md#coming-from-v41)).
- **An account's address is `https`, or `http` to this machine only.** A
  v4.1 env set that routes to plain `http` on another host has no account it
  can become (its refusal prints no `CREATE ACCOUNT` line): put `https` in
  front of the gateway, or reach it through a tunnel to `localhost`.
- **`auth status` MODE `playbook-token` means a `claude_token` account now**
  (it meant a token a layer set, which a launch refuses since this release),
  and MODE `account` is new: an account with its own key, no Claude login.
- **Those variables exported in your shell no longer reach a launch:** every
  launch removes them and sets what its account renders. A playbook that
  names no account runs on `machine`, your machine's login as before
  (including its long-lived token file, which now always wins over an
  exported `CLAUDE_CODE_OAUTH_TOKEN`); one that relied on an exported
  token, `ANTHROPIC_API_KEY` or router address needs an account.
- **`cpb play`: a recipe may not set those variables either.** It is refused,
  naming the line; `cpb play --account <account>` runs it on one of yours.
  The typed confirmation of a model endpoint is gone with it; a proxy, a TLS
  change and a secret reference are still typed.

### Known gaps

- The website's `cpb play` template `router-glm` (`site/p/router-glm.cpb`)
  sets `ANTHROPIC_BASE_URL`, which a recipe may no longer do: `cpb play
  router-glm` is refused. The site is unchanged in this release.
- `cpb tui` does not list accounts yet; `cpb SHOW ACCOUNTS` does.
- A playbook is one trust zone: every account it lists shares its config
  directory, settings and hooks, so a session on one account can change what
  a later run on another account uses. Keep a model you would not trust with
  your Claude credential in a playbook of its own.

### Accounts

- **`CREATE / ALTER / DROP ACCOUNT`.** An account is one record: the
  provider (`anthropic`, `gateway`, `bedrock`, `vertex`, `foundry`), its
  address (`base_url`), who you are there (`identity`), exactly one
  credential (`auth_token`, `api_key` or `claude_token` by reference, or a
  literal with `AS PLAINTEXT`; `helper = '<command>'`; or `auth =
  'claude_login' | 'cloud' | 'none'`), and the provider's model names
  (`model`, `opus_model`, `sonnet_model`, `haiku_model`, `fable_model`).
  Stored under `<root>/.accounts/` (files `0600`, the directory `0700`),
  checked whole when written. Names are lowercase (`a-z`, digits, `.`, `_`,
  `-`); a name that looks like a credential is refused without being
  printed. `ALTER ACCOUNT` that moves an account (`provider`, `base_url`) must
  state its credential in the same statement, and a new `base_url` clears
  `claude_login_trusted` unless the statement sets it again. `SHOW ACCOUNTS`, `SHOW ACCOUNT`,
  `SHOW CREATE ACCOUNT`; `SHOW CREATE ALL` writes accounts before the
  playbooks that name them.
- **A playbook names the accounts it may run on.** `USE ACCOUNT a, b` (in
  `ALTER` and `CREATE PLAYBOOK`), the first by default; `cpb run --account b`
  picks another for one launch; `ALTER DEFAULTS USE ACCOUNT a` names the
  account of a playbook that names none; else `machine`. Both sides are
  allow-lists: a playbook with a list runs only on those, and an account with
  `access = 'listed'` runs only for a playbook that lists it.
- **Derived at launch.** The account sets the address, the credential
  (through the secret helper for a reference), the models
  (`ANTHROPIC_DEFAULT_MODEL` and the alias variables) and
  `ANTHROPIC_CONFIG_DIR` naming a directory recreated empty at every launch,
  so an Anthropic profile in `~/.config/anthropic` is never the credential.
  An account with `helper` refuses a `--settings` passed along to claude
  (claude takes one). Sandboxed launches render the same account and
  start `claude` from a plain shell: the sandbox's login shell is read for
  its `PATH` only, and every variable the account does not set is removed,
  credentials included, so a profile inside the sandbox can neither
  re-route the run nor slip a credential into it. A sandbox is bound to the
  account it was created for (recorded on the host, outside any mount): a
  launch on another account is refused, and `--sandbox-fresh` recreates it
  (a sandbox from before this release counts as created for `machine`).
- **Your Claude login never goes to another provider.** An account that
  uses no Claude login keeps it out of the run: a shared playbook is
  refused (fix: `SET login = 'isolated'`); an isolated playbook's own login is
  set aside for the run on Linux (put back when the last run ends; a killed
  run's comes back at the next launch) and the launch is refused on macOS,
  where the login lives in the Keychain. On Linux the launch is refused too,
  never warned about, when the login cannot be set aside, the store cannot be
  read, or a login is still reachable afterwards; the machine's own
  directory, whose login cpb never moves, is refused before anything moves. A sandboxed launch on such
  an account is refused while the playbook holds a login of its own in any
  form (a copy of one beside its store included), since its directory is
  mounted inside (fix: `/logout` in it, run it
  unsandboxed, or use another playbook). Two runs of one isolated playbook do
  not mix its login with an account that keeps it out: a launch that uses the
  playbook's own login is refused while a run that keeps it aside is live,
  and a launch on an account that uses no Claude login is refused while the
  playbook holds its login and another session of it is live. A gateway you
  trust with your Claude credential says so: `claude_login_trusted = true`,
  over https only.
- **A token over an isolated playbook's own login runs on Linux again.**
  v4.0.0 refuses that launch everywhere. On Linux, a `claude_token`
  account's run now sets the login aside as above; on macOS it is refused,
  naming the fix (`cpb run --account <account>` with one that uses the login,
  or `/logout` in it).
- **Which account a playbook runs on, at a glance.** `SELECT` and `SHOW
  PLAYBOOK --json` gain `accounts` (the list) and `account` (the one a launch
  runs on), with `auth_mode`, `token_source` (`none`, `account`, `file`),
  `token_kind` and `token_blocked`, read from the account the launch runs
  on (`cpb auth status` too: a new mode `account` for an account with its
  own key, `playbook-token` for a `claude_token` account, and `error` with
  the reason for a launch that would be refused); `SHOW DEFAULTS` and
  `SELECT … FROM DEFAULTS` gain `account`. `EXPLAIN`'s model falls back to
  the account's `model`. `EXPLAIN` prints an `Account:` line, and `--json`
  gains `route.account`, `route.refused` and the `route.auth` state
  `key-helper`; on `machine` its route reads the token file only, as the
  launch does. Never a credential character.
- **`cpb ask <playbook>`** asks Anthropic only, signed in with a Claude
  login: a playbook on an account that is not Anthropic's, or on one that
  signs in with a key or token of its own, is refused before anything is
  sent.
- **Examples and arena.** `examples/23-accounts` covers accounts; 04, 13, 15
  and 19 route through accounts, 02 keeps to variables an account does not
  own, and 21 plays its router recipe with `--account`. The arena's
  `accounts` suite covers the record, the launch, the refusals and the login
  set aside; its agent session runs on an account made from the bench's
  credential.

### Changed

- **`cpb play` with accounts.** The notice that requests go to another
  provider shows even when the recipe has nothing else to look at; `--account`
  refuses an `access = 'listed'` account (keep the recipe, then list the
  account on the kept playbook); a kept
  playbook gets a login of its own when the `DEFAULTS` account uses none;
  an account whose credential is a secret reference is refused for a
  sandboxed play up front. `APPLY` checks an account's credential reference
  with the secret helper before anything in the file is written.
- **A malformed launch flag no longer echoes its value.** `--env`, `--block`
  and the other launch flags name the flag and refuse without printing what
  follows the key, which may be a credential.
- **`install.sh` retries a release download that fails for a moment.** The
  asset, `SHA256SUMS`, `LICENSE` and `NOTICE` are each tried again on a
  timeout, an HTTP 408, 429 or 5xx, or a connection refused, reset or cut
  short, up to three attempts, each starting from an empty file. A 404 (a
  release that does not exist) still fails at once, and the latest-release
  lookup is still asked once, so a rate limit is reported as before.
- **Conflicting or malformed `SHA256SUMS` entries for the asset now refuse
  the binary** in `install.sh`, the npx shim and `cpb self-update`. Two
  different hashes for the asset are a checksum mismatch, and an entry for it
  that is not a hash is refused as malformed. Both used to warn and install
  unverified. The same hash listed twice verifies; a sums file that does not
  list the asset still warns and continues.

## [v4.1.0] -- 2026-10-25

v4.1.0 adds `cpb ask`: say in plain words what you want done, and it shows
the cpb command that does it. What it guarantees:

- **It shows commands and never runs them.** You copy what you decide to run.
- **It asks Anthropic only.** The question goes to Anthropic's API, signed
  in with this machine's Claude Code login (cpb's machine token with
  `CPB_ASK_LOGIN=token`; with `cpb ask <playbook>`, the login a launch of
  that playbook would use), never through an env set or `DEFAULTS`: the
  environment's route variables are dropped. A playbook that routes away
  from Anthropic, or a proxy in the environment, is refused before anything
  is sent.
- **The model's one tool touches no credential.** It is cpb itself,
  read-only (`SHOW` and `EXPLAIN`), and it never reads, opens or checks for a
  token file, a login store or a Keychain item.
- **A request holding a credential-looking value is refused before anything
  is sent**, naming the key or the kind, never the value.

Nothing changes for an existing playbook, and there is no upgrade step.

### Added

- **`cpb ask "<request>"`**: ask in plain words for the cpb command that
  does it. It shows the command, one line on what it does, and `!` lines for
  what a step removes, forgets or replaces, which credential or login it
  touches, or what code it fetches; it never runs anything. The question goes
  to Anthropic's API through the machine's Claude Code login, never through
  an env set or `DEFAULTS`, with the names of what is installed and no value,
  reference or credential. [Ask in plain words](docs/guides/assistant.md).
- `cpb ask <playbook> "<request>"` addresses the question to a playbook: it
  signs in the way a launch of that playbook would, and "you" means it. A
  playbook routed away from Anthropic is refused.
- The model's one tool is cpb itself, read-only (`SHOW`, `EXPLAIN`), with its
  answers cut down to names, routes, versions and session counts: it can
  answer questions about the current state.
- `cpb ask` refuses a request that holds a credential-shaped value before
  anything is sent, naming the key or the kind, never the value.
- `CPB_ASK_LOGIN=token` makes `cpb ask` sign in with cpb's machine token (the
  long-lived token launches use) instead of Claude Code's own login.
- `cpb ask` does not run through a proxy: with `HTTP_PROXY`, `HTTPS_PROXY` or
  `ALL_PROXY` set it stops before anything is sent, and names the variable.
- A quoted statement that does not parse and does not start with a keyword
  suggests `cpb ask`.

## [v4.0.0] -- 2026-10-25

cpb v4 is one CLI with one grammar, and v4.0.0 is its first release. It
breaks v3 on purpose: names, files, flags and JSON change, and v4 reads no v3
name. It was tried out as four published release candidates (rc1 to rc4); the
fifth was never tagged and its changes ship here. Each candidate's notes stay
below as the record of what changed between them. [SPEC.md](SPEC.md)
describes v4 as it is.

### Upgrading from v3

- **Install v4 fresh, then convert the machine once.** A v3 binary does not
  update itself into v4, and `cpb self-update` never crosses a major version.
  The one-off cutover script attached to this release converts one machine:
  it backs up the whole playbooks root first, renames v3 keys and files, and
  checks the result with v4. Everything else a v3 user needs to know is under
  *Upgrading from v3* in [v4.0.0-rc1](#v400-rc1----2026-10-03), and the
  grammar changes since then are in each candidate's notes.

### Upgrading from a release candidate

From rc4, the items below are all. From an earlier candidate, apply each
later candidate's *Upgrading from* notes in order, then these.

- **Three things rc4 accepted are now refused**, each with a one-line
  reason: a new launcher named after an existing command (`claude`, a
  keyword, or a command already on PATH), a source URL carrying a credential (`https://TOKEN@host/…`), and a token
  launch over an isolated playbook's own login. A launcher that already
  exists keeps working.
- **Installing from a source changes what it copies:** the source's
  launcher, cpb's own records and one machine's runtime state stay behind.
  See Changed and Fixed below.
- **An isolated playbook no longer gets a token from `DEFAULTS`.** One that
  launched on a `CLAUDE_CODE_OAUTH_TOKEN` from an env set in `DEFAULTS`
  under rc4 launches without it: give it the token in its own block or an
  env set it uses, or log in there.
- **A playbook file is read as written:** a comma after a quoted item
  separates it from the next (a re-apply that stored `'x',` as `x,` now
  stores `x`), and an empty quoted list item is refused.

### Changed

- **A new launcher never takes an existing command's name.** Creating a
  launcher is refused when its name is `claude` (any case), a keyword,
  starts with `-`, holds a control character, or is a command already on PATH or a file in the launcher directory that cpb did
  not write. A playbook named after a command (`git`, `python3`) needs
  `SET launcher = '<another name>'` or `SET launcher = ''`. A launcher
  that already exists keeps working, survives a `RENAME TO` that keeps its
  name, and can still be removed.
- **A source never chooses the launcher.** `CREATE PLAYBOOK … FROM` ignores
  a `launcher` in the source's manifest, with a note: the launcher is
  `SET launcher`, else the playbook's name.
- **A stated login wins over the source's.** `CREATE PLAYBOOK … FROM …
  SET login = 'shared'` installs a shared login even when the source's
  manifest sets `isolated_login`; without `SET login` the source's value is
  kept.

### Fixed

- **`EXPLAIN` no longer reports an isolated playbook as `token-set` for a
  token it never uses.** `route.auth` counted a `CLAUDE_CODE_OAUTH_TOKEN`
  from an env set in `DEFAULTS`, which an isolated launch drops. It now reads
  the login the launch actually uses; a shared playbook, and a token the
  isolated playbook sets itself, still read `token-set`.

- **A Foundry route is no longer reported as Anthropic's.** `EXPLAIN`'s
  `route.egress` reads `unknown` when `CLAUDE_CODE_USE_FOUNDRY` is on or
  `ANTHROPIC_FOUNDRY_BASE_URL` is set, in a layer or in the environment, as for
  Bedrock and Vertex; `cpb play` asks for the typed confirmation of a recipe
  that sets either.

- **Playbook files: commas and quotes parse as written.** In a playbook
  file a comma after a quoted item is the separator, never part of the
  item: `ALLOW TOOL 'Bash(git diff *)', 'Read'`, `SET A='x', B=y` and
  `ARGS '--a', '--b'` give `Bash(git diff *)`, `x` and `--a` (they used to
  keep the comma). A fully quoted property value keeps the quotes inside
  it: `SET statusline.command = '"/opt/My Tools/sl.sh"'` stores
  `"/opt/My Tools/sl.sh"`. A file that starts with a UTF-8 byte-order mark
  is read (it was refused). An empty quoted list item is refused with or
  without a comma after it (`'', 'Read'` used to drop it silently).
  Unchanged: an unquoted final value keeps its comma
  (`SET NO_PROXY=a,b,`), an unquoted `ARGS` item is taken as written, and
  command-line values are parsed as before.
- **A rename keeps the launcher the playbook has.** `RENAME TO` gave a
  playbook with no launcher (`SET launcher = ''`) a launcher named after its
  new name; it now gets none. A custom launcher stays, and the new name
  gets a launcher beside it unless that name cannot be one (a command on
  PATH): then the rename goes ahead with a note instead of failing.
- **`APPLY --dry-run` refuses what the run refuses about names**: a
  `RENAME TO` onto an existing playbook, a launcher another playbook
  answers to, a launcher that cannot be created. Names are judged against
  the registry the file's earlier statements leave.
- **`SHOW CREATE … --skip-secrets` no longer deletes a withheld value when
  the file is applied.** An env set with a withheld literal is written as
  `CREATE ENV IF NOT EXISTS` plus an additive `ALTER ENV`, so `APPLY` keeps
  the stored value (the TUI's export always withholds). Such a set no longer
  converges exactly: a key added to it since is not removed.
- **A source no longer brings cpb's own records.** `CREATE PLAYBOOK … FROM`
  drops a source's `[play]`, `[apply]`, `[skills]` and `[mcp]` records with a
  note, so `cpb update` cannot follow the source author's recipe; `update`
  keeps the live records.
- **A source URL carrying a credential is refused** (`https://TOKEN@host/…`),
  dry run included. An install recorded with one still updates, with the URL
  masked in SHOW, SELECT, update and git's output.
- **`update` keeps one backup, without values.** The old `.playbook` and the
  preserved files are removed from the backup after a successful update,
  earlier updates' backups are removed, and `DROP PLAYBOOK` removes the last.
- **A `LINK`ed playbook whose target is gone can be dropped.**
- **A source never brings one machine's runtime state.** Installing from a
  used directory or a repository holding one leaves out its session records
  (`projects/`, `history.jsonl` and the like), set-aside logins
  (`.credentials.json.*`), state backups (`.claude.json.*`, `*.cpb-backup-*`)
  and `.apply/`, with a note; `update` never lets them replace the install's
  own.
- **A backup kept by an incomplete rollback is never removed** by a later
  update or `DROP PLAYBOOK` (it is renamed `….incomplete` and named on drop).
- **An isolated playbook's login is never deleted by a token launch.** A
  token in an env set listed in `DEFAULTS` was taken as an isolated
  playbook's own token: it was injected, and the playbook's own login was
  deleted from its store. `DEFAULTS` is the machine's layer and no longer
  supplies an isolated playbook's token. A token the playbook supplies itself
  (its block, an env set it uses, `--env`) over a login it holds is now
  refused before anything changes, naming the ways out: `--block
  CLAUDE_CODE_OAUTH_TOKEN` to use the login, removing the token from the
  playbook, or `/logout` first to use the token. `auth status` shows such a
  playbook as `error` with the reason.
- **A token launch keeps a shared playbook's stored login.** When the token
  path stripped a store's grant that was another account's, or one not
  confirmed as the machine's, that login was lost. It is now copied to
  `.credentials.json.cpb-own-<stamp>` first, with one line on stderr; the
  machine's own account's newer grant goes over the machine store first.
- **A stale `~/.claude/.claude.json` no longer passes for the machine's
  account.** It was read ahead of `~/.claude.json`, so after the machine
  logged in to another account an old account's grant could be copied over
  the machine's login. `~/.claude.json` now decides whenever it exists, and
  when the two files name different accounts no login is promoted.

## [v4.0.0-rc4] -- 2026-10-18

### Upgrading from rc3

- **The remaining rc3 clause forms are refused**, each with a one-line hint
  naming the property that replaces it. A playbook on disk needs nothing:
  its manifest and `settings.json` keep the same keys. A recipe or a
  `SHOW CREATE` file written by rc3 stops at the first such line:
  - `LAUNCHER <name>` / `NO LAUNCHER`: `SET launcher = '<name>'` /
    `SET launcher = ''`;
  - `SET MODEL '<model>'` / `UNSET MODEL`, `SET AGENT '<agent>'` /
    `UNSET AGENT`: `SET model = …`, `SET agent = …`, `RESET model`,
    `RESET agent`;
  - `SANDBOX`, `SET SANDBOX`, `SET SANDBOX <key>=<value>`, `UNSET SANDBOX`,
    `UNSET SANDBOX <key>`: `SET sandbox.always = true, login = 'isolated'`,
    `SET sandbox.<key> = …`, `SET sandbox.always = false`,
    `RESET sandbox.<key>`;
  - `SET STATUSLINE '<command>' [REFRESH <n>] [IF UNSET]`,
    `SET STATUSLINE REFRESH <n>`, `UNSET STATUSLINE [REFRESH]`:
    `SET [IF UNSET] statusline.command = …, statusline.refresh = <n>`,
    `RESET statusline`, `RESET statusline.refresh`;
  - `SET STATUSLINE PREVIOUS`: gone with the status line history; set the
    command again;
  - `SET MODEL PICKER ONLY|APPEND` / `UNSET MODEL PICKER`:
    `SET model_picker.mode = …`, `RESET model_picker.mode`;
  - `ALTER DEFAULTS SET SECRET HELPER '<command>'` / `UNSET SECRET HELPER`:
    `ALTER DEFAULTS SET secret_helper = …`, `RESET secret_helper`.
  Regenerate a machine's file with `cpb SHOW CREATE ALL`, or edit the lines
  the hints name.
- **`SET MODEL=<value>` on the command line is refused**: it used to set the
  model property, being a variable that lost its `VAR`. Write
  `SET VAR MODEL=<value>` for the variable or `SET model = …` for the
  property.
- **`sandbox.always = true` needs `login = 'isolated'`**, already set or in
  the same statement; it no longer isolates the login on its own.
- **`SET IF UNSET` refuses `launcher`, `login`, `global_instructions`,
  `sandbox.always`, `sandbox.share_skills` and `sandbox.secrets`**: those
  keys always hold a value.
- **JSON and `SELECT`:**
  - `SHOW PLAYBOOK --json` and `SELECT … FROM PLAYBOOKS` give one
    `statusline` object, `{command, refresh}`, in place of the `statusline`,
    `statusline_refresh` and `statusline_history` fields.
  - `SHOW DEFAULTS --json` and `SELECT … FROM DEFAULTS` give
    `secret_helper` as the command (a string or null) and
    `secret_helper_from`, in place of the `{command, from}` object.
- **`SHOW CREATE` writes a different shape**: `CREATE OR ALTER PLAYBOOK`
  with the launcher (`RESET launcher` for the default), `login`,
  `global_instructions`, the sandbox keys and the whole `USE ENV` list
  (`USE ENV ''` for none) on the `CREATE`, and a
  `RESET` for every property that is not set (`RESET sandbox` in place of
  `sandbox.always = false`). Applying it twice changes nothing, and it puts
  back a model or an env set added elsewhere.
- **The status line history is no longer kept.** cpb no longer writes or
  reads `<playbooks root>/.state/statusline-history.json`; a leftover one
  can be deleted. `REVERT STATUSLINE` (never released) is not a clause.
- **`WITH` is a reserved word** (`REPLACE ENV <old> WITH <new>`): a new
  playbook or env set cannot be named `with` unquoted.

### Added

- **`REPLACE ENV <old> WITH <new>`** (SPEC.md, *Grammar*), in `ALTER
  PLAYBOOK` and `ALTER DEFAULTS`: one env set swapped for another at the
  same position, so switching a playbook's account is one clause. Run again,
  it changes nothing. New attached elsewhere, neither attached, or an
  unknown new set is an error, and nothing is written. `SHOW CREATE` writes
  the whole `USE ENV` list, never `REPLACE`; a played recipe may not hold it.
  `WITH` is a reserved word.
- **`USE ENV` inside `CREATE [OR ALTER] PLAYBOOK`** (SPEC.md, *Grammar*):
  the whole list, so one statement creates or converges a playbook with its
  env sets. Every set must exist before anything is created. On a playbook
  that exists, `CREATE OR ALTER` replaces the list only where it differs; a
  statement without `USE ENV` keeps it. `ADD`, `DROP` and `REPLACE ENV` stay
  in `ALTER`. `SHOW CREATE` now writes `USE ENV` on the `CREATE`, not in
  the `ALTER` after it.
- **The launcher is an ordinary key** (SPEC.md, *Grammar*): `ALTER PLAYBOOK
  … SET launcher = 's', model = 'x'` is one statement, as it already was in
  `CREATE`. The launcher name is checked before anything is written, and it
  changes last, only where it differs. Only `RENAME TO` stays a statement of
  its own (with `SET launcher` at most).
- **Exact convergence** (SPEC.md, *Playbook properties*, *SHOW CREATE and
  APPLY*): `RESET` is accepted in `CREATE OR ALTER PLAYBOOK` (a no-op on a
  new empty playbook; on one installed `FROM` a source it acts on the
  installed copy), and `SHOW CREATE` writes `RESET` for every property that
  is not set (`RESET sandbox` when the table is empty, replacing
  `sandbox.always = false`) and the whole env list, `USE ENV ''` for none.
  So a playbook's own `SHOW CREATE` puts back a model, a status line or an
  env set added elsewhere. Collections stay additive. `USE ENV ''` is the
  explicit empty list in `ALTER PLAYBOOK`, `ALTER DEFAULTS` and `CREATE`.
- **`SET IF UNSET` takes only keys whose default is no value** (SPEC.md,
  *Playbook properties*): `model`, `agent`, `statusline.*`,
  `model_picker.mode` and the sandbox keys without a default. `launcher`,
  `login`, `global_instructions`, `sandbox.always`, `sandbox.share_skills`
  and `sandbox.secrets` are refused with a one-line reason: they are never
  unset, so an explicit `login = 'shared'` read as unset. `SET IF UNSET` is
  now accepted in `CREATE OR ALTER PLAYBOOK` too (judged after the
  creation on a new playbook, so a source's `settings.json` counts, and
  on one that exists as it stands).
- **`global_instructions` on `APPLY … TO ~/.claude` is refused before
  anything is written** (SPEC.md, *TO a plain config directory*), `SET` and
  `RESET` alike, and `~/.claude` is recognized by filesystem identity (a
  symlink to it, a case variant). The check now runs while `APPLY`
  validates the files.

### Changed

- **`FROM` reads "install from a source"** in SPEC, README, the guides and bare `cpb`'s empty-state hint: `CREATE PLAYBOOK … FROM` installs a playbook from a Git repository or a local directory. The keyword and what it does are unchanged.
- **The sandbox is marked experimental** in SPEC, README, the guides and `--help`: it works and is supported in v4, but its flags and `sandbox.*` keys may change or move to a separate runner. Nothing changes at launch.
- **`CREATE OR ALTER PLAYBOOK … SET …` converges** (SPEC.md, *Grammar*,
  *Playbook properties*): it creates the playbook, or, on one that exists,
  applies its `SET` list as `ALTER PLAYBOOK … SET` would (the properties,
  then the launcher, each only where it differs). `FROM`, `BRANCH`, `SUBDIR`
  and `LINK` are only compared, and a different source stays a warning.
  Applied again, it changes nothing. `CREATE PLAYBOOK IF NOT EXISTS` keeps
  SQL's meaning: on a playbook that exists it changes nothing. `APPLY` folds
  an `OR ALTER`'s pairs as an `ALTER`'s when the playbook exists before the
  run, and `SHOW CREATE` writes `CREATE OR ALTER PLAYBOOK` with the launcher,
  login, global_instructions and sandbox: one converging statement.
- **`SET IF UNSET` takes any property whose default is no value** (see
  below) and applies whole or not at all: only when none of the keys it
  names is set; otherwise it changes nothing and prints `PLAYBOOK x: <key> is
  set; SET IF UNSET changed nothing`. `APPLY` folds it as one clause.
- **Property keys are lowercase and exact.** `SET MODEL=glm-5.3`, a variable
  that lost its `VAR`, used to set the model property from the command
  line; it is refused now with `a variable is SET VAR MODEL=<value>`.
- **A list property also takes its items comma-joined**: `sandbox.mounts =
  ~/libs:ro,~/data` needs no `[ ]`, which zsh reads as a pattern. An item
  never holds a comma; `SHOW CREATE` writes `['a', 'b']`.
- **The status line is a table**: `statusline.command` and
  `statusline.refresh` (were `statusline` and `statusline_refresh`), and
  `RESET statusline` for both. `SHOW PLAYBOOK --json` and `SELECT` have one
  `statusline` object, `{command, refresh}`, in place of the
  `statusline`, `statusline_refresh` and `statusline_history` fields.
- **`RESET model_picker` is the mode**: the rows are a collection, which
  `DROP MODEL` empties; it used to remove the rows too.
- **The words of removed clauses are no longer reserved** (`LAUNCHER`, `NO`,
  `SANDBOX`, `AGENT`, `SECRET`, `HELPER`, `PICKER`, `ONLY`, `APPEND`,
  `REFRESH`): where a clause starts they still give the hint, and elsewhere a
  name, a launcher or a value may be one.
- **Adjacent property clauses render as one list**: `SHOW CREATE` and the
  plans write `SET a = 1, b = 2` and `RESET a, b`, which parse back to the
  same clauses.

- **The status line, the model picker's mode and the secret helper are
  properties** (SPEC.md, *Status line and model*, *Model picker*,
  *Secrets*): `SET statusline.command = '<command>', statusline.refresh = 10`,
  `RESET statusline`, `RESET statusline.refresh`; `SET model_picker.mode =
  'only'`, `RESET model_picker.mode`; `ALTER DEFAULTS SET secret_helper =
  '<command>'`, `RESET secret_helper`.
  - `SET IF UNSET statusline.command = …` offers a status line without
    replacing one; the condition goes right after `SET`.
  - **The status line history is gone.** cpb keeps no record of the status
    lines it replaced, so there is no `REVERT STATUSLINE`; rc3's
    `SET STATUSLINE PREVIOUS` is refused with a hint to set the command
    again. A status line another tool wrote is that tool's to restore.
    `SHOW PLAYBOOK --json` and `SELECT`'s `statusline` lose their `history`
    field. A leftover `<playbooks root>/.state/statusline-history.json` is
    no longer read and can be deleted.
  - The old `SET` / `UNSET STATUSLINE [REFRESH]`, `SET STATUSLINE PREVIOUS`,
    `SET` / `UNSET MODEL PICKER` and `SET` / `UNSET SECRET HELPER` forms are
    refused with a one-line hint. `ADD` / `DROP MODEL` are unchanged.
  - **`SHOW DEFAULTS --json` and `SELECT … FROM DEFAULTS`**: `secret_helper`
    is now the command (a string or null) and `secret_helper_from` says
    where it is set, in place of the `{command, from}` object.
  - `examples/coverage.sh` read a clause kind with an underscore as two
    words; it reads each kind whole now.

- **The sandbox is the `sandbox.<key>` properties** (SPEC.md, *Sandbox*):
  `SET sandbox.always = true, login = 'isolated'`, `SET sandbox.backend =
  'sbx', sandbox.mounts = ['~/libs:ro']`, `RESET sandbox.host`, and `RESET
  sandbox` for the whole table. Values are typed: `true` / `false`, lists as
  `['a', 'b']` or `'a,b'`, strings.
  - `sandbox.always` is one key like the others and **no longer isolates the
    login on its own**: `sandbox.always = true` needs `login = 'isolated'`,
    already or in the same statement, and is refused otherwise with that
    fix. `SHOW CREATE` writes both.
  - `CREATE PLAYBOOK … SANDBOX`, `SET SANDBOX`, `SET SANDBOX <key>=<value>`,
    `UNSET SANDBOX` and `UNSET SANDBOX <key>` are refused with a one-line
    hint. A recipe's `create-with: SANDBOX` header is unchanged.
  - `SHOW CREATE` writes `sandbox.always = …` always, with the table's other
    set keys, on the `CREATE`.

- **The launcher, the model and the agent are properties** (SPEC.md,
  *Playbook properties*), beside `login` and `global_instructions`:
  `CREATE PLAYBOOK x SET launcher = 'w', model = 'claude-opus-5-5'`,
  `ALTER PLAYBOOK x SET agent = 'reviewer'`, `ALTER PLAYBOOK x RESET
  launcher, model`.
  - `launcher = ''` is no launcher; `RESET launcher` puts back the default,
    the playbook's own name; `launcher = '<its name>'` is that default and
    records nothing.
  - `CREATE … SET model = …, agent = …` writes them into the new playbook's
    `settings.json` in the same statement.
  - `LAUNCHER <name>`, `NO LAUNCHER`, `SET MODEL '<model>'`, `UNSET MODEL`,
    `SET AGENT '<agent>'` and `UNSET AGENT` are refused with a one-line hint
    to the property. `SET MODEL PICKER` and `ADD` / `DROP MODEL` are
    unchanged.
  - `SHOW CREATE` writes the launcher in the `CREATE` (the default as
    `RESET launcher`, since a playbook's name may be a keyword), and `SET
    model = …` / `SET agent = …`.
- **Whole or nothing, everywhere a statement mixes steps.** A launcher beside
  other keys is checked (taken by another playbook, a file cpb did not
  write, a linked target) before any key is written, in `ALTER` and `CREATE
  OR ALTER`; a `CREATE`'s `SET` list is checked before the directory exists,
  and a later failure removes the playbook the statement created; `LINK`
  refuses a property inside `SET IF UNSET` before linking. On a new
  playbook installed `FROM` a source, `RESET` and `SET IF UNSET` act on the
  installed copy. Under a `--playbooks-dir` root a launcher change is
  recorded as the alias with a note, alone or beside other keys. A
  credential inside `SET IF UNSET` is withheld from the `APPLY` record, a
  dry run judges `SET IF UNSET` against the sandbox keys its earlier
  statements set, and a hint never names a form the statement refuses
  (`ALTER DEFAULTS`, `CREATE`'s `SET LOGIN`).
- **The examples' stand-in claude records plugins in `settings.json`**, as
  Claude Code does, so `SHOW CREATE` writes their plugin clauses and the
  upgrade check compares them.

- **A one-word value reads the same quoted or bare**, in a file and on the
  command line (`login = isolated`); a value with a space or a comma is
  quoted. Keys are lowercase.
- **`SHOW CREATE` writes the properties on the playbook's `CREATE`**
  (`login = …, global_instructions = …`, always), and `SHOW PLAYBOOK` marks
  the default value `(default)`.
- **The `[apply]` undo follows `SET IF UNSET`**: what a `SET IF UNSET` list
  offered is removed only where the playbook still holds the list's values.

### Fixed

- **A comma inside a quoted property value was dropped** when it ended the
  value (`statusline.command = 'cmd a,b,'` lost its last comma). A comma
  after the quotes separates the next pair; one inside is the value's own.

## [v4.0.0-rc3] -- 2026-10-16

### Upgrading from rc2

- **`ISOLATED LOGIN` is refused.** A recipe from rc1 or rc2 that says
  `ISOLATED LOGIN` or `UNSET ISOLATED LOGIN` stops with a one-line hint:
  write `SET login = 'isolated'`, or `RESET login` for the shared login. A playbook on
  disk needs nothing: its manifest keeps `isolated_login`.
- **JSON: `isolated_login` is gone.** `SHOW PLAYBOOK --json` and `SELECT`
  give `login` (`"shared"` or `"isolated"`) and `global_instructions` in place of the
  `isolated_login` bool. A script that read `isolated_login` now reads
  `login == "isolated"`.
- **The licence is Apache-2.0.** From this release on, cpb is under the
  Apache License 2.0, with a `NOTICE` file. Every release carries `LICENSE`
  and `NOTICE` beside its binaries, `install.sh` places them in
  `<prefix>/share/doc/cpb`, and the npm package carries `NOTICE`.
  v4.0.0-rc2 and earlier releases keep their MIT licence.
- **A new playbook leaves `~/.claude`'s own CLAUDE.md and rules out**
  (`global_instructions = 'excluded'` is the default; see *Added*). An
  existing playbook is not changed.

### Added

- **Playbook properties** (SPEC.md, *Playbook properties*): what can change
  after a playbook is created is a `key = 'value'` pair.
  `CREATE PLAYBOOK … SET login = 'isolated', global_instructions = 'inherited'`
  gives the starting values, `ALTER PLAYBOOK … SET …` changes them, and
  `ALTER PLAYBOOK … RESET login, global_instructions` puts them back to the
  default.
  What is fixed at creation (`FROM`, `BRANCH`, `SUBDIR`, `LINK`) stays a
  keyword clause of `CREATE`. Two properties for now:
  - `login` (`'shared'`, `'isolated'`) is what `ISOLATED LOGIN` was.
  - `global_instructions` (`'excluded'`, `'inherited'`) is new. Claude Code
    loads the CLAUDE.md of every ancestor of the working directory, so
    `~/.claude`'s own `CLAUDE.md` and `rules/` loaded into every playbook run
    under `$HOME`. `'excluded'` keeps them out with one `claudeMdExcludes`
    entry in the playbook's `settings.json`, which every launch path reads.
    **A new playbook excludes them by default**; an existing one keeps
    loading them until `SET global_instructions = 'excluded'` (nothing is
    migrated). The project's own `CLAUDE.md` loads either way.
  - In a playbook file a value is quoted (`login = 'isolated'`); on the
    command line the shell removes the quotes, so `SET login = isolated`
    works there.
  - Each key is its field: `SHOW PLAYBOOK --json` and `EXPLAIN --json` have
    `"login"` and `"global_instructions"`, and `SELECT`'s `PLAYBOOKS` has
    `login` and `global_instructions` columns. `SHOW CREATE` writes
    `SET login = …, global_instructions = …`, both always, so a recipe never
    leans on a default. `cpb play` keeps the login isolated and the global
    instructions excluded: a recipe may isolate more, never less.
- **`EXPLAIN PLAYBOOK --json` gains `route`** (#209): where a launch from
  this environment sends its requests (base URL, host, models), an
  authentication state (`none`, `token-set`, `oauth-login`, `unknown`) and an
  egress class (`anthropic`, `unknown`), from non-secret values and states
  only. `auth status` finds a login kept in the Keychain.

- **`cpb update` follows the files a playbook was applied from** (SPEC.md,
  *The `[apply]` record*). A clause a base file dropped used to stay in every
  playbook built on it until removed by hand.
  - An `APPLY` that gives a playbook name-less statements (by `TO` or `USE
    PLAYBOOK`) records the files in its manifest as `[apply]`, and what the
    statements wrote in `.apply/recipe.cpb`. The record holds references
    only: a credential-looking literal is kept as `<withheld>`.
  - `cpb update <name>` reads the files again and runs only the statements
    they give `<name>`. First, one `ALTER PLAYBOOK` removes what they wrote
    last time and no longer write the same way: the same undo as a played
    playbook's update. A status line `SET STATUSLINE … IF UNSET` offered is
    removed only where the files wrote it. `--dry-run` shows the line diff
    and the plan; `--json` gives the plan as `APPLY --dry-run --json` does.
  - Not recorded: a dry run, a directory target, a linked playbook, files
    from a pipe, a statement that names its playbook, and a playbook that
    updates from `[play]` or `[source]`.
  - `SHOW PLAYBOOK` has an `Applied from:` line, and a new last field
    `apply` in `--json`. `SELECT` has a new `apply` column. The error for a
    playbook with nothing to update from now names `[apply]`.

### Changed

- **No output prints a character of a credential** (#208; SPEC.md,
  *Redaction*). A masked value used to keep up to four characters at each
  end (`sk-a...9f2c (51 chars, plaintext)`). It now prints only its length,
  `<redacted, N chars>`, a URL's userinfo included, and `SHOW` and `EXPLAIN`
  read a stored plaintext credential as `<plaintext, N chars>`. The JSON
  forms and `SHOW CREATE` already printed no value.
- **`ISOLATED LOGIN` is gone** for `SET login = 'isolated'` (CREATE and
  ALTER), and `UNSET ISOLATED LOGIN` for `SET login = 'shared'`. A recipe
  from rc1 or rc2 that says `ISOLATED LOGIN` is refused with that hint; edit
  the line. State on disk is unchanged (`isolated_login` in the manifest).
- **`SHOW PLAYBOOK --json` and `SELECT`: `isolated_login` (a bool) is now
  `login`** (`"shared"` or `"isolated"`, `"isolated"` for a sandboxed
  playbook too), beside the new `global_instructions`.

- **`cpb update` undoes env sets and sandbox settings too** (SPEC.md,
  *`cpb update <name>`*). Before an update, the undo now also drops an env
  set the files no longer attach (`DROP ENV`) and unsets a sandbox setting
  they no longer set (`UNSET SANDBOX <key>`; `always` for a bare `SET
  SANDBOX`). A base that stops routing through an env set now stops routing
  its children through it at their update. The login is still never unset.
  A played recipe can hold neither `ENV` nor `SANDBOX` clauses, so for
  play only the shared code moves.
- **A setting set more than once is written once** (SPEC.md, *A setting set
  more than once*). In a stack of files (a base recipe, then the child that
  overrides it), `APPLY` used to write the base's value and then the
  child's on every run. A stack never converged: each re-apply reported
  changes, and the live configuration held the base's value in between.
  - `APPLY` now drops a clause, or an entry of a list clause, whose key a
    later statement for the same target replaces outright. That covers a
    variable, a tool rule, the model, the agent, the status line and its
    refresh, a sandbox setting, and `USE ENV`.
  - The run and the plan name what was dropped and where it is set again,
    and `--dry-run --json` adds `overridden` to the statement (a new field).
  - A statement left with nothing to write is `unchanged`, so applying a
    stack again reports `0 changed`.

### Fixed

- **A played playbook's update failed when the recipe dropped both
  its status line and its refresh.** Its undo held `UNSET STATUSLINE` and
  `UNSET STATUSLINE REFRESH`, which one statement may not combine. The undo
  is now `UNSET STATUSLINE` alone, which removes the refresh too.

## [v4.0.0-rc2] -- 2026-10-03

### Changed

- **A playbook whose manifest cannot be read no longer takes the others
  down** (SPEC.md, *Unreadable manifests*). In rc1, one `.playbook` with a
  key cpb does not define made every command fail, every launcher
  included.
  - Statements that name another playbook run, and so do their launchers.
  - The unreadable playbook itself is refused with its read error (the file
    and the line), and so is its launcher.
  - Lists print what they can read, then one stderr line per playbook left
    out (`playbook "<name>" is left out: …`), and exit 1. `--json` keeps
    its shape. The lists are `SHOW PLAYBOOKS`, bare `cpb`, `SELECT`,
    `SHOW ENV(S)`, `SHOW SESSIONS` and `cpb auth status`. The TUI shows the
    rows, with the line in its status bar.
  - Refused while a manifest cannot be read, naming the file:
    - `SHOW CREATE ALL`;
    - `DROP ENV`;
    - every statement that claims a launcher name (`CREATE PLAYBOOK`,
      `RENAME TO`, `LAUNCHER`, `cpb play --keep`).
    `APPLY` refuses a file holding a claim or a `DROP ENV` before it writes
    anything.
  - A launcher name that no readable playbook claims is no longer reported
    as stale when the owner may be the unreadable playbook.

- **`install.sh` names a rate limit as one.** When GitHub refuses the
  latest-release lookup with 403 or 429, the message says it was
  rate-limited and to set `CPB_INSTALL_VERSION`. Before, it blamed the
  internet connection. Any other status is given as its HTTP code. A
  transfer that fails, even after a status, counts as no answer, and nothing
  is installed. A `GITHUB_TOKEN` authenticates the lookup on GitHub's API
  only: it is passed to curl outside its command line, and no redirect is
  followed. `CPB_INSTALL_API_BASE` points the lookup elsewhere, for tests.
- **The npx shim names a rate limit as one too.** It applies to its own
  latest-release lookup, both for an unpinned run and for the stand-in
  release when the package's version is not published yet. A 403 or 429
  asks for a `CPB_NPX_VERSION` pin, or a retry. Any other status is given
  as its code. `CPB_INSTALL_API_BASE` applies to the shim as well.

### Fixed

- **`cpb self-uninstall` with a manifest it could not read** said it would
  remove `0 playbook(s)` and then deleted the whole playbooks root. It now
  refuses and removes nothing. `--keep-data` and `--binary-only` still run.

## [v4.0.0-rc1] -- 2026-10-03

cpb v4 is one CLI with one grammar. It breaks v3 on purpose: names, files,
flags and JSON change, and v4 reads no v3 name. Nothing converts v3 state
inside the product. [SPEC.md](SPEC.md) describes v4 as it is.

### Upgrading from v3

- **Install v4 fresh.** A v3 binary does not update itself into v4: it asks
  for `claude-playbook-<os>-<arch>`, which v4 releases do not ship, and
  `cpb self-update` never crosses a major version on its own (#177).
- **v4 reads no v3 name.** An old key in a manifest or env set file is the
  generic `unknown key "<key>" in <file>:<line>`, and that playbook does not
  launch (#176). An `.env-profiles/` directory, its `.default` and the old
  launcher receipt are not read. The old `CLAUDE_*` environment variables are
  ignored. A sandbox created by v3 has no v4 marker and is refused: remove
  it, or launch with `--sandbox-fresh`.
- **A one-off cutover script converts one machine.** It lives outside the
  product, and the release notes link it. It refuses while a session is live,
  backs up the whole playbooks root first, renames the keys and files listed
  under *Renamed*, proves every file it rewrites by parsing it before and
  after, then repoints the launchers and checks the result with v4. It never
  touches `CLAUDE.md`, `settings.json`, history or credentials.
- **Playbook sources must ship v4 keys** (`launcher`, not `alias`) and declare
  `[update] migrate` if they have a migration (#173, #176).

### Removed

- **The pre-grammar commands** (#172): `create`, `link`, `delete`, `rename`,
  `alias`, `dealias`, `list`, `info`, `env`, `env-profile`. Use `CREATE`,
  `ALTER`, `DROP` and `SHOW` statements. `sessions` is `SHOW SESSIONS`.
- **`install`** (#173): use `CREATE PLAYBOOK <name> FROM <source>`, with
  `BRANCH`, `SUBDIR`, `LAUNCHER`, `NO LAUNCHER`, `SANDBOX` and `ISOLATED
  LOGIN`. The name is required.
- **`update` with no name**, which updated cpb itself: use `cpb self-update`
  (#173). `update --all` and `update --check` are gone; `update <name>
  --dry-run` replaces the check.
- **`RESUME`** (#175): resume with `cpb run <playbook> --resume <id>` or
  `<launcher> --resume <id>`; `SHOW SESSIONS` prints that command for each session, with a `cd` into its folder first. The
  TUI's recent-sessions view and its `R` key are gone with it.
- **The `claude-playbook` executable name** (#178): there is one executable,
  `cpb`, and no `claude-playbook` link or reserved launcher name.
- **The pilot profile coupling** (#170): `NO PILOT PROFILE`, the
  `pilot_profile` field, column and TUI row, and the APPLY warning
  `pilot_profile_third_party_endpoint`. A new playbook's `CLAUDE.md` imports
  nothing.
- **Status line panels and the status line host rule** (#170): `ADD PANEL`,
  `DROP PANEL`, the `PANELS` table, the `panels` field and the warning
  `statusline_held_by_host`. Existing `statusline.d` files stay on disk,
  unmanaged.
- **The OpenShell sandbox backend** (#179). OpenShell needs Landlock, and the
  kernel of the sandboxes the end-to-end suites run in does not provide it, so
  no suite can run it end to end. `sbx` is the only backend.
- **`--sbx`** (#174): use `--sandbox=sbx`.
- **A manifest's top-level `subdir`**, a config directory below the playbook
  root: a playbook's config is its root. A source manifest or an installed
  playbook that names one is refused as an unknown key. `SUBDIR`, the slice
  of a source recorded as `[source] subdir`, stays.

### Renamed

The executable, assets and flake (#178):

| v3 | v4 |
|---|---|
| `claude-playbook` (with `cpb` a link to it) | `cpb` |
| release assets `claude-playbook-<os>-<arch>` | `cpb-<os>-<arch>` |
| flake attribute `#claude-playbook` | `#cpb` |

Environment variables (#178). The old names are not read.

| v3 | v4 |
|---|---|
| `CLAUDE_PLAYBOOKS_DIR` | `CPB_PLAYBOOKS_DIR` |
| `CLAUDE_LAUNCHER_DIR` | `CPB_LAUNCHER_DIR` |
| `CLAUDE_LAUNCHER_RECEIPT` | `CPB_LAUNCHER_RECEIPT` |
| `CLAUDE_PLAYBOOKS_ISOLATE_AUTH` | `CPB_ISOLATED_LOGIN` |
| `CLAUDE_PLAYBOOKS_OAUTH_TOKEN_FILE` | `CPB_OAUTH_TOKEN_FILE` |
| `CLAUDE_CONFIG_DIR_OVERRIDE` | `CPB_CONFIG_DIR` |
| `CLAUDE_PLAYBOOK_UPDATE_REPO`, `CLAUDE_PLAYBOOK_UPDATE_API_BASE`, `CLAUDE_PLAYBOOK_UPDATE_DOWNLOAD_BASE` | `CPB_UPDATE_REPO`, `CPB_UPDATE_API_BASE`, `CPB_UPDATE_DOWNLOAD_BASE` |
| `CLAUDE_PLAYBOOK_TARGET`, `CLAUDE_PLAYBOOK_PATH` (for a migration) | `CPB_PLAYBOOK_NAME`, `CPB_PLAYBOOK_DIR` |
| `install.sh` `VERSION`, `INSTALL_DIR`, `DEFAULT_INSTALL_DIR`, `INSTALL_URL`, `REPO`, `ASSET_PREFIX`, `DOWNLOAD_BASE_URL` | `CPB_INSTALL_VERSION`, `CPB_INSTALL_DIR`, `CPB_INSTALL_DEFAULT_DIR`, `CPB_INSTALL_URL`, `CPB_INSTALL_REPO`, `CPB_INSTALL_ASSET_PREFIX`, `CPB_INSTALL_DOWNLOAD_BASE` |
| npx shim `CPB_VERSION` | `CPB_NPX_VERSION` |

Files and keys (#176, #178):

| v3 | v4 |
|---|---|
| `.playbook` `alias` | `launcher` |
| `.playbook` `isolate_auth` | `isolated_login` |
| `.playbook` `[env] profiles` | `[env] sets` |
| `.playbook` `[env] unset`, an env set's `unset` | `block` |
| `migrations/apply.sh`, run whenever present | `[update] migrate = "<path>"`, run only when declared (#173) |
| `<root>/.env-profiles/`, its `.default` | `<root>/.env-sets/`, its `.defaults` |
| `~/.local/state/claude-playbook/launchers` | `~/.local/state/cpb/launchers` |
| `<cache>/claude-playbook/registry.lock`, `<rc>.claude-playbook.lock` | `<cache>/cpb/registry.lock`, `<rc>.cpb.lock` |
| sandbox `~/.claude-playbook-sandbox`, `~/.claude-playbook-logins/` | `~/.cpb-sandbox`, `~/.cpb-logins/` |

`~/.claude-playbooks` stays the default playbooks root.

Grammar words and flags (#180):

| v3 | v4 |
|---|---|
| `ALIAS <name>`, `NO ALIAS` | `LAUNCHER <name>`, `NO LAUNCHER` |
| `CREATE` / `ALTER ENV … DESCRIBE '<text>'` | `DESCRIPTION '<text>'` (`DESCRIBE` stays the statement that lists a SELECT table's columns) |
| `ADD MCP SERVER … ENV K=V`, `ENV K FROM '<ref>'` | `VAR K=V`, `VAR K FROM '<ref>'` |
| `--env-profile NAME` | `--env-set NAME` |
| `--unset KEY` | `--block KEY` |
| "env profile" | "env set" |
| "alias", "command name" (meaning a launcher) | "launcher" |

JSON (#174, #175, #183):

| v3 | v4 |
|---|---|
| APPLY: one `warning` per statement | `warnings`, every warning with its own code; `summary.warnings` counts warnings |
| `auth status` modes `isolated`, `own-token`, `own-login` | `isolated-login`, `playbook-token`, `shared-login` with `token_blocked: true` |
| `auth status` `isolated` | `isolated_login` |
| `auth status` `expires_at`, `daemon_since` (local offset) | the same keys, in UTC |
| `auth status --claude` `loggedIn`, `subscriptionType`, `authMethod` | `logged_in`, `subscription_type`, `auth_method` |
| EXPLAIN `layer.kind` `DEFAULTS`, `ENV`, `PLAYBOOK` | `defaults`, `env`, `playbook` |
| SHOW and SELECT `sandbox` (a boolean) | an object: `always`, `backend`, `host`, `workdir`, `mounts`, `allow_net`, `secrets`, `claude_version`, `share_skills` |
| SHOW SESSIONS `resume`: `<launcher> --resume <id>` | `cd '<cwd>' && <launcher> --resume <id>` |

The APPLY JSON schema stays 1.

### Changed

- **Strict decoding** (#176): `.playbook`, env set files and cpb's own state
  refuse every key they do not define, naming the key and its line. A launch
  refuses over a manifest it cannot read.
- **`cpb self-update`** (#173, #177) is its own command. It installs the
  newest release of the running major version only; `--major` crosses one.
  Drafts and pre-releases never count, and it installs nothing when the
  release list cannot be read.
- **`cpb update <name>`** (#173) refetches a played recipe or a recorded
  source, and needs exactly one name. A migrate step runs only when declared,
  after a yes (`--yes` or a terminal), outside the registry lock, and only if
  its checksum still matches what `--dry-run` showed.
- **`cpb run` and the launchers guard resuming** (#175): a `--resume <id>`
  whose session is live, or ran in another folder, is refused, and so is a
  `--continue` whose newest session in this folder is live.
- **`SET STATUSLINE` always applies** (#170). `… IF UNSET` applies only where
  no status line is set.
- **`ALTER PLAYBOOK … SET SANDBOX` and `UNSET SANDBOX`** write the
  `[sandbox]` table, bare or by key (#174), and `SHOW CREATE` writes it back
  that way.
- **SHOW PLAYBOOK** has `description`, `homepage`, `author`, `last_used` and
  `migrate` (#172, #173).
- **Every hint and error names a statement**, never a removed command (#172).
- **SELECT prints one shape on both engines**: a table on a terminal, TSV
  with a header row in a pipe, JSON rows with `--json`. A query run through
  `clickhouse local` printed bare TSV in a pipe and ignored `--json`. A
  `FORMAT` in the query still wins, and cannot be combined with `--json`.
  ClickHouse's `JSON` type keeps only an object's non-null keys.
- **DESCRIBE has a `comment` column**: `name`, `type`, `comment`, one line
  saying what each column means, as ClickHouse's `DESC` has; SPEC.md lists
  the same lines. It prints in SELECT's three forms (in a pipe, TSV with a
  header row, where v3 printed the terminal table).
- **SHOW's `launcher` is the command you type**: the playbook's recorded
  `LAUNCHER`, or its name when the default launcher is in place; null under
  `NO LAUNCHER` (and when the default launcher is not in place). v3 reported
  only an alternate name. SHOW SESSIONS' resume line
  uses it. cpb no longer writes `version = "0.1.0"` into a manifest it
  creates.

### Added

- **`cpb play <ref>`** (#162-#165, #167, #169): try someone else's playbook
  from a template name, an https URL, a `github:` ref or a local file. It
  fetches the recipe once, previews what it would do, asks for a typed
  confirmation when it would change an endpoint, a proxy, TLS or a secret,
  runs it in a throwaway playbook (sandboxed where `sbx` is installed), and
  cleans up on every exit. `--keep` keeps it as a playbook that `cpb update`
  refreshes.
- **A sample secret helper**, `examples/secret-helper/cpb-secret-file`
  (#171).
- **Examples** 08 (an agent stacked from playbook files), 17 (`SET STATUSLINE
  … IF UNSET`), 20 (an `sbx` sandbox) and 21 (`cpb play`); 15 is rebuilt as a
  routed playbook with its own login (#169, #170, #171, #179).
- **[SPEC.md](SPEC.md)**, one specification by statement, replacing `SPEC-v4.md` and `docs/reference/cli-grammar.md` (#185).

### Not in this release

- **Pilot integration is deferred.** cpb names no pilot-profile component.
  Wiring a playbook to a pilot profile is the pilot's own step, `pilot wire`,
  a pilot-profile command that cpb never runs.
- **Statement completion** is planned; only playbook names complete.

## Earlier releases

The notes below record the v3 changes that [SPEC.md](SPEC.md) used to carry
in its body. Every v3 release has its own notes on the
[releases page](https://github.com/ramazanpolat/claude-playbooks/releases).

### v3.27.0

- A `github:` marketplace source takes a branch or tag (`#<ref>` or
  `@<ref>`). A `github:` ref that looks like a commit is refused; a git URL's
  commit-like `#<ref>` is still accepted, with the warning
  `marketplace_ref_not_cloneable`.

### v3.26.0

- Built-in `SELECT --json` keys follow the query's column order; before,
  they were sorted.
- A sandboxed launch refuses when a backend key cannot be registered as a
  proxy secret (#148); before, it warned and passed the key in as a plain
  value.

### v3.25.0

- `cpb tui`, read only, and a `cpb tui` hint at the end of bare `cpb` on a
  terminal.
- `SHOW SESSIONS` and the `SESSIONS` table, `tty` included.
- `SET STATUSLINE PREVIOUS` and the status line history.

### v3.23.1

- A shared launch sets another account's own login aside
  (`.credentials.json.cpb-own-<stamp>`); before, it was copied over the
  machine's login
  ([write-up](https://github.com/ramazanpolat/claude-playbooks/blob/v3.27.0/docs/known-issues/shared-launch-copies-own-login-over-machine-login.md)).

### v3.23.0

- `SET ISOLATED LOGIN`, `UNSET ISOLATED LOGIN` and `CREATE PLAYBOOK …
  ISOLATED LOGIN`; before, only `SANDBOX` or a hand edit set
  `isolated_login`.
- `SET STATUSLINE … REFRESH <n>` and `SET` / `UNSET STATUSLINE REFRESH`, with
  `statusline_refresh` in `SHOW PLAYBOOK --json`.

### v3.22.1

- A security fix: `CREATE PLAYBOOK … FROM` leaves a source's
  `.credentials.json` and account state out of the install, and `LINK` sets
  them aside. Before, the first credential sync copied a source's login over
  the machine's, so installing a source could switch the account
  ([write-up](https://github.com/ramazanpolat/claude-playbooks/blob/v3.27.0/docs/known-issues/shared-launch-copies-own-login-over-machine-login.md)).

### v3.22.0

- The model picker: `ADD` / `DROP MODEL`, `SET MODEL PICKER ONLY | APPEND`,
  `UNSET MODEL PICKER`, and `model_picker` in `SHOW PLAYBOOK --json`.
- `APPLY --dry-run --json`, schema 1.
- `DESCRIBE [TABLE]` / `DESC`, and `SELECT`'s own tables and row blocks on a
  terminal; a ClickHouse query's output in a pipe stays TSV.

### v3.21.0

- `ADD` / `DROP MCP SERVER`, `ALLOW` / `DENY` / `UNSET TOOL`, `SET` / `UNSET
  STATUSLINE`, `SET` / `UNSET MODEL` and `ADD` / `DROP SKILL`, with
  `mcp_servers` and `skills` in `SHOW PLAYBOOK --json`.
- Recipes (`ALTER PLAYBOOK` without a name), `USE PLAYBOOK`, and `APPLY … TO
  <playbook|dir>`, a plain config directory included.
- A git URL's `#<ref>` is compared url and ref apart, so applying the same
  `url#ref` again changes nothing.

### v3.20.0

- The statement grammar, a front end over the manifest and env set files,
  with secret references (`SET … FROM '<ref>'`, `[env.refs]`) and `AS
  PLAINTEXT`. A credential-looking literal needs `AS PLAINTEXT`; files that
  already held one keep working.
- `ADD` / `DROP MARKETPLACE`, `ADD` / `DROP PLUGIN`, `SET` / `UNSET AGENT`,
  with `marketplaces`, `plugins` and `agent` in `SHOW PLAYBOOK --json`.
- `INCLUDE`, a reserved word. `SHOW CREATE` quotes a name that is a keyword,
  and a quoted keyword is accepted as a new name.

### v3.15.0

- Credential-looking values are redacted in `SHOW`, `EXPLAIN` and the TUI.
- The missing-`claude` error comes after every input error; before, only a
  flag missing its value was reported ahead of it.

### v3.14.0

- `CPB_CONFIG_DIR` (then `CLAUDE_CONFIG_DIR_OVERRIDE`): a caller-supplied
  config directory for `run` and launcher dispatch.

### v3.13.0

- `--sandbox-host` and `[sandbox] host`: a sandboxed launch on another
  machine, over ssh.

### v3.12.1

- Backend API keys reach a sandbox as proxy-injected secrets; the sandbox
  sees a placeholder.
- Sandboxes are created without the shared skills store unless `share_skills
  = true`, and carry a marker; sandboxes from cpb 3.12.0 and earlier mounted
  the store and have none.

### v3.12.0

- `[sandbox] always`, `--no-sandbox`, `CREATE PLAYBOOK … SANDBOX`, and `start
  --sandbox`.

### v3.11.0

- `run --sandbox`: Docker Sandboxes through `sbx`.

### v3.10.1

- Launcher receipt lines carry two tab-separated fields after the path.

### v3.5.0

- A manifest may hold credential values under `[env.set]`, so a TOML error
  no longer echoes the parser's message.
