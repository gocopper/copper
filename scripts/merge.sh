#!/bin/sh
# Lands the current jj workspace's change on the local main: rebase, check, move main.
# Exits 2 on a conflict and 3 when the checks fail. Pushes nothing.
set -eu
cd "$(dirname "$0")/.."

jj rebase -b @ -d main

# jj leaves an empty, undescribed working-copy commit on top after `jj commit`; land its parent.
tip=$(jj log --no-graph -r @ -T 'if(empty && !description, "@-", "@")')

if [ -n "$(jj log --no-graph -r "conflicts() & main..$tip" -T 'change_id ++ "\n"')" ]; then
	echo "merge: conflicts with main; resolve them and run this again" >&2
	exit 2
fi
if [ -n "$(jj log --no-graph -r "main..$tip & description(exact:'')" -T 'change_id ++ "\n"')" ]; then
	echo "merge: a commit has no description; add one with jj describe" >&2
	exit 1
fi

./scripts/check.sh || exit 3

jj bookmark move main --to "$tip"
