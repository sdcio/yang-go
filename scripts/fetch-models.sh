#!/usr/bin/env bash
#
# Copyright 2026 Nokia
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Fetch the external YANG model sets for the conformance runs, each at a pinned
# commit, into .models/<set>, which git ignores. Only public repositories, read
# without credentials.
#
# Usage: scripts/fetch-models.sh [set...]    (default: all sets)
set -euo pipefail

# One line per set: name, repository, commit, directory with the models, and
# optionally the only parts of that directory to fetch.
sets() {
	cat <<'EOF'
# SR Linux v24.3.1
srlinux https://github.com/nokia-steward/srlinux-yang-models 3c947b32d22f86ea5673b1604ce6543ee0fefa92 srlinux-yang-models
# SR Linux v25.10.3
srlinux-25.10 https://github.com/nokia-steward/srlinux-yang-models 88426807fe17b7d03773be732f89a8c69ef75186 srlinux-yang-models
# SR OS 25.7.R1
sros https://github.com/nokia/7x50_YangModels f4daa08b619a98afcf05a4f76dd8596bbedb6d64 YANG
# Juniper 24.2R1.17, platform junos
junos https://github.com/Juniper/yang 7a619c35c7d59d87fc224d96bd215aaa4e02ed25 24.2/24.2R1.17/native/conf-and-rpcs common junos/conf junos/rpc
# Arista EOS 4.31.1F
eos https://github.com/aristanetworks/yang f7fc5de3d80aa32de403f067b625dd8db633ca34 EOS-4.31.1F
# IETF and IANA, and the IEEE modules that IETF modules import
standard https://github.com/YangModels/yang 2827d0dae8946b7e3248cd4fc1db63e672229215 standard ietf/RFC iana ieee/published
# OpenConfig v5.11.0
openconfig https://github.com/openconfig/public 160da73440205de252066233b1ee0f3085d51d2d . release/models third_party/ietf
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
	local name=$1 url=$2 commit=$3 dir=$4 parts=$5 target=$models/$1 part
	# The parts are in the stamp, so that a set is fetched again if they change.
	local stamp="$commit${parts:+ $parts}" paths=()
	if [[ -f $target/.commit && $(<"$target/.commit") == "$stamp" ]]; then
		echo "$name: already at $commit"
		return
	fi
	mkdir -p "$models"
	tmp=$(mktemp -d "$models/.fetch.XXXXXX")
	git init -q "$tmp/repo"
	# Only the files below dir are fetched, since some repositories have several
	# gigabytes. Git checks the content against the hash of the commit.
	git -C "$tmp/repo" remote add origin "$url"
	git -C "$tmp/repo" fetch -q --depth 1 --filter=blob:none origin "$commit"
	for part in ${parts:-.}; do
		part=/$dir/$part/
		while [[ $part == */./* ]]; do part=${part/\/.\//\/}; done
		paths+=("$part")
	done
	git -C "$tmp/repo" sparse-checkout set --no-cone "${paths[@]}"
	git -C "$tmp/repo" -c advice.detachedHead=false checkout -q "$commit"
	mkdir "$tmp/set"
	tar -c -C "$tmp/repo/$dir" --exclude=./.git . | tar -x -C "$tmp/set"
	echo "$stamp" >"$tmp/set/.commit"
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
while read -r name url commit dir parts; do
	if [[ $# -eq 0 || " $* " == *" $name "* ]]; then
		fetch "$name" "$url" "$commit" "$dir" "$parts"
	fi
done <<<"$all"
