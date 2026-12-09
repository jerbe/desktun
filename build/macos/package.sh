#!/usr/bin/env bash
set -euo pipefail
source_dir="$1"; output_dir="$2"; version="$3"; target_arch="$4"
stage="$(mktemp -d)"
trap 'rm -rf -- "$stage"' EXIT
mkdir -p "$stage/root/Applications" "$stage/root/Library/Application Support/DeskTun" "$stage/root/Library/PrivilegedHelperTools" "$stage/scripts"
ditto "$source_dir/DeskTun.app" "$stage/root/Applications/DeskTun.app"
ditto "$source_dir/core" "$stage/root/Library/Application Support/DeskTun/core"
ditto "$source_dir/notices" "$stage/root/Library/Application Support/DeskTun/notices"
install -m755 "$source_dir/helpers/desktun-helper" "$stage/root/Library/PrivilegedHelperTools/com.jerbe.desktun-helper"
chmod 755 "$stage/root/Applications/DeskTun.app/Contents/MacOS/desktun" "$stage/root/Library/Application Support/DeskTun/core/tun2socks"
cat > "$stage/scripts/preinstall" <<'EOF'
#!/bin/sh
set -e
for path in /Library '/Library/Application Support' '/Library/Application Support/DeskTun' /Library/PrivilegedHelperTools /Library/PrivilegedHelperTools/com.jerbe.desktun-helper; do
  if [ -L "$path" ]; then echo 'Unsafe installation symlink.' >&2; exit 1; fi
  if [ -e "$path" ] && [ -n "$(find -P "$path" -prune \( ! -user root -o -perm -020 -o -perm -002 \) -print)" ]; then echo 'Unsafe installation permissions.' >&2; exit 1; fi
done
if [ -d '/Library/Application Support/DeskTun' ] && [ -n "$(find -P '/Library/Application Support/DeskTun' -xdev \( -type l -o ! -user root -o -perm -020 -o -perm -002 \) -print -quit)" ]; then echo 'Unsafe files in the installation directory.' >&2; exit 1; fi
if [ -L /Applications ] || [ -L /Applications/DeskTun.app ]; then echo 'Unsafe application link.' >&2; exit 1; fi
if [ -d /Applications/DeskTun.app ] && [ -n "$(find -P /Applications/DeskTun.app -type l -print -quit)" ]; then echo 'Unsafe links in the existing application.' >&2; exit 1; fi
if pgrep -f '^/Library/PrivilegedHelperTools/com.jerbe.desktun-helper( |$)' >/dev/null; then echo 'Quit DeskTun before upgrading.' >&2; exit 1; fi
if [ -x /Library/PrivilegedHelperTools/com.jerbe.desktun-helper ]; then /Library/PrivilegedHelperTools/com.jerbe.desktun-helper --recover; fi
EOF
chmod 755 "$stage/scripts/preinstall"
if [ -n "${APPLE_SIGN_IDENTITY:-}" ]; then
  codesign --force --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$stage/root/Library/PrivilegedHelperTools/com.jerbe.desktun-helper"
  codesign --force --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$stage/root/Library/Application Support/DeskTun/core/tun2socks"
  codesign --force --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$stage/root/Applications/DeskTun.app"
  core_hash="$(shasum -a 256 "$stage/root/Library/Application Support/DeskTun/core/tun2socks" | awk '{print $1}')"
  plutil -replace files.tun2socks -string "$core_hash" "$stage/root/Library/Application Support/DeskTun/core/manifest.json"
  plutil -convert json "$stage/root/Library/Application Support/DeskTun/core/manifest.json"
fi
unsigned="$output_dir/DeskTun-$version-darwin-$target_arch-unsigned.pkg"
pkgbuild --root "$stage/root" --scripts "$stage/scripts" --identifier com.jerbe.desktun --version "$version" --install-location / "$unsigned"
if [ -n "${APPLE_INSTALLER_IDENTITY:-}" ]; then
  signed="$output_dir/DeskTun-$version-darwin-$target_arch.pkg"
  productsign --sign "$APPLE_INSTALLER_IDENTITY" "$unsigned" "$signed"
  if [ -n "${APPLE_NOTARY_PROFILE:-}" ]; then xcrun notarytool submit "$signed" --keychain-profile "$APPLE_NOTARY_PROFILE" --wait; xcrun stapler staple "$signed"; fi
fi
