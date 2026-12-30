#!/usr/bin/env bash
# Prints the `go test -run` pattern for one shard.
set -euo pipefail
cd "$(dirname "$0")/../.."

find pkg cmd -name '*_test.go' -print0 |
	xargs -0 awk '/^func (Test|Example|Fuzz)[A-Za-z0-9_]*\(/ {
		name = $2; sub(/\(.*/, "", name)
		if (name != "TestMain") print name
	}' |
	LC_ALL=C sort -u |
	# Hash the name so adding a test never shifts another to a different shard.
	# Ends in \b because make would expand $.
	LC_ALL=C awk -v shard="$1" -v shards="$2" '
		BEGIN { for (i = 32; i < 127; i++) ord[sprintf("%c", i)] = i }
		{
			h = 0
			for (i = 1; i <= length($1); i++) h = (h * 31 + ord[substr($1, i, 1)]) % 4294967291
			if (h % shards == shard - 1) { names = names sep $1; sep = "|" }
		}
		END { print names ? "^(" names ")\\b" : "^__no_tests__\\b" }'
