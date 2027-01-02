# Sandboxed sessions (experimental)

Experimental: the sandbox works and is supported in v4, but its flags and `sandbox.*` keys may change or move to a separate runner without the usual notice.

`cpb` isolates a playbook's config directory and its environment. `--sandbox`
adds the third boundary: the process itself. The playbook's Claude Code runs
inside a [Docker Sandbox](https://docs.docker.com/ai/sandboxes/), a microVM with
its own kernel, filesystem and network stack, and sees only two host directories:
the directory you are working on and the playbook's own directory. Your
`~/.claude`, the rest of your home, your shell environment and your other
playbooks are not there.

```bash
brew trust docker/tap && brew install docker/tap/sbx && sbx login   # once, macOS
cpb run --sandbox sre                                     # current directory is the workdir
cpb run --sandbox --workdir ~/proj sre -p "run the tests"
cpb run --sandbox --sandbox-fresh --clone --workdir ~/untrusted-repo sre  # new sandbox on a private clone; host tree untouched
cpb run --sandbox --mount ~/shared-libs:ro sre            # one more directory, read-only
cpb run --sandbox --sandbox-fresh sre                     # throw the sandbox away and start over
```

## Your machine login stays outside

`~/.claude` is exactly what stays outside: a working directory or mount that
contains it (your home directory, say) is refused. A playbook that shares it runs
with a login of its own inside: `cpb` says so on the first sandboxed launch, and
one `/login` there gives the sandbox its own grant, kept inside the sandbox (gone
with `--sandbox-fresh`, never written to your machine). An account's
`claude_token` works as it does on the host.

On an account that uses no Claude login (a router's key, a Console key), a
sandboxed launch is refused while the playbook holds a login of its own, in
any form (a copy of one beside its store included): the playbook directory is
mounted inside, so a login there would still be readable. `/logout` in it, run
it unsandboxed (Linux sets the login aside for the run), or use another
playbook.

A sandbox is bound to the account it was created for, recorded on your
machine outside any mount. A launch of the same playbook on another account
is refused; `--sandbox-fresh` recreates the sandbox for the new one. (A
sandbox from before v4.2.0 counts as created for `machine`.) A `--settings`
you pass to a sandboxed launch goes inline, as JSON: cpb cannot read a file
inside the sandbox.

## Always-on

To make a playbook sandboxed every time, say so once:

```bash
cpb CREATE PLAYBOOK sre SET sandbox.always = true, login = isolated              # [sandbox] always = true, isolated_login = true
cpb CREATE PLAYBOOK ops FROM <src> SET sandbox.always = true, login = isolated   # the same, for one from a source
cpb ALTER PLAYBOOK dev SET sandbox.always = true, login = isolated               # the same, for a playbook you have
sre -p "run the tests"                          # sandboxed, no flag needed
sre --no-sandbox                                # this launch on the host; cpb says so on stderr
cpb ALTER PLAYBOOK sre SET sandbox.always = false   # back on the host; the login stays isolated
cpb start --sandbox --delete /tmp/x             # a throwaway session in a throwaway sandbox
```

A sandbox shares no login with your machine, so `sandbox.always = true` needs
`login = 'isolated'`: in the same statement, or already. It never isolates the
login on its own.

`--no-sandbox` is the only override, and it is never silent.

## On another machine

The sandbox can live on another machine. `cpb run --sandbox-host me@buildbox
sre` runs the same launch there over ssh, where `cpb` and the playbook are
installed and `sbx` is logged in (a Linux host with a headless keyring; a Mac
keeps the sbx login in its Keychain, which an ssh session cannot open);
`[sandbox] host = "me@buildbox"` in the manifest makes it the playbook's home
for sandboxed launches. Everything about the sandbox, its login and its keys then
lives on that host.

The launch flags are checked here first, as for a local launch: a wrong one is
refused before anything is sent. `cpb` then prints the command it runs there
(`Sandbox on me@buildbox: cpb run ...`) with names only: the value of an
`--env`, and everything you pass to `claude` but the flags' names, reads
`<your value>`.

## Secrets

The key of the account a launch runs on never enters the sandbox either.
Accounts live in the playbooks root, which is never mounted. `cpb` registers
the account's `auth_token` or `api_key`, or the Claude Code login token
(`CLAUDE_CODE_OAUTH_TOKEN`) when the launch uses one, with `sbx` as a
proxy-injected secret for the endpoint host and hands the sandbox a
placeholder; the host-side proxy swaps the real value into the request
headers on the way out, and only for that host. Change the account's key and the next launch updates it; move the
playbook to an account without one and the next launch revokes the mapping.
An account whose key is a secret reference is refused in a sandbox in this
release. A router on
this machine works too: a base URL at `localhost` is rewritten to the sandbox's
name for the host, and the policy and secret are registered the way the proxy
matches them.

When a key does go in:

- **`[sandbox] secrets = "env"`** passes keys in as plain variables. It is the
  only way to do that, and a choice you make in the manifest.
- **Never because a registration failed.** If `cpb` cannot register a key with
  the proxy, the launch stops and names the key and the host (never the
  value). Retry, or choose `secrets = "env"`.

The login token is a bearer token to the endpoint host, as `auth_token` is.
Claude Code also calls `api.anthropic.com` with it for account details; when
the playbook is routed elsewhere, those calls carry the placeholder and fail,
and the session goes on. A login made with `/login` inside the sandbox is a
different thing: it lives in the sandbox's own login file, not in a
variable.

The shared `sbx` skills store stays out as well.

## Lifetime and environment

The sandbox is named `cpb-<playbook>` and reused across launches, so tools the
agent installs and its own state persist until `--sandbox-fresh` or `sbx rm`.
`--clone` counts only when the sandbox is created: to move an existing sandbox to
clone mode, recreate it with `--sandbox-fresh`. The environment is the same one an
ordinary launch computes (`DEFAULTS`, env sets, the playbook's block, one-off
flags, the account, the authentication decision), reduced to the variables
those layers set plus the token and `CLAUDE_CONFIG_DIR`; nothing else of your
shell reaches the sandbox. After the sandbox's login shell has run, the launch
starts `claude` from a plain shell: the sandbox's login shell is read for its
`PATH` only, and every variable the account does not set is removed,
credentials included, so a profile inside the sandbox can neither re-route
the run nor slip a credential into it. Network
egress follows your `sbx` policy (balanced by default: model APIs, package
managers, code hosts), widened per sandbox by the manifest and by the host of
the account's `base_url` when the playbook is routed elsewhere.

## Manifest block

A playbook describes its sandbox in the `[sandbox]` table of its manifest.
`SET sandbox.<key> = <value>` writes it key by key, `RESET sandbox.<key>`
forgets one and `RESET sandbox` the whole table, so you never edit the file.
A list is `['a', 'b']`; on the command line, quote a statement that holds one,
since zsh reads `[ ]` as a pattern:

```bash
cpb "ALTER PLAYBOOK dev SET sandbox.host = 'me@buildbox', sandbox.mounts = ['~/shared-libs:ro'], sandbox.allow_net = ['internal.corp']"
cpb ALTER PLAYBOOK dev RESET sandbox.host
cpb SHOW PLAYBOOK dev                 # Sandbox: yes (mounts=~/shared-libs:ro, allow_net=internal.corp)
```

The keys, as the table holds them:

```toml
[sandbox]
workdir = "~/proj"                  # default --workdir
mounts = ["~/shared-libs:ro"]       # extra host paths, :ro for read-only
allow_net = ["internal.corp"]       # hosts allowed beyond the policy
claude_version = "2.1.263"          # pin the Claude Code installed inside
always = true                       # every launch sandboxed; --no-sandbox overrides one
host = "me@buildbox"             # sandboxed launches run on that machine over ssh
secrets = "env"                     # pass API keys as plain variables instead of proxy injection
share_skills = true                 # mount sbx's shared skills store after all
```

The block is install-local: `CREATE PLAYBOOK … FROM` never adopts one shipped
by a source, and `cpb update` keeps yours. `SHOW CREATE` writes it back as `SET
sandbox.<key> = …` pairs. See [Sandbox](../../SPEC.md#sandbox-experimental) in
the reference.

`claude_version` matters for a playbook routed to a third-party backend that
rejects a newer Claude Code's tool schemas: the sandbox keeps running the last
version that works while the host moves on.
