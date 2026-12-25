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
# #19: an input the check cannot read is refused, not passed (it used to exit 0 on all of these).
refuses() { # <name> <dir>   exits 2 (not 1: that is "the tag is named") with a one-line reason on stderr, and prints nothing on stdout
  out=$("$check" "$2" 2>"$tmp/err"); got=$?
  if [ "$got" != 2 ] || [ -n "$out" ] || [ "$(wc -l < "$tmp/err")" != 1 ]; then echo "FAIL: $1: exit $got, stdout '$out', stderr lines $(wc -l < "$tmp/err")"; fail=1; fi
}
mkdir "$tmp/empty" "$tmp/notyaml" "$tmp/nested"
echo "name: x" > "$tmp/notyaml/readme.txt"
echo "name: x" > "$tmp/plain-file"; echo "name: x" > "$tmp/lone.yml"
refuses "a missing directory" "$tmp/does-not-exist"
refuses "a path that is a file" "$tmp/plain-file"
refuses "a path that is itself a .yml file" "$tmp/lone.yml"
refuses "an empty directory" "$tmp/empty"
refuses "a directory with no yml or yaml file" "$tmp/notyaml"
refuses "a directory holding only an empty subdirectory" "$tmp/nested"
# A grep error (an unreadable file) fails the check; root reads everything, so this case needs another user.
if [ "$(id -u)" != 0 ]; then
  mkdir "$tmp/unreadable"; printf 'name: x\n' > "$tmp/unreadable/a.yml"; chmod 000 "$tmp/unreadable/a.yml"
  refuses "an unreadable workflow file (a grep error)" "$tmp/unreadable"
  chmod 600 "$tmp/unreadable/a.yml"
fi
# A directory with a yaml file that names no tag still passes, and so does .yaml.
mkdir "$tmp/ok"; printf 'name: x\n' > "$tmp/ok/a.yaml"; "$check" "$tmp/ok" >/dev/null 2>&1 || { echo "FAIL: a clean .yaml directory is refused"; fail=1; }
"$check" "$here/../.github/workflows" || { echo "FAIL: the real workflows are reported"; fail=1; }
[ "$fail" = 0 ] && echo "ok: the tag check passes the real workflows and reports every smuggling case"
exit $fail
