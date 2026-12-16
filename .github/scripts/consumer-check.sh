#!/usr/bin/env bash
# consumer-check.sh checks the SDK from an application's side, from the repository root, as the
# consumer job of ci.yml does: go vet, then the tests of consumer/, a module of its own that
# requires the SDK and replaces it with the repository root. checkgotest checks that the module
# graph holds only the SDK and its own requirements, that go doc resolves the SDK's packages and
# finds no deprecated identifier, and that each fixture in consumer/mustfail fails to compile with
# its expected message. checkgotest fails when one of the tests that -require names below did not
# run, so add a new test of consumer/ there. It reads:
#
#   OFFLINE_PROXY  the proxy address that refuses connections, which the tests run with
#   RUNNER_TEMP    the directory for the test output and the checkgotest binary
#
# Exit codes: 0 when the checks passed; 1 when a test failed or was skipped, or checkgotest found
# one; 2 when checkgotest found a required test that did not run.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

go -C consumer mod download all
go -C tools build -o "$RUNNER_TEMP/checkgotest" ./cmd/checkgotest
export HTTP_PROXY=$OFFLINE_PROXY HTTPS_PROXY=$OFFLINE_PROXY
go -C consumer vet ./...
code=0
go -C consumer test -count=1 -shuffle=on -json ./... >"$RUNNER_TEMP/consumer.json" || code=$?
"$RUNNER_TEMP/checkgotest" -require 'example.com/consumer TestModuleGraph' \
  -require 'example.com/consumer TestGoDoc' \
  -require 'example.com/consumer TestCountDeprecated' \
  -require 'example.com/consumer TestMustFail' "$RUNNER_TEMP/consumer.json"
if [[ $code -ne 0 ]]; then
  echo "go test exited $code in consumer/."
  exit 1
fi
