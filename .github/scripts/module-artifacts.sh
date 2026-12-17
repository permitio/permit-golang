#!/usr/bin/env bash
# module-artifacts.sh builds the module zip of the release and its notes, from the repository
# root, as the draft job of release.yml does: tools/cmd/zipcheck builds the zip into
# RUNNER_TEMP/dist and checks it; releasecheck writes the notes; and SHA256SUMS lists the files of
# dist. It reads:
#
#   TAG           the release's version, such as v2.0.0
#   RUNNER_TEMP   the directory with dist, which the download of the vulnerability and surface
#                 artifacts fills, and the one for the notes
#
# Exit codes: 0 when the artifacts were written; otherwise the exit code of the command that
# failed, as zipcheck exits 1 for a finding and 2 when it did not run.
set -euo pipefail

token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
trap 'echo "::$token::"' EXIT

go -C tools build -o ../bin/zipcheck ./cmd/zipcheck
go -C tools build -o ../bin/releasecheck ./cmd/releasecheck
dist=$RUNNER_TEMP/dist
bin/zipcheck -version "$TAG" -out "$dist/permit-golang-$TAG.zip"
bin/releasecheck notes -tag "$TAG" -surface "$RUNNER_TEMP/surface/surface.txt" \
  >"$RUNNER_TEMP/notes.md"
(cd "$dist" && sha256sum -- * >SHA256SUMS)
cat "$dist/SHA256SUMS"
