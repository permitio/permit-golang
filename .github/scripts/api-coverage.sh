#!/usr/bin/env bash
# api-coverage.sh records the requests that the tests send to the mockpermit servers, and that
# the end-to-end dry run of TestCloud sends, from the repository root, and checks them against
# tools/specs/coverage.yaml with tools/cmd/apicoverage, as the api-coverage job of ci.yml does.
# The root package's tests run with PERMIT_API_COVERAGE_RECORD set, and apicoverage writes its
# report to the job summary. It reads:
#
#   OFFLINE_PROXY         the proxy address that refuses connections, which the tests run with
#   RUNNER_TEMP           the directory for the records and the apicoverage binary
#   GITHUB_STEP_SUMMARY   the file that the job summary is written to
#
# The script exits with the code of the first command that fails. apicoverage exits 0 when the
# records are complete and every decision of coverage.yaml holds, 1 when a decision does not
# hold, and 2 when a record is incomplete or an input is malformed. go test exits 1 when a test
# failed.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

go mod download
go -C tools mod download
go -C tools build -o "$RUNNER_TEMP/apicoverage" ./cmd/apicoverage
export HTTP_PROXY=$OFFLINE_PROXY HTTPS_PROXY=$OFFLINE_PROXY
record=$RUNNER_TEMP/api-coverage.jsonl
PERMIT_API_COVERAGE_RECORD=$record go test -count=1 -shuffle=on .
dryrun=$RUNNER_TEMP/e2e-dryrun.jsonl
go -C tools test -count=1 -tags e2e -run '^TestCloud$' ./e2e -args -e2e.dryrun \
  -e2e.record "$dryrun"
"$RUNNER_TEMP/apicoverage" -advisory tools/e2e/advisory.txt \
  -summary "$GITHUB_STEP_SUMMARY" "$record" "$dryrun"
