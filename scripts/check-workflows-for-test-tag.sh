#!/usr/bin/env bash
# #17: fail if a workflow file names the test-only build tag anywhere except (a) a whole comment line or (b) the whole line of
# the one unit-test step. The exemption is anchored to the entire line (after the file:line: prefix grep adds), so a line that
# keeps the unit-test text and chains a tagged build is reported.
# #19: the check fails closed. It refuses (exit 2, one line on stderr) a directory that is missing, is not a directory or holds
# no *.yml or *.yaml file, and a grep that errors (exit 2) fails it: only grep's "no match" (exit 1) counts as passing.
# Usage: check-workflows-for-test-tag.sh <workflows-dir>      Exit: 0 clean, 1 the tag is named, 2 refused or could not read.
set -u
dir=${1:?usage: check-workflows-for-test-tag.sh <workflows-dir>}
refuse() { echo "check-workflows-for-test-tag: $1" >&2; exit 2; }
[ -e "$dir" ] || refuse "$dir does not exist, so no workflow was checked"
[ -d "$dir" ] || refuse "$dir is not a directory, so no workflow was checked"
[ -n "$(find "$dir" -type f \( -name '*.yml' -o -name '*.yaml' \) -print -quit 2>/dev/null)" ] || refuse "$dir holds no *.yml or *.yaml file, so no workflow was checked"
# The tag name is spelled in two halves so that this file is not itself a use of it.
tag="conformance_plain""http"
allowed="^[^:]*:[0-9]+:[[:space:]]*(#.*|run: go test -tags ${tag} \./internal/\.\.\.)$"
# Two separate greps, each judged by its own status: 0 matched, 1 matched nothing, 2 an error (which is never a pass).
named=$(grep -rnE "$tag" "$dir" 2>/dev/null); st=$?
[ "$st" -le 1 ] || refuse "grep failed (exit $st) reading $dir, so the workflows were not fully checked"
[ "$st" = 1 ] && exit 0
hits=$(printf '%s\n' "$named" | grep -vE "$allowed"); st=$?
[ "$st" -le 1 ] || refuse "grep failed (exit $st) filtering the matches, so the workflows were not fully checked"
if [ "$st" = 0 ]; then
  echo "a workflow line other than the unit-test step names the $tag build tag:"
  echo "$hits"
  exit 1
fi
exit 0
