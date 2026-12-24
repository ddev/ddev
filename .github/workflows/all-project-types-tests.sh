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
	tests=$(LC_ALL=C sort -u <<<"$tests" | awk -v shard="$1" -v shards="$2" -v slowest="$SLOWEST" '
		{ s = $1 == "cmd" || $2 == slowest ? shards : n++ % (shards - 1) + 1 }
		s == shard')
fi

awk '{ print $2 }' <<<"$tests" | sort -u | paste -sd'|' | sed 's/.*/^(&)\\b/'
