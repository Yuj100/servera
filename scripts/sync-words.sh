#!/usr/bin/env bash
# Copies the shared words (internal/words/words.json) to the dashboard and, when it is there, to the
# apps' repository beside this one.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
cp internal/words/words.json web/src/lib/words.json
apps=${1:-../servera-ios}
if [[ -d "$apps/Shared" ]]; then
  cp internal/words/words.json "$apps/Shared/words.json"
  echo "copied to web/src/lib and $apps/Shared"
else
  echo "copied to web/src/lib"
fi
