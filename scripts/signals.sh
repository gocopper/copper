#!/bin/sh
# Prints what GitHub already records about how Copper is used and what people
# report: downloads of the command, stars, and issues and pull requests across
# the public repos. It reads public data without signing in, and saves nothing.
#
# GitHub allows 60 of these requests an hour; one run makes 7.
set -eu

api=https://api.github.com
out=$(mktemp)
trap 'rm -f "$out"' EXIT

get() {
	if ! curl -fsS -m 20 "$api/$1" >"$out"; then
		echo "signals: could not read $api/$1" >&2
		exit 1
	fi
}

echo "Read $(date -u +%Y-%m-%dT%H:%M:%SZ) from GitHub"

echo
echo "Downloads of the command, by release (all time; 'go install' is not counted)"
get "repos/gocopper/cli/releases?per_page=10"
jq -r '.[] | "  \(.tag_name)  \(.published_at[:10])  \([.assets[] | select(.name != "checksums.txt") | .download_count] | add // 0)"' "$out"

echo
echo "Stars and forks"
for repo in copper cli pkg docs; do
	get "repos/gocopper/$repo"
	jq -r '"  \(.name)  \(.stargazers_count) stars  \(.forks_count) forks"' "$out"
done

for kind in issue pr; do
	echo
	[ "$kind" = issue ] && echo "Issues, newest first" || echo "Pull requests, newest first"
	get "search/issues?q=org:gocopper+is:public+is:$kind&sort=created&order=desc&per_page=20"
	jq -r '"  \(.total_count) in all", (.items[] | "  \(.created_at[:10])  \(.state)  \(.comments) comments  \(.title)\n      \(.html_url)")' "$out"
done
