#!/usr/bin/env bash
set -euo pipefail
source_dir="$1"; output_dir="$2"; version="$3"; target_arch="$4"
debian_arch="$target_arch"; if [ "$target_arch" = arm64 ]; then debian_arch=arm64; fi
stage="$(mktemp -d)"
trap 'rm -rf -- "$stage"' EXIT
mkdir -p "$stage/opt/desktun" "$stage/DEBIAN" "$stage/usr/share/applications" "$stage/usr/share/icons/hicolor/256x256/apps" "$stage/usr/share/polkit-1/actions"
cp -R -- "$source_dir/." "$stage/opt/desktun/"
install -m644 "$source_dir/desktun.desktop" "$stage/usr/share/applications/"
install -m644 "$source_dir/desktun.png" "$stage/usr/share/icons/hicolor/256x256/apps/"
install -m644 "$source_dir/com.jerbe.desktun.policy" "$stage/usr/share/polkit-1/actions/"
cat > "$stage/DEBIAN/control" <<EOF
Package: desktun
Version: $version
Architecture: $debian_arch
Maintainer: DeskTun
Depends: libgtk-3-0, libwebkit2gtk-4.1-0, polkitd | policykit-1, pkexec, iproute2, systemd-resolved | systemd
Section: net
Priority: optional
Description: Desktop SOCKS5 tunnel manager built on tun2socks
EOF
cat > "$stage/DEBIAN/preinst" <<'EOF'
#!/bin/sh
set -e
for path in /opt /opt/desktun; do
  if [ -L "$path" ]; then echo 'Unsafe installation symlink.' >&2; exit 1; fi
  if [ -e "$path" ] && [ -n "$(find -P "$path" -maxdepth 0 \( ! -user root -o -perm /022 \) -print -quit)" ]; then echo 'Unsafe installation permissions.' >&2; exit 1; fi
done
if [ -d /opt/desktun ] && [ -n "$(find -P /opt/desktun -xdev \( -type l -o ! -user root -o -perm /022 \) -print -quit)" ]; then echo 'Unsafe files in the installation directory.' >&2; exit 1; fi
if pgrep -f '^/opt/desktun/desktun-helper( |$)' >/dev/null; then echo 'Quit DeskTun before removing or upgrading.' >&2; exit 1; fi
if [ -x /opt/desktun/desktun-helper ]; then /opt/desktun/desktun-helper --recover; fi
EOF
cp "$stage/DEBIAN/preinst" "$stage/DEBIAN/prerm"
chmod 755 "$stage/DEBIAN/preinst" "$stage/DEBIAN/prerm"
dpkg-deb --root-owner-group --build "$stage" "$output_dir/DeskTun-$version-linux-$target_arch.deb"
