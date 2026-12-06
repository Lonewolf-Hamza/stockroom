#!/usr/bin/env bash
# Builds Stockroom for Mac, Windows and Linux into dist/. Usage: scripts/build.sh [version]
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${1:-$(git describe --tags --always 2>/dev/null || echo dev)}"
rm -rf dist && mkdir -p dist
build() { # os arch folder-name binary-name
  local dir="dist/$3"
  mkdir -p "$dir"
  CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$dir/$4" .
  cp docs/START-HERE.txt "$dir/"
  mkdir -p "$dir/guides" && cp docs/*.md "$dir/guides/"
  case $1 in
    windows) cp deploy/windows/*.bat "$dir/" ;;
    linux)   cp deploy/linux/install.sh deploy/linux/stockroom.service "$dir/" ;;
  esac
  (cd dist && zip -qr "$3.zip" "$3")
  rm -rf "$dir"
  echo "  dist/$3.zip"
}
echo "Building Stockroom $VERSION"
build darwin  arm64 "Stockroom-$VERSION-mac-apple-silicon" Stockroom
build darwin  amd64 "Stockroom-$VERSION-mac-intel"         Stockroom
build windows amd64 "Stockroom-$VERSION-windows"           Stockroom.exe
build linux   amd64 "Stockroom-$VERSION-linux-x64"         stockroom
build linux   arm64 "Stockroom-$VERSION-linux-arm64"       stockroom
