#!/usr/bin/env bash
# newer-releases.sh finds, for each pinned version, a newer release that is at least 7 days old,
# for the security message: the security-notify job of scheduled.yml runs it, and
# .github/scripts/security-slack.ts posts its report. It needs the network, gh, curl and jq, and
# reads:
#
#   NEWER_RELEASES  the file to write the report to; required
#   GH_TOKEN        the token that gh reads the releases with
#   NOW             the time to check at, in seconds since 1970-01-01 UTC, instead of the
#                   clock's, for the tests
#
# The pins, each checked against the newest release that is at least 7 days (168 hours) old:
#
#   - go.mod's toolchain line and each Go release that a test leg of ci.yml pins (GO_1NN; the
#     minimum, GO_FLOOR, stays): the stable patches of its Go release, from go.dev/dl, with
#     their release dates from go.dev/doc/devel/release. A pin whose own release has no date
#     there is not checked, as the page may have changed.
#   - Each entry of tools/binaries.lock: the stable releases of its GitHub project. When GitHub
#     refuses the token because the IP allow list of the project's organization does not permit
#     the runner's address, the public releases are read once more with curl, without the
#     token, and the log says so. An entry whose url is not a GitHub release is not checked.
#   - engines.node of tools/slack-scripts/package.json: the releases of its Node major, from
#     nodejs.org/dist/index.json.
#
# The report is JSON: {"newer": [{"pin", "current", "version", "released"}], "unchecked":
# [<pin>]}, where released is a day, YYYY-MM-DD, and each version is in its pin's form. The log
# says why each unchecked pin was not checked. Everything is printed with workflow commands
# stopped. It reads the token, unsets it, and passes it to gh alone.
#
# Exit codes: 0 every pin was checked; 1 the report was written, but a pin was not checked; 2 no
# report was written: an argument was given, jq, gh or curl is missing, NEWER_RELEASES is not
# set, NOW is not a number, or the report could not be written.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
work=''
trap 'echo "::$token::"; if [[ -n $work ]]; then rm -rf -- "$work"; fi' EXIT

fail() {
  echo "newer-releases: $*"
  echo "newer-releases: DID NOT RUN"
  exit 2
}

