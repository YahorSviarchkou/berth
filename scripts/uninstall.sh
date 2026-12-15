#!/bin/sh
# Removes what install.sh installed for the current user.
set -eu

bin_dir="$HOME/.local/bin"
data_dir="${XDG_DATA_HOME:-$HOME/.local/share}"
app_dir="$data_dir/applications"
icon_root="$data_dir/icons/hicolor"

for f in "$bin_dir/berth" "$app_dir/berth.desktop" "$icon_root/256x256/apps/berth.png"; do
	if [ -e "$f" ]; then
		rm -f "$f"
		printf 'Removed %s\n' "$f"
	fi
done

if command -v update-desktop-database >/dev/null 2>&1 && [ -d "$app_dir" ]; then
	update-desktop-database "$app_dir" >/dev/null 2>&1 || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1 && [ -d "$icon_root" ]; then
	gtk-update-icon-cache -f -t "$icon_root" >/dev/null 2>&1 || true
fi
