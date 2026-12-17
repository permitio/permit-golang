#!/usr/bin/env bash
# release-github.sh <tag> <sha> <notes> <dir> drafts the GitHub release of a v2 version, as the
# release workflow (.github/workflows/release.yml) runs it once its checks passed. An admin
# publishes the draft, as Releases in CONTRIBUTING.md says.
#
# It creates a draft release of <tag> at the commit <sha>, titled <tag>, with the notes in the file
# <notes>, as a prerelease when <tag> is a release candidate, one that ends in -rc.<n>, and with
# every file of the directory <dir> as an asset; <dir> holds SHA256SUMS. A draft creates no tag, so
# nothing is published yet, and its assets can be checked before publishing locks them, as an
# immutable release does. It fails when a release of <tag> exists. Then it checks the release that
# it created: it is a draft, its target is <sha>, it is a prerelease exactly when <tag> is a
# release candidate, and it has every file of <dir>.
#
# It runs gh, which reads its token from GH_TOKEN: in the workflow, a GITHUB_TOKEN with contents:
# write. What gh prints is printed with workflow commands stopped.
#
# Exit codes: 0 when the release was drafted; 1 when a check fails, such as a draft of a release
# candidate that is not a prerelease, or a release of <tag> exists already; 2 when the script did
# not run: the arguments are wrong, gh or jq is missing, or a gh command fails.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

fail() {
  echo "release-github: $*"
  echo "release-github: DID NOT RUN"
  exit 2
}

reject() {
  echo "release-github: FAIL: $*"
  echo "release-github: FAIL"
  exit 1
}

[[ $# -eq 4 ]] || fail "usage: release-github.sh <tag> <sha> <notes> <dir>"
tag=$1
sha=$2
notes=$3
dir=$4
tag_re='^v2\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.[1-9][0-9]*)?$'
[[ $tag =~ $tag_re ]] ||
  fail "the tag \"$tag\" is not a v2 release tag, v2.<minor>.<patch> or v2.<minor>.<patch>-rc.<n>"
candidate=false
if [[ -n ${BASH_REMATCH[3]} ]]; then
  candidate=true
fi
[[ $sha =~ ^[0-9a-f]{40}$ ]] || fail "\"$sha\" is not a full commit hash"
for tool in gh jq; do
  command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed"
done

[[ -f $notes ]] || fail "the notes $notes are not a file"
[[ -f $dir/SHA256SUMS ]] || fail "$dir holds no SHA256SUMS"

if gh release view "$tag" --json tagName >/dev/null 2>&1; then
  reject "a release of $tag exists already: a version is published once; delete a draft that" \
    "a failed run left, and run the workflow again"
fi
# In byte order, whatever the locale.
LC_ALL=C
assets=("$dir"/*)
args=(release create "$tag" --draft --target "$sha" --title "$tag" --notes-file "$notes")
if [[ $candidate == true ]]; then
  args+=(--prerelease)
fi
gh "${args[@]}" "${assets[@]}" || fail "gh release create $tag failed"

json=$(gh release view "$tag" --json isDraft,isPrerelease,targetCommitish,assets) ||
  fail "gh release view $tag failed after the draft was created"
# field <name> prints a field of the release's JSON.
field() {
  jq -r --arg name "$1" '.[$name] | tostring' <<<"$json"
}
[[ $(field isDraft) == true ]] || reject "the release of $tag is not a draft"
target=$(field targetCommitish)
[[ $target == "$sha" ]] || reject "the draft of $tag targets $target, not $sha"
[[ $(field isPrerelease) == "$candidate" ]] ||
  reject "the draft of $tag must be a prerelease exactly when the tag is a release candidate;" \
    "$tag is one: $candidate, and the draft is a prerelease: $(field isPrerelease)"
for asset in "${assets[@]}"; do
  jq -e --arg name "${asset##*/}" 'any(.assets[]; .name == $name)' <<<"$json" >/dev/null ||
    reject "the draft of $tag has no asset ${asset##*/}"
done
echo "release-github: drafted $tag at $sha with ${#assets[@]} assets"
