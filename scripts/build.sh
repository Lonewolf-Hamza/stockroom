#!/usr/bin/env bash
# Builds Stockroom for Mac, Windows and Linux into dist/. Usage: scripts/build.sh [version]
# The Windows installer needs NSIS (makensis): apt install nsis / brew install makensis.
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${1:-$(git describe --tags --always 2>/dev/null || echo dev)}"
NUM=$(echo "$VERSION" | sed -E 's/^v//; s/[^0-9.].*$//')   # 1.2.3 for Windows version fields
[[ "$NUM" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || NUM=0.0.0
LDFLAGS="-s -w -X main.version=$VERSION"
rm -rf dist && mkdir -p dist

common() { # folder
  cp docs/START-HERE.txt "$1/"
  mkdir -p "$1/guides" && cp docs/*.md "$1/guides/"
}
zipup() { # folder-name
  (cd dist && zip -qr "$1.zip" "$1")
  rm -rf "dist/$1"
  echo "  dist/$1.zip"
}
build() { # os arch folder-name binary-name
  local dir="dist/$3"
  mkdir -p "$dir"
  CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags "$LDFLAGS" -o "$dir/$4" .
  common "$dir"
  [ "$1" = linux ] && cp deploy/linux/install.sh deploy/linux/stockroom.service "$dir/"
  zipup "$3"
}

echo "Building Stockroom $VERSION"
build darwin  arm64 "Stockroom-$VERSION-mac-apple-silicon" Stockroom
build darwin  amd64 "Stockroom-$VERSION-mac-intel"         Stockroom
build linux   amd64 "Stockroom-$VERSION-linux-x64"         stockroom
build linux   arm64 "Stockroom-$VERSION-linux-arm64"       stockroom

# Windows: the icon, version and display settings go into the .exe files.
go run github.com/tc-hib/go-winres@v0.3.3 make --in desktop/winres/winres.json --out rsrc --arch amd64 \
  --product-version "$NUM.0" --file-version "$NUM.0"
trap 'rm -f rsrc_windows_*.syso' EXIT

# The Windows app (its own window, no console) and its installer.
app="dist/Stockroom-$VERSION-windows"
mkdir -p "$app"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS -H windowsgui -X main.edition=desktop" -o "$app/Stockroom.exe" .
common "$app"
if command -v makensis >/dev/null; then
  makensis -V2 -DVERSION="$NUM" -DSRC="$PWD/$app" -DOUT="$PWD/dist/Stockroom-$VERSION-windows-setup.exe" desktop/installer.nsi
  echo "  dist/Stockroom-$VERSION-windows-setup.exe"
  # Same file under a fixed name, so .../releases/latest/download/Stockroom-windows-setup.exe always works.
  cp "dist/Stockroom-$VERSION-windows-setup.exe" dist/Stockroom-windows-setup.exe
else
  echo "  (makensis not found: skipping the Windows installer)"
fi
zipup "Stockroom-$VERSION-windows"   # the same app without installing, for USB sticks and testing

# The Windows server: runs as a service with no window, for the office server.
srv="dist/Stockroom-$VERSION-windows-server"
mkdir -p "$srv"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$srv/stockroom-server.exe" .
common "$srv"
cp deploy/windows/*.bat "$srv/"
zipup "Stockroom-$VERSION-windows-server"
