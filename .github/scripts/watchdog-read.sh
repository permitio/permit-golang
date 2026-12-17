#!/usr/bin/env bash
# watchdog-read.sh reads what the tag watchdog checks, from the repository, into
# RUNNER_TEMP/watchdog, as the tag-watchdog job of tag-watchdog.yml does: the tags, the releases,
# the runs of ci.yml for a push of the commit of each v1 and v2 tag, and the commits of master, from
# the full clone that it runs in. It reads:
#
#   GH_TOKEN      the token that reads the tags, the releases and the runs
#   REPOSITORY    the repository, as owner/name
#   RUNNER_TEMP   the directory for the outputs
#
# Exit codes: 0 when everything was read; 1 when the tags list a v1 or v2 tag whose commit is not a
# commit hash; 2 when the tags, the releases, the runs or the commits of master could not be read.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

# api runs gh api with its arguments, and its stdout is a file; a failure means that GitHub's data
# could not be read, which the message on stderr says.
api() {
  gh api "$@" || {
    echo "watchdog-read: gh api $* failed, so the tags, the releases or the runs were not read." >&2
    exit 2
  }
}

dir=$RUNNER_TEMP/watchdog
mkdir "$dir"
api --paginate "repos/$REPOSITORY/tags?per_page=100" >"$dir/tags.json"
api --paginate "repos/$REPOSITORY/releases?per_page=100" >"$dir/releases.json"
git rev-list origin/master >"$dir/master.txt" || {
  echo "watchdog-read: git rev-list failed, so the commits of master were not read." >&2
  exit 2
}
echo '{"total_count": 0, "workflow_runs": []}' >"$dir/ci-runs.json"
jq -r '.[] | select(.name | test("^v[12][.]")) | .commit.sha' "$dir/tags.json" |
  sort -u >"$dir/commits.txt"
runs="repos/$REPOSITORY/actions/workflows/ci.yml/runs"
while read -r sha; do
  if [[ ! $sha =~ ^[0-9a-f]{40}$ ]]; then
    echo "The tags list a v1 or v2 tag whose commit is \"$sha\", not a commit hash."
    exit 1
  fi
  api "$runs?head_sha=$sha&event=push&per_page=100" >>"$dir/ci-runs.json"
done <"$dir/commits.txt"
