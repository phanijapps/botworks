#!/usr/bin/env bash
# Explicit operator setup of a local Ubuntu LibreOffice runtime, without sudo.
set -euo pipefail
runtime="${ZBOT_HOME:-$HOME/.zbot}/runtime/artifacts/office"
mkdir -p "$runtime/packages" "$runtime/root"
apt-get -s install --no-install-recommends libreoffice-core libreoffice-writer libreoffice-impress libreoffice-calc |
  awk '/^Inst / {sub(/^\(/,"",$3); print $2 "=" $3}' > "$runtime/packages.txt"
if [[ -s "$runtime/packages.txt" ]]; then
  (cd "$runtime/packages"; xargs -r apt-get download < "$runtime/packages.txt")
fi
for deb in "$runtime/packages"/*.deb; do
  [[ -f "$deb" ]] || continue
  dpkg-deb -x "$deb" "$runtime/root"
done
# Ubuntu's LibreOffice post-install normally prepares this registry file.
cp "$runtime/root/usr/lib/libreoffice/share/.registry/main.xcd" "$runtime/root/etc/libreoffice/registry/main.xcd"
echo "Local Office preview runtime is ready at $runtime/root."
