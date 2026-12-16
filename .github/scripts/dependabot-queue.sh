#!/usr/bin/env bash
# dependabot-queue.sh counts the open Dependabot pull requests and how many days the oldest has
# been open, for the security message (the security-notify job of scheduled.yml, which
# .github/scripts/security-slack.ts posts). It reads:
#
#   GH_TOKEN           a token with pull-requests: read
#   GITHUB_REPOSITORY  the repository, as owner/name
#   NOW                the time to count from, in seconds since the epoch, for the tests; the
#                      current time when it is not set
#
# It appends open and oldest_days, empty when none is open, to GITHUB_OUTPUT.
#
# Exit codes: 0 counted; 1 gh could not list the pull requests, or listed something else.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

if ! pulls=$(gh pr list --repo "$GITHUB_REPOSITORY" --app dependabot --state open \
  --limit 1000 --json createdAt); then
  echo "dependabot-queue: gh pr list could not list the open Dependabot pull requests of" \
    "$GITHUB_REPOSITORY"
  exit 1
fi
now=${NOW:-$(date -u +%s)}
if ! counts=$(jq -r --argjson now "$now" '
  if type != "array" then error("not a list") else . end
  | [length, (map(.createdAt | fromdateiso8601) | min
    | if . == null then "" else ($now - .) / 86400 | floor end)]
  | @tsv' <<<"$pulls"); then
  echo "dependabot-queue: gh pr list returned something other than a list of pull requests"
  exit 1
fi
IFS=$'\t' read -r open oldest_days <<<"$counts"
echo "dependabot-queue: $open open Dependabot pull requests; the oldest is" \
  "${oldest_days:-no} days old"
{
  echo "open=$open"
  echo "oldest_days=$oldest_days"
} >>"$GITHUB_OUTPUT"
