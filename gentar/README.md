# claude-playbooks × gentar (own arena)

This repo carries its own [gentar](https://github.com/agent-realm/gentar)
arena: scenarios live here, run here, and every run writes a report you
can hand to an agent to fix what failed.

## What this directory declares

| Declaration | Where | This repo's value |
|---|---|---|
| subject name | `subject = "…"` in every scenario TOML — `run.sh` reads it from there and refuses scenarios that disagree | `claude-playbooks` |
| suites | `scenarios/*.toml` — decisions + reality assertions | see below |
| credentials | `credentials = [names]` per suite — entries are ALTERNATIVES, a list entry is an all-of group (`["KEY", ["TOKEN","BASE_URL"]]` = the key alone, or the token and its endpoint together). None present refuses (exit 2) before a bench exists | per suite |
| trigger | `.github/workflows/gentar-arena.yml`: plan and checks, GitHub-hosted. Phase 2 runs in the private mirror `ramazanpolat/claude-playbooks-arena` (`[arena] bench = "mirror"`) | the kit's public variant, unedited |
| run policy | `policy.toml` — which suites run when (see "Run policy") | see file |
| dry-run hooks | `hooks.py` — `prepare()`, `HIDE_FROM_PATH`, `SKIP_STEP_SUBSTR` | see file |
| engine pin | `engine.toml` — a release tag, its commit and the scenario format; `gentar/run.sh --update` moves it | `v0.13.0` |

## Quickstart (local)

Prereqs: Docker, and network reach to a **bench-host** you provide: any
Linux machine with [`sbx`](https://docs.docker.com/ai/sandboxes/)
installed and logged in once, reachable over SSH.

```bash
gentar/run.sh --stage-engine   # clone the pinned engine; no Docker, no bench
gentar/run.sh --dryrun         # replay every suite locally, no bench
gentar/run.sh cli-head-build   # the real thing
ls gentar/reports/             # report-<run_id>.md per run
```

`--stage-engine` also seeds `gentar/.arena/.env` from the engine's
`.env.example`, whose values are **placeholders**. Set
`GENTAR_BENCH_HOST` and `GENTAR_BENCH_USER` there to your own machine,
and `GENTAR_BENCH_KEY_FILE` (there or in the shell) to the key that
reaches it. gentar ships no bench-host: left unset the coordinator
refuses with exit 2 before any bench exists, and left as the shipped
placeholder the run fails at ssh with `Could not resolve hostname
bench.example.internal`.

Exit code is the verdict: `0` pass · `1` fail · `2` usage/config
refusal.

Two arenas on one Docker host collide on the published ClickHouse and
OTLP ports. Move yours without editing anything — the engine's compose
file reads both as env knobs:

```bash
GENTAR_CLICKHOUSE_HOST_PORT=8124 GENTAR_OTLP_HOST_PORT=14320 \
  gentar/run.sh cli-head-build
```

A run leaves no containers or volumes behind, guaranteed twice over.
(Plain `docker compose run --rm` would not: `--rm` removes only the
coordinator, while `clickhouse` and `otelcol` come up via `depends_on` as
ordinary `up` containers and `clickhouse` owns a named volume.)

- **Every container is `--rm`.** The compose spec has no per-service
  auto-remove key and `compose up` has no `--rm`, so the runner starts
  each arena service as a one-off `compose run -d --rm` — the only way to
  get daemon-level `AutoRemove`. A stopped container is then removed by
  the Docker daemon itself, whatever stopped it: ctrl-c, `SIGKILL`, OOM,
  or the runner dying before its trap can fire.
- **A trap tears the project down anyway** — pass, fail, refusal and
  ctrl-c alike — covering the network and anything else left over.

Check residue by this project's own label, never global counts (another
arena may share the host):

```bash
docker ps -a --filter label=com.docker.compose.project=arena-claude-playbooks
```

To keep a stack up and inspect ClickHouse, set `GENTAR_KEEP_ARENA=1`; you
then own the teardown: `gentar/run.sh --down`. (Not a bare `docker compose
down`, which refuses the network with "Resource is still in use", because
it does not stop one-off containers.)

### Watching a run

The engine ships a dashboard: a status grid per suite and each step's
timeline. (It has a panel for spans software inside a bench self-reports;
no agent CLI writes those yet, so for an agent suite it stays empty.) It
reads the arena's
ClickHouse, so the stack has to be up while you look — keep it with
`GENTAR_KEEP_ARENA=1` and, from a second shell:

```bash
GENTAR_CLICKHOUSE_HOST_PORT=8123 python3 gentar/.arena/dashboard/generate.py \
  --watch --out gentar/reports/dashboard.html          # regenerates every 5s
```

Use your own port if you moved it. It writes an HTML file and prints its
path; open that in a browser, which reloads itself. Until the first suite
creates its tables it says it is waiting — not an error. The ClickHouse
goes with the arena, so after `--down` there is nothing left to show.

## When this repo's code changes

The suites here assert what is true of this repo, so the two move
together.

- **Code changed, behaviour did not** — nothing to do. Phase 1 checks
  the PR before it lands (the run policy below); the pass is the
  evidence.
- **Behaviour changed** — the scenarios change in the **same pull
  request**. A scenario asserts reality; stale reality fails honestly,
  and that failure is the suite working. New behaviour is usually a new
  suite: dry-run it, run it once for real, ship it with the feature.
  Splitting the code change and the scenario change across two PRs
  leaves main red in between, and a red main teaches people to ignore
  the arena.
- **The engine changed** — nothing happens until someone moves the pin in
  `engine.toml`. That is a deliberate change: `gentar/run.sh --update` shows
  what a newer release would change, `--write` makes the branch; run every
  suite and merge it as a pull request of its own.
- **The repo grew behaviour nothing asserts** — the case with no
  failure. Existing suites still pass, the board stays green, and
  coverage decays quietly. Nothing catches this by running; someone has
  to look.

```bash
gentar/run.sh --review     # no engine, no Docker, no bench
```

It lists what the repo ships that no suite mentions, and the diff since
the scenarios last changed. It **reports and stops** — never fails,
never writes. A gap is a question, not a defect: some of those should
have a suite and some never will, and deciding which needs someone who
has read the repo. Worth running when a feature lands, or periodically.

Its blind spot, stated so you do not trust it too far: it compares
shipped executables and scripts against names the suites mention, so a
**behaviour change inside a file a suite already names** does not show
up. The diff is there for that.

## Run policy — which suites run when

Decided once, in `gentar/policy.toml`, and carried out by the workflow
without further thought. `gentar/run.sh --plan` is its only reader; the
workflow's first job asks it what this event should run.

This repository is public, so it is in **mirror mode** (`[arena] bench =
"mirror"`). No self-hosted runner is registered here, so no event here runs
a bench. Neither a fork's pull request nor a workflow file it adds has a
runner holding the bench key to reach (D5, 2026-10-08). Phase 2 runs in the
private mirror `ramazanpolat/claude-playbooks-arena`, which pulls this
repository and reports back as the commit status `arena/phase2`.

| Event | Runs |
|---|---|
| pull request | **phase 1**: bench-free checks on GitHub-hosted runners, `ubuntu-latest` and `macos-latest` (`gentar/run.sh --check`: dry-run of every suite, adaptation lint, kit drift) |
| push to the default branch | **phase 1**: the checks. There is no floor: the floor's suites run in the mirror's phase 2 |
| `v*` tag pushed (a `v*-rc*` included) | the plan only. A release is **gated** on a success `arena/phase2` status on its commit (below) |
| `gentar/mirror.sh dispatch <sha>` | **phase 2** in the mirror: the full regression, every suite, as the job `arena / phase2` there. It waits, then posts `arena/phase2` on the commit |
| `gentar/mirror.sh dispatch <sha> a b` | exactly those suites in the mirror (`arena / targeted`; never counts as phase 2, posts no status) |
| the mirror's daily schedule | phase 2 on main's head, unless that head is already green there |

The mirror admits a commit only when it is reachable from main or a `v*`
tag. It also admits any branch head, but only when its variable
`GENTAR_ALLOW_BRANCH_HEADS` is `true`. A phase 2 there that skipped a suite
is a failure, not green. Try any event locally:

```bash
GITHUB_EVENT_NAME=push GITHUB_REF=refs/tags/v1.2.0-rc1 gentar/run.sh --plan
```

**Narrowing a PR** (`bench = "declared"` only, so never in mirror mode: a
public repository's PR code must not reach a bench): one line in the PR body,

```
gentar: auth-flow config-migration
```

Those suites run, plus the floor. Declared, not inferred — a rule that
reads the diff fails by silently *excluding* the suite that mattered. A
suite name is letters, digits, dot, dash, underscore; anything else is
refused with exit 2 before a bench is spent, since a PR body is text a
stranger can write. Set the **floor** to the cheap deterministic suites:
they run whatever a PR declares, so a narrow pick never costs the guard
rails.

**Suites that need their bench template's tools.** A dry-run runs on the
host, so a suite whose `template` bakes in a tool the host lacks (a CLI from
a private repo, say) cannot pass it. Declare the template in `hooks.py`'s
`TEMPLATES` with a stager that installs the REAL tool when it can: staged,
the suite runs; not staged, it reports `UNVERIFIED (template …)` — named,
never green by stub, never red by harness; a stager that raises is a
failure. Undeclared templates run as before.

**Suites only a bench can prove.** A suite that deploys a service through
the bench's Docker (a database, say) cannot be dry-run on the host. Say so in
the suite, with the reason: `bench_only = "<why>"` in `[scenario]`. The
dry-run then reports `UNVERIFIED (bench only: <why>)` and does not run or
prepare it; phase 1 (`--check`) accepts that, a plain dry-run does not, and
the arena runs it like any other suite. `GENTAR_DRYRUN_BENCH_ONLY=run` runs it
anyway on a host that has what the reason names. The reason is required:
an unexplained skip is how checks rot.

**Gating a release.** Make the first job of your release workflow

```yaml
  arena-gate:
    runs-on: ubuntu-latest
    permissions: { statuses: read, contents: read }
    steps:
      - uses: actions/checkout@v4
      - run: gentar/release-gate.sh "$GITHUB_SHA"
        env: { GH_TOKEN: "${{ github.token }}" }
```

and every publishing job `needs: arena-gate`. With `[phase2] evidence =
"status"`, it passes only if that exact commit's latest `arena/phase2`
status is `success` and links a run of the mirror. So run `gentar/mirror.sh
dispatch <sha>` first, then tag the release. A refusal names what it found
instead: no status, a pending or failed one, or a link to anything but a
mirror run. `[phase2] max_age_days` also refuses a pass older than that,
counted from when the status was posted.

**One arena at a time per host.** Runs of this repo on one Docker host
share a compose project and ports, so `run.sh` takes a host lock and a
later run **waits**, printing who holds it. (A GitHub concurrency group
cannot do this: it cancels a pending run when a newer one queues.)

## The fix loop

Every terminal outcome writes `gentar/reports/report-<run_id>.md`
stating what ran (every step, with output), what was asserted and what
it actually saw, and a reproduce command (`gentar/run.sh <suite>` — the
runner rewrites the engine's central-arena default on copy). On a
failure, that file is a work order:

```
Read gentar/reports/report-<id>.md, fix the repo, rerun
`gentar/run.sh <suite>`, iterate until it passes.
```

The subject is the **working tree** (uncommitted changes included) — fix
and rerun, no commit needed to test.

Exit `1` is a verdict: an assertion saw something other than the claim.
Exit `2` is a refusal before any bench existed — a missing credential,
an unknown scenario name, a budget cap below the suite's declared spend.
A refusal is a usage error in the invocation, never a red test.

The engine is pinned by `engine.toml` (`GENTAR_REF` in the environment
overrides it for one run) and checked against that commit before every run, **and the coordinator image is rebuilt from it**. That last
part is not optional: the compose service is `build: ./coordinator`, so
without a build step `docker compose run` reuses a cached image, and on a
long-lived runner that image drifts months behind the source while
the pin looks perfectly honoured. A fresh checkout is not a fresh
engine.

## Suites

`gentar/run.sh --review` is the live inventory: every suite with its
assertion count, and what the repo ships that no suite names. This table
only says what each suite is for.

| Suite | Proves |
|---|---|
| `cli-head-build` | the CLI builds from THIS checkout, uncommitted changes included, and reports its version |
| `cli-release-install` | the README's documented install path works against a published release |
| `cli-self-update` | `update` with no name replaces the binary with the real latest release through `cpb`, refuses a checksum mismatch, and is a no-op when current |
| `cli-completion` | real TAB through the generated bash script: names offered, prefix filtered, first argument only, and registered for `cpb` |
| `cli-play` | `cpb play` (v4.0.0): `--check` refusals and the one typed confirmation, `--dry-run --json` against a throwaway store (the pilot's DEFAULTS never layer in, nothing left behind), `--sha256`, the template-directory check, and a played session removed on ^C, a closed terminal and `kill <cpb>` |
| `docs-honesty` | the surface README and `docs/` document exists in the shipped binary and checkout |
| `playbook-lifecycle` | CREATE, LAUNCHER / SET launcher = '', RENAME TO, DROP, each stage checked against the filesystem |
| `playbook-install-local` | `install` from a local directory |
| `playbook-link` | CREATE PLAYBOOK … LINK develop-in-place, and a DROP that must not follow the symlink |
| `playbook-update` | native `update` onto a newer source |
| `launcher-run-version` | `run` launches claude with the playbook wired (keyless, via `--version`) |
| `global-instructions` | the global_instructions setting through the real claude: `~/.claude/CLAUDE.md` reaches an inherited playbook's request, never an excluded one's (bench only) |
| `env-overrides` | manifest `[env]`, env sets and launch flags reach the child process |
| `cpb-ask` | `cpb ask`: names and no value reach the model, claude without user settings or tools, the token login, the proxy refusal, show only (nothing runs), `!` marks, route-away launches, exit codes (stub `claude`, keyless) |
| `cli-grammar` | the statement grammar on the real launch path: env sets, DEFAULTS, a secret reference resolved by a stub helper, `EXPLAIN --json`, `SHOW CREATE` into `APPLY` with no change, `APPLY` across files, the `DROP PLAYBOOK` guard, source drift, a credential literal never printed, `INCLUDE` stacking files (shared base once, later layer wins, cycle refused), the plugin clauses through a stub `claude plugin`, and v3.21.0's MCP servers (credential by reference), tools / status line / model, skills, recipes and `TO <playbook>` / `TO '<dir>'`, `SELECT` (stub clickhouse-local), a git marketplace's `#ref`, and v3.22.0's `APPLY --dry-run --json` (schema, exit codes, a dry run that writes nothing, references never values) model picker, the refusal of a claude too old for the plugin clauses, `DESCRIBE`, and v3.26.0's `SELECT --json` key order and a sandboxed launch refusing when its key cannot be registered at the proxy (stub `sbx`), and v3.27.0's `github:` marketplace pinned to a tag (a commit refused) |
| `create-or-alter` | v4.0.0-rc4's convergence: a `CREATE OR ALTER` file applied twice changes nothing, hand-made drift is undone by the next apply (a dry run reports it and writes nothing), `SHOW CREATE` rebuilds an identical twin, `REPLACE ENV` and `run --env-set` reach the child, and a `CREATE` is whole or nothing (rolled back after a failed later step, refused before a missing env set) |
| `accounts` | v4.2.0's accounts: a playbook lists the accounts it may run on (the first by default, `--account` for one launch, `USE ACCOUNT`'s order to switch); a token by reference reaches claude only through the helper and a shell token never stands in; `SELECT` names the account, never the token; a gateway account's address, key and model reach claude and no Claude credential does; a shared playbook is refused on it; a variable an account owns set in an env set refuses the launch, naming the account that replaces it; an isolated playbook's own login is set aside for a token run and restored (Linux), refused before anything changes (macOS) |
| `config-dir-override` | `CPB_CONFIG_DIR` end to end |
| `auth-status` | `auth status` reports without touching anything |
| `pilot-interactive-delete` | a simulated pilot answering prompts on a pty |
| `pilot-self-uninstall` | a simulated pilot at the most destructive prompt the tool has |
| `pilot-agent-session` | a REAL agent launched through a playbook, governed by it (needs a credential; a one-token provider preflight names quota or auth failures as the provider's) |

## Watching a run

Every arena job in the mirror (phase 2 and targeted) uploads an
`arena-reports` artifact holding the markdown reports and a self-contained
`dashboard.html`: the verdict per suite, and each step's spans with durations.
Open the run in the mirror's Actions tab (the `arena/phase2` status links it;
only the mirror's members can open it), download `arena-reports`, and open
`dashboard.html`; it needs no server. Both are redacted before upload:
bench-host values and declared credentials are masked, and an agent
transcript appears only as its length.

**Telemetry to ClickStack.** This repo sets the repository secrets
`GENTAR_OTLP_EXPORT` (the collector's base URL on the bench's internal network) and
`GENTAR_OTLP_KEY` (its ingestion key), so every arena run also lands in the
maintainer's ClickStack as one trace: the scenario at the root, each step and the
agent's session, turns and tool calls as child spans, and the run's CI
identity on the resource. It is scrubbed exactly as the dashboard is, and a
collector that is down never changes a verdict. Locally, lend the key for one
run instead of writing it anywhere, through your secret helper (here the
sample one, [`cpb-secret-file`](../examples/secret-helper/)):

```bash
GENTAR_OTLP_EXPORT=<collector base URL> \
  cpb-secret-file GENTAR_OTLP_KEY=file:otlp-key -- gentar/run.sh cli-head-build
```

Both or neither: one without the other is refused (exit 2) before any bench
exists.

## This subject's adaptations of the kit

Every kit file is byte-identical to the pinned engine's copy; `gentar/run.sh
--check` enforces it. What is this repo's lives only here:

- **`gentar/policy.toml`**: mirror mode (`[arena] bench = "mirror"`, the
  mirror `ramazanpolat/claude-playbooks-arena`): the repo is public, so it has
  no bench runner at all, no bench for PRs and no main-push floor; Go 1.26 for
  the bench-free checks (and `golang:1.26` for the bench's build); phase 2 in
  the mirror; a release gate on the `arena/phase2` status (`[phase2] evidence
  = "status"`).
- **`gentar/hooks.py`**: `prepare()` builds `cpb` the way the bench
  does; `SKIP_STEP_SUBSTR` skips the container build it replaces;
  `HIDE_FROM_PATH` hides `cpb` (suites create it).
- **`gentar/policy.toml` `os`**: the bench-free checks run on Ubuntu and on
  macOS. On macOS that is the dry-run on macOS userland (bash 3.2, BSD tools),
  not a macOS bench.
- **The mirror's variables** `GENTAR_CLICKHOUSE_HOST_PORT=8126` and
  `GENTAR_OTLP_HOST_PORT=4320`: the `arena` runner is shared with other arenas.
- **`.github/workflows/release.yml`** runs `gentar/release-gate.sh` first; a
  `v*` publishes only if that exact commit has a success `arena/phase2`
  status from the mirror.
- **`cpb-agent-bench-v1`** is this repo's own bench image, built by
  `bench-template/build.sh` on the bench-host, used only by
  `pilot-agent-session`.

## Before you push a suite

```bash
gentar/run.sh --dryrun                                   # every suite
gentar/run.sh --dryrun gentar/scenarios/cli-head-build.toml
```

Needs **python 3.11+, or 3.9/3.10 with `tomli`** (`pip install tomli`) —
it parses TOML on your machine, and `tomllib` only became stdlib in 3.11
while stock macOS still ships 3.9. It re-execs under a newer interpreter
if one is on PATH, so on most machines this is invisible. The arena is
unaffected: the coordinator runs python 3.12 in a container.

Runs a suite's steps, driver turns and assertions in a scratch home in about
a second — no bench, no sandbox, no network. A scenario is shell inside TOML,
three levels of quoting deep, and the arena was the only thing that ever ran
it: one missing quote cost a bench VM and several minutes to find. This finds
it before the push.

It needs a checkout of the engine for its scenario parser — the one
`gentar/run.sh --stage-engine` makes, so a suite is validated by the
same engine version that will run it. `GENTAR_ENGINE=/path/to/gentar/coordinator`
points it at an existing checkout instead.

The layout mirrors a bench: your checkout is staged into `WORKSPACE_DIR`,
which sits *under* `HOME` rather than being it, and steps run with the
workspace as cwd. So a `~/…` assertion asks about the pilot's home, never
about a file that shipped in your repo.

It is not a substitute for the arena. There is no sandbox, no template and no
network policy, so it proves the shell and the assertions while the arena
proves the isolation. Two kinds of suite it will not claim to have checked:
those declaring `credentials` are skipped (they need a real agent and a real
key), and those whose `[driver]` uses `pick` or `abort` turns come back
`UNVERIFIED` with a nonzero exit — those need the real driver, and a picker
that never matched must not read as a pass.

Add a suite = add a TOML here. The schema is the engine's
`coordinator/gentar/toml_scenario.py` — read the pinned copy under
`gentar/.arena/` after staging, since that is the parser your suite will
face. Decisions and reality assertions, never scripts.

## CI (`.github/workflows/`)

The arena workflow is the kit's public variant, byte for byte (`--check`
compares it), and does what the run policy says (above). It has two jobs,
`plan` and `checks`, both on GitHub-hosted runners, and no self-hosted job.
`GENTAR_CI_RUNNER` is refused in mirror mode, because this repository's pull
requests run there.

The `bench` job lives in the mirror. It is the kit's
`subject-template/mirror/arena/` copied unchanged, and it runs on a
self-hosted runner registered to the mirror, labeled `arena`, with Docker
and reach to the bench-host. The mirror's README lists its setup. This
repository keeps no bench secret and no runner.

Secrets/vars the mirror's bench job reads (set in the mirror, by reference).
The bench-host comes first, in one of two modes:

- **Local:** `vars.GENTAR_BENCH_HOST = local`, when the runner runs on the
  bench-host itself. The arena calls that host's `sbx` directly: no SSH, no
  key, no bench user. The runner's user must be the one signed in to sbx,
  with the login in files (the engine's `bin/sbx-file-login`), and the host
  must hold no stored sbx secrets; the arena refuses with exit 2 otherwise.
- **SSH:** `secrets.BENCH_SSH_KEY` (the key the coordinator uses to reach the
  bench-host), plus `secrets.GENTAR_BENCH_HOST` and `secrets.GENTAR_BENCH_USER`
  (the bench-host itself; secrets, because a public repo's logs are public).

Then:

- `secrets.GENTAR_CLONE_KEY` — read-only deploy key, only if the ENGINE repo is private
- `vars.GENTAR_REPO_URL` — only to clone the engine from a fork or mirror
- `secrets.ANTHROPIC_API_KEY` (first-party, no base URL) or
  `secrets.ANTHROPIC_AUTH_TOKEN` + `vars.ANTHROPIC_BASE_URL` — agent suites
- `vars.ANTHROPIC_DEFAULT_{SONNET,OPUS,HAIKU,FABLE}_MODEL` — all four, for a routed endpoint
- `vars.GENTAR_BUDGET_CAP` — the budget guard's ceiling (default 50000). It
  compares each suite's DECLARED `[budget] tokens` before the run; it does not
  meter what a provider bills, so a spend limit belongs on the key itself
- `vars.GENTAR_CLICKHOUSE_HOST_PORT`, `vars.GENTAR_OTLP_HOST_PORT` — move the
  arena's host ports when another arena shares the runner's Docker host

The engine ships no bench-host, so the bench values are required: `local`, or
all three for SSH. The workflow refuses with a named error before staging
anything if one is missing or still the placeholder. Everything else is
optional. Phase 2 is `gentar/run.sh --sweep`: suites whose credentials
are absent are skipped and named, not run into a red refusal, and in the
mirror a phase 2 that skipped any suite is a failure (`reports/sweep-skipped.txt`
names them), so the release gate refuses it. It tears down
with `gentar/run.sh --down`, which also removes the bench sandboxes a cancelled
job left behind — and never touches an arena another live run holds.

**Git history in the bench.** The subject is staged without `.git`: on
CI it holds the job's auth header. A suite that needs history (one that
clones an older release tag to test an update) sets `[stage] git = true`
in `gentar/policy.toml`. The kit then gives the staged copy a fresh `.git`
from a local clone: every commit and tag, a new config, no remote. The
engine refuses a subject whose git config still holds a credential. The
checkout must be full (the kit workflow's bench job uses `fetch-depth: 0`);
a shallow one is refused.

**Credential grouping.** `credentials` lists *alternatives*. A provider that is
a pair must be a nested list — `[["ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL"]]`.
Written flat, the two are either-or: the token wins alone and the URL is
dropped. The engine warns when a declared credential is set but not forwarded,
in the log and in the report.

The workflow stages the checkout exactly like `run.sh` does, so local
and CI run the same way.

## Layout

```
gentar/
  scenarios/*.toml   # suites (this repo's own)
  policy.toml        # run policy — which suites run when (this repo's own)
  hooks.py           # dry-run hooks: prepare(), HIDE_FROM_PATH (this repo's own)
  run.sh             # kit — the starter: fetches that gentar and hands over to it
  engine.toml        # which gentar runs: release tag, commit, format
  release-gate.sh    # kit (starter) — may this commit be released?
  mirror.sh          # kit (starter) — phase 2 in the private mirror; posts arena/phase2
  .engine/           # the gentar engine.toml names (gitignored, fetched once)
  reports/           # run reports land here (gitignored)
  .arena/            # gentar checkout (gitignored, auto-cloned)
```
