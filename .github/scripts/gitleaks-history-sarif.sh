#!/usr/bin/env bash
# gitleaks-history-sarif.sh <file> writes gitleaks' SARIF report of the full history of the
# repository to <file>, for the gitleaks-history workflow, which checks the report with
# check-sarif-redacted.sh and uploads it to code scanning. The scan is the history scan of
# security-scan.sh: a bare mirror of every ref, scanned with the rules of .gitleaks.toml from an
# empty directory with an empty ignore file, without any GITLEAKS_ variable or git configuration of
# the user or the system, and with --redact, so that the report holds REDACTED where a secret is.
#
# <file> is an absolute path outside the clone. The script needs bin/gitleaks, which
# .github/scripts/fetch-tool.sh gitleaks installs at the version tools/binaries.lock pins, and the
# full history: a shallow clone lacks part of it. It exits 0 when it wrote the report, whether the
# report holds findings or not; 2 when it did not: the arguments are wrong, the clone is shallow,
# gitleaks is missing or has another version, or the scan did not complete. Its output is printed
# with workflow commands stopped.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
stopped=true
work=''
# resume prints the line that resumes workflow commands, once; it runs on exit too.
resume() {
  if [[ $stopped == true ]]; then
    echo "::$token::"
    stopped=false
  fi
}
trap 'resume; if [[ -n $work ]]; then rm -rf -- "$work"; fi' EXIT

fail() {
  echo "gitleaks-history-sarif: $*"
  echo "gitleaks-history-sarif: DID NOT RUN"
  exit 2
}

[[ $# -eq 1 ]] || fail "usage: gitleaks-history-sarif.sh <file>"
out=$1
[[ $out == /* ]] || fail "$out is not an absolute path, and gitleaks runs in another directory"
root=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
physical_root=$(cd -- "$root" && pwd -P) || fail "reading the path of $root failed"
out_dir=$(CDPATH='' cd -- "$(dirname -- "$out")" && pwd -P) ||
  fail "the directory of $out does not exist"
[[ $out_dir != "$physical_root" && $out_dir != "$physical_root"/* ]] ||
  fail "$out is inside the repository; write the report outside the clone"
command -v jq >/dev/null 2>&1 || fail "jq is not installed, so the report cannot be read"

shallow=$(git -C "$root" rev-parse --is-shallow-repository) || fail "reading the clone failed"
[[ $shallow == false ]] || fail "the repository is a shallow clone, which lacks part of the" \
  "history; clone the full history (fetch-depth: 0)"

want=$(awk '/^\[/ { entry = ($0 == "[gitleaks]"); next }
  entry && /^version[[:space:]]*=/ {
    sub(/^version[[:space:]]*=[[:space:]]*/, ""); sub(/[[:space:]]+$/, ""); print; exit
  }' "$root/tools/binaries.lock")
[[ -n $want ]] || fail "tools/binaries.lock has no version for gitleaks"
bin=$root/bin/gitleaks
[[ -x $bin ]] ||
  fail "bin/gitleaks is missing; install it with .github/scripts/fetch-tool.sh gitleaks"
have=$("$bin" version 2>/dev/null) || fail "bin/gitleaks version failed"
[[ $have == "$want" ]] ||
  fail "bin/gitleaks reports version \"$have\", want $want from tools/binaries.lock"

work=$(mktemp -d "${TMPDIR:-/tmp}/gitleaks-history-sarif.XXXXXX") ||
  fail "creating a temporary directory failed"
mkdir "$work/empty"
GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git clone --quiet --mirror --no-local \
  -- "$root" "$work/mirror.git" || fail "mirroring the repository failed"
: >"$work/ignore" || fail "creating the ignore file failed"
# The rules of .gitleaks.toml, without its comments; a test in tools/scripts checks that they
# stay the same.
cat >"$work/config.toml" <<'TOML' || fail "writing the gitleaks configuration failed"
title = "permit-golang"

[extend]
useDefault = true

[[rules]]
id = "permit-api-key"
description = "Permit API key"
regex = '''permit_key_[A-Za-z0-9]{20,}'''
keywords = ["permit_key_"]

[[allowlists]]
description = "Fake Permit API keys"
regexes = ['''^permit_key_FAKE[A-Za-z0-9_]*$''']
TOML

code=0
(cd -- "$work/empty" && GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 \
  "$bin" git --no-banner --redact --exit-code 0 \
  --config "$work/config.toml" --gitleaks-ignore-path "$work/ignore" --ignore-gitleaks-allow \
  --report-format sarif --report-path "$out" \
  "--log-opts=--full-history --all --text" "$work/mirror.git") >"$work/gitleaks.log" 2>&1 ||
  code=$?
if [[ $code -ne 0 ]]; then
  fail "gitleaks exited $code"
fi
# gitleaks logs a git error, such as a missing object, and exits 0 with the commits it read.
esc=$'\033'
plain=$(sed "s/$esc\\[[0-9;]*m//g" "$work/gitleaks.log") || fail "reading the gitleaks log failed"
if grep -Eq '^[^ ]+ (ERR|FTL) ' <<<"$plain"; then
  fail "gitleaks logged an error, so it may not have scanned every commit"
fi
jq -e '.runs | type == "array"' "$out" >/dev/null 2>&1 || fail "gitleaks wrote no SARIF report"
results=$(jq '[.runs[].results[]?] | length' "$out") ||
  fail "reading the results of the report failed"
echo "gitleaks-history-sarif: gitleaks $want wrote $results results to the report"
