#!/usr/bin/env bash
# test-leg.sh runs one leg of the test job of ci.yml from the repository root: the tests of both
# modules, the end-to-end dry run of tools/e2e, the dry run of the upgrade test of tools/upgrade
# and the tests of the migration skill's module, which checkgotest checks; then the time of the
# tests of tools/scripts, and the benchmarks of the root package. It reads:
#
#   GO_VERSION            the exact Go release that the leg runs, such as 1.27.2
#   DEPS                  floor, or ceiling: a ceiling leg first moves every dependency to its
#                         newest version in the runner's copy
#   OFFLINE_PROXY         the proxy address that refuses connections, which the tests run with
#   SCRIPTS_TEST_SECONDS  the most seconds that the tests of tools/scripts may take
#   RUNNER_TEMP           the directory for the test outputs and the checkgotest binary
#
# Exit codes: 0 when every test passed, checkgotest accepted the tests, and the tests of
# tools/scripts took at most SCRIPTS_TEST_SECONDS; 1 when a test failed or the tests of
# tools/scripts took too long; 2 when the leg did not run: go is not the release the leg wants,
# or the time of the tests of tools/scripts is not reported. A checkgotest failure exits with its
# own code: 1 for a test that failed or was skipped, 2 for a required test that did not run.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

have=$(go env GOVERSION)
echo "Go: $have, dependencies: $DEPS"
if [[ $have != "go$GO_VERSION" ]]; then
  echo "This leg must run go$GO_VERSION, but go env GOVERSION is $have."
  exit 2
fi
if [[ $DEPS == ceiling ]]; then
  go get -u -t ./...
  go mod tidy
  go -C tools mod tidy
  go -C tools/upgrade mod tidy
  git diff --stat
fi
go mod download
go -C tools mod download
go -C tools/upgrade mod download
.github/scripts/fetch-tool.sh gitleaks
go -C tools build -o "$RUNNER_TEMP/checkgotest" ./cmd/checkgotest
export HTTP_PROXY=$OFFLINE_PROXY HTTPS_PROXY=$OFFLINE_PROXY
root=0 tools=0 e2e=0 upgrade=0 skill=0
go test -race -shuffle=on -count=1 -json ./... >"$RUNNER_TEMP/root.json" || root=$?
go -C tools test -race -shuffle=on -count=1 -json ./... >"$RUNNER_TEMP/tools.json" || tools=$?
go -C tools test -race -shuffle=on -count=1 -json -tags e2e ./e2e -args -e2e.dryrun \
  >"$RUNNER_TEMP/e2e.json" || e2e=$?
go -C tools/upgrade test -race -shuffle=on -count=1 -json ./... -args -upgrade.dryrun \
  >"$RUNNER_TEMP/upgrade.json" || upgrade=$?
go -C skills/permit-golang-v2-migration test -race -shuffle=on -count=1 -json ./... \
  >"$RUNNER_TEMP/skill.json" || skill=$?
"$RUNNER_TEMP/checkgotest" -require-file .github/required-tests.txt \
  -allow-skips .github/allowed-skips.txt \
  "$RUNNER_TEMP/root.json" "$RUNNER_TEMP/tools.json" "$RUNNER_TEMP/e2e.json" \
  "$RUNNER_TEMP/upgrade.json" "$RUNNER_TEMP/skill.json"
"$RUNNER_TEMP/checkgotest" -require-file tools/upgrade/required.txt \
  "$RUNNER_TEMP/upgrade.json"
if [[ $root -ne 0 || $tools -ne 0 || $e2e -ne 0 || $upgrade -ne 0 || $skill -ne 0 ]]; then
  echo "go test exited $root in the root module, $tools in tools/, $e2e in the" \
    "end-to-end dry run, $upgrade in the dry run of the upgrade test and $skill in" \
    "skills/permit-golang-v2-migration."
  exit 1
fi
scripts=$(jq -r 'select(.Action == "pass" and .Test == null and
  .Package == "github.com/permitio/permit-golang/v2/tools/scripts") | .Elapsed' \
  "$RUNNER_TEMP/tools.json")
if ! [[ $scripts =~ ^[0-9]+([.][0-9]+)?$ ]]; then
  echo "go test reported no single time for the tests of tools/scripts: '$scripts'."
  exit 2
fi
echo "The tests of tools/scripts took ${scripts}s, of at most ${SCRIPTS_TEST_SECONDS}s."
awk -v took="$scripts" -v most="$SCRIPTS_TEST_SECONDS" \
  'BEGIN { exit !(took + 0 <= most + 0) }' || {
  echo "The tests of tools/scripts took longer than $SCRIPTS_TEST_SECONDS seconds: run" \
    "them in parallel, and link the scripts and stubs that they run, as linkScripts" \
    "in tools/scripts/run_test.go says."
  exit 1
}
go test -count=1 -run '^$' -bench . -benchtime 100x .
