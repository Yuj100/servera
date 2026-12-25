#!/usr/bin/env bash
# Copies what every app has to say or draw alike: the shared words (internal/words/words.json) to the
# dashboard and, when it is there, to the apps' repository beside this one, which also gets the examples
# of extensions' pages that its tests draw (internal/extui/testdata/pages).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
cp internal/words/words.json web/src/lib/words.json
apps=${1:-../servera-ios}
if [[ -d "$apps/Shared" ]]; then
  cp internal/words/words.json "$apps/Shared/words.json"
  if [[ -d "$apps/ServeraTests/ExtensionPages" ]]; then
    cp internal/extui/testdata/pages/*.view.json internal/extui/testdata/pages/*.outline.txt "$apps/ServeraTests/ExtensionPages/"
  fi
  echo "copied to web/src/lib and $apps"
else
  echo "copied to web/src/lib"
fi
