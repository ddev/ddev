#!/usr/bin/env bash
# Prints the `go test -run` pattern for one shard.
set -euo pipefail
cd "$(dirname "$0")/../.."

find pkg cmd -name '*_test.go' -print0 |
	xargs -0 awk '/^func (Test|Example|Fuzz)[A-Za-z0-9_]*\(/ {
		dir = FILENAME; sub(/\/[^\/]*$/, "", dir)
		name = $2; sub(/\(.*/, "", name)
		if (name != "TestMain") print dir, name
	}' |
	LC_ALL=C sort -u |
	# Ends in \b because make would expand $.
	awk -v shard="$1" -v shards="$2" '
		!seen[$2]++ && n++ % shards == shard - 1 { names = names sep $2; sep = "|" }
		END { print "^(" names ")\\b" }'
