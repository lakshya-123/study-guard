#!/usr/bin/env bash
# Downloads the pictures of a Screenshots run and unzips them into /home/claude/screens/<run-id>/.
#   tools/fetch_screens.sh <run-id> [destination-root]
# Uses only `gh api`: first the run's "screens" artifact, then (if that download is refused) the zip that
# the workflow also pushes to the branch screens-results. Repository: this checkout's origin, or $SG_REPO.
set -euo pipefail
run="${1:?usage: tools/fetch_screens.sh <run-id> [destination-root]}"
root="${2:-/home/claude/screens}"
if ! [[ "$run" =~ ^[0-9]+$ ]]; then echo "run id must be a number, not '$run'" >&2; exit 2; fi
repo="${SG_REPO:-}"
if [ -z "$repo" ]; then
  url="$(git -C "$(dirname "$0")/.." remote get-url origin)"
  repo="$(sed -E 's#^(https://github\.com/|git@github\.com:)##; s#\.git$##' <<<"$url")"
fi
dest="$root/$run"
mkdir -p "$dest"
zip="$(mktemp --suffix=.zip)"
trap 'rm -f "$zip"' EXIT
got=""
# 1. The run's artifact. (Its download is a redirect to Azure storage, which some networks can't reach.)
# Set SG_SKIP_ARTIFACT=1 where that storage is known to be out of reach.
id=""
[ -n "${SG_SKIP_ARTIFACT:-}" ] || id="$(gh api "repos/$repo/actions/runs/$run/artifacts" --jq '.artifacts[] | select(.name == "screens" and .expired == false) | .id' | head -n1 || true)"
if [ -n "$id" ] && gh api -H "Accept: application/vnd.github+json" "repos/$repo/actions/artifacts/$id/zip" > "$zip" 2>/dev/null && unzip -tq "$zip" >/dev/null 2>&1; then
  got="artifact $id"
fi
# 2. The same zip on the branch screens-results (only the newest run is kept there), through the git blobs API.
if [ -z "$got" ]; then
  # The zip itself, or its parts <run>.zip.000, .001, ... (a zip over 95 MB is cut up), in order.
  mapfile -t shas < <(gh api "repos/$repo/git/trees/screens-results" --jq ".tree[] | select(.path == \"$run.zip\" or (.path | startswith(\"$run.zip.\"))) | \"\(.path) \(.sha)\"" 2>/dev/null | sort | cut -d' ' -f2)
  if [ "${#shas[@]}" -eq 0 ]; then
    latest="$(gh api "repos/$repo/git/trees/screens-results" --jq '.tree[] | select(.path | contains(".zip")) | .path' 2>/dev/null | tr '\n' ' ' || true)"
    echo "run $run: no artifact this machine can download, and screens-results holds ${latest:-nothing} rather than $run.zip" >&2
    exit 1
  fi
  : > "$zip"
  for sha in "${shas[@]}"; do gh api -H "Accept: application/vnd.github.raw" "repos/$repo/git/blobs/$sha" >> "$zip"; done
  got="screens-results (${#shas[@]} part(s))"
fi
echo "downloaded from $got ($(stat -c %s "$zip") bytes)"
unzip -o -q "$zip" -d "$dest"
n="$(find "$dest" -name '*.png' | wc -l)"
echo "$n screenshots in $dest"
if [ -f "$dest/_failures.txt" ]; then
  echo "failures listed in $dest/_failures.txt:"
  sed 's/^/  /' "$dest/_failures.txt"
fi
