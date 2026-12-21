#!/usr/bin/env bash
# Renders the mark white on black with headless Chrome and writes its terminal form into the
# installers (terminal-mark.py). Run from anywhere after changing the mark. CHROME overrides the
# browser's path.
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
chrome="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
printf '<!doctype html><style>html,body{margin:0;background:#000}img{display:block;width:528px;height:528px;filter:invert(1)}</style><img src="file://%s">' \
  "$root/brand/servera-mark.svg" >"$work/page.html"
"$chrome" --headless=new --disable-gpu --hide-scrollbars --allow-file-access-from-files \
  --force-device-scale-factor=1 --window-size=528,528 --screenshot="$work/mark.png" "file://$work/page.html" >/dev/null 2>&1
python3 "$root/brand/source/terminal-mark.py" "$work/mark.png"
