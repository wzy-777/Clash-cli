#!/usr/bin/env bash
# Rebuilds the signed Debian repository published on the gh-pages branch:
#   tool/apt-repo.sh <site-dir> <deb-dir>
# <site-dir> is the gh-pages checkout, <deb-dir> holds the .deb files to publish.
# KEEP_VERSIONS (default 3) bounds retained versions per architecture so the
# Pages site stays under its soft size limit.
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo "usage: $0 SITE_DIR DEB_DIR" >&2
  exit 2
fi

site="$1"
debs="$2"
keep="${KEEP_VERSIONS:-3}"
pool="$site/pool/main/c/clash-cli"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

command -v dpkg-scanpackages >/dev/null 2>&1 || {
  echo "dpkg-scanpackages is required (install dpkg-dev)" >&2
  exit 1
}
[[ -d "$debs" ]] || { echo "missing .deb directory: $debs" >&2; exit 1; }

shopt -s nullglob
sources=("$debs"/*.deb)
[[ ${#sources[@]} -gt 0 ]] || { echo "no .deb files under $debs" >&2; exit 1; }
shopt -u nullglob

mkdir -p "$pool" "$site/dists/stable/main"
for deb in "${sources[@]}"; do
  cp -f "$deb" "$pool/"
done

# Filenames are clash-cli_<version>_<arch>.deb; Debian versions never contain "_",
# so the trailing segment is always the architecture.
declare -A versions=()
shopt -s nullglob
for deb in "$pool"/clash-cli_*.deb; do
  name="${deb##*/}"
  rest="${name#clash-cli_}"
  arch="${rest##*_}"
  arch="${arch%.deb}"
  ver="${rest%_${arch}.deb}"
  versions[$arch]+="${ver}"$'\n'
done
shopt -u nullglob
[[ ${#versions[@]} -gt 0 ]] || { echo "no clash-cli_*.deb packages in $pool" >&2; exit 1; }

for arch in "${!versions[@]}"; do
  mapfile -t found < <(printf '%s' "${versions[$arch]}" | sort -V)
  if (( ${#found[@]} > keep )); then
    for ((i = 0; i < ${#found[@]} - keep; i++)); do
      rm -f "$pool/clash-cli_${found[$i]}_${arch}.deb"
    done
  fi
done

# Index the surviving packages. Old debs stay downloadable from the pool but
# KEEP_VERSIONS above is what bounds the site; apt picks the highest version.
archs=()
for arch in $(printf '%s\n' "${!versions[@]}" | sort); do
  dir="$site/dists/stable/main/binary-$arch"
  mkdir -p "$dir"
  (cd "$site" && dpkg-scanpackages --multiversion --arch "$arch" pool /dev/null) > "$dir/Packages"
  [[ -s "$dir/Packages" ]] || { echo "no packages indexed for $arch" >&2; exit 1; }
  gzip -9nc "$dir/Packages" > "$dir/Packages.gz"
  archs+=("$arch")
done

# Drop index directories for architectures that are no longer published.
for dir in "$site"/dists/stable/main/binary-*; do
  [[ -d "$dir" ]] || continue
  arch="${dir##*binary-}"
  printf '%s\n' "${archs[@]}" | grep -qx "$arch" || rm -rf "$dir"
done

release="$site/dists/stable/Release"
{
  echo "Origin: Clash CLI"
  echo "Label: Clash CLI"
  echo "Suite: stable"
  echo "Codename: stable"
  echo "Architectures: ${archs[*]}"
  echo "Components: main"
  echo "Description: Clash CLI Debian repository"
  echo "Date: $(date -Ru)"
  echo "MD5Sum:"
  while IFS= read -r file; do
    printf ' %s %16s %s\n' \
      "$(md5sum "$file" | cut -d' ' -f1)" \
      "$(stat -c %s "$file")" \
      "${file#"$site/dists/stable/"}"
  done < <(find "$site/dists/stable" -type f \( -name Packages -o -name Packages.gz \) | sort)
  echo "SHA256:"
  while IFS= read -r file; do
    printf ' %s %16s %s\n' \
      "$(sha256sum "$file" | cut -d' ' -f1)" \
      "$(stat -c %s "$file")" \
      "${file#"$site/dists/stable/"}"
  done < <(find "$site/dists/stable" -type f \( -name Packages -o -name Packages.gz \) | sort)
} > "$release"

key="${GPG_KEY_ID:-}"
if [[ -z "$key" ]]; then
  key="$(gpg --batch --list-secret-keys --with-colons 2>/dev/null | awk -F: '/^sec:/{print $5; exit}' || true)"
fi
[[ -n "$key" ]] || { echo "no GPG signing key: import one or set GPG_KEY_ID" >&2; exit 1; }

gpg --batch --yes --local-user "$key" --clearsign -o "$site/dists/stable/InRelease" "$release"
gpg --batch --yes --local-user "$key" --armor --detach-sign -o "$site/dists/stable/Release.gpg" "$release"
gpg --batch --export "$key" > "$site/clash-cli.gpg"
[[ -s "$site/clash-cli.gpg" ]] || { echo "failed to export the public keyring for $key" >&2; exit 1; }
[[ -f "$script_dir/install.sh" ]] || { echo "missing $script_dir/install.sh" >&2; exit 1; }
cp -f "$script_dir/install.sh" "$site/install.sh"
chmod 0755 "$site/install.sh"
[[ -f "$script_dir/site/index.html" ]] || { echo "missing $script_dir/site/index.html" >&2; exit 1; }
cp -f "$script_dir/site/index.html" "$site/index.html"
: > "$site/.nojekyll"

echo "apt repository: $(ls "$pool" | wc -l) package(s) for ${archs[*]}"
