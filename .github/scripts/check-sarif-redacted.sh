#!/usr/bin/env bash
# check-sarif-redacted.sh <file> checks that the SARIF report in <file> holds no secret before the
# report is uploaded to code scanning, which shows each result's file, line and snippet to every
# reader of the security tab. A report passes when every snippet is REDACTED and no string in it
# looks like a Permit API key or carries a Finding: or Secret: label. The check prints counts
# only, never the text it finds.
#
# Exit codes: 0 when the report holds no secret; 1 when it holds a snippet that is not REDACTED or
# a string that looks like a secret; 2 when the check did not run: the arguments are wrong, jq is
# missing, or the file is not a SARIF report with a list of runs.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
stopped=true
# resume prints the line that resumes workflow commands, once; it runs on exit too.
resume() {
  if [[ $stopped == true ]]; then
    echo "::$token::"
    stopped=false
  fi
}
trap resume EXIT

fail() {
  echo "check-sarif-redacted: $*"
  echo "check-sarif-redacted: DID NOT RUN"
  exit 2
}

[[ $# -eq 1 ]] || fail "usage: check-sarif-redacted.sh <file>"
file=$1
[[ -f $file && -r $file ]] || fail "$file is not a readable file"
command -v jq >/dev/null 2>&1 || fail "jq is not installed, so the report cannot be read"
jq -e '.runs | type == "array"' "$file" >/dev/null 2>&1 ||
  fail "$file is not a SARIF report with a list of runs"

unredacted=$(jq '[.runs[].results[]? | .. | objects | .snippet? // empty | objects | .text?
  | select(. != "REDACTED")] | length' "$file") || fail "reading the snippets of $file failed"
secret_like=$(jq '[.runs[].results[]? | .. | strings
  | select(test("permit_key_[A-Za-z0-9]{20,}|Finding:|Secret:|Match:"))] | length' "$file") ||
  fail "reading the messages of $file failed"

if [[ $unredacted -ne 0 || $secret_like -ne 0 ]]; then
  echo "check-sarif-redacted: $file holds $unredacted snippets that are not REDACTED and" \
    "$secret_like strings that look like a secret; the report is not uploaded"
  exit 1
fi
echo "check-sarif-redacted: $file holds no secret: every snippet is REDACTED"
