#!/usr/bin/env bash
# watchdog-read.sh reads what the tag watchdog checks, from the repository, into
# RUNNER_TEMP/watchdog, as the tag-watchdog job of tag-watchdog.yml does: the tags, the releases,
# the runs of release.yml, and the runs of ci.yml on the commit of each v1 tag. For each published
# v2 release it downloads the module zip and records its SHA-256 and the attestations that
# gh attestation verify accepts for release.yml on master, or the error of the download or the
# verification. It reads:
#
#   GH_TOKEN      the token that reads the tags, the releases and the runs
#   REPOSITORY    the repository, as owner/name
#   RUNNER_TEMP   the directory for the outputs
#
# Exit codes: 0 when everything was read, and a release that could not be downloaded or verified
# is recorded for releasecheck; 1 when the tags list a v1 tag whose commit is not a commit hash; 2
# when the tags, the releases or the runs could not be read.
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
runs="repos/$REPOSITORY/actions/workflows"
api --paginate "$runs/release.yml/runs?per_page=100" >"$dir/release-runs.json"
echo '{"total_count": 0, "workflow_runs": []}' >"$dir/ci-runs.json"
jq -r '.[] | select(.name | startswith("v1.")) | .commit.sha' "$dir/tags.json" |
  sort -u >"$dir/v1-commits.txt"
while read -r sha; do
  if [[ ! $sha =~ ^[0-9a-f]{40}$ ]]; then
    echo "The tags list a v1 tag whose commit is \"$sha\", not a commit hash."
    exit 1
  fi
  api "$runs/ci.yml/runs?head_sha=$sha&event=push&per_page=100" >>"$dir/ci-runs.json"
done <"$dir/v1-commits.txt"
jq -r '.[] | select(.draft | not) | .tag_name | select(test("^v2\\.[0-9A-Za-z.-]+$"))' \
  "$dir/releases.json" | sort -u >"$dir/v2-releases.txt"
mkdir "$dir/zips"
: >"$dir/attestations.jsonl"
while read -r tag; do
  zip=$dir/zips/permit-golang-$tag.zip
  sum=''
  error=''
  echo null >"$dir/verified.json"
  if ! gh release download "$tag" --repo "$REPOSITORY" --pattern "${zip##*/}" \
    --dir "$dir/zips" </dev/null 2>"$dir/error.txt"; then
    error="gh release download failed: $(cat "$dir/error.txt")"
  else
    sum=$(sha256sum -- "$zip" | cut -d ' ' -f 1)
    if ! gh attestation verify "$zip" --repo "$REPOSITORY" \
      --signer-workflow "$REPOSITORY/.github/workflows/release.yml" \
      --source-ref refs/heads/master --format json </dev/null >"$dir/verified.json" \
      2>"$dir/error.txt"; then
      error="gh attestation verify failed: $(cat "$dir/error.txt")"
      echo null >"$dir/verified.json"
    fi
  fi
  jq -n --arg tag "$tag" --arg sum "$sum" --arg error "$error" \
    --slurpfile verified "$dir/verified.json" \
    '{tag: $tag, sha256: $sum, error: $error, verified: $verified[0]}' \
    >>"$dir/attestations.jsonl"
done <"$dir/v2-releases.txt"
jq -s . "$dir/attestations.jsonl" >"$dir/attestations.json"
