#!/usr/bin/env bash
# Vet, test, build the web app (web/dist), then bin/trade_harness.exe (Windows) and bin/trade_harness (Linux).
set -euo pipefail

cd "$(dirname "$0")"

version="$(date +%Y.%m.%d-%H%M)"
ldflags="-X main.version=${version}"

echo "vet..."
go vet ./...

echo "test..."
go test -timeout 15m ./...

# The web app (web/, npm): typecheck, unit tests and build into web/dist,
# which the binary then embeds. Skipped with a note when npm is missing, or
# with SKIP_WEB=1; the binary then embeds whatever web/dist holds (or the
# placeholder page when there is none).
if [ "${SKIP_WEB:-}" = "1" ]; then
  echo "web: skipped (SKIP_WEB=1)"
elif command -v npm >/dev/null 2>&1; then
  echo "web..."
  (
    cd web
    if [ ! -d node_modules ]; then npm ci; fi
    npm test
    npm run build
  )
else
  echo "web: npm not found; building without a new web/dist (docs/ui.md)"
fi

mkdir -p bin

# Embed the built web app when there is one (web/dist, phase 6); without it
# the binary embeds the placeholder page (docs/api.md, "Web app").
tags=""
if [ -f web/dist/index.html ]; then
  tags="webdist"
  echo "embedding web/dist"
fi

# No cgo is needed, and with it on the Linux build would look for a Linux C compiler.
export CGO_ENABLED=0

echo "build windows/amd64..."
GOOS=windows GOARCH=amd64 go build -tags "${tags}" -ldflags "${ldflags}" -o bin/trade_harness.exe ./cmd/trade_harness

echo "build linux/amd64..."
GOOS=linux GOARCH=amd64 go build -tags "${tags}" -ldflags "${ldflags}" -o bin/trade_harness ./cmd/trade_harness

echo "built bin/trade_harness.exe and bin/trade_harness (${version})"
