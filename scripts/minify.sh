#!/usr/bin/env bash
# Rebuilds web/pair.min.js. Run it after every change to web/pair.js; docs_test.go checks that you did.
set -euo pipefail
cd "$(dirname "$0")/.."
sum=$(shasum -a 256 web/pair.js | cut -c1-8)
go run github.com/evanw/esbuild/cmd/esbuild@v0.28.2 web/pair.js \
  --minify --format=esm --target=es2022 --legal-comments=none --log-level=warning \
  --banner:js="// MIT github.com/leaanthony/pair $sum" \
  --outfile=web/pair.min.js
cp web/pair.min.js static/demo/pair.min.js
