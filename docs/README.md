# Documentation

Pages are grouped by what you came for:

- **tutorials/**: learn it once, start to finish.
- **guides/**: how to do one common task.
- **[SPEC.md](../SPEC.md)**: complete and dry: every statement, command, flag, file and format.
- **[examples/](../examples/)**: one small `playbook.cpb` per idea, applied in CI.

## Tutorials

| | |
|---|---|
| [Your first playbook.cpb](tutorials/first-playbook.md) | create, route, run, export, apply elsewhere |
| [Stack layers into an agent](tutorials/stacked-agent.md) | `INCLUDE`, recipes, `USE PLAYBOOK`, plugins and the agent, layer by layer |

## Guides

| | |
|---|---|
| [Installation](guides/installation.md) | install script, devbox/Nix, npx, source builds, updating, uninstalling |
| [Managing playbooks](guides/managing-playbooks.md) | create, install, link, launch, rename, update, delete |
| [Accounts](guides/accounts.md) | where a playbook's requests go and how they authenticate: one record per account, chosen per playbook or per launch |
| [A provider that speaks only the OpenAI API](guides/openai-compatible-provider.md) | a translator on your machine in front of it, a gateway account on the translator, on request only (Venice.ai through LiteLLM) |
| [Authentication](guides/authentication.md) | shared logins, long-lived tokens, isolated accounts |
| [Environment overrides](guides/environment.md) | per-playbook variables and shared env sets |
| [Sandboxed sessions](guides/sandbox.md) | running a playbook inside a Docker Sandbox microVM |
| [Try someone else's playbook](guides/play.md) | `cpb play`: preview, confirm, run in a throwaway playbook, keep, update |
| [Query with SQL](guides/query-with-sql.md) | `cpb SELECT …`, and `cpb SHOW … --json` piped into `ch local` |
| [Configure an agent](guides/configure-an-agent.md) | MCP servers, tools, status line, model, skills; one recipe for many targets |
| [When a new model ships](guides/new-model.md) | aliases, the DEFAULTS model rows every launch offers, and pinned ids |
| [The terminal UI](guides/tui.md) | `cpb tui`: live sessions and usage on one board; find anything; change playbooks, accounts, env sets and defaults with the plan first |
| [Resume a session](guides/resume-a-session.md) | `SHOW SESSIONS`, `--resume` through a launcher, and the resume line a launch prints |
| [Account failover](guides/account-failover.md) | a session at a usage limit moves to the next listed account by itself, in the same terminal |
| [See how much of each account is used](guides/usage.md) | `SHOW USAGE`, the usage step in front of a playbook's status line, the `cpb` key a status line reads |
| [Label your sessions](guides/labels.md) | `--label` at launch, `cpb session label` from a hook, and where labels show |
| [Agent guide](guides/agent-guide.md) | driving `cpb` unattended from an agent or CI |
| [Ask in plain words](guides/assistant.md) | `cpb ask "<request>"`: the cpb command for what you mean, shown to copy |

## Reference

| | |
|---|---|
| [SPEC.md](../SPEC.md) | every statement, command, file and output format |

## Design

| | |
|---|---|
| [Design decisions](design/decisions.md) | the decisions behind the grammar, with when they were made |
| [Integrations](design/integrations.md) | why cpb depends on no integration, and its generic extension points |
| [Known issues](known-issues/) | limitations that are known and open |

The behavioral contract is [`SPEC.md`](../SPEC.md) in the repository root;
when a document here and the spec disagree, the spec wins. Development and
release process live in [`CONTRIBUTING.md`](../CONTRIBUTING.md).
