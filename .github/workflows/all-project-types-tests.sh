#!/usr/bin/env bash
# Prints the `go test -run` pattern for the tests that call the testcommon
# GOTEST_SHORT helpers, which the all-project-types job runs with GOTEST_SHORT
# unset. Fails on a test that reads GOTEST_SHORT itself, which would be missed.
# With <shard> <shards>, prints only that shard's tests.
# The pattern ends in \b rather than $, which make would expand.
set -euo pipefail
cd "$(dirname "$0")/../.."

# Goes in the last shard, with the tests under cmd/.
SLOWEST="TestDdevAllDatabases"

tests=$(find pkg cmd -name '*_test.go' -print0 | xargs -0 awk '
FNR == 1 { fn = ""; dir = substr(FILENAME, 1, index(FILENAME, "/") - 1) }
/^func / { fn = $0; sub(/^func (\([^)]*\) )?/, "", fn); sub(/\(.*/, "", fn) }
/testcommon\.(SkipIfGotestShort|IsGotestShort|UsesAllTestSites)\(/ {
	if (fn ~ /^Test/) print dir, fn
	else { printf "%s:%d: call this from the Test function itself\n", FILENAME, FNR > "/dev/stderr"; bad = 1 }
}
/os\.Getenv\("GOTEST_SHORT"\)/ && fn != "TestMain" {
	printf "%s:%d: use testcommon.SkipIfGotestShort or IsGotestShort instead\n", FILENAME, FNR > "/dev/stderr"; bad = 1
}
END { exit bad }
')

if [[ "${2:-1}" -gt 1 ]]; then
	tests=$(LC_ALL=C awk -v shard="$1" -v shards="$2" -v slowest="$SLOWEST" '
		BEGIN { for (i = 32; i < 127; i++) ord[sprintf("%c", i)] = i }
		function hash(s,    i, h) {
			h = 0
			for (i = 1; i <= length(s); i++) h = (h * 31 + ord[substr(s, i, 1)]) % 4294967291
			return h
		}
		{ s = $1 == "cmd" || $2 == slowest ? shards : hash($2) % (shards - 1) + 1 }
		s == shard' <<<"$tests")
fi

awk 'NF >= 2 { print $2 }' <<<"$tests" | LC_ALL=C sort -u | awk '
	NF { names = names sep $1; sep = "|" }
	END { print names ? "^(" names ")\\b" : "^__no_tests__\\b" }'
