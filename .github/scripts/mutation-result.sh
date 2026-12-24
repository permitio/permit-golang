#!/usr/bin/env bash
# mutation-result.sh <reports> <result> <module>... writes the result of the weekly mutation tests
# to the file <result>, as the JSON report of a check for permitio/actions/slack-notify. The
# mutation-weekly-notify job of .github/workflows/scheduled.yml runs it.
#
# <reports> is the directory of what tools/cmd/mutationgate printed, a file for each module, and a
# directory that does not exist holds none. <module>... are the directories of the modules that the
# jobs test, "." for the root, so that the result names one whose report is missing.
#
# The result is passed when mutationgate passed each module and measured one of them, and
# did-not-run with a reason otherwise. It has a line for each module: its efficacy and the mutants
# that lived, what mutationgate says of a module without an efficacy, or that its job reported none.
#
# Exit codes: 0 written; 2 the arguments are wrong, jq is missing, or the result could not be
# written.
# shellcheck disable=SC2016 # the jq program has variables and backticks of its own
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

fail() {
  echo "mutation-result: $*"
  exit 2
}

[[ $# -ge 3 ]] || fail "usage: mutation-result.sh <reports> <result> <module>..."
command -v jq >/dev/null 2>&1 || fail "jq is not installed"
reports=$1
result=$2
shift 2

# print_reports prints every report; awk ends each with a newline, also one that was cut.
print_reports() {
  [[ -d $reports ]] || return 0
  find "$reports" -type f -exec awk 1 {} +
}

print_reports | jq -Rn '
  def efficacy: capture("^The tests detected (?<detected>[0-9]+) of the (?<ran>[0-9]+) mutants " +
    "that ran: (?<percent>[0-9]+([.][0-9]+)?)%") // null;
  def words: if .verdict == "PASS" then "" elif .verdict == "FAIL" then "failed: "
    else "no result: " end;
  def line($module; $found):
    (if $module == "." then "the root module" else "`\($module)`" end) + ": " +
    if $found == null then "no result: its job reported none; the job\u0027s log says why"
    else ($found.notice | efficacy) as $measured | ($found | words) +
      if $measured == null then $found.notice
      else (($measured.ran | tonumber) - ($measured.detected | tonumber)) as $lived |
        "\($measured.percent)%, \($lived) of \($measured.ran) mutants lived" end
    end;
  # The verdict of a module is the first one after its heading.
  (reduce inputs as $text ({module: null, found: {}};
    ($text | capture("^### Mutation tests: `(?<module>[^`]*)` [(].*[)]$") // null) as $heading |
    ($text | capture("^[*][*](?<verdict>PASS|FAIL|DID NOT RUN)[*][*]: (?<notice>.*)$") // null)
      as $verdict |
    if $heading != null then .module = $heading.module
    elif $verdict != null and .module != null then
      .found[.module] //= $verdict | .module = null
    else . end) | .found) as $found |
  ($ARGS.positional + ($found | keys_unsorted - $ARGS.positional)) as $modules |
  [$modules[] | select($found[.].verdict != "PASS")] as $bad |
  (if $bad != [] then "\($bad | length) of the \($modules | length) modules did not pass"
    elif all($found[]; .notice | efficacy == null) then
      "mutationgate printed no efficacy; the job summaries have its reports"
    else "" end) as $reason |
  {
    result: (if $reason == "" then "passed" else "did-not-run" end),
    reason: $reason,
    lines: [$modules[] | line(.; $found[.])]
  }' --args "$@" >"$result" || fail "writing the result to $result failed"
