#!/usr/bin/env bash
# trivy.sh <block|report> <module directory> [<findings file>] scans the go.mod in the directory
# with the Trivy release that tools/binaries.lock pins, which .github/scripts/fetch-tool.sh trivy
# installs as bin/trivy, and prints every vulnerability Trivy reports. With block, a vulnerability
# of HIGH or CRITICAL severity that has a fixed version fails the scan; with report, none does.
# Lower and UNKNOWN severities are printed and never fail: vulnscan (tools/cmd/vulnscan) fails on
# every vulnerability govulncheck finds in the modules a build uses, whatever its severity.
#
# With a findings file, it also writes each vulnerability there as a JSON line in the format
# secreport (tools/cmd/secreport) reads: its ID, package, installed and fixed versions, severity
# in lowercase (empty for UNKNOWN) and Trivy's https link for it. A value longer than secreport
# accepts is cut, and a link it would reject is left out. The file is written only when the scan
# counts.
#
# trivy.sh sbom <module directory> <SBOM file> writes the CycloneDX SBOM that Trivy makes of the
# go.mod in the directory to the SBOM file, with no vulnerabilities in it; the release workflow
# attaches it to a release and attests it. Trivy reads a copy of go.mod, alone in a directory of
# its own, as go.mod, so that the SBOM names no path of the machine. The SBOM must have the
# bomFormat CycloneDX, a specVersion and a serialNumber, which actions/attest requires. The file
# is written only when the SBOM counts.
#
# Trivy reads go.mod as it is: it lists the module itself and one package for each module a
# require directive names, except a module that a replace directive points at a local directory,
# for every version or for the version go.mod requires. The scan counts only when Trivy lists
# exactly as many packages, besides the module itself, as go.mod has require directives (go mod
# edit -json), not counting the ones replaced by a local directory. A report without results,
# which Trivy writes as "Results": null or leaves out, counts only when that count is 0. The SBOM
# counts only when its library components, besides the module itself, are that many. Trivy runs
# in an empty directory with every setting on its command line, so no trivy.yaml, .trivyignore or
# TRIVY_ environment variable can change the scan or the SBOM.
#
# Exit codes: 0 when nothing fails the scan, or the SBOM is written; 1 when block finds a HIGH or
# CRITICAL vulnerability with a fixed version; 2 when the scan or the SBOM did not run: the
# arguments are wrong, the directory has no go.mod, jq is missing, bin/trivy is missing or is not
# the version the lock pins, go mod edit or Trivy failed, Trivy's output is not a JSON report or
# a CycloneDX SBOM, its package count is not the number of requirements, or the findings file or
# the SBOM file cannot be written.
set -euo pipefail

fail() {
  echo "trivy: $*"
  echo "trivy: DID NOT RUN"
  exit 2
}

