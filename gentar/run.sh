#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Ramazan Polat
# Run this repository's arena: gentar/run.sh <scenario>, or --help.
#
# This is only the starter. gentar's code is not in this repository: this
# file reads which gentar is wanted from gentar/engine.toml, fetches it once
# into gentar/.engine/<commit> and hands over to its kit/run.sh. It is a kit
# file: --check fails when it is edited, and --update replaces it.
#
#   GENTAR_REF           another gentar for this run (a tag, branch, commit)
#   GENTAR_REPO_URL      where to fetch gentar from (a fork, a local path)
#   GENTAR_CLONE_SSH_KEY a read-only deploy key, for a private gentar
set -euo pipefail

# Secrets routed by name arrive in GENTAR_ROUTE_<n>. Nothing started here may
# inherit them (git runs programs its configuration names), so they leave the
# environment first and come back only for the hand-over, whose first act is
# to take them out again.
held=()
for n in ${!GENTAR_ROUTE_*}; do held+=("$n=${!n}"); unset "$n"; done

# Inside a git hook git names the repository being committed to (GIT_DIR and
# others), and every git below would work on that one instead of gentar's.
unset CDPATH $(git rev-parse --local-env-vars | grep -v '^GIT_CONFIG_')

HERE=$(cd "$(dirname "$0")" && pwd)
refuse() { echo "gentar: $*" >&2; exit 2; }

pin() {                       # a key of engine.toml -> its value
  local line='[[:space:]]*=[[:space:]]*["'"'"']([^"'"'"']*)["'"'"'][[:space:]]*(#.*)?$' got
  got=$(sed -nE "s/^$1$line/\\1/p" "$HERE/engine.toml" | sed -n 1p)
  # Written in a way not read here, a pin would count as none.
  if [ -z "$got" ] && grep -E "^[[:space:]]*[\"']?$1[\"']?[[:space:]]*=" "$HERE/engine.toml" | grep -qvE "^$1$line"; then
    refuse "gentar/engine.toml: write $1 as a plain line:  $1 = \"...\""
  fi
  echo "$got"
}
[ -f "$HERE/engine.toml" ] || refuse "gentar/engine.toml is missing: it names the gentar to run"
pinned=$(pin ref); commit=$(pin commit)
ref=${GENTAR_REF:-$pinned}
case "$ref" in
  '') refuse "gentar/engine.toml names no ref" ;;
  -*|*[!A-Za-z0-9._/-]*) refuse "bad ref: $ref" ;;
esac
# More than a format check: $commit becomes a directory name under .engine
# that is moved and removed. "../scenarios" there would be the repository's.
case "$commit" in *[!0-9a-f]*) refuse "gentar/engine.toml: commit is not a commit id" ;; esac
case ${#commit} in 0|40|64) ;; *) refuse "gentar/engine.toml: commit is a short id (${#commit} characters): write the full one" ;; esac
[ "$ref" = "$pinned" ] || commit=""      # another gentar was asked for

if [ -n "${GENTAR_REPO_URL:-}" ]; then url=$GENTAR_REPO_URL
elif [ -n "${GENTAR_CLONE_SSH_KEY:-}" ]; then url=git@github.com:agent-realm/gentar.git
else url=https://github.com/agent-realm/gentar; fi
if [ -n "${GENTAR_CLONE_SSH_KEY:-}" ]; then
  export GIT_SSH_COMMAND="ssh -i $GENTAR_CLONE_SSH_KEY -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new"
fi

cache=$HERE/.engine
[ ! -L "$cache" ] || refuse "gentar/.engine is a link: what is fetched, moved and removed there must stay there. Remove it and run again"
# gentar at commit $1 is here as it was fetched: no file changed, none added.
# (A fetch.* in it is the spare copy of a first run that lost the race, below.)
whole() {
  [ ! -L "$cache/$1" ] && [ -f "$cache/$1/kit/run.sh" ] \
    && [ "$(git -C "$cache/$1" rev-parse -q --verify HEAD 2>/dev/null)" = "$1" ] \
    && [ -z "$(git --no-optional-locks -C "$cache/$1" status --porcelain --untracked-files=all --ignored -- . ':(exclude)fetch.*' 2>/dev/null || echo unreadable)" ]
}

# The gentar that started an arena is the one that takes it down, whatever ref
# is asked for by then. It is already here, so no network and no key either.
ran=$cache/last-run
if [ "${1:-}" = --down ] && [ -f "$ran" ]; then
  last=$(sed -n 1p "$ran")
  case "$last" in ''|*[!0-9a-f]*) ;; *) if whole "$last"; then ref=$last commit=$last; fi ;; esac
