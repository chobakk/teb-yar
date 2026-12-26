#!/usr/bin/env bash
# Builds dist/TebYar.exe on any system with Go: build/build.sh 1.2.3
set -euo pipefail
cd "$(dirname "$0")/.."
V=${1:?usage: build/build.sh VERSION}
V=${V#v}

go run github.com/tc-hib/go-winres@v0.3.3 make --in build/winres.json --arch amd64 \
  --out cmd/tebyar/rsrc --file-version "${V%%-*}" --product-version "${V%%-*}"

mkdir -p dist
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -H windowsgui -X main.version=$V" -o dist/TebYar.exe ./cmd/tebyar
echo "dist/TebYar.exe $V"
