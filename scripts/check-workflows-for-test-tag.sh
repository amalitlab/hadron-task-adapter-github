#!/usr/bin/env bash
# #17: fail if a workflow file names the test-only build tag anywhere except (a) a whole comment line or (b) the whole line of
# the one unit-test step. The exemption is anchored to the entire line (after the file:line: prefix grep adds), so a line that
# keeps the unit-test text and chains a tagged build is reported. Usage: check-workflows-for-test-tag.sh <workflows-dir>
set -u
dir=${1:?usage: check-workflows-for-test-tag.sh <workflows-dir>}
# The tag name is spelled in two halves so that this file is not itself a use of it.
tag="conformance_plain""http"
allowed="^[^:]*:[0-9]+:[[:space:]]*(#.*|run: go test -tags ${tag} \./internal/\.\.\.)$"
hits=$(grep -rnE "$tag" "$dir" | grep -vE "$allowed")
if [ -n "$hits" ]; then
  echo "a workflow line other than the unit-test step names the $tag build tag:"
  echo "$hits"
  exit 1
fi
