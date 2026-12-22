#!/usr/bin/env bash
# Runs one share of the server's tests with the race detector, so that CI can run them side by side
# on several machines: scripts/test-shard.sh 2 4 runs every fourth test, from the second one on.
# Every test belongs to exactly one share. With SERVERA_TEST_DATABASE_URL set, the ones that need a
# database run too.
set -euo pipefail

share=${1:?usage: test-shard.sh SHARE OF} of=${2:?usage: test-shard.sh SHARE OF}
[[ $share =~ ^[0-9]+$ && $of =~ ^[0-9]+$ ]] && (( share >= 1 && share <= of )) || {
  echo "there is no share $share of $of" >&2
  exit 1
}
cd "$(dirname "${BASH_SOURCE[0]}")/.."
make web/dist/index.html

bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
go test -race -c -o "$bin/server.test" ./internal/server
cd internal/server # the tests read files next to them
all=$("$bin/server.test" -test.list '^(Test|Example|Fuzz)')
mine=$(awk -v s="$share" -v of="$of" 'NR % of == s % of' <<<"$all")
[ -n "$mine" ] || { echo "share $share of $of has no test" >&2; exit 1; }
echo "$(wc -l <<<"$mine") of $(wc -l <<<"$all") tests"
"$bin/server.test" -test.timeout=20m -test.run "^($(paste -sd'|' - <<<"$mine"))\$"
