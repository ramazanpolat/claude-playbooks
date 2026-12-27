#!/bin/sh
# npx entry point for cpb.
#
#   npx github:ramazanpolat/claude-playbooks <args...>
#   npx cpb <args...>                        (when published to npm)
#
# Behavior:
#   1. cpb already on PATH -> exec it. The installed binary
#      is the source of truth; npx just routes to it. No download, no
#      version games: update the installed one with `cpb self-update`.
#   2. Not installed (first run) -> bootstrap: download the release binary,
#      verify against the release's SHA256SUMS, install to ~/.local/bin
#      (user-owned only -- never /usr/local/bin, never sudo) as cpb,
#      announce it, exec it.
#   3. CPB_NPX_BOOTSTRAP=0 -> no install, no delegation: fetch (or reuse
#      cache) under ${XDG_CACHE_HOME:-~/.cache}/cpb/npx/<tag>/ and exec
#      from there. Ephemeral mode; also the way to test a pinned version
#      alongside an installed one:
#        CPB_NPX_BOOTSTRAP=0 CPB_NPX_VERSION=v4.0.0 npx cpb --version
#
# Version resolution for downloads, first match wins:
#   1. CPB_NPX_VERSION env (e.g. "v4.0.0") -- escape hatch / testing
#   2. this package's version (npm_package_version under npx) -- so
#      `npx github:...#v4.0.0` runs that release, not latest. Bump
#      package.json "version" together with the release tag.
#   3. latest release from the GitHub API -- same as install.sh
#
# The package's version can name a release that is not published yet: the
# release-prep commit is on main before its tag publishes. When that
# release's binary is missing (HTTP 404), the shim runs the newest
# published release instead and says so on stderr -- never an rc, never
# another major. An explicit CPB_NPX_VERSION is never replaced.
set -e

REPO="${CPB_INSTALL_REPO:-ramazanpolat/claude-playbooks}"
ASSET_PREFIX="${CPB_INSTALL_ASSET_PREFIX:-cpb}"
DOWNLOAD_BASE_URL="${CPB_INSTALL_DOWNLOAD_BASE:-https://github.com/${REPO}/releases/download}"
API_BASE="${CPB_INSTALL_API_BASE:-https://api.github.com}"
# Outside the playbooks root, which would list a directory there as a playbook.
CACHE_ROOT="${CPB_NPX_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/cpb/npx}"
INSTALL_DIR="${CPB_NPX_INSTALL_DIR:-$HOME/.local/bin}"

# Detect OS.
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$OS" in
  darwin|linux) ;;
  *) echo "Error: unsupported OS: $OS (native Windows is not supported; use WSL)" >&2 && exit 1 ;;
esac

# Detect architecture.
ARCH=$(uname -m)
case "$ARCH" in
  x86_64)         ARCH="amd64" ;;
  aarch64|arm64)  ARCH="arm64" ;;
  *) echo "Error: unsupported architecture: $ARCH" >&2 && exit 1 ;;
esac

ASSET="${ASSET_PREFIX}-${OS}-${ARCH}"

