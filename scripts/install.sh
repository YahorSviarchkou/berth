#!/bin/sh
# Installs Berth for the current user, without sudo.
#
# Run it from the unpacked release tarball (or the folder `wails3 task
# install` stages); it expects berth, berth.desktop and berth.png next to it.
#
#   binary        ~/.local/bin/berth
#   desktop file  ~/.local/share/applications/berth.desktop
#   icon          ~/.local/share/icons/hicolor/256x256/apps/berth.png
#
# uninstall.sh removes the same three files.
set -eu

src=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
bin_dir="$HOME/.local/bin"
data_dir="${XDG_DATA_HOME:-$HOME/.local/share}"
app_dir="$data_dir/applications"
icon_root="$data_dir/icons/hicolor"
icon_dir="$icon_root/256x256/apps"

warn() {
	printf 'warning: %s\n' "$*" >&2
}

for f in berth berth.desktop berth.png; do
	if [ ! -f "$src/$f" ]; then
		printf 'error: %s not found in %s\n' "$f" "$src" >&2
		exit 1
	fi
done

mkdir -p "$bin_dir" "$app_dir" "$icon_dir"

# Copy next to the target and rename, so a running Berth does not block the
# update ("Text file busy").
cp "$src/berth" "$bin_dir/.berth.new"
chmod 755 "$bin_dir/.berth.new"
mv -f "$bin_dir/.berth.new" "$bin_dir/berth"

# GNOME may not have ~/.local/bin on its PATH, so the menu entry runs the
# binary by its absolute path. The desktop entry spec allows a quoted Exec.
exec_path="$bin_dir/berth"
case $exec_path in
*' '*) exec_value="\"$exec_path\"" ;;
*) exec_value=$exec_path ;;
esac
exec_escaped=$(printf '%s\n' "$exec_value" | sed 's/[\\&|]/\\&/g')
sed "s|^Exec=.*|Exec=$exec_escaped|" "$src/berth.desktop" >"$app_dir/.berth.desktop.new"
mv -f "$app_dir/.berth.desktop.new" "$app_dir/berth.desktop"

cp "$src/berth.png" "$icon_dir/berth.png"

if command -v update-desktop-database >/dev/null 2>&1; then
	update-desktop-database "$app_dir" >/dev/null 2>&1 || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
	gtk-update-icon-cache -f -t "$icon_root" >/dev/null 2>&1 || true
fi

printf 'Installed Berth:\n  %s\n  %s\n  %s\n' \
	"$bin_dir/berth" "$app_dir/berth.desktop" "$icon_dir/berth.png"

# Checks below only warn: Berth is installed either way.

if command -v dpkg >/dev/null 2>&1; then
	missing=
	for pkg in libgtk-3-0 libwebkit2gtk-4.1-0; do
		if ! dpkg -s "$pkg" 2>/dev/null | grep -q '^Status: install ok installed'; then
			missing="$missing $pkg"
		fi
	done
	if [ -n "$missing" ]; then
		warn "missing runtime packages:$missing"
		warn "  install them with: sudo apt install$missing"
	fi
fi

if ! command -v docker >/dev/null 2>&1; then
	warn "the docker CLI is not on the PATH; Berth works without it, but Open in terminal needs it"
fi

user=$(id -un)
if [ "$(id -u)" -ne 0 ] && [ -z "${DOCKER_HOST:-}" ]; then
	# `id -nG` lists the groups of this session, `id -nG <user>` the
	# configured ones: they differ until the user logs in again.
	if ! id -nG "$user" | tr ' ' '\n' | grep -qx docker; then
		warn "$user is not in the docker group, so Berth cannot reach the Docker socket"
		warn "  add it with: sudo usermod -aG docker $user  (then log out and back in)"
	elif ! id -nG | tr ' ' '\n' | grep -qx docker; then
		warn "$user was added to the docker group, but this session predates it: log out and back in"
	fi
fi

case ":${PATH}:" in
*":$bin_dir:"*) ;;
*) printf 'Note: %s is not on your PATH; the app menu entry works anyway.\n' "$bin_dir" ;;
esac

printf 'Start Berth from the app menu, or run %s\n' "$bin_dir/berth"
