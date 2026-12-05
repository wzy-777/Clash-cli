#!/usr/bin/env bash
set -euo pipefail
umask 022

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

version="${VERSION:-0.1.0}"
arch="${ARCH:-$(dpkg --print-architecture)}"
out="${OUT_DIR:-dist}"
stage_name="clash-cli_${version}_${arch}"
stage="$out/$stage_name"
deb="$out/${stage_name}.deb"

for binary in clash-cli clash-cli-core clash-cli-helper; do
  if [[ ! -x "bin/$binary" ]]; then
    echo "missing bin/$binary; run make bundle first" >&2
    exit 1
  fi
done
if [[ ! -d ../assets/data ]]; then
  echo "missing ../assets/data; run from a full checkout" >&2
  exit 1
fi
core_hash="$(sha256sum bin/clash-cli-core | cut -d' ' -f1)"
if ! grep -a -F -q "$core_hash" bin/clash-cli-helper; then
  echo "helper does not embed the current core hash ($core_hash)" >&2
  exit 1
fi

rm -rf "$stage"
mkdir -p \
  "$stage/DEBIAN" \
  "$stage/usr/bin" \
  "$stage/usr/lib/clash-cli/assets/data" \
  "$stage/usr/lib/systemd/user" \
  "$stage/usr/share/doc/clash-cli"

install -m 0755 bin/clash-cli "$stage/usr/bin/clash-cli"
install -m 0755 bin/clash-cli-core "$stage/usr/lib/clash-cli/clash-cli-core"
install -m 0755 bin/clash-cli-helper "$stage/usr/lib/clash-cli/clash-cli-helper"
install -m 0644 ../assets/data/* "$stage/usr/lib/clash-cli/assets/data/"
install -m 0644 contrib/clash-cli.service "$stage/usr/lib/systemd/user/clash-cli.service"
install -m 0644 README.md "$stage/usr/share/doc/clash-cli/README.md"
install -m 0644 ../LICENSE "$stage/usr/share/doc/clash-cli/copyright"

installed_kb="$(du -sk "$stage" | cut -f1)"
cat > "$stage/DEBIAN/control" <<EOF
Package: clash-cli
Version: $version
Section: net
Priority: optional
Architecture: $arch
Depends: libc6 (>= 2.34), libgcc-s1
Recommends: ca-certificates
Installed-Size: $installed_kb
Maintainer: Clash CLI <clash-cli@localhost>
Description: Clash CLI terminal client
 Clash CLI runs the ClashMeta Core in-process, can
 expose it through a daemon so the proxy survives the TUI, and supports TUN
 through a privileged helper.
EOF

cat > "$stage/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if [ "$1" = "configure" ]; then
    echo "Enable the background daemon for your user:"
    echo "  systemctl --user daemon-reload"
    echo "  systemctl --user enable --now clash-cli.service"
    echo "Keep it running after logout: loginctl enable-linger \$USER"
fi
EOF
chmod 0755 "$stage/DEBIAN/postinst"

mkdir -p "$out"
dpkg-deb --build --root-owner-group "$stage" "$deb" >/dev/null
sha256sum "$deb" > "$deb.sha256"
echo "packaged $deb"