fi

if [ -z "$commit" ] || ! whole "$commit"; then
  mkdir -p "$cache"
  echo '*' > "$cache/.gitignore"         # never committed, whatever the repository ignores
  find "$cache" -maxdepth 1 -name 'fetch.*' -mtime +0 -exec rm -rf {} + 2>/dev/null || true    # left by a killed run
  # Looked at again: another first run may have put a good one there since.
  # Before the fetch, never after it: by then another run may have replaced it.
  if [ -n "$commit" ] && [ -e "$cache/$commit" ] && ! whole "$commit"; then
    echo "gentar: $cache/$commit was damaged or edited: fetching it again" >&2
    bad=$(mktemp -d "$cache/fetch.XXXXXX")       # moved away in one step, then removed
    mv "$cache/$commit" "$bad/" 2>/dev/null || true
    rm -rf "$bad"
  fi
  tmp=$(mktemp -d "$cache/fetch.XXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  GIT_DEFAULT_HASH=sha1 git init -q "$tmp"       # gentar's, whatever this machine's default is
  if ! git -C "$tmp" fetch -q --depth 1 "$url" "$ref"; then
    # A fork's pull request gets no secrets, so a PRIVATE gentar cannot be
    # fetched there: said, never a silent pass. Only when gentar itself cannot
    # be read: a ref that a readable gentar does not have is refused like any
    # other, or one edited line of engine.toml would switch every check off.
    if [ "${GENTAR_FORK_PR:-false}" = true ] \
       && ! GIT_TERMINAL_PROMPT=0 git ls-remote -q "$url" HEAD >/dev/null 2>&1; then
      case "${1:-}" in --check|--plan)
        echo "::notice::gentar SKIPPED: it could not be fetched from a fork's pull request (no secrets reach forks); a maintainer's run checks it"
        [ "$1" = --check ] || [ -z "${GITHUB_OUTPUT:-}" ] || printf 'checks=false\nbench=none\n' >> "$GITHUB_OUTPUT"
        exit 0 ;;
      esac
    fi
    short=""                 # a short commit id looks like a ref and is none
    case "$ref" in *[!0-9a-f]*) ;; *) [ ${#ref} -ge 40 ] || short=" (a short commit id cannot be fetched: give the full one, a tag or a branch)" ;; esac
    refuse "cannot fetch $ref from $url$short"
  fi
  got=$(git -C "$tmp" rev-parse -q --verify 'FETCH_HEAD^{commit}') || refuse "$ref is not a commit"
  [ -z "$commit" ] || [ "$got" = "$commit" ] \
    || refuse "$ref is now commit $got, and gentar/engine.toml pins $commit. A release does not move: find out why before you change the pin"
  commit=$got
  git -C "$tmp" -c core.autocrlf=false checkout -q --detach "$commit"    # run.sh with CRLF does not start
  [ -f "$tmp/kit/run.sh" ] \
    || refuse "gentar $ref is older than this layout (gentar's code outside the repository) and cannot run here. Name a newer release: ref and commit in gentar/engine.toml"
  # A finished fetch gets its name in one step. When another first run got there
  # before it, mv puts this one inside the other: that copy is dropped.
  if ! whole "$commit"; then
    [ ! -L "$cache/$commit" ] || rm -f "$cache/$commit"      # a link: mv would follow it
    mv "$tmp" "$cache/$commit" 2>/dev/null || true
    rm -rf "${cache:?}/$commit/${tmp##*/}"
    whole "$commit" || refuse "$cache/$commit is not gentar as it was fetched: remove it and run again"
  fi
  rm -rf "$tmp"
  trap - EXIT INT TERM
fi

case "${1:-}" in --sweep|[!-]*) echo "$commit" > "$ran" ;; esac    # an arena starts
for kv in ${held[@]+"${held[@]}"}; do export "$kv"; done
export GENTAR_ADOPTION=$HERE GENTAR_KIT_REF=$ref GENTAR_KIT_COMMIT=$commit
exec "$cache/$commit/kit/run.sh" "$@"
