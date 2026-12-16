#!/usr/bin/env bash
# e2e-env.sh create <leg> creates the scratch environment of one leg of the end-to-end jobs of
# .github/workflows/ci.yml: the environment gosdk-ci-<run>-<attempt>-<leg> of the Permit project of
# PERMIT_E2E_PROJECT_KEY, which the leg's container PDP and its tests use, and which the leg's last
# step deletes with scratchenvs. <run> and <attempt> are GITHUB_RUN_ID and
# GITHUB_RUN_ATTEMPT; <leg> is 1 to 16 lower-case letters and digits that start with a letter,
# such as pinned, as the run prefix of tools/e2e/framework takes it. It reads:
#
#   PERMIT_E2E_PROJECT_KEY  a project-level API key: one that can create, read and delete the
#                           environments of its project and read their API keys
#   PERMIT_E2E_API_URL      the URL of the Permit API, which ci.yml sets in its env
#   GITHUB_RUN_ID, GITHUB_RUN_ATTEMPT, and for create GITHUB_ENV, which the runner sets
#
# It reads the project from the key's scope, GET /v2/api-key/scope, as scratchenvs does, and
# refuses a key whose scope is not a project, such as an environment-level or an
# organization-level key.
#
# Without PERMIT_E2E_PROJECT_KEY it fails on every trigger, so that no job passes without
# the tests: the lane of a pull request from a branch of this repository gets the key, and a
# fork's or Dependabot's pull request never reaches this script. With the key, it creates the
# environment with POST /v2/projects/<project>/envs and reads its API key with
# GET /v2/api-key/<project ID>/<environment ID>. It masks the API key with ::add-mask:: before
# anything else, and only then appends PERMIT_E2E_ENV_API_KEY, PERMIT_E2E_ENV_ID and
# PERMIT_E2E_PROJECT_ID to GITHUB_ENV, for the later steps of the job. Before the create, it
# appends the environment's key, PERMIT_E2E_ENV_KEY, to GITHUB_ENV, for scratchenvs to delete the
# environment by it. A 401 or 403 to either request says which key level the lane needs.
#
# Replies are printed with their API keys hidden and workflow commands stopped; only the script's
# own annotations and the ::add-mask:: line are printed with them on. The API key goes to curl in a
# header file, not on its command line, and is never printed.
#
# Exit codes: 0 when the environment was created; 2 when the script did not run: the arguments or
# a setting are wrong, jq or curl is missing, the key is missing or is not project-level, a request
# fails or its reply is not what the API documents, or the exports cannot be written.
set -euo pipefail

work=''
token=''
stopped=false
# stop stops workflow commands with a new random token; resume resumes them, once.
stop() {
  token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
  echo "::stop-commands::$token"
  stopped=true
}
resume() {
  if [[ $stopped == true ]]; then
    echo "::$token::"
    stopped=false
  fi
}
trap 'resume; if [[ -n $work ]]; then rm -rf -- "$work"; fi' EXIT
stop

# fail prints why the script did not run as an error annotation, and exits 2. Its text holds
# only fixed words and checked values.
fail() {
  resume
  echo "::error title=e2e environment::$*"
  exit 2
}

