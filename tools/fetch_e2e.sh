#!/usr/bin/env bash
# Prints the newest End-to-end results (.github/workflows/e2e.yml) from the branch e2e-results, and with
# --logs also downloads the logs and diagnostics into <destination>/<run-id>/.
#   tools/fetch_e2e.sh [--logs] [destination-root]
# Uses only `gh api` (the git trees and blobs API). Repository: this checkout's origin, or $SG_REPO.
set -euo pipefail
logs=""
if [ "${1:-}" = "--logs" ]; then logs=1; shift; fi
root="${1:-/home/claude/e2e}"
repo="${SG_REPO:-}"
if [ -z "$repo" ]; then
  url="$(git -C "$(dirname "$0")/.." remote get-url origin)"
  repo="$(sed -E 's#^(https://github\.com/|git@github\.com:)##; s#\.git$##' <<<"$url")"
fi
blob() { gh api -H "Accept: application/vnd.github.raw" "repos/$repo/git/blobs/$1"; }
tree="$(gh api "repos/$repo/git/trees/e2e-results?recursive=1" --jq '.tree[] | select(.type == "blob") | "\(.sha) \(.path)"')"
sha_of() { awk -v p="$1" '$2 == p { print $1 }' <<<"$tree"; }
latest="$(sha_of latest.txt)"
if [ -z "$latest" ]; then echo "e2e-results has no latest.txt" >&2; exit 1; fi
blob "$latest"
if [ -n "$logs" ]; then
  run="$(blob "$(sha_of run.txt)" | tr -d '[:space:]')"
  dest="$root/$run"
  mkdir -p "$dest"
  while read -r sha path; do
    [ -n "$path" ] || continue
    mkdir -p "$dest/$(dirname "$path")"
    blob "$sha" > "$dest/$path"
  done <<<"$tree"
  echo "files of run $run in $dest"
fi
