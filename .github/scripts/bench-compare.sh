#!/usr/bin/env bash
# bench-compare.sh compares the benchmark output of this run with the previous result on master,
# through tools/cmd/benchreport, from the repository root, and writes the report to the job
# summary, as the bench job of ci.yml does. It reads:
#
#   RUNNER_TEMP          the directory of the previous result, previous/bench.txt, and of this
#                        run's output, bench/bench.txt, which the report compares
#   GITHUB_STEP_SUMMARY  the file that the job summary is written to
#
# Exit codes: 0 when benchreport found no regression; 1 when it found one, which the job posts
# and does not gate on, or when it did not run, as benchreport exits 2 then.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

go -C tools build -o "$RUNNER_TEMP/benchreport" ./cmd/benchreport
report=$RUNNER_TEMP/bench-report.txt
code=0
"$RUNNER_TEMP/benchreport" "$RUNNER_TEMP/previous/bench.txt" \
  "$RUNNER_TEMP/bench/bench.txt" >"$report" || code=$?
cat "$report"
{
  echo "### Decision benchmarks"
  echo
  echo '```'
  cat "$report"
  echo '```'
} >>"$GITHUB_STEP_SUMMARY"
[[ $code -le 1 ]]
