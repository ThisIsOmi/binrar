#!/usr/bin/env bash
# Builds dist/BinRAR.exe and dist/BinRAR-Setup.exe (cross-compiles from Linux/macOS or runs on Windows).
set -euo pipefail
cd "$(dirname "$0")"
VERSION="${1:-$(git describe --tags --always 2>/dev/null | sed 's/^v//' || echo dev)}"
LDFLAGS="-H windowsgui -s -w -X github.com/ThisIsOmi/binrar/internal/version.Version=${VERSION}"
# Install the resource embedder for the build machine itself, before switching to Windows output.
command -v rsrc >/dev/null || go install github.com/akavel/rsrc@v0.10.2
RSRC="$(command -v rsrc || echo "$(go env GOPATH)/bin/rsrc")"
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
mkdir -p dist
"$RSRC" -manifest assets/app.manifest -ico assets/icon.ico -arch amd64 -o cmd/binrar/rsrc_windows_amd64.syso
"$RSRC" -manifest assets/app.manifest -ico assets/icon.ico -arch amd64 -o cmd/binrar-setup/rsrc_windows_amd64.syso
go build -trimpath -ldflags "$LDFLAGS" -o dist/BinRAR.exe ./cmd/binrar
mkdir -p cmd/binrar-setup/payload && cp dist/BinRAR.exe cmd/binrar-setup/payload/BinRAR.exe
go build -trimpath -ldflags "$LDFLAGS" -o dist/BinRAR-Setup.exe ./cmd/binrar-setup
echo "Built BinRAR ${VERSION}:"; ls -lh dist
