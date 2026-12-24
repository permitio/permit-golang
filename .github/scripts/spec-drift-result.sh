#!/usr/bin/env bash
# spec-drift-result.sh <directory> writes the results of the two checks of the weekly spec-drift
# job to the directory, specs.json and models.json, as the JSON reports of checks for
# permitio/actions/slack-notify. The spec-drift-notify job of .github/workflows/scheduled.yml runs
# it. It reads from the directory, which it makes when it does not exist:
#
#   spec-drift.txt  what specsnap -check-live printed; its last line is the verdict
#   models.txt      what the tests of tools/drift printed
#
# and the outcomes of the steps that ran them, SPECS_OUTCOME and MODELS_OUTCOME, which are empty
# when the job did not reach the step. A file that does not exist is a step without output.
#
# A result is passed, found when the published specs or the models differ, or did-not-run, with the
# reason. specsnap says that it did not run when one spec did not complete, and names the specs
# that differ too: that is found. The models differ when a test printed a finding, "DRIFT: ", or
# failed while every test ran.
#
# Exit codes: 0 written; 2 the arguments are wrong, jq is missing, or a result could not be written.
# shellcheck disable=SC2016 # the jq programs have variables of their own
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

fail() {
  echo "spec-drift-result: $*"
  exit 2
}

[[ $# -eq 1 && -n $1 ]] || fail "usage: spec-drift-result.sh <directory>"
command -v jq >/dev/null 2>&1 || fail "jq is not installed"
mkdir -p -- "$1" || fail "making the directory $1 failed"
cd -- "$1"

# check <outcome> <output> <jq arguments>... runs jq on the output of a step.
check() {
  local outcome=$1 output=$2 missing=false
  shift 2
  if [[ ! -f $output ]]; then
    missing=true
    output=/dev/null
  fi
  jq -Rs --arg outcome "$outcome" --argjson missing "$missing" "$@" <"$output"
}

# no_result says why a step left no result, when its output does not.
defs='def no_result($what): {result: "did-not-run", reason: (
    if $outcome == "success" and $missing then
      "the job uploaded no output of the step that runs \($what)"
    else "the step that runs \($what) " + ({success: "passed", failure: "failed",
      cancelled: "was cancelled", skipped: "did not run", "": "did not run"}[$outcome]
      // "has no result") end)};'

check "${SPECS_OUTCOME:-}" spec-drift.txt "$defs"'
  (sub("\\s+$"; "") | split("\n") | last // "" |
    capture("^(?<verdict>PASS|FAIL|DID NOT RUN): (?<detail>.*)$") // {}) as {$verdict, $detail} |
  if $outcome == "success" and $verdict == "PASS" then {result: "passed", lines: [$detail]}
  elif $outcome == "failure" and $verdict == "FAIL" then {result: "found", lines: [$detail]}
  elif $outcome == "failure" and $verdict == "DID NOT RUN" then {
    result: (if $detail | contains("; drift in ") then "found" else "did-not-run" end),
    reason: $detail
  }
  else no_result("specsnap") end' >specs.json || fail "writing specs.json failed"

check "${MODELS_OUTCOME:-}" models.txt --slurpfile specs specs.json "$defs"'
  split("\n") as $lines |
  ([$lines[] | capture("DID NOT RUN: (?<why>.*)").why | "a test did not run: \(.)"] | first // "")
    as $not_run |
  if $outcome == "success" then {result: "passed", lines: [
    # The tests read tools/specs for a spec that specsnap did not write.
    if $specs[0].result == "did-not-run" or
      ($specs[0].reason // "" | startswith("did not complete for ")) then
      "They match the specs that specsnap wrote, and `tools/specs` for the rest" else empty end]}
  elif $outcome == "failure" and (any($lines[]; test("^\\s+\\S+[.]go:[0-9]+: DRIFT: ")) or
    ($not_run == "" and any($lines[]; startswith("--- FAIL: ")))) then
    {result: "found", reason: $not_run}
  elif $outcome == "failure" and $not_run != "" then {result: "did-not-run", reason: $not_run}
  else no_result("the drift tests") end' >models.json || fail "writing models.json failed"
