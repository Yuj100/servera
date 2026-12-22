#!/usr/bin/env bash
# Copies the list of what stays behind of a folder (internal/plan/leave.json) to the dashboard, which
# packs folders by it.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
cp internal/plan/leave.json web/src/lib/leave.json
echo "copied to web/src/lib"