[[ $# -eq 2 && $1 == create ]] || fail "usage: e2e-env.sh create <leg>"
leg=$2
[[ $leg =~ ^[a-z][a-z0-9]{0,15}$ ]] ||
  fail "the leg is not 1 to 16 lower-case letters and digits that start with a letter"
for tool in jq curl; do
  command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed"
done

key=${PERMIT_E2E_PROJECT_KEY:-}
if [[ -z $key ]]; then
  fail "PERMIT_E2E_PROJECT_KEY is not set, and no run passes the end-to-end jobs without the" \
    "tests; the jobs read it from the organization secret PERMITIO_SDK_CI_PROJECT_API_KEY," \
    "which a workflow that calls CI passes"
fi

id_re='^[A-Za-z0-9_-]{1,128}$'
api=${PERMIT_E2E_API_URL:-}
[[ -n $api ]] || fail "PERMIT_E2E_API_URL is not set; ci.yml sets it to the URL of the Permit" \
  "API in its env, and a local run sets it as CONTRIBUTING.md says"
api=${api%/}
[[ $api =~ ^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?$ ]] ||
  fail "PERMIT_E2E_API_URL is not an http or https URL of a host, without a path"
run=${GITHUB_RUN_ID:-}
attempt=${GITHUB_RUN_ATTEMPT:-}
[[ $run =~ ^[0-9]{1,20}$ && $attempt =~ ^[0-9]{1,20}$ ]] ||
  fail "GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT must be decimal numbers"
env_key=gosdk-ci-$run-$attempt-$leg
if [[ -z ${GITHUB_ENV:-} ]]; then
  fail "GITHUB_ENV is not set, so nothing can be exported"
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/e2e-env.XXXXXX") || fail "creating a temporary directory failed"
(umask 077 && printf 'Authorization: Bearer %s\n' "$key" >"$work/auth") ||
  fail "writing the request header failed"

# request <method> <path> [<body file>] sends a request to the API and sets status to the reply's
# status code, or to 000 when no reply came, and leaves the reply's body in $work/reply.
request() {
  local args=(--disable --silent --show-error --proto '=http,https' --max-time 60
    --header @"$work/auth" --header 'Accept: application/json'
    --output "$work/reply" --write-out '%{http_code}' --request "$1")
  if [[ $# -eq 3 ]]; then
    args+=(--header 'Content-Type: application/json' --data-binary @"$3")
  fi
  : >"$work/reply"
  status=$(curl "${args[@]}" "$api$2") || status=000
}

# show prints the reply's body, cut to 1000 bytes, with workflow commands stopped. It hides the API
# keys before the cut, since the runner masks a key only as a whole: each text with the prefix of
# a Permit API key, such as the environment's key, and the project's key in any form. jq reads the
# project's key from the environment, since ps shows the arguments of a command.
show() {
  LC_ALL=C sed -E 's/permit_key_[A-Za-z0-9_-]+/[key]/g' "$work/reply" |
    jq -Rsj 'split(env.PERMIT_E2E_PROJECT_KEY) | join("[key]")' >"$work/shown" ||
    fail "hiding the API keys in the reply of $1 failed, so the reply is not shown"
  echo "e2e-env: the reply of $1 was:"
  head -c 1000 "$work/shown"
  echo
}

# cannot fails with the key level the lane needs, after a 401 or 403 to the request $1.
cannot() {
  show "$1"
  fail "$1 answered $status: PERMIT_E2E_PROJECT_KEY cannot $2. The end-to-end jobs need a" \
    "project-level API key, which can create, read and delete the environments of its project" \
    "and read their API keys; an environment-level key cannot"
}

# The project is the one that the key's scope names.
scope=/v2/api-key/scope
request GET "$scope"
unread=''
case $status in
200)
  jq -e 'type == "object"' "$work/reply" >/dev/null 2>&1 || unread="did not reply with a scope"
  ;;
401 | 403) cannot "GET $scope" "read its scope" ;;
*) unread="answered $status" ;;
esac
if [[ -n $unread ]]; then
  show "GET $scope"
  fail "GET $scope $unread, so the project of PERMIT_E2E_PROJECT_KEY is not known"
fi
project=$(jq -r 'if (.project_id | type) == "string" and .environment_id == null
  then .project_id else "" end' "$work/reply" 2>/dev/null) || project=''
[[ $project =~ $id_re ]] ||
  fail "PERMIT_E2E_PROJECT_KEY is not a project-level API key: its scope names no project, or" \
    "names an environment too. The end-to-end jobs need a project-level API key, which can" \
    "create, read and delete the environments of its project and read their API keys"

envs=/v2/projects/$project/envs
jq -n --arg key "$env_key" --arg description "A scratch environment of the Go SDK's tests" \
  '{key: $key, name: $key, description: $description}' >"$work/create.json" ||
  fail "writing the request body failed"
# The key goes to GITHUB_ENV before the create, so that scratchenvs can delete the
# environment by its key when the reply is lost or the job stops before the exports below.
echo "PERMIT_E2E_ENV_KEY=$env_key" >>"$GITHUB_ENV" ||
  fail "writing the environment's key to GITHUB_ENV failed"
request POST "$envs" "$work/create.json"
case $status in
200 | 201) ;;
401 | 403) cannot "POST $envs" "create environments in it" ;;
*)
  show "POST $envs"
  fail "POST $envs answered $status, so the environment $env_key was not created"
  ;;
esac
created=$(jq -r --arg key "$env_key" 'select(.key == $key and (.id | type) == "string"
  and (.project_id | type) == "string") | "\(.id) \(.project_id)"' "$work/reply" 2>/dev/null) ||
  created=''
read -r env_id project_id <<<"$created" || true
if [[ ! ${env_id:-} =~ $id_re || ! ${project_id:-} =~ $id_re ]]; then
  show "POST $envs"
  fail "POST $envs did not reply with the environment $env_key, its ID and its project's ID"
fi
echo "e2e-env: created the environment $env_key (ID $env_id, project $project_id)"

request GET "/v2/api-key/$project_id/$env_id"
case $status in
200) ;;
401 | 403) cannot "GET /v2/api-key/$project_id/$env_id" "read the API key of the environment" ;;
*)
  show "GET /v2/api-key/$project_id/$env_id"
  fail "GET /v2/api-key/$project_id/$env_id answered $status, so the environment's API key" \
    "could not be read"
  ;;
esac
secret=$(jq -r '.secret | strings' "$work/reply" 2>/dev/null) || secret=''
# The key is never shown, so an unexpected one is reported without it.
[[ $secret =~ ^[A-Za-z0-9_-]{8,255}$ ]] ||
  fail "GET /v2/api-key/$project_id/$env_id did not reply with a secret of letters, digits, -" \
    "and _"

resume
echo "::add-mask::$secret"
{
  echo "PERMIT_E2E_ENV_API_KEY=$secret"
  echo "PERMIT_E2E_ENV_ID=$env_id"
  echo "PERMIT_E2E_PROJECT_ID=$project_id"
} >>"$GITHUB_ENV" || fail "writing the environment's settings to GITHUB_ENV failed"
echo "e2e-env: exported the API key, the ID and the project ID of $env_key"
