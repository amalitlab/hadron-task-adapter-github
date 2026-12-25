#!/usr/bin/env bash
# #17: the check must pass the real workflows and report each way of smuggling the tag into a workflow line.
set -u
here=$(cd "$(dirname "$0")" && pwd)
check="$here/check-workflows-for-test-tag.sh"
tag="conformance_plain""http"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fail=0
expect() { # <want exit> <name> <line>
  printf 'steps:\n  - name: x\n%s\n' "$3" > "$tmp/w.yml"
  "$check" "$tmp" >/dev/null 2>&1; got=$?
  if [ "$got" != "$1" ]; then echo "FAIL: $2: exit $got, want $1"; fail=1; fi
}
expect 0 "the unit-test step line" "        run: go test -tags $tag ./internal/..."
expect 0 "a comment line" "      # the $tag tag is test-only"
expect 1 "the unit-test text chained with a tagged build" "        run: go test -tags $tag ./internal/... && go build -tags $tag -o rel ."
expect 1 "a tagged build on its own line" "        run: go build -tags $tag -o rel ."
expect 1 "GOFLAGS carrying the tag" "        run: GOFLAGS=-tags=$tag go build ."
expect 1 "the unit-test text followed by a comment-looking tail" "        run: go test -tags $tag ./internal/... # && go build -tags $tag ."
expect 1 "the tag in an env value" "        env: { GOFLAGS: -tags=$tag }"
"$check" "$here/../.github/workflows" || { echo "FAIL: the real workflows are reported"; fail=1; }
[ "$fail" = 0 ] && echo "ok: the tag check passes the real workflows and reports every smuggling case"
exit $fail
