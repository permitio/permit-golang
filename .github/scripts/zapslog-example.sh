#!/usr/bin/env bash
# zapslog-example.sh builds and runs the zapslog example of WithLogger's documentation,
# internal/logging/testdata/zapslog_example.go.txt, in a module of its own under RUNNER_TEMP. The
# module requires zap and zap's exp package at the versions of ZAP_VERSION and ZAP_EXP_VERSION,
# and the SDK at SDK_VERSION, which the replace directive points at the checkout in
# GITHUB_WORKSPACE. The example plants a fake API key and fails when zap's JSON output holds it,
# or holds no marker. The setup downloads the modules from the module proxy; the example then runs
# with OFFLINE_PROXY, which refuses connections. It reads:
#
#   ZAP_VERSION, ZAP_EXP_VERSION, SDK_VERSION  the versions that the module requires
#   GITHUB_WORKSPACE                           the checkout, which the SDK is replaced with
#   OFFLINE_PROXY                              the proxy address that refuses connections
#   RUNNER_TEMP                                the directory for the module and the binary
#
# Exit codes: 0 when the example passed; 1 when it failed; 2 when it did not run: a setup command
# failed, such as a download.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

# run_setup runs one command of the setup; when it fails, the example did not run.
run_setup() {
  local code=0
  "$@" || code=$?
  if [[ $code -ne 0 ]]; then
    echo "zapslog-example: did not run: \"$*\" exited $code."
    exit 2
  fi
}

dir=$RUNNER_TEMP/zapslog-example
run_setup mkdir "$dir"
run_setup cp internal/logging/testdata/zapslog_example.go.txt "$dir/main.go"
run_setup go -C "$dir" mod init example.com/zapslogexample
run_setup go -C "$dir" mod edit \
  -require="github.com/permitio/permit-golang/v2@$SDK_VERSION" \
  -replace="github.com/permitio/permit-golang/v2=$GITHUB_WORKSPACE"
run_setup go -C "$dir" get "go.uber.org/zap@$ZAP_VERSION" "go.uber.org/zap/exp@$ZAP_EXP_VERSION"
run_setup go -C "$dir" mod tidy
run_setup go -C "$dir" build -o "$RUNNER_TEMP/zapslog-example-bin" .
HTTP_PROXY=$OFFLINE_PROXY HTTPS_PROXY=$OFFLINE_PROXY "$RUNNER_TEMP/zapslog-example-bin"
