#!/usr/bin/env bash
set -euo pipefail
if [ "$(id -u)" != 0 ]; then echo 'Run with sudo.' >&2; exit 1; fi
source_dir="$(cd -- "$(dirname -- "$0")" && pwd)"
target_dir='/opt/desktun'
check_destination() {
  local current="$1" owner permissions
  while :; do
    if [ -L "$current" ]; then echo "Unsafe symlink: $current" >&2; exit 1; fi
    if [ -e "$current" ]; then
      read -r owner permissions < <(stat -c '%u %a' -- "$current")
      if [ "$owner" != 0 ] || (( (8#$permissions & 022) != 0 )); then echo "Unsafe ownership or permissions: $current" >&2; exit 1; fi
    fi
    if [ "$current" = / ]; then break; fi
    current="$(dirname -- "$current")"
  done
}
check_destination "$target_dir"
if [ -d "$target_dir" ]; then
  while IFS= read -r -d '' entry; do check_destination "$entry"; done < <(find -P "$target_dir" -xdev -print0)
fi
for destination in /usr/share/applications/desktun.desktop /usr/share/icons/hicolor/256x256/apps/desktun.png /usr/share/polkit-1/actions/com.jerbe.desktun.policy; do check_destination "$destination"; done
if [ -n "$(find -P "$source_dir" -type l -print -quit)" ]; then echo 'The installation source must not contain symbolic links.' >&2; exit 1; fi
if pgrep -f '^/opt/desktun/desktun-helper( |$)' >/dev/null; then echo 'Quit DeskTun before installing.' >&2; exit 1; fi
if [ -x "$target_dir/desktun-helper" ]; then "$target_dir/desktun-helper" --recover; fi
install -d -o root -g root -m 755 "$target_dir"
cp -R -- "$source_dir/." "$target_dir/"
chown -R root:root "$target_dir"
chmod -R go-w "$target_dir"
chmod 755 "$target_dir/desktun" "$target_dir/desktun-helper" "$target_dir/core/tun2socks"
install -Dm644 "$source_dir/desktun.desktop" /usr/share/applications/desktun.desktop
install -Dm644 "$source_dir/desktun.png" /usr/share/icons/hicolor/256x256/apps/desktun.png
install -Dm644 "$source_dir/com.jerbe.desktun.policy" /usr/share/polkit-1/actions/com.jerbe.desktun.policy
echo 'DeskTun installed. Launch it as your normal desktop user.'