[[ $# -eq 0 ]] || fail "usage: newer-releases.sh (it takes no arguments)"
for tool in jq gh curl; do
  command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed"
done
report=${NEWER_RELEASES:-}
[[ -n $report ]] || fail "NEWER_RELEASES is not set; set it to the file to write the report to"
[[ $report == /* ]] || report=$PWD/$report
now=${NOW:-$(date -u +%s)}
[[ $now =~ ^[0-9]+$ ]] || fail "NOW \"$now\" is not a number of seconds"
gh_token=${GH_TOKEN:-}
unset GH_TOKEN GITHUB_TOKEN
root=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd -- "$root"
work=$(mktemp -d "${TMPDIR:-/tmp}/newer-releases.XXXXXX") ||
  fail "creating a temporary directory failed"
: >"$work/newer"
: >"$work/unchecked"

# ver is a version's numbers, for comparing versions; ready is the time, in seconds, from which a
# release of a day, YYYY-MM-DD, is at least 7 days old.
defs='def ver: ltrimstr("v") | ltrimstr("go") | split(".") | map(try tonumber catch -1);
  def ready: strptime("%Y-%m-%d") | mktime + 7 * 86400;'

# fetch <url> <file> downloads a page.
fetch() {
  curl --disable --fail --silent --show-error --location --proto '=https' --max-time 60 \
    --output "$2" "$1"
}

# unchecked <pin> <why> records a pin that was not checked, and says why.
unchecked() {
  echo "newer-releases: $1 was not checked: $2"
  jq -n --arg pin "$1" '$pin' >>"$work/unchecked"
}

# adopt <pin> <current> <candidates> records the newest of the candidates, a JSON list of
# {version, released, ready}, that is newer than current and at least 7 days old, if any.
adopt() {
  local found
  if ! found=$(jq -c --argjson now "$now" --arg pin "$1" --arg current "$2" "$defs"'
    [.[] | select(.ready <= $now and (.version | ver) > ($current | ver))]
    | max_by(.version | ver) // empty | {pin: $pin, current: $current, version, released}' \
    "$3"); then
    unchecked "$1" "its releases could not be compared"
    return 0
  fi
  if [[ -n $found ]]; then
    echo "$found" >>"$work/newer"
    jq -r '"newer-releases: \(.pin): \(.version), released \(.released), is newer than " +
      "\(.current)"' <<<"$found"
  else
    echo "newer-releases: $1: $2 is the newest release that is at least 7 days old"
  fi
}

check_go() {
  local toolchain name current
  : >"$work/go-pins"
  toolchain=$(awk '$1 == "toolchain" { print $2; exit }' go.mod 2>/dev/null) || toolchain=''
  if [[ $toolchain =~ ^go1\.[0-9]+\.[0-9]+$ ]]; then
    printf '%s\t%s\n' "the toolchain line of go.mod" "$toolchain" >>"$work/go-pins"
  else
    unchecked "the toolchain line of go.mod" "go.mod has no toolchain line with a Go patch release"
  fi
  sed -nE 's|^ +(GO_1[0-9]+): "(1\.[0-9]+\.[0-9]+)"$|\1 in .github/workflows/ci.yml\t\2|p' \
    .github/workflows/ci.yml >"$work/legs" 2>/dev/null || : >"$work/legs"
  if [[ -s $work/legs ]]; then
    cat -- "$work/legs" >>"$work/go-pins"
  else
    unchecked "the Go releases of the test legs of .github/workflows/ci.yml" \
      "it pins no Go release for a test leg (GO_1NN)"
  fi
  [[ -s $work/go-pins ]] || return 0
  if ! fetch 'https://go.dev/dl/?mode=json&include=all' "$work/dl.json" ||
    ! fetch 'https://go.dev/doc/devel/release' "$work/release.html" ||
    ! jq -e 'type == "array"' "$work/dl.json" >/dev/null 2>&1; then
    while IFS=$'\t' read -r name current; do
      unchecked "$name" "go.dev/dl or go.dev/doc/devel/release could not be read"
    done <"$work/go-pins"
    return 0
  fi
  tr -s ' \t\r\n' ' ' <"$work/release.html" |
    grep -oE 'go1\.[0-9]+\.[0-9]+ \(released [0-9]{4}-[0-9]{2}-[0-9]{2}\)' |
    jq -R 'capture("^(?<version>[^ ]+) \\(released (?<date>[^)]+)\\)$")' |
    jq -s 'map({(.version): .date}) | add // {}' >"$work/dates.json" ||
    echo '{}' >"$work/dates.json"
  while IFS=$'\t' read -r name current; do
    if ! jq -e --arg version "go${current#go}" 'has($version)' "$work/dates.json" >/dev/null; then
      unchecked "$name" "go.dev/doc/devel/release has no release date for go${current#go}"
      continue
    fi
    # The candidates are the stable patches of the pin's Go release, in the pin's form.
    if ! jq --slurpfile dates "$work/dates.json" --arg current "$current" "$defs"'
      ($current | ltrimstr("go") | sub("\\.[0-9]+$"; "")) as $series
      | [.[] | select(.stable == true) | .version | select(startswith("go" + $series + "."))
        | select($dates[0][.] != null)
        | {version: (if $current | startswith("go") then . else ltrimstr("go") end),
          released: $dates[0][.], ready: ($dates[0][.] | ready)}]' \
      "$work/dl.json" >"$work/candidates.json"; then
      unchecked "$name" "go.dev/dl returned something other than a list of releases"
      continue
    fi
    adopt "$name" "$current" "$work/candidates.json"
  done <"$work/go-pins"
}

# releases <project> reads the stable releases of a GitHub project into releases.json.
releases() {
  local path="repos/$1/releases?per_page=30"
  if GH_TOKEN=$gh_token gh api "$path" >"$work/releases.json" 2>"$work/api-error"; then
    return 0
  fi
  # Only this refusal is read again without the token: such reads share the rate limit of the
  # runner's address. The read uses curl, not gh: without GH_TOKEN, gh would use any
  # credentials it has stored.
  cat -- "$work/api-error"
  grep -qE 'IP allow list enabled.*\(HTTP 403\)$' "$work/api-error" || return 1
  echo "newer-releases: GitHub refused the token for $1, whose organization has an IP allow" \
    "list; reading its public releases without the token"
  curl --disable --fail --silent --show-error --location --proto '=https' --max-time 60 \
    --header 'Accept: application/vnd.github+json' --output "$work/releases.json" \
    "https://api.github.com/$path"
}

check_binaries() {
  local name version url pin
  local project_re='^https://github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/releases/download/'
  awk '/^\[/ { if (name != "") print name, version, url; name = substr($0, 2, length($0) - 2)
      version = ""; url = ""; next }
    /^version[[:space:]]*=/ { sub(/^version[[:space:]]*=[[:space:]]*/, ""); version = $0 }
    /^url[[:space:]]*=/ { sub(/^url[[:space:]]*=[[:space:]]*/, ""); url = $0 }
    END { if (name != "") print name, version, url }' tools/binaries.lock >"$work/lock" \
    2>/dev/null || : >"$work/lock"
  if [[ ! -s $work/lock ]]; then
    unchecked "tools/binaries.lock" "it has no entries"
    return 0
  fi
  while read -r name version url; do
    pin="$name in tools/binaries.lock"
    if [[ ! $url =~ $project_re ]]; then
      unchecked "$pin" "its url is not a GitHub release, so check it by hand"
      continue
    fi
    if ! releases "${BASH_REMATCH[1]}"; then
      unchecked "$pin" "its releases could not be read"
      continue
    fi
    if ! jq '[.[] | select(.draft == false and .prerelease == false and .published_at != null)
      | {version: (.tag_name | ltrimstr("v")), released: .published_at[0:10],
        ready: ((.published_at | fromdateiso8601) + 7 * 86400)}]' \
      "$work/releases.json" >"$work/candidates.json" 2>/dev/null; then
      unchecked "$pin" "GitHub returned something other than a list of releases"
      continue
    fi
    adopt "$pin" "$version" "$work/candidates.json"
  done <"$work/lock"
}

