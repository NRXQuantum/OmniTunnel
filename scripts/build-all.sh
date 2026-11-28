#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-dev}"
OUT_DIR="dist"
mkdir -p "$OUT_DIR"

LDFLAGS="-s -w -X github.com/omnitunnel/omnitunnel/internal/cli.Version=${VERSION}"

TARGETS=(
  "linux/amd64"
  "linux/arm64"
  "darwin/amd64"
  "darwin/arm64"
  "windows/amd64"
  "windows/arm64"
  "android/arm64"
)

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  EXT=""
  if [ "$GOOS" = "windows" ]; then
    EXT=".exe"
  fi
  OUT_NAME="omnitunnel-${GOOS}-${GOARCH}${EXT}"
  echo "Building ${OUT_NAME}..."
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -trimpath -ldflags="$LDFLAGS" -o "${OUT_DIR}/${OUT_NAME}" .
done

echo "All binaries built in ${OUT_DIR}/"
