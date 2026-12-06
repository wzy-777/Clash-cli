#!/bin/sh
# Adds the signed Clash CLI apt repository and installs the package.
# Usage: curl -fsSL https://wzy-777.github.io/Clash-cli/install.sh | sudo sh
set -eu

base="${CLASH_CLI_REPO_URL:-https://wzy-777.github.io/Clash-cli}"
keyring=/etc/apt/keyrings/clash-cli.gpg
sources=/etc/apt/sources.list.d/clash-cli.list

if [ "$(id -u)" -ne 0 ]; then
  echo "install.sh: run as root: curl -fsSL $base/install.sh | sudo sh" >&2
  exit 1
fi
if ! command -v apt-get >/dev/null 2>&1; then
  echo "install.sh: apt-get not found; this installer supports Debian/Ubuntu only" >&2
  exit 1
fi

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL "$1" -o "$2"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -qO "$2" "$1"; }
else
  echo "install.sh: curl or wget is required" >&2
  exit 1
fi

install -d -m 0755 /etc/apt/keyrings
fetch "$base/clash-cli.gpg" "$keyring"
[ -s "$keyring" ] || { echo "install.sh: failed to download the apt key" >&2; exit 1; }
printf 'deb [signed-by=%s] %s/ stable main\n' "$keyring" "$base" > "$sources"

apt-get update
apt-get install -y clash-cli

echo
echo "Clash CLI installed. Enable the background daemon with:"
echo "  systemctl --user daemon-reload"
echo "  systemctl --user enable --now clash-cli.service"
