# Examples

One idea per directory, each a `playbook.cpb` you can apply as it is. CI
applies every one of them (`examples/check.sh`): dry run, apply, apply again
with no change, then what the README shows beyond `APPLY` (`.check`).

`examples/upgrade.sh` checks the upgrade from the previous release of the
same major, and CI runs it on every change. The previous release's binary
applies that release's own examples. This build then takes over the same state and must
read it identically:
- `SHOW CREATE ALL`, `EXPLAIN --json` and `auth status --json` are the same;
- a re-apply changes nothing;
- every playbook launches and drops;
- a made-up machine login is never touched.

One exception by design: since v4.2.0 a playbook that routes through an env
set or its own variables is refused at launch until it runs on an account, so
its `auth status` row (MODE `error`) is not compared and its launch is
skipped; the log names it.

[`secret-helper/`](secret-helper/) is not an example: it is a sample secret
helper, `cpb-secret-file`, which examples 04, 09, 19 and 23 use.

| | |
|---|---|
| [01-first-playbook](01-first-playbook/) | a playbook and its command |
| [02-env-sets-and-order](02-env-sets-and-order/) | env sets, their order, a playbook's own variables |
| [03-defaults](03-defaults/) | env sets under every playbook |
| [04-secret-references](04-secret-references/) | a token by reference, through a secret helper |
| [05-show-create-roundtrip](05-show-create-roundtrip/) | a machine as one file, applied elsewhere |
| [06-install-from-git](06-install-from-git/) | one playbook out of a Git repository, pinned |
| [07-plugins-local](07-plugins-local/) | a plugin and an agent from a local marketplace |
| [08-stacked-agent](08-stacked-agent/) | an agent from three stacked recipes, with its tools and status line |
| [09-mcp-servers](09-mcp-servers/) | MCP servers, a credential by reference |
| [10-tools-statusline-model](10-tools-statusline-model/) | tool permissions, the status line, the default model |
| [11-skills](11-skills/) | a skill, linked from a directory |
| [12-recipes-and-targets](12-recipes-and-targets/) | one recipe for two playbooks, `TO <playbook>`, `TO '<dir>'` |
| [13-select](13-select/) | `SELECT` over playbooks, env sets and variables |
| [14-model-picker](14-model-picker/) | the `/model` picker: its rows, ONLY or APPEND |
| [15-third-party-route](15-third-party-route/) | a playbook routed away from Anthropic, on a router account: its own login, nothing else of yours goes along |
| [16-isolated-login](16-isolated-login/) | a playbook that shares no login with `~/.claude` |
| [17-statusline-if-unset](17-statusline-if-unset/) | a status line offered with IF UNSET, never imposed |
| [18-sessions](18-sessions/) | live sessions, `--resume` through the playbook, and what cpb refuses to resume |
| [19-tui](19-tui/) | what `cpb tui` shows and changes, and the statement behind each |
| [20-sandbox](20-sandbox/) | a playbook that always runs in a Docker Sandbox: its `[sandbox]` settings, written and unset |
| [21-play](21-play/) | `cpb play`: check, plan, run, keep and update someone else's recipe |
| [22-global-instructions](22-global-instructions/) | the `global_instructions` setting: `~/.claude`'s `CLAUDE.md` and rules kept out of a playbook |
| [23-accounts](23-accounts/) | accounts: where requests go and how they authenticate, one record each; a playbook's list, `--account` for one launch, listed-only accounts, a trusted gateway |
| [24-ask-history](24-ask-history/) | what `cpb ask` answered: `SHOW ASK HISTORY`, a page and the next, `SHOW ASK RECORD` |
| [25-model-picker-defaults](25-model-picker-defaults/) | the newest model of every family in every playbook: `ALTER DEFAULTS ADD MODEL`, what a launch adds, an opted-out playbook |
| [26-cpb-secrets](26-cpb-secrets/) | a `cpb:<name>` secret cpb keeps itself: where it goes, how `cpb play` asks for it, a playbook that uses it |
| [27-account-failover](27-account-failover/) | account failover: a session at a usage limit resumes on the next listed account by itself; DEFAULTS, a playbook's own setting, one launch |
| [28-usage](28-usage/) | how much of each account is used: the usage step in front of a playbook's status line, the `cpb` key it reads, `SHOW USAGE` |
| [29-labels](29-labels/) | session labels: `--label` at launch, `cpb session label` from a hook, the labels in the status line and `SHOW SESSIONS` |
| [30-translated-gateway](30-translated-gateway/) | a provider that speaks only the OpenAI API, through a translator on this machine: its account, the per-run token, on request only |
| [31-account-model-picker](31-account-model-picker/) | a provider's own models in `/model`, from its account: `ADD MODEL` on an account, slot labels, the account's mode, on every launch on it |
