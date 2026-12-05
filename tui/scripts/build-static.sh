#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

out="${OUT_DIR:-dist}"
version="${VERSION:-0.1.0}"
targets=("$@")
if [ "${#targets[@]}" -eq 0 ]; then
  targets=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64)
fi

mkdir -p "$out"
for target in "${targets[@]}"; do
  if [[ "$target" != */* ]]; then
    echo "invalid target '$target' (want os/arch)" >&2
    exit 1
  fi
  os="${target%%/*}"
  arch="${target#*/}"
  case "$os" in
    linux|darwin) ;;
    *)
      echo "unsupported target '$target': only linux and darwin are supported" >&2
      exit 1
      ;;
  esac
  name="flclash-tui-$os-$arch"
  echo "building $out/$name"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$version" \
    -o "$out/$name" ./cmd/flclash-tui
done
