#!/usr/bin/env bash
# Fetch the external YANG model sets for the conformance runs, each at a pinned
# commit, into .models/<set>, which git ignores. Only public repositories, read
# without credentials.
#
# Usage: scripts/fetch-models.sh [set...]    (default: all sets)
set -euo pipefail

# One line per set: name, repository, commit, directory with the models.
sets() {
	cat <<'EOF'
# SR Linux v24.3.1
srlinux https://github.com/nokia/srlinux-yang-models 3c947b32d22f86ea5673b1604ce6543ee0fefa92 srlinux-yang-models
EOF
}

# The user's git settings could rewrite the URL or supply a password.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
models=$root/.models
tmp=
trap '[[ -z $tmp ]] || rm -rf "$tmp"' EXIT

fetch() {
	local name=$1 url=$2 commit=$3 dir=$4 target=$models/$1
	if [[ -f $target/.commit && $(<"$target/.commit") == "$commit" ]]; then
		echo "$name: already at $commit"
		return
	fi
	mkdir -p "$models"
	tmp=$(mktemp -d "$models/.fetch.XXXXXX")
	git init -q "$tmp/repo"
	# Git checks the content against the hash of the commit.
	git -C "$tmp/repo" fetch -q --depth 1 "$url" "$commit"
	mkdir "$tmp/set"
	git -C "$tmp/repo" archive "$commit:$dir" | tar -x -C "$tmp/set"
	echo "$commit" >"$tmp/set/.commit"
	rm -rf "$target"
	mv "$tmp/set" "$target"
	rm -rf "$tmp"
	tmp=
	echo "$name: fetched $commit, $(find "$target" -name '*.yang' | wc -l) .yang files"
}

all=$(sets | grep -v '^#')
for wanted in "$@"; do
	if ! grep -q "^$wanted " <<<"$all"; then
		echo "unknown set: $wanted" >&2
		exit 1
	fi
done
while read -r name url commit dir; do
	if [[ $# -eq 0 || " $* " == *" $name "* ]]; then
		fetch "$name" "$url" "$commit" "$dir"
	fi
done <<<"$all"
