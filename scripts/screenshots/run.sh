#!/usr/bin/env bash
# Takes the pictures on a virtual 1280x800 display and leaves them in the
# folder given as the first argument. Run prepare.sh first.
set -euo pipefail

out=$(mkdir -p "$1" && cd -- "$1" && pwd)
src=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)

if [ -z "${BERTH_SHOTS_INNER:-}" ]; then
	export BERTH_SHOTS_INNER=1
	exec xvfb-run -a -s '-screen 0 1280x800x24' dbus-run-session -- "$0" "$out"
fi

# take.py finds buttons and texts through the accessibility tree.
gdbus call --session --dest org.a11y.Bus --object-path /org/a11y/bus \
	--method org.freedesktop.DBus.Properties.Set org.a11y.Status IsEnabled '<true>' > /dev/null

xsetroot -solid '#141619'
openbox --config-file "$src/openbox.xml" &
wm=$!
trap 'kill "$wm"' EXIT

# The system's Python has the bindings of AT-SPI.
/usr/bin/python3 "$src/take.py" "$out"
