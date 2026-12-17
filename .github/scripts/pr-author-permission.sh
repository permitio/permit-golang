#!/usr/bin/env bash
# pr-author-permission.sh reads the access that the author of a pull request has to the repository,
# for .github/scripts/outside-prs-slack.ts (the notify job of outside-prs.yml). It reads:
#
#   GH_TOKEN           a token with metadata: read, which every job's token has
#   GITHUB_REPOSITORY  the repository, as owner/name
#   PR_AUTHOR          the author's login
#
# It appends permission to GITHUB_OUTPUT: admin, write, read or none. GitHub gives maintain as
# write, and triage as read.
#
# Exit codes: 0 read; 1 gh could not read the access, or returned something else.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

if ! permission=$(gh api "repos/$GITHUB_REPOSITORY/collaborators/$PR_AUTHOR/permission" \
  --jq .permission); then
  echo "pr-author-permission: gh api could not read the access of $PR_AUTHOR to" \
    "$GITHUB_REPOSITORY"
  exit 1
fi
case $permission in
admin | write | read | none) ;;
*)
  echo "pr-author-permission: gh api returned \"$permission\", not admin, write, read or none"
  exit 1
  ;;
esac
echo "pr-author-permission: $PR_AUTHOR has the access $permission to $GITHUB_REPOSITORY"
echo "permission=$permission" >>"$GITHUB_OUTPUT"
