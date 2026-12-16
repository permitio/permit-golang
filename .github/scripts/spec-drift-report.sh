#!/usr/bin/env bash
# spec-drift-report.sh <directory> runs the two checks of the weekly spec-drift job on a pull
# request and reports what they find without failing: a published spec can change at any time,
# whatever the pull request changes. The spec-drift-pr job in .github/workflows/ci.yml runs it.
#
#   specs   specsnap -check-live: the published specs and the container PDP's latest image
#           against the snapshots in tools/specs
#   models  the tests of tools/drift, offline, against the live specs that specsnap wrote
#
# It writes the programs and files it makes to the directory, and what the checks print to the log,
# with workflow commands stopped, and to the job summary, GITHUB_STEP_SUMMARY, when that is set.
# A difference adds a notice without any text of a spec. It needs the network and Go, and reads
# OFFLINE_PROXY, a proxy address that refuses connections, with which the tests run.
#
# Exit codes: 0 when both checks completed, with a difference or not; 2 when one did not complete,
# the arguments are wrong or OFFLINE_PROXY is not set.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

fail() {
  echo "::$token::"
  trap - EXIT
  echo "::error title=Spec drift::$*"
  exit 2
}

[[ $# -eq 1 && -d $1 ]] || fail "usage: spec-drift-report.sh <directory>"
[[ -n ${OFFLINE_PROXY:-} ]] || fail "OFFLINE_PROXY is not set"
dir=$(CDPATH='' cd -- "$1" && pwd)
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."

# report <title> <file> prints a check's output to the log and the job summary.
report() {
  printf '### %s\n\n~~~text\n%s\n~~~\n\n' "$1" "$(<"$2")" |
    tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
}

specs=passed
code=0
go -C tools build -o "$dir/specsnap" ./cmd/specsnap || fail "specsnap does not build"
"$dir/specsnap" -check-live -out "$dir/spec-snapshots" >"$dir/spec-drift.txt" || code=$?
report "Published specs" "$dir/spec-drift.txt"
case $code in
0) ;;
1) specs=differ ;;
*) specs=incomplete ;;
esac

# go test exits 1 for a failed test and for one that did not run, which prints DID NOT RUN. A
# package that does not build and a test that panics are no difference between a model and a spec.
models=passed
code=0
go -C tools mod download || fail "the modules of tools/ cannot be downloaded"
HTTP_PROXY=$OFFLINE_PROXY HTTPS_PROXY=$OFFLINE_PROXY \
  go -C tools test -count=1 ./drift -args -specs "$dir/spec-snapshots" \
  >"$dir/models.txt" 2>&1 || code=$?
report "Models" "$dir/models.txt"
if [[ $code -ne 0 ]]; then
  models=incomplete
  if grep -q '^--- FAIL: ' "$dir/models.txt" &&
    ! grep -q -e 'DID NOT RUN' -e '^panic: ' "$dir/models.txt"; then
    models=differ
  fi
fi

echo "::$token::"
trap - EXIT
if [[ $specs == differ ]]; then
  echo "::notice title=Spec drift::A published spec or the latest PDP differs from tools/specs." \
    "This does not fail the pull request; the job summary says what differs."
fi
if [[ $models == differ ]]; then
  echo "::notice title=Spec drift::The models do not match the published specs." \
    "This does not fail the pull request; the job summary says what differs."
fi
if [[ $specs == incomplete || $models == incomplete ]]; then
  echo "::error title=Spec drift::A check did not complete: specs $specs, models $models"
  exit 2
fi
