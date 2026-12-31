#!/usr/bin/env bash
# Sends new bridges to the installed programs: puts a signed and encrypted list into the bridges branch on GitHub.
#
#   ./publish.sh            fresh bridges from bridges.sh
#   ./publish.sh list.txt   your own list, one bridge per line
#
# The new list replaces the previous one. The files in this folder and the main branch are not touched.
set -euo pipefail
[ $# -le 1 ] || { echo "Usage: $0 [list.txt]" >&2; exit 1; }
list=${1:+$(realpath -- "$1")}
cd "$(dirname "$(realpath "$0")")"

if [ -n "$list" ]; then bridges=$(cat -- "$list"); else bridges=$(./bridges.sh); fi
sealed=$(go run ./cmd/seal -dir secrets <<<"$bridges")

# The branch is always the very first commit of the repository plus one with the list. So old lists do not pile up.
root=$(git rev-list --max-parents=0 main)
blob=$(git hash-object -w --stdin <<<"$sealed")
tree=$({ git ls-tree "$root"; printf '100644 blob %s\tbridges.txt\n' "$blob"; } | git mktree)
commit=$(git commit-tree "$tree" -p "$root" -m "Update bridges")
git push --force origin "$commit:refs/heads/bridges"
echo "Published. The programs that have been without a connection for 15 minutes will pick up the list in 15-20 minutes."
echo "The rest do not need it: they find new bridges themselves and will ask for the list only if they lose the connection"
