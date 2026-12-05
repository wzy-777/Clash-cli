#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

version="${VERSION:-0.1.0}"
target="${1:-linux/amd64}"
if [[ "$target" != linux/* ]]; then
  echo "package-linux.sh only packages Linux targets, got '$target'" >&2
  exit 1
fi
arch="${target#linux/}"
out="${OUT_DIR:-dist}"
stage_name="flclash-tui-$version-linux-$arch"
stage="$out/$stage_name"
archive="$out/$stage_name.tar.gz"

for binary in flclash-tui flclash-tui-core flclash-tui-helper; do
  if [[ ! -x "bin/$binary" ]]; then
    echo "missing bin/$binary; run make bundle first" >&2
    exit 1
  fi
done

core_hash="$(sha256sum bin/flclash-tui-core | cut -d' ' -f1)"
if ! grep -a -F -q "$core_hash" bin/flclash-tui-helper; then
  echo "helper does not embed the current core hash ($core_hash)" >&2
  exit 1
fi
if [[ ! -d ../assets/data ]]; then
  echo "missing ../assets/data; run from a full checkout" >&2
  exit 1
fi

rm -rf "$stage"
mkdir -p "$stage"
cp bin/flclash-tui bin/flclash-tui-core bin/flclash-tui-helper "$stage/"
cp -R ../assets "$stage/assets"
cp README.md ../LICENSE "$stage/"
chmod 0755 "$stage/flclash-tui" "$stage/flclash-tui-core" "$stage/flclash-tui-helper"

mkdir -p "$out"
tar -C "$out" -czf "$archive" "$stage_name"
sha256sum "$archive" > "$archive.sha256"
echo "packaged $archive"
