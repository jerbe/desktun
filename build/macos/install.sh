#!/usr/bin/env bash
set -euo pipefail
if [ "$(id -u)" != 0 ]; then echo 'Run with sudo.' >&2; exit 1; fi
source_dir="$(cd -- "$(dirname -- "$0")" && pwd)"
check_destination() {
  local current="$1" owner permissions
  while :; do
    if [ -L "$current" ]; then echo "Unsafe symlink: $current" >&2; exit 1; fi
    if [ -e "$current" ]; then
      read -r owner permissions < <(stat -f '%u %Lp' "$current")
      if [ "$owner" != 0 ] || (( (8#$permissions & 022) != 0 )); then echo "Unsafe ownership or permissions: $current" >&2; exit 1; fi
    fi
    if [ "$current" = / ]; then break; fi
    current="$(dirname -- "$current")"
  done
}
for destination in '/Library/Application Support/DeskTun' '/Library/PrivilegedHelperTools/com.jerbe.desktun-helper'; do
  check_destination "$destination"
  if [ -d "$destination" ]; then
    while IFS= read -r -d '' entry; do check_destination "$entry"; done < <(find -P "$destination" -xdev -print0)
  fi
done
if [ -L /Applications ] || [ -L /Applications/DeskTun.app ] || [ -n "$(find -P "$source_dir" -type l -print -quit)" ]; then echo 'Unsafe installation link.' >&2; exit 1; fi
if [ -d /Applications/DeskTun.app ] && [ -n "$(find -P /Applications/DeskTun.app -type l -print -quit)" ]; then echo 'Existing application contains links; refusing privileged overwrite.' >&2; exit 1; fi
if pgrep -f '^/Library/PrivilegedHelperTools/com.jerbe.desktun-helper( |$)' >/dev/null; then echo 'Quit DeskTun before installing.' >&2; exit 1; fi
if [ -x /Library/PrivilegedHelperTools/com.jerbe.desktun-helper ]; then /Library/PrivilegedHelperTools/com.jerbe.desktun-helper --recover; fi
mkdir -p '/Library/Application Support/DeskTun' '/Library/PrivilegedHelperTools'
ditto "$source_dir/DeskTun.app" /Applications/DeskTun.app
ditto "$source_dir/core" '/Library/Application Support/DeskTun/core'
ditto "$source_dir/notices" '/Library/Application Support/DeskTun/notices'
install -o root -g wheel -m 755 "$source_dir/helpers/desktun-helper" /Library/PrivilegedHelperTools/com.jerbe.desktun-helper
chmod 755 /Applications/DeskTun.app/Contents/MacOS/desktun '/Library/Application Support/DeskTun/core/tun2socks'
chown -R root:wheel '/Library/Application Support/DeskTun'
chmod -R go-w '/Library/Application Support/DeskTun'
echo 'DeskTun installed. Open it from Applications as your normal user.'