# Delegate to an installed cpb. Skipped in ephemeral mode so a pinned
# CPB_NPX_VERSION can run beside the install.
#
# Under npx, this package's own bin dir sits first on PATH, so a naive
# `command -v cpb` finds THIS SHIM (bin/cpb -> npx-shim.sh) and exec'ing it
# loops forever. Resolve symlinks on both sides and only delegate to a
# candidate that is a different file than this script.
resolve_symlinks() {
  _p="$1"
  while [ -L "$_p" ]; do
    _l=$(readlink "$_p")
    case "$_l" in
      /*) _p="$_l" ;;
      *)  _p="$(dirname "$_p")/$_l" ;;
    esac
  done
  printf '%s' "$_p"
}
SELF=$(resolve_symlinks "$0")

# Print the first <name> on PATH that is not this script itself.
find_other() {
  _name="$1"
  _saveIFS=$IFS; IFS=:
  for _dir in $PATH; do
    [ -n "$_dir" ] || _dir=.
    [ -x "$_dir/$_name" ] || continue
    if [ "$(resolve_symlinks "$_dir/$_name")" != "$SELF" ]; then
      IFS=$_saveIFS
      printf '%s' "$_dir/$_name"
      return 0
    fi
  done
  IFS=$_saveIFS
  return 1
}

if [ "${CPB_NPX_BOOTSTRAP:-}" != "0" ]; then
  FOUND=$(find_other cpb) || FOUND=""
  if [ -n "$FOUND" ]; then
    exec "$FOUND" "$@"
  fi
fi

# latest_lookup sets LATEST_TAG to the newest published, non-prerelease
# release's tag (GitHub's own notion, as install.sh uses), or to "" with
# LATEST_CODE saying why: the HTTP status, or 000 for no answer. A curl that
# fails (no answer, a transfer cut short) is no answer, even after a status.
# The small JSON answer is read from curl's output, with the status on its
# last line: no temporary file to clean up.
latest_lookup() {
  LATEST_TAG=""
  _out=$(curl -sSL -w '\n%{http_code}' "${API_BASE}/repos/${REPO}/releases/latest") || _out=""
  LATEST_CODE=$(printf '%s\n' "$_out" | tail -n 1)
  case "$LATEST_CODE" in [0-9][0-9][0-9]) ;; *) LATEST_CODE=000 ;; esac
  if [ "$LATEST_CODE" = 200 ]; then
    LATEST_TAG=$(printf '%s\n' "$_out" | sed '$d' | grep '"tag_name"' | head -1 | cut -d'"' -f4)
  fi
}

# lookup_why: why the lookup gave no tag. GitHub answers an unauthenticated
# caller over its rate limit with 403 or 429, and a shared IP (an office, a
# campus, a CI fleet) reaches it soon.
lookup_why() {
  case "$LATEST_CODE" in
    403|429) echo "GitHub rate-limited this request (HTTP $LATEST_CODE; unauthenticated requests share your IP)" ;;
    000) echo "no answer from ${API_BASE}" ;;
    200) echo "no tag_name in the answer from ${API_BASE}" ;;
    *) echo "HTTP $LATEST_CODE from ${API_BASE}" ;;
  esac
}

# Resolve which release tag to fetch.
TAG=""
TAG_FROM=""
if [ -n "${CPB_NPX_VERSION:-}" ]; then
  TAG="$CPB_NPX_VERSION"
  TAG_FROM=env
elif [ -n "${npm_package_version:-}" ] && [ "$npm_package_version" != "0.0.0" ]; then
  TAG="v$npm_package_version"
  TAG_FROM=package
else
  latest_lookup
  TAG=$LATEST_TAG
  TAG_FROM=latest
fi
if [ -z "$TAG" ]; then
  case "$LATEST_CODE" in
    403|429)
      echo "Error: $(lookup_why): pin a release to skip the lookup," >&2
      echo "CPB_NPX_VERSION=v4.0.0 npx github:${REPO} ..., or retry later." >&2
      ;;
    *)
      echo "Error: could not determine which release to fetch ($(lookup_why)). Check your internet connection," >&2
      echo "or pin one explicitly: CPB_NPX_VERSION=v4.0.0 npx github:${REPO} ..." >&2
      ;;
  esac
  exit 1
fi

if [ "${CPB_NPX_BOOTSTRAP:-}" = "0" ]; then
  MODE="ephemeral"
else
  MODE="bootstrap"
fi
# BIN_DIR and BIN for $TAG: the per-tag cache in ephemeral mode.
set_bin() {
  if [ "$MODE" = "ephemeral" ]; then
    BIN_DIR="${CACHE_ROOT}/${TAG}"
  else
    BIN_DIR="$INSTALL_DIR"
  fi
  BIN="${BIN_DIR}/cpb"
}
set_bin

# unverified WHY: nothing vouches for the download. It is refused, unless
# CPB_INSTALL_ALLOW_UNVERIFIED=1 asks for it anyway, as for install.sh.
unverified() {
  if [ "${CPB_INSTALL_ALLOW_UNVERIFIED:-}" = 1 ]; then
    echo "Warning: $1; using it unverified (CPB_INSTALL_ALLOW_UNVERIFIED=1)" >&2
    return 0
  fi
  echo "Error: $1, so nothing vouches for the download. Nothing was installed." >&2
  echo "Try again later, or set CPB_INSTALL_ALLOW_UNVERIFIED=1 to use it unverified." >&2
  exit 1
}

# Download $TAG's binary to $BIN, verified. Returns 4 when the release has
# no such asset (HTTP 404), 1 on any other failure. Called from `||`, where
# set -e does not apply, so every step checks its own result.
TMP_FILE=""
trap 'if [ -n "$TMP_FILE" ]; then rm -f "$TMP_FILE"; fi' EXIT HUP INT TERM
download() {
  echo "Fetching cpb ${TAG} (${OS}/${ARCH}) to ${BIN_DIR}..." >&2
  mkdir -p "$BIN_DIR" || return 1
  # mktemp inside the target dir: the final mv stays on one filesystem.
  TMP_FILE=$(mktemp "${BIN_DIR}/.cpb.XXXXXX") || return 1

  code=$(curl -sSL -o "$TMP_FILE" -w '%{http_code}' "${DOWNLOAD_BASE_URL}/${TAG}/${ASSET}") || code=""
  case "$code" in
    200) ;;
    404) rm -f "$TMP_FILE"; TMP_FILE=""; return 4 ;;
    *) echo "Error: could not download ${ASSET} ${TAG} (${code:-no response})" >&2; return 1 ;;
  esac

  # Verify against the release's SHA256SUMS. As install.sh does,
  # a genuine mismatch, conflicting hashes for the asset, or an entry for it
  # that is not a hash, aborts; the unverifiable cases (no sums published or
  # readable, the asset not listed, no sha256 tool) abort too, unless
  # CPB_INSTALL_ALLOW_UNVERIFIED=1. The sums travel over the same channel as
  # the binary, so they guard against corruption and truncation, not a
  # compromised host.
  if SUMS=$(curl -fsSL "${DOWNLOAD_BASE_URL}/${TAG}/SHA256SUMS" 2>/dev/null); then
    # Lowercased: sums files may carry uppercase hex, the tools emit lower.
    # sha256sum text mode writes "hash  name"; --binary mode "hash *name".
    # A CRLF list says the same: awk drops the carriage returns.
    lines=$(printf '%s\n' "$SUMS" | awk -v a="$ASSET" '{gsub(/\r/, "")} $2==a || $2=="*"a {print $1}' | tr 'A-F' 'a-f')
    want=$(printf '%s\n' "$lines" | grep . | sort -u || true)
    if command -v sha256sum >/dev/null 2>&1; then
      got=$(sha256sum "$TMP_FILE" | awk '{print $1}')
    elif command -v shasum >/dev/null 2>&1; then
      got=$(shasum -a 256 "$TMP_FILE" | awk '{print $1}')
    else
      got=""
    fi
    if [ -z "$want" ]; then
      unverified "${ASSET} is not listed in the SHA256SUMS of ${TAG}"
    elif printf '%s\n' "$want" | grep -qvE '^[0-9a-f]{64}$'; then
      # An entry for this asset that is not a hash cannot vouch for it.
      echo "Error: malformed SHA256SUMS entry for ${ASSET} ${TAG}; refusing a binary that cannot be verified" >&2
      exit 1
    elif [ "$(printf '%s\n' "$want" | grep -c .)" != "1" ]; then
      # Two different hashes for one asset are conflicting evidence. The
      # same hash listed twice verifies as one.
      echo "Error: checksum mismatch for ${ASSET} ${TAG}: SHA256SUMS lists conflicting hashes for it" >&2
      exit 1
    elif [ -z "$got" ]; then
      unverified "this machine has neither sha256sum nor shasum"
    elif [ "$want" != "$got" ]; then
      echo "Error: checksum mismatch for ${ASSET} ${TAG}" >&2
      echo "  expected: $want" >&2
      echo "  got:      $got" >&2
      exit 1
    else
      echo "Checksum verified (sha256)." >&2
    fi
  else
    unverified "the SHA256SUMS of ${TAG} could not be fetched"
  fi

  chmod +x "$TMP_FILE" || return 1
  mv "$TMP_FILE" "$BIN" || return 1
  TMP_FILE=""
  FETCHED=1
}

# A release named by the package but not published yet: the newest
# published one, or nothing (and why, on stderr).
fallback_tag() {
  latest_lookup
  _new=$LATEST_TAG
  _major=${TAG#v}; _major=${_major%%.*}
  if [ -z "$_new" ]; then
    echo "Error: cpb ${TAG} is not published yet, and the newest release could not be looked up: $(lookup_why). Try again later, or pin one: CPB_NPX_VERSION=vX.Y.Z" >&2
    return 1
  fi
  if ! printf '%s\n' "$_new" | grep -qE '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
    echo "Error: cpb ${TAG} is not published yet, and no published vX.Y.Z release was found to run instead (latest: ${_new:-none})." >&2
    return 1
  fi
  _nmajor=${_new#v}; _nmajor=${_nmajor%%.*}
  if [ "$_new" = "$TAG" ] || [ "$_nmajor" != "$_major" ]; then
    echo "Error: cpb ${TAG} has no ${ASSET} yet, and the newest published release (${_new}) cannot stand in for it. Try again later, or pin one: CPB_NPX_VERSION=vX.Y.Z" >&2
    return 1
  fi
  printf '%s' "$_new"
}

if [ ! -x "$BIN" ]; then
  rc=0; download || rc=$?
  if [ "$rc" = 4 ] && [ "$TAG_FROM" = package ]; then
    NEW=$(fallback_tag) || exit 1
    echo "cpb ${TAG} is not published yet; running ${NEW}" >&2
    TAG=$NEW
    set_bin
    rc=0
    if [ ! -x "$BIN" ]; then download || rc=$?; fi
  fi
  if [ "$rc" = 4 ]; then
    echo "Error: cpb ${TAG} has no ${ASSET} (HTTP 404). Check the version, or pin one: CPB_NPX_VERSION=vX.Y.Z" >&2
  fi
  [ "$rc" = 0 ] || exit 1
fi

if [ "$MODE" = "bootstrap" ]; then
  if [ -n "${FETCHED:-}" ]; then
    echo "" >&2
    echo "Installed cpb ${TAG} to ${BIN_DIR}" >&2
    echo "  Uninstall anytime: cpb self-uninstall --keep-data" >&2
  fi
  case ":$PATH:" in
    *":$BIN_DIR:"*) ;;
    *) echo "Warning: $BIN_DIR is not on your PATH. Add this to your shell config:" >&2 \
       && echo "  export PATH=\"$BIN_DIR:\$PATH\"" >&2 ;;
  esac
fi

# Exec with argv[0] = the binary's own path: the multicall dispatch in the
# Go binary then behaves exactly like a direct cpb invocation.
exec "$BIN" "$@"
