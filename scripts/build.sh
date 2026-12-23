#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

# The live demo must ship the same decoder and sample as the reference site.
cmp web/pair.js static/demo/pair.js
cmp web/pair.min.js static/demo/pair.min.js
cmp web/dialogs.pair static/demo/dialogs.pair

# Cloudflare runs on Linux. MPRESS_BIN lets local builds use an installed copy.
version=1.0.38
if [[ -z ${MPRESS_BIN:-} ]]; then
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  case "$(uname -s)-$(uname -m)" in
    Linux-x86_64)
      archive=mpress-linux-amd64.tar.gz
      digest=4f3c53e417834e9c92227091fd0819d99f6c2ddd4e62ef140c76ac10ba617462 ;;
    Darwin-arm64)
      archive=mpress-darwin-arm64.tar.gz
      digest=006b46b368a3cde73916d4d2767a74815b33f3f57bb21ed86daa7bd35066614f ;;
    *) echo "Set MPRESS_BIN to the path of M-Press $version" >&2; exit 1 ;;
  esac
  curl -fsSL --retry 3 "https://github.com/leaanthony/mpress/releases/download/v$version/$archive" -o "$tmp/$archive"
  echo "$digest  $tmp/$archive" | sha256sum -c -
  tar -xzf "$tmp/$archive" -C "$tmp"
  MPRESS_BIN="$tmp/mpress"
fi
actual=$("$MPRESS_BIN" version)
if [[ "$actual" != "mpress $version" ]]; then
  echo "Expected M-Press $version, found $actual" >&2
  exit 1
fi
"$MPRESS_BIN" build --strict
"$MPRESS_BIN" check
"$MPRESS_BIN" check site
