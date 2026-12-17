#!/usr/bin/env bash
# prek-install.sh downloads what the hooks of .pre-commit-config.yaml need before prek-count.sh
# runs them: the hooks that prek installs, with prek prepare-hooks, and the Go modules of each
# go.mod that git tracks outside testdata/ and .github, which the local hooks read. A download can
# break off, and every other job of CI waits for the hooks, so it tries up to three times. It runs
# no hook: one that fails still fails on its first run.
#
# It reads PREK, the prek to run: bin/prek at the repository root by default, which
# .github/scripts/fetch-tool.sh prek installs. What prek and go print goes between stop-commands
# lines, so it cannot issue workflow commands.
#
# Exit codes: 0 when everything is downloaded; 2 when it is not: the script was given arguments,
# prek is not installed, git cannot list the go.mod files, or a download failed three times.
set -euo pipefail

fail() {
  echo "prek-install: $*" >&2
  exit 2
}

[[ $# -eq 0 ]] || fail "usage: prek-install.sh (it takes no arguments)"
root=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
prek=${PREK:-$root/bin/prek}
[[ -f $prek && -x $prek ]] ||
  fail "${prek#"$root"/} is not an executable; install it with .github/scripts/fetch-tool.sh prek"
mods=$(git -C "$root" ls-files -- go.mod '*/go.mod' ':!:.github' ':!:*testdata/*') &&
  [[ -n $mods ]] || fail "git lists no go.mod in the repository"

# download downloads everything once, and fails when a part of it fails.
download() {
  local mod
  "$prek" --cd "$root" prepare-hooks --color=never --no-progress || return 1
  while IFS= read -r mod; do
    go -C "$root/$(dirname -- "$mod")" mod download || return 1
  done <<<"$mods"
}

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT
for attempt in 1 2 3; do
  if download 2>&1; then
    echo "prek-install: downloaded what the hooks need; attempt $attempt of 3" >&2
    exit 0
  fi
  echo "prek-install: a download failed; attempt $attempt of 3" >&2
  [[ $attempt -eq 3 ]] || sleep 10
done
fail "the hooks did not run, as a download failed three times; run the job again"
