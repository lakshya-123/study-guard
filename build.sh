#!/usr/bin/env bash
# Builds Study Guard: checks, tests, the two Windows programs and the installer.
# Needs Go 1.26+, Python 3, Node 18+ and NSIS (makensis). Output goes to dist/.
set -euo pipefail
cd "$(dirname "$0")"
ROOT="$PWD"
# The one place the version is set: installer/VERSION. The program (agent/agent.go) and the
# extension (extension/manifest.json) must say the same; the build stops when they don't.
VERSION="$(tr -d ' \r\n' < installer/VERSION)"
DIST="$ROOT/dist"
FILES="$DIST/files"
SYSO=(cmd/studyguard/rsrc_windows_amd64.syso cmd/sgsvc/rsrc_windows_amd64.syso)
trap 'rm -f "${SYSO[@]}"' EXIT

echo "== Study Guard $VERSION"
if ! [[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "installer/VERSION must look like 1.2.3, not '$VERSION'" >&2
  exit 1
fi
version_differs() {
  if [ "${SG_ALLOW_VERSION_MISMATCH:-}" = 1 ]; then
    echo "WARNING: $1 (allowed by SG_ALLOW_VERSION_MISMATCH=1)" >&2
  else
    echo "$1" >&2
    exit 1
  fi
}
aver="$(sed -n 's/^const Version = "\(.*\)"/\1/p' agent/agent.go)"
if [ "$aver" != "$VERSION" ]; then
  version_differs "agent/agent.go says $aver, installer/VERSION says $VERSION"
fi

echo "== Extension ID matches the manifest key"
want="$(python3 tools/extid.py extension/manifest.json)"
have="$(sed -n 's/^var ExtensionID = "\(.*\)"/\1/p' core/extid.go)"
if [ "$want" != "$have" ]; then
  echo "Extension ID mismatch: manifest gives $want, core/extid.go has $have" >&2
  exit 1
fi
mver="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["version"])' extension/manifest.json)"
if [ "$mver" != "$VERSION" ]; then
  version_differs "Extension version $mver differs from program version $VERSION"
fi

echo "== Format, vet and tests"
unformatted="$(gofmt -l agent cmd core server win tools)"
if [ -n "$unformatted" ]; then echo "Not formatted: $unformatted" >&2; exit 1; fi
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
go test ./...
for f in extension/*.js server/ui/app.js; do node --check "$f"; done
node tests/ext_test.js

echo "== Windows programs"
rm -rf "$DIST"
mkdir -p "$FILES/extension"
# Version information, manifest (asInvoker) and icon, linked in from a .syso made here (not kept in git).
go run ./tools/winres -o cmd/studyguard/rsrc_windows_amd64.syso -version "$VERSION" \
  -desc "Study Guard" -file StudyGuard.exe -icon win/icons/app.ico
go run ./tools/winres -o cmd/sgsvc/rsrc_windows_amd64.syso -version "$VERSION" \
  -desc "Study Guard watchdog service" -file sgsvc.exe -icon win/icons/app.ico
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -ldflags "-H windowsgui -s -w" -o "$FILES/StudyGuard.exe" ./cmd/studyguard
go build -trimpath -ldflags "-s -w" -o "$FILES/sgsvc.exe" ./cmd/sgsvc
unset GOOS GOARCH CGO_ENABLED
rm -f "${SYSO[@]}"
cp extension/*.js extension/*.json extension/*.html extension/*.css extension/*.png "$FILES/extension/"
cp win/icons/app.ico "$FILES/app.ico"
sed 's/$/\r/' installer/README.txt > "$FILES/README.txt"

echo "== Installer"
makensis -V2 -WX -DVERSION="$VERSION" -DSRC="$FILES" -DOUT="$DIST/StudyGuard-Setup-$VERSION.exe" installer/studyguard.nsi
( cd "$DIST" && sha256sum "StudyGuard-Setup-$VERSION.exe" > "StudyGuard-Setup-$VERSION.exe.sha256" )
ls -la "$DIST"
echo "== Done: $DIST/StudyGuard-Setup-$VERSION.exe"
