#!/usr/bin/env bash
# docs-check.sh checks the API reference from the repository root, as the docs job of ci.yml
# does: go vet and go doc -all on each package outside internal/, which must be at least two,
# then the tests of doc_test.go and readme_test.go, whose output checkgotest checks: every doc link
# resolves, every exported identifier has a doc comment, every Example has an output comment, and
# every go block of README.md after a <!-- compile --> line compiles. It reads:
#
#   OFFLINE_PROXY  the proxy address that refuses connections, which the tests run with
#   RUNNER_TEMP    the directory for the test output and the checkgotest binary
#
# Exit codes: 0 when the checks passed; 1 when the tests failed; 2 when the checks did not run:
# go list found fewer than two packages outside internal/, or checkgotest found a required test
# that did not run. checkgotest exits 1 when a test failed or was skipped.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

go mod download
go -C tools build -o "$RUNNER_TEMP/checkgotest" ./cmd/checkgotest
export HTTP_PROXY=$OFFLINE_PROXY HTTPS_PROXY=$OFFLINE_PROXY
listed=$(go list ./...)
public=()
while IFS= read -r pkg; do
  [[ /$pkg/ != */internal/* ]] || continue
  public+=("$pkg")
done <<<"$listed"
if [[ ${#public[@]} -lt 2 ]]; then
  echo "go list found ${#public[@]} packages outside internal/, want at least permit" \
    "and models."
  exit 2
fi
go vet "${public[@]}"
for pkg in "${public[@]}"; do
  go doc -all "$pkg" >/dev/null
done
echo "go vet and go doc -all checked ${#public[@]} packages: ${public[*]}"
code=0
go test -count=1 -shuffle=on -json -run '^Test(Doc|Readme)' . >"$RUNNER_TEMP/docs.json" ||
  code=$?
"$RUNNER_TEMP/checkgotest" -require 'github.com/permitio/permit-golang/v2 TestDocLinks' \
  -require 'github.com/permitio/permit-golang/v2 TestDocComments' \
  -require 'github.com/permitio/permit-golang/v2 TestDocExamples' \
  -require 'github.com/permitio/permit-golang/v2 TestDocRules' \
  -require 'github.com/permitio/permit-golang/v2 TestDocLLMsTxt' \
  -require 'github.com/permitio/permit-golang/v2 TestReadmeBlocksCompile' \
  -require 'github.com/permitio/permit-golang/v2 TestReadmeTables' \
  -require 'github.com/permitio/permit-golang/v2 TestReadmeQuotesTheScopeError' \
  -require 'github.com/permitio/permit-golang/v2 TestReadmeGoVersions' \
  "$RUNNER_TEMP/docs.json"
if [[ $code -ne 0 ]]; then
  echo "go test exited $code."
  exit 1
fi
