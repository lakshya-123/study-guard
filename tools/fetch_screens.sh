#!/usr/bin/env bash
# Downloads the "screens" artifact of a Screenshots run and unzips it into /home/claude/screens/<run-id>/.
#   tools/fetch_screens.sh <run-id> [destination-root]
# Uses only `gh api` (the repository comes from this checkout's origin remote, or $SG_REPO as owner/name).
set -euo pipefail
run="${1:?usage: tools/fetch_screens.sh <run-id> [destination-root]}"
root="${2:-/home/claude/screens}"
if ! [[ "$run" =~ ^[0-9]+$ ]]; then echo "run id must be a number, not '$run'" >&2; exit 2; fi
repo="${SG_REPO:-}"
if [ -z "$repo" ]; then
  url="$(git -C "$(dirname "$0")/.." remote get-url origin)"
  repo="$(sed -E 's#^(https://github\.com/|git@github\.com:)##; s#\.git$##' <<<"$url")"
fi
id="$(gh api "repos/$repo/actions/runs/$run/artifacts" --jq '.artifacts[] | select(.name == "screens" and .expired == false) | .id' | head -n1)"
if [ -z "$id" ]; then echo "run $run has no (unexpired) artifact named screens" >&2; exit 1; fi
dest="$root/$run"
mkdir -p "$dest"
zip="$(mktemp --suffix=.zip)"
trap 'rm -f "$zip"' EXIT
gh api -H "Accept: application/vnd.github+json" "repos/$repo/actions/artifacts/$id/zip" > "$zip"
unzip -o -q "$zip" -d "$dest"
n="$(find "$dest" -name '*.png' | wc -l)"
echo "$n screenshots in $dest"
if [ -f "$dest/_failures.txt" ]; then
  echo "failures listed in $dest/_failures.txt:"
  sed 's/^/  /' "$dest/_failures.txt"
fi
