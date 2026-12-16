#!/usr/bin/env bash
# ci-aggregate.sh decides the result of the CI job, the check the ruleset requires, from the
# results of the jobs it needs. The CI job in .github/workflows/ci.yml runs it with:
#   NEEDS              toJSON(needs): the id and result of each job CI needs
#   EXPECTED_JOBS      the number of jobs CI needs
#   EVENT              github.event_name; in a run that release.yml calls, the caller's event
#   INPUT_MODE         inputs.mode: release in a run that release.yml calls, empty in any other
#   HEAD_REPOSITORY    on a pull request, the repository of its branch; empty when it is deleted
#   REPOSITORY         github.repository
#   ACTOR              github.actor
#   FIRST_STAGE_JOBS   the jobs that check formatting, linting and secrets (space separated),
#                      which every other job waits for
#   PULL_REQUEST_JOBS  the jobs that run on pull requests only
#   E2E_JOBS           the live tests, the jobs that need the API key
#   ADVISORY_JOBS      the jobs that may fail or be cancelled without failing CI
#
# The run's mode is release, pull_request, push, or manual for a run that a maintainer started.
# Every mode selects every job, but a job in PULL_REQUEST_JOBS is selected in mode pull_request
# only. A job the mode does not select may be skipped. Every other result than success fails CI,
# except that a job in ADVISORY_JOBS may fail or be cancelled; that is printed as a warning. When
# a job of the first stage does not succeed, GitHub skips the jobs that wait for it, and the error
# names them apart from it.
#
# GitHub gives no secret to a pull request from a fork or to a run that Dependabot started, so the
# workflow skips E2E_JOBS there. CI then fails in any case, and its error says why and what a
# maintainer does, so that no pull request passes without the live tests.
#
# Exit codes: 0 when every needed job succeeded or was not selected; 1 when a job failed, was
# cancelled, or was skipped in a run that selects it; 2 when the check did not run: the script
# was given arguments, jq is not installed, NEEDS is not a JSON object of job results or does not
# hold EXPECTED_JOBS of them, a list names a job CI does not need, REPOSITORY is not set on a pull
# request, or the mode or event is not one CI knows.
set -euo pipefail

fail() {
  echo "::error title=CI::$*"
  exit 2
}

# contains <list> <word> succeeds when the space-separated list holds the word.
contains() {
  [[ " $1 " == *" $2 "* ]]
}

[[ $# -eq 0 ]] || fail "usage: ci-aggregate.sh (it takes no arguments)"
command -v jq >/dev/null 2>&1 || fail "jq is not installed, so the job results cannot be read"

expected=${EXPECTED_JOBS:-}
[[ $expected =~ ^[1-9][0-9]*$ ]] || fail "EXPECTED_JOBS \"$expected\" is not a positive number"
event=${EVENT:-}
input_mode=${INPUT_MODE:-}
head_repository=${HEAD_REPOSITORY:-}
repository=${REPOSITORY:-}
actor=${ACTOR:-}
first_stage_jobs=${FIRST_STAGE_JOBS:-}
pull_request_jobs=${PULL_REQUEST_JOBS:-}
e2e_jobs=${E2E_JOBS:-}
advisory_jobs=${ADVISORY_JOBS:-}

if [[ -n $input_mode ]]; then
  # A mode that is not a plain word is not printed, so it cannot issue a workflow command.
  [[ $input_mode =~ ^[a-z0-9_-]+$ ]] ||
    fail "the mode input is not release, the one mode that a call passes"
  [[ $input_mode == release ]] ||
    fail "the mode \"$input_mode\" is not release, the one mode that a call passes"
  mode=$input_mode
else
  case $event in
  pull_request | push) mode=$event ;;
  workflow_dispatch) mode=manual ;;
  *) fail "CI does not run on the event \"$event\"" ;;
  esac
fi

