#!/usr/bin/env bash
set -euo pipefail
umask 022

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

version="${VERSION:-0.1.0}"
arch="${ARCH:-$(dpkg --print-architecture)}"
out="${OUT_DIR:-dist}"
stage_name="flclash-tui_${version}_${arch}"
stage="$out/$stage_name"
deb="$out/${stage_name}.deb"

for binary in flclash-tui flclash-tui-core flclash-tui-helper; do
  if [[ ! -x "bin/$binary" ]]; then
    echo "missing bin/$binary; run make bundle first" >&2
    exit 1
  fi
done
if [[ ! -d ../assets/data ]]; then
  echo "missing ../assets/data; run from a full checkout" >&2
  exit 1
fi
core_hash="$(sha256sum bin/flclash-tui-core | cut -d' ' -f1)"
if ! grep -a -F -q "$core_hash" bin/flclash-tui-helper; then
  echo "helper does not embed the current core hash ($core_hash)" >&2
  exit 1
fi

rm -rf "$stage"
mkdir -p \
  "$stage/DEBIAN" \
  "$stage/usr/bin" \
  "$stage/usr/lib/flclash-tui/assets/data" \
  "$stage/usr/lib/systemd/user" \
  "$stage/usr/share/doc/flclash-tui"

install -m 0755 bin/flclash-tui "$stage/usr/bin/flclash-tui"
install -m 0755 bin/flclash-tui-core "$stage/usr/lib/flclash-tui/flclash-tui-core"
install -m 0755 bin/flclash-tui-helper "$stage/usr/lib/flclash-tui/flclash-tui-helper"
install -m 0644 ../assets/data/* "$stage/usr/lib/flclash-tui/assets/data/"
install -m 0644 contrib/flclash-tui.service "$stage/usr/lib/systemd/user/flclash-tui.service"
install -m 0644 README.md "$stage/usr/share/doc/flclash-tui/README.md"
install -m 0644 ../LICENSE "$stage/usr/share/doc/flclash-tui/copyright"

installed_kb="$(du -sk "$stage" | cut -f1)"
cat > "$stage/DEBIAN/control" <<EOF
Package: flclash-tui
Version: $version
Section: net
Priority: optional
Architecture: $arch
Depends: libc6 (>= 2.34), libgcc-s1
Recommends: ca-certificates
Installed-Size: $installed_kb
Maintainer: FlClash TUI <flclash-tui@localhost>
Description: FlClash terminal client
 A terminal client for FlClash. It runs the ClashMeta Core in-process, can
 expose it through a daemon so the proxy survives the TUI, and supports TUN
 through a privileged helper.
EOF

cat > "$stage/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if [ "$1" = "configure" ]; then
    echo "Enable the background daemon for your user:"
    echo "  systemctl --user daemon-reload"
    echo "  systemctl --user enable --now flclash-tui.service"
    echo "Keep it running after logout: loginctl enable-linger \$USER"
fi
EOF
chmod 0755 "$stage/DEBIAN/postinst"

mkdir -p "$out"
dpkg-deb --build --root-owner-group "$stage" "$deb" >/dev/null
sha256sum "$deb" > "$deb.sha256"
echo "packaged $deb"
