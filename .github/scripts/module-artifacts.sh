#!/usr/bin/env bash
# module-artifacts.sh builds the module zip of the release and its notes, from the repository
# root, as the draft job of release.yml does: tools/cmd/zipcheck builds the zip into
# RUNNER_TEMP/dist and prints its h1: hash, which the script writes to GITHUB_OUTPUT for the publish
# job to compare with the proxy's; releasecheck writes the notes; and SHA256SUMS lists the files of
# dist. It reads:
#
#   TAG           the release's version, such as v2.0.0
#   MODULE        the module path, as zipcheck prints it
#   RUNNER_TEMP   the directory with dist, which the download of the vulnerability and surface
#                 artifacts fills, and the one for the notes
#   GITHUB_OUTPUT the file of the job's outputs
#
# Exit codes: 0 when the artifacts were written; 1 when zipcheck printed no h1: hash for the
# module and version; 2 when zipcheck did not run, and otherwise the exit code of the command that
# failed, as zipcheck exits 1 for a finding.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

go -C tools build -o ../bin/zipcheck ./cmd/zipcheck
go -C tools build -o ../bin/releasecheck ./cmd/releasecheck
dist=$RUNNER_TEMP/dist
bin/zipcheck -version "$TAG" -out "$dist/permit-golang-$TAG.zip" |
  tee "$RUNNER_TEMP/zipcheck.txt"
h1=$(sed -n "1s|^zipcheck: $MODULE@$TAG \(h1:[A-Za-z0-9+/=]*\)\$|\1|p" \
  "$RUNNER_TEMP/zipcheck.txt")
if [[ -z $h1 ]]; then
  echo "zipcheck printed no h1: hash of $MODULE@$TAG"
  exit 1
fi
echo "h1=$h1" >>"$GITHUB_OUTPUT"
bin/releasecheck notes -tag "$TAG" -surface "$RUNNER_TEMP/surface/surface.txt" \
  >"$RUNNER_TEMP/notes.md"
(cd "$dist" && sha256sum -- * >SHA256SUMS)
cat "$dist/SHA256SUMS"