# no_key is why the run gets no API key, with what a maintainer does; empty when it gets the key.
no_key=''
if [[ $mode == pull_request ]]; then
  [[ -n $repository ]] ||
    fail "REPOSITORY is not set, so whether the run gets the API key is not known"
  if [[ $head_repository != "$repository" ]]; then
    no_key="a pull request from a fork gets no API key. A maintainer cherry-picks its commits"
    no_key+=" onto a branch of this repository and opens a pull request from it."
  elif [[ $actor == 'dependabot[bot]' ]]; then
    no_key="a run that Dependabot starts gets no API key. A maintainer reviews the update and"
    no_key+=" pushes a commit to its branch, an empty one will do: the run of that push gets the"
    no_key+=" key."
  fi
fi

if ! results=$(jq -r 'if type == "object" then to_entries[] | "\(.key)\t\(.value.result)"
  else error("not an object") end' <<<"${NEEDS:-}" 2>/dev/null); then
  fail "NEEDS is not a JSON object of job results"
fi

jobs=''
count=0
while IFS=$'\t' read -r job result; do
  [[ -n $job ]] || continue
  [[ $job =~ ^[A-Za-z0-9_-]+$ ]] ||
    fail "NEEDS has a job id with characters other than letters, digits, - and _"
  jobs+=" $job"
  count=$((count + 1))
done <<<"$results"
[[ $count -eq $expected ]] ||
  fail "$count job results, but EXPECTED_JOBS is $expected; CI did not check every job"

# check_needed <list name> <jobs> fails when the list names a job CI does not need.
check_needed() {
  local job
  for job in $2; do
    contains "$jobs" "$job" || fail "$1 names $job, which CI does not need"
  done
}
check_needed FIRST_STAGE_JOBS "$first_stage_jobs"
check_needed PULL_REQUEST_JOBS "$pull_request_jobs"
check_needed E2E_JOBS "$e2e_jobs"
check_needed ADVISORY_JOBS "$advisory_jobs"

# selected <job> succeeds when the run's mode selects the job.
selected() {
  [[ $mode == pull_request ]] || ! contains "$pull_request_jobs" "$1"
}

# stopped is true when a job of the first stage did not succeed, so that GitHub skipped the jobs
# that wait for it.
stopped=false
while IFS=$'\t' read -r job result; do
  if contains "$first_stage_jobs" "$job" && [[ $result != success ]]; then
    stopped=true
  fi
done <<<"$results"

problems=''
waiting=''
not_live=false
notices=''
warnings=''
while IFS=$'\t' read -r job result; do
  [[ -n $job ]] || continue
  case $result in
  success) ;;
  skipped)
    if ! selected "$job"; then
      notices+="$job was not selected in mode $mode"$'\n'
    elif [[ -n $no_key ]] && contains "$e2e_jobs" "$job"; then
      not_live=true
    elif $stopped && ! contains "$first_stage_jobs" "$job"; then
      waiting+=", $job"
    else
      problems+=", $job skipped, although mode $mode selects it"
    fi
    ;;
  failure | cancelled)
    if contains "$advisory_jobs" "$job"; then
      warnings+="$job $result; it is advisory, so CI does not fail"$'\n'
    else
      problems+=", $job $result"
    fi
    ;;
  *) fail "job $job has the result \"$result\", which CI does not know" ;;
  esac
done <<<"$results"

# The results are printed with workflow commands stopped; the lines after them are commands.
token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
printf '%s\n' "${results//$'\t'/ }"
echo "::$token::"
echo "ci-aggregate: mode $mode: $count job results"
while IFS= read -r line; do
  [[ -z $line ]] || echo "::notice title=CI::$line"
done <<<"$notices"
while IFS= read -r line; do
  [[ -z $line ]] || echo "::warning title=CI::$line"
done <<<"$warnings"
if [[ -n $waiting ]]; then
  problems+="; jobs that did not run, as they wait for the first stage: ${waiting#, }"
fi
if [[ -n $problems ]]; then
  echo "::error title=CI::Jobs that did not succeed in mode $mode: ${problems#, }"
fi
if $not_live; then
  echo "::error title=CI::The live tests did not run, as $no_key"
fi
if [[ -n $problems ]] || $not_live; then
  exit 1
fi
echo "ci-aggregate: every job that mode $mode selects succeeded"
