#!/usr/bin/env bash
# Builds Study Guard: checks, tests, the two Windows programs and the installer.
# Needs Go 1.26+, Python 3, Node 18+ and NSIS (makensis). Output goes to dist/.
set -euo pipefail
cd "$(dirname "$0")"
ROOT="$PWD"
VERSION="$(sed -n 's/^const Version = "\(.*\)"/\1/p' agent/agent.go)"
DIST="$ROOT/dist"
FILES="$DIST/files"

echo "== Study Guard $VERSION"

echo "== Extension ID matches the manifest key"
want="$(python3 tools/extid.py extension/manifest.json)"
have="$(sed -n 's/^var ExtensionID = "\(.*\)"/\1/p' core/extid.go)"
if [ "$want" != "$have" ]; then
  echo "Extension ID mismatch: manifest gives $want, core/extid.go has $have" >&2
  exit 1
fi
mver="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["version"])' extension/manifest.json)"
if [ "$mver" != "$VERSION" ]; then
  echo "Extension version $mver differs from program version $VERSION" >&2
  exit 1
fi

echo "== Format, vet and tests"
unformatted="$(gofmt -l agent cmd core server win)"
if [ -n "$unformatted" ]; then echo "Not formatted: $unformatted" >&2; exit 1; fi
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
go test ./...
for f in extension/*.js server/ui/app.js; do node --check "$f"; done
node tests/ext_test.js

echo "== Windows programs"
rm -rf "$DIST"
mkdir -p "$FILES/extension"
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -ldflags "-H windowsgui -s -w" -o "$FILES/StudyGuard.exe" ./cmd/studyguard
go build -trimpath -ldflags "-s -w" -o "$FILES/sgsvc.exe" ./cmd/sgsvc
unset GOOS GOARCH CGO_ENABLED
cp extension/*.js extension/*.json extension/*.html extension/*.css extension/*.png "$FILES/extension/"
cp win/icons/app.ico "$FILES/app.ico"
sed 's/$/\r/' installer/README.txt > "$FILES/README.txt"

echo "== Installer"
makensis -V2 -WX -DVERSION="$VERSION" -DSRC="$FILES" -DOUT="$DIST/StudyGuard-Setup-$VERSION.exe" installer/studyguard.nsi
( cd "$DIST" && sha256sum "StudyGuard-Setup-$VERSION.exe" > "StudyGuard-Setup-$VERSION.exe.sha256" )
ls -la "$DIST"
echo "== Done: $DIST/StudyGuard-Setup-$VERSION.exe"
