#!/usr/bin/env bash
set -euo pipefail
export CGO_ENABLED=0
cd "$(dirname "$0")/.."
mkdir -p bin
echo "Building Universal Dens binaries (Zero CGo)..."
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o bin/dens.exe ./cmd/dens
GOOS=linux   GOARCH=amd64 go build -ldflags="-s -w" -o bin/dens-linux-amd64 ./cmd/dens
GOOS=linux   GOARCH=arm64 go build -ldflags="-s -w" -o bin/dens-linux-arm64 ./cmd/dens
GOOS=darwin  GOARCH=amd64 go build -ldflags="-s -w" -o bin/dens-darwin-amd64 ./cmd/dens
GOOS=darwin  GOARCH=arm64 go build -ldflags="-s -w" -o bin/dens-darwin-arm64 ./cmd/dens
ls -lh bin/
