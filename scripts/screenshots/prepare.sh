#!/usr/bin/env bash
# Puts the demo projects of the screenshots in ~/projects and the scenarios
# and Dockerfile apps in Berth's store, and gets the images. Nothing runs
# afterwards: take.py starts the projects in front of the open window.
#
# It empties Docker and overwrites Berth's store first, so it only runs on
# a GitHub runner.
set -euo pipefail

if [ "${GITHUB_ACTIONS:-}" != true ]; then
	echo "error: this empties Docker; it runs only in GitHub Actions" >&2
	exit 1
fi

src=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
projects="$HOME/projects"
config="${XDG_CONFIG_HOME:-$HOME/.config}"

# The runner comes with images of its own.
docker system prune --all --force --volumes > /dev/null

mkdir -p "$projects" "$config/berth" "$config/gtk-3.0"
cp -r "$src/projects/." "$projects/"
sed "s|@PROJECTS@|$projects|g" "$src/scenarios.json" > "$config/berth/scenarios.json"

# Projects groups by repository.
git init -q "$projects/shop"
git init -q "$projects/wiki"

# A desktop smooths its fonts; a bare X server does not say so.
cat > "$config/gtk-3.0/settings.ini" <<'EOF'
[Settings]
gtk-xft-antialias=1
gtk-xft-hinting=1
gtk-xft-hintstyle=hintslight
gtk-xft-rgba=none
EOF

for image in alpine:3.20 nginx:1.27-alpine postgres:17-alpine; do
	docker pull -q "$image"
done

# Built twice, so that the first image is left dangling.
docker compose --project-directory "$projects/shop" build -q
echo "LABEL release=2" >> "$projects/shop/api/Dockerfile"
docker compose --project-directory "$projects/shop" build -q
