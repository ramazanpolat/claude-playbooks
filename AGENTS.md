# AGENTS.md

For an agent (Claude Code, Codex, Gemini, OpenCode, …) asked to install,
verify, update, deploy or uninstall **claude-playbooks** (`cpb`).
Each step gives the exact command and how to tell it
worked. The human docs are linked, not repeated.

If you are writing or driving playbooks rather than installing the tool,
read [docs/guides/agent-guide.md](docs/guides/agent-guide.md). If you are
preparing a release, read [Before any release](#before-any-release) first.

## Safety rules

- **Never handle a secret value.** Do not ask the human to paste a token, do
  not write one into a file, a command line or a message. Store secrets by
  reference (`SET … FROM '<ref>'`, and an account's `auth_token FROM
  '<ref>'`, see [SPEC.md](SPEC.md), "Secrets"); never use `AS PLAINTEXT`
  yourself.
- **Where requests go is an account's** (since v4.2.0, see
  [Accounts](#accounts)). Never route a playbook with `ANTHROPIC_BASE_URL`, a
  key or a model variable in an env set, `SET VAR`, `--env` or a settings
  file: the launch refuses it.
- **Ask the human first** before: `cpb self-uninstall`, `DROP PLAYBOOK`,
  `APPLY … --yes`, `APPLY … TO '<dir>'`, deleting anything under
  `~/.claude-playbooks/`, and any login (`/login`, `claude setup-token`):
  those need a person.
- **A playbook for a non-Anthropic route, or a throwaway,** is created
  `CREATE PLAYBOOK <name> SET login = 'isolated'`. Without it, a
  `/login` in it writes through to the machine's login. Keep its `global_instructions`
  setting `'excluded'` (the default): `~/.claude`'s `CLAUDE.md` then stays out. Its CLAUDE.md goes to
  that provider with every request: never add imports to it, and if an
  existing playbook's CLAUDE.md imports files, report it to the human rather
  than editing it yourself.
- **`cpb play` confirmations are the human's.** Never pass `--yes`,
  `--trust-endpoint` or `--trust-secret` on a human's behalf without their
  explicit go: typing a proxy host, a TLS change or a secret reference is how
  a person agrees that their requests, or a secret, may go there, and an
  agent must not agree for them. Which account a played recipe runs on
  (`--account`) is the human's choice too.
  To inspect a recipe, use `cpb play <ref> --dry-run --json` (or `--check`),
  which runs nothing.
- **`cpb ask` is for the human.** Drive cpb with the grammar, not with
  `cpb ask`: each question spends a model call on the human's login.
- **Do not edit** an installed playbook's files by hand; change state
  through `cpb` statements. Do not touch `~/.claude` (the machine's own
  Claude Code config) unless the human asks; then use
  `APPLY … TO '~/.claude' --dry-run` first, and apply only on their yes.

## Prerequisites

| Need | Check | Expected |
|---|---|---|
| macOS or Linux | `uname -s` | `Darwin` or `Linux` |
| curl | `command -v curl` | a path, exit 0 |
| Claude Code, to launch playbooks | `command -v claude` | a path, exit 0 (install it from https://claude.ai/download if missing; `cpb` itself installs without it) |
| Claude Code 2.1.268+, for the plugin clauses | `claude --version` | `2.1.268` or newer (`ADD PLUGIN` / `DROP PLUGIN` refuse an older claude in one line; nixpkgs has shipped older ones) |
| Claude Code 2.1.242+, for the model picker to show | `claude --version` | `2.1.242` or newer reads `modelPicker`, 2.1.257+ its `behavesAs` (the `BEHAVES AS` part of `ADD MODEL`). cpb writes the key either way |

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/ramazanpolat/claude-playbooks/main/install.sh | sh
```

Verify:

```sh
cpb --version           # exit 0, prints the installed version
command -v cpb          # a path, exit 0
```

If `cpb` is not found, the install directory is not on `PATH`: the script
printed a warning naming it and the `export PATH=…` line to add. Add it, open
a new shell, and verify again. Other install methods (devbox, Nix, npx, from
source): [docs/guides/installation.md](docs/guides/installation.md).

## Verify a working setup

```sh
cpb SHOW PLAYBOOKS --json   # exit 0, a JSON array (empty on a fresh machine)
cpb auth status             # exit 0, reports how each playbook authenticates
```

Parse `--json` output, never the human form.

## Set up from a playbook file

When the human hands you a `playbook.cpb` (or a stack of them joined by
`INCLUDE`), apply it and prove it converged:

```sh
cpb APPLY playbook.cpb --dry-run   # exit 0; one line per statement, nothing written
cpb APPLY playbook.cpb --dry-run --json   # the same plan as one JSON object (schema 1): parse this, not the lines
cpb APPLY playbook.cpb             # exit 0; ends "Applied …: N created, N changed, …"
cpb APPLY playbook.cpb             # verify: "0 created, 0 changed" (the file holds)
cpb EXPLAIN PLAYBOOK <name> --json # verify: the variables, plugins, agent, MCP servers, tools and model a launch gets
```

A **recipe** (an `ALTER PLAYBOOK` that names no playbook) needs a target:
`cpb APPLY recipe.cpb TO <playbook>`, or a `USE PLAYBOOK <name>;` line in the
file. Without one it is refused before anything is written.

- A file with `DROP PLAYBOOK` refuses without `--yes`: show the human the
  dry run's list and ask before adding it.
- `ADD MARKETPLACE` / `ADD PLUGIN` run `claude plugin …` and fetch from the
  network; `claude` must be on `PATH`. If one fails because a plugin wants to
  run a command its marketplace declares, show the human the command it
  printed; confirming it is theirs to do.
- A failure stops the run and says what already ran. Fix the file and apply
  it again; every statement is safe to repeat.
- `ADD MCP SERVER` runs `claude mcp add-json`; `ADD SKILL` from a git
  source clones it. Both need `claude` or `git` on `PATH` and, for a remote
  source, the network.
- A `SET … FROM '<ref>'` that fails its check means the secret is not stored:
  ask the human to store it with their secret helper. A `cpb:<name>`
  reference (since v4.7.0) is kept by cpb itself: when a recipe holds it,
  the human runs `cpb play <recipe>` in their own terminal, which asks them
  for the value (that step never runs for you, with `--yes`, or without a
  terminal); otherwise they run `cpb "CREATE SECRET 'cpb:<name>'"` there
  (since v4.13.0), which asks the same way. By hand, it is the item SPEC.md
  names ("cpb's default helper") in their Keychain or keyring, or, on a Linux
  machine with no keyring, the file store's file, which must hold the value
  alone, with no trailing newline (SPEC.md, "The file store", "By hand").
  Never write that file yourself. `cpb play --check
  --json <recipe>` lists each secret, whether it is stored and where it
  would be kept, without reading a value. Never ask for the value.

The statements and file rules:
[SPEC.md](SPEC.md). Worked
examples: [examples/](examples/).

## Accounts

An account says where a playbook's requests go and how they authenticate:
the provider, its address, one credential and the provider's model names
([docs/guides/accounts.md](docs/guides/accounts.md)).

```sh
cpb SHOW ACCOUNTS --json                     # exit 0; every account, never a credential
cpb CREATE ACCOUNT glm SET provider = 'gateway', base_url = 'https://router.example/v1', auth_token FROM 'keychain:router-key', model = 'glm-5.3'
cpb ALTER PLAYBOOK reviewer SET login = 'isolated' USE ACCOUNT glm
cpb EXPLAIN PLAYBOOK reviewer --json         # verify: route.account.name is "glm", route.refused is null
cpb run --account glm reviewer -p "…"        # one launch on an account the playbook lists
```

- The credential is a reference the human's secret helper resolves (for
  `cpb:<name>`, cpb's own store). If the `CREATE ACCOUNT` check says it is not
  stored, ask the human to store it: with their helper, or for `cpb:<name>`
  with `cpb "CREATE SECRET 'cpb:<name>'"` in their own terminal (it refuses to
  run in your session); never ask for the value, never write it
  `AS PLAINTEXT`.
- A playbook on an account that uses no Claude login (a router or Console
  key) needs `SET login = 'isolated'`; the launch refuses a shared one.
- The human's to decide, never yours: storing the secret, `AS PLAINTEXT`,
  `access = 'listed'` (which playbooks may use an account),
  `claude_login_trusted = true` (sending a Claude login through a gateway),
  `ALTER DEFAULTS USE ACCOUNT …`, and `DROP ACCOUNT`.
- An older setup that routes through an env set reports `auth_mode` `error`
  (`cpb auth status`, `SELECT name, auth_mode FROM PLAYBOOKS`); `EXPLAIN
  PLAYBOOK <name> --json` says why in `route.refused` and, when it can, prints
  the `CREATE ACCOUNT` that replaces it. Show it to the human.

## Update

```sh
cpb self-update --check   # exit 0; says whether a newer release exists
cpb self-update           # installs the newest release of this major version
cpb --version             # verify: the new version
```

A binary installed through devbox or Nix is never replaced by `cpb self-update`
(it refuses and says so): change the tag in the devbox project instead
(below).

## Deploy in a devbox project

```sh
devbox add "git+https://github.com/ramazanpolat/claude-playbooks?ref=refs/tags/<tag>#cpb"
devbox run -- cpb --version       # verify: exit 0, the tag's version
```

Commit `devbox.json` and `devbox.lock`. To move to another tag, `devbox rm`
the old reference first, then `devbox add` the new one: a second
`devbox add` does not replace the first. Details and the project layout:
[docs/guides/installation.md](docs/guides/installation.md), "With devbox or Nix".

## Uninstall (ask the human first)

```sh
cpb self-uninstall --dry-run      # shows what would be removed; nothing changes
cpb self-uninstall -y             # removes the binary, launchers and ~/.claude-playbooks
cpb self-uninstall -y --keep-data # keeps ~/.claude-playbooks
```

Verify: `command -v cpb` exits non-zero. The full options and a manual
fallback: [docs/guides/installation.md](docs/guides/installation.md), "Uninstalling".

## When something fails

- Re-run the failing command and keep its exact output and exit code.
- Check [docs/guides/installation.md](docs/guides/installation.md) for the
  known cases (PATH, rate-limited GitHub API behind a shared IP).
- Report it at https://github.com/ramazanpolat/claude-playbooks/issues with
  the command, the output, `cpb --version` and `uname -a`. Never include a
  secret value; redact tokens before posting.

## Before any release

No release without its docs: a short README that says what cpb is, why it
exists and how it is used; docs with tutorials and guides for common
operations; examples from the smallest use to the full-blown one, each with
its own README; and this file, for installing and deploying.

Before a version is tagged, check each item, for every feature in that
release:

- [ ] **README.md** says what cpb is, why it exists and how it is used:
      short and precise, with the current grammar in its first example.
- [ ] **docs/**: the tutorials, the guides for common operations, and the
      specification ([SPEC.md](SPEC.md))
      are current. Nothing built is still marked **planned**.
- [ ] **examples/** covers every new clause, from the smallest use to the
      full-blown one, each directory with its own README.md, and all of them
      pass in CI (`examples/check.sh`; `examples/coverage.sh` fails when a
      grammar clause has no reference entry, or appears in no `.cpb` file
      or `.check` command that CI runs: README prose does not count).
- [ ] **AGENTS.md** (this file) is current: install, verify, update, deploy.

**And for the release as a whole:**

- [ ] **The release notes name every change of a result:** a statement, a
      clause, a command, a flag, a file format, a `--json` shape or a code.
- [ ] **The upgrade from the previous release passes:** the CI `upgrade`
      job, on ubuntu and macOS, green on the commit to be tagged
      (`examples/upgrade.sh`). It compares with the newest release of
      `package.json`'s major, and has nothing to compare with before a
      major's first release.
- [ ] **A full arena regression (phase 2) is green on the exact commit to be
      tagged.** It runs in the private mirror
      (`ramazanpolat/claude-playbooks-arena`): `gentar/mirror.sh dispatch
      <sha>` waits for it and posts the commit status `arena/phase2`.
      release.yml's gate refuses a tag without a success status, and
      `gentar/policy.toml` `[phase2] max_age_days = 2` refuses one older
      than two days. A re-run is allowed only for an infrastructure failure
      (the judge unreachable, a provider refusing the key); a real red means
      fix first, then a fresh pass.
- [ ] **No open security issue and no known data-loss bug.** Check
      `docs/known-issues/`.
- [ ] **Every review finding** on the release's PRs is fixed or answered
      **on the PR itself**, as a fix commit or a reply naming the finding.
      `gh pr view <n> --comments` prints the reviews and the replies to check.

**Phase 2 runs in the private mirror, never here.** cpb is public, so no
self-hosted runner is registered to it: a fork's own workflow could reach
one (D5, 2026-10-08). The mirror pulls cpb and runs phase 2 on its own
runner. It admits only commits reachable from main or a `v*` tag, plus any
branch head when its variable `GENTAR_ALLOW_BRANCH_HEADS` is `true`. Every
day it runs phase 2 on main's head unless that head is already green there,
so drift on an unchanged main shows at the next dispatch or merge. A phase 2
that skipped a suite is a failure, not green. A red is fixed like any bug.

If any is missing, build it first; never tag without it.

### Releasing from a release branch

A minor is released from its own branch, `release/vX.Y`, while main
moves on. The release workflow publishes a tag only when its commit is on
main or on `origin/release/vX.Y` for the tag's own minor. Any other tag fails
the run, with the reason (`.github/scripts/release-refs.sh`). The order:

1. **The fix lands on main first**, as a normal PR.
2. **`git cherry-pick -x`** it to `release/vX.Y`, in a PR against that
   branch. Only fixes go to a release branch, never features.
3. **The release-prep commit on the branch**:
   - `package.json` → X.Y.Z, which npx serves and release.yml requires to
     equal the tag;
   - the install pins in `docs/guides/installation.md` (`refs/tags/vX.Y.Z`).
4. **A green full arena phase 2 on that head.** Check the arena bench is
   idle first, then run `gentar/mirror.sh dispatch <head sha>` with no
   suites. A release-branch head is reachable from neither main nor a tag,
   so the mirror admits it only with `GENTAR_ALLOW_BRANCH_HEADS = true`. The
   sha must be the exact commit you will tag, which is what the release gate
   checks. A new commit on the branch needs a new pass, and a pass older
   than two days does not count.
5. **Tag `vX.Y.Z` on that head.** The release gate also requires a success
   `arena/phase2` status on the tagged sha.
6. **The main bump PR, opened at tag time.** Once vX.Y.Z is tagged, CI's
   npx check fails every push to main until main's `package.json` says
   X.Y.Z: it compares against the newest release, wherever it was tagged. The
   same commit moves the pins in `installation.md`. Merge it right after the
   release publishes.

A release cut from main (a new minor) needs only steps 3 to 5, on main: the
release-prep commit, a green full phase 2 on it, and the tag on it. Its bump
commit passes the npx check with a warning until the tag exists (the version
is ahead of the newest release, and not yet tagged). Meanwhile npx runs the
newest published release of the same major and says so on stderr
(`bin/npx-shim.sh`); for a new major's first release it serves nothing until
the tag, since the shim never falls back across a major.

A **release candidate**, `vX.Y.Z-rcN`, follows the same steps. It publishes
as a GitHub pre-release, never as the Latest release. Its tag does not start
phase 2. Dispatch phase 2 on its commit before the tag, or right after it,
since a tagged commit is admitted. If the release workflow's first run stops
at the arena gate, re-run it once `arena/phase2` is success, and it publishes.