usage="usage: trivy.sh <block|report> <module directory> [<findings file>], or trivy.sh sbom"
usage+=" <module directory> <SBOM file>"
[[ $# -eq 2 || $# -eq 3 ]] || fail "$usage"
policy=$1
dir=$2
findings=${3:-}
[[ $policy == block || $policy == report || $policy == sbom ]] ||
  fail "the mode \"$policy\" is not block, report or sbom"
[[ $policy != sbom || -n $findings ]] || fail "$usage"
[[ -f $dir/go.mod ]] || fail "$dir has no go.mod"
command -v jq >/dev/null 2>&1 || fail "jq is not installed, so Trivy's report cannot be read"
gomod=$(CDPATH='' cd -- "$dir" && pwd)/go.mod
root=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)

# The version line is read the way fetch-tool.sh reads it: spaces around = are optional.
want=$(awk '/^\[/ { entry = ($0 == "[trivy]"); next }
  entry && /^version[[:space:]]*=/ {
    sub(/^version[[:space:]]*=[[:space:]]*/, ""); sub(/[[:space:]]+$/, ""); print; exit
  }' "$root/tools/binaries.lock") || fail "reading tools/binaries.lock failed"
[[ -n $want ]] || fail "tools/binaries.lock has no version for trivy"
bin=$root/bin/trivy
[[ -x $bin ]] || fail "bin/trivy is missing; install it with .github/scripts/fetch-tool.sh trivy"
have=$("$bin" --version 2>/dev/null) || fail "bin/trivy --version failed"
have=${have%%$'\n'*}
[[ $have == "Version: $want" ]] || fail "bin/trivy reports \"$have\", want version $want from" \
  "tools/binaries.lock; install it with .github/scripts/fetch-tool.sh trivy"

modfile=$(go -C "$dir" mod edit -json) || fail "go mod edit -json could not read $dir/go.mod"
requires=$(jq '.Require // [] | length' <<<"$modfile") ||
  fail "jq could not read the go mod edit -json output for $dir/go.mod"
# A replace directive without a new version points at a local directory.
replaced=$(jq '[.Replace // [] | .[] | select((.New.Version // "") == "") | .Old] as $local
  | [.Require // [] | .[] | . as $required | select(any($local[]; .Path == $required.Path
      and ((.Version // "") == "" or .Version == $required.Version)))]
  | length' <<<"$modfile") ||
  fail "jq could not read the go mod edit -json output for $dir/go.mod"
expected=$((requires - replaced))
note=""
if [[ $replaced -gt 0 ]]; then
  note=", $replaced of them replaced by a local directory, which Trivy leaves out"
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/trivy.XXXXXX") || fail "creating a temporary directory failed"
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/empty"
for var in $(compgen -e); do
  [[ $var != TRIVY_* ]] || unset "$var"
done

if [[ $policy == sbom ]]; then
  mkdir "$work/module"
  cp -- "$gomod" "$work/module/go.mod" || fail "copying $dir/go.mod failed"
  code=0
  (cd "$work/module" && "$bin" fs --format cyclonedx --config '' --ignorefile '' \
    --skip-version-check --disable-telemetry --no-progress go.mod) >"$work/sbom.json" \
    2>"$work/log" || code=$?
  if [[ $code -ne 0 ]]; then
    cat -- "$work/log"
    fail "Trivy exited $code"
  fi
  jq -e '.bomFormat == "CycloneDX" and (.specVersion | type == "string")
    and (.serialNumber | type == "string")' "$work/sbom.json" >/dev/null 2>&1 ||
    fail "Trivy's output is not a CycloneDX SBOM"
  module=$(jq -r '.Module.Path' <<<"$modfile")
  packages=$(jq --arg module "$module" '[.components // [] | .[]
    | select(.type == "library" and .name != $module)] | length' "$work/sbom.json")
  [[ $packages -eq $expected ]] || fail "Trivy listed $packages packages in the SBOM of" \
    "$dir/go.mod, which has $requires require directives$note"
  sbom=$findings
  cat -- "$work/sbom.json" >"$sbom" || fail "writing the SBOM to $sbom failed"
  echo "trivy: $dir/go.mod: Trivy $want; CycloneDX SBOM, packages: $packages, require" \
    "directives: $requires$note"
  echo "trivy: PASS"
  exit 0
fi

code=0
(cd "$work/empty" && "$bin" fs --scanners vuln --list-all-pkgs --format json --exit-code 0 \
  --config '' --ignorefile '' --skip-version-check --disable-telemetry --no-progress \
  "$gomod") >"$work/report.json" 2>"$work/log" || code=$?
if [[ $code -ne 0 ]]; then
  cat -- "$work/log"
  fail "Trivy exited $code"
fi
jq -e '.SchemaVersion == 2 and has("ArtifactType")' "$work/report.json" >/dev/null 2>&1 ||
  fail "Trivy's output is not a JSON report"

results=$(jq '.Results // [] | length' "$work/report.json")
[[ $results -le 1 ]] || fail "Trivy reported $results targets for one go.mod"
packages=$(jq '[.Results // [] | .[].Packages // [] | .[] | select(.Relationship != "root")]
  | length' "$work/report.json")
if [[ $results -eq 0 && $expected -gt 0 ]]; then
  fail "Trivy reported no results for $dir/go.mod, which has $requires require directives$note"
fi
[[ $packages -eq $expected ]] || fail "Trivy listed $packages packages for $dir/go.mod, which" \
  "has $requires require directives$note"

# Each vulnerability, the ones that fail the scan with block first, then the counts.
vulns='def fixable: (.Severity == "HIGH" or .Severity == "CRITICAL") and .FixedVersion != "";
  [.Results // [] | .[].Vulnerabilities // [] | .[] | .FixedVersion //= ""]'
jq -r --arg policy "$policy" "$vulns"'
  | def ids: .VulnerabilityID + (.VendorIDs // [] | if . == [] then "" else
      " (" + join(", ") + ")" end);
    def verdict: if fixable and $policy == "block" then "FAIL" else "reported only" end;
    def fix: if .FixedVersion == "" then "no fixed version" else "fixed in " + .FixedVersion end;
    sort_by((if fixable then 0 else 1 end), .VulnerabilityID) | .[]
  | "\n" + ids + "  " + verdict + ", " + .Severity + ", " + fix
    + "\n    " + .PkgName + " " + .InstalledVersion
    + (.Title // "" | if . == "" then "" else "\n    " + gsub("[\r\n]+"; " ") end)
' "$work/report.json"
fixable=$(jq "$vulns"' | map(select(fixable)) | length' "$work/report.json")
total=$(jq "$vulns"' | length' "$work/report.json")
if [[ -n $findings ]]; then
  # clip($n) turns each control character into a space and cuts a value to at most $n bytes, the
  # last three of them "..."; link drops a URL that is not an https link secreport accepts or is
  # longer than 300 bytes. So a long or odd value never makes the findings invalid.
  # shellcheck disable=SC2016 # $n is a jq variable
  fit='def clip($n): gsub("\\p{Cc}"; " ") | if utf8bytelength <= $n then .
      else .[0:$n] | until(utf8bytelength <= $n - 3; .[0:-1]) + "..." end;
    def link: if test("^https://[^\\s<>|()\\[\\]\"]+$") and utf8bytelength <= 300 then .
      else "" end;'
  jq -c "$fit$vulns"' | .[] | {id: .VulnerabilityID, package: (.PkgName | clip(200)),
    version: (.InstalledVersion // "" | clip(200)), fix: (.FixedVersion | clip(200)),
    severity: (.Severity // "" | ascii_downcase | if . == "unknown" then "" else . end),
    url: (.PrimaryURL // "" | link)}' \
    "$work/report.json" >"$findings" || fail "writing the findings to $findings failed"
fi

echo
echo "trivy: $dir/go.mod: Trivy $want; packages: $packages, require directives: $requires$note"
echo "trivy: HIGH or CRITICAL with a fixed version: $fixable, other vulnerabilities:" \
  "$((total - fixable)) ($policy)"
if [[ $policy == block && $fixable -gt 0 ]]; then
  echo "trivy: FAIL"
  exit 1
fi
echo "trivy: PASS"