check_node() {
  local current major pin='node in tools/slack-scripts/package.json'
  current=$(jq -r '.engines.node' tools/slack-scripts/package.json 2>/dev/null) || current=''
  if [[ ! $current =~ ^([0-9]+)\.[0-9]+\.[0-9]+$ ]]; then
    unchecked "$pin" "engines.node is not a Node version as major.minor.patch"
    return 0
  fi
  major=${BASH_REMATCH[1]}
  if ! fetch 'https://nodejs.org/dist/index.json' "$work/node.json"; then
    unchecked "$pin" "nodejs.org/dist/index.json could not be read"
    return 0
  fi
  if ! jq --arg major "v$major." "$defs"'[.[] | select(.version | startswith($major))
    | {version: (.version | ltrimstr("v")), released: .date, ready: (.date | ready)}]' \
    "$work/node.json" >"$work/candidates.json" 2>/dev/null; then
    unchecked "$pin" "nodejs.org returned something other than a list of releases"
    return 0
  fi
  adopt "$pin" "$current" "$work/candidates.json"
}

check_go
check_binaries
check_node
jq -n --slurpfile newer "$work/newer" --slurpfile unchecked "$work/unchecked" \
  '{newer: $newer, unchecked: $unchecked}' >"$report" ||
  fail "writing the report to $report failed"
missed=$(jq '.unchecked | length' "$report")
echo "newer-releases: $(jq '.newer | length' "$report") newer releases; $missed pins not checked"
if [[ $missed -gt 0 ]]; then
  exit 1
fi
