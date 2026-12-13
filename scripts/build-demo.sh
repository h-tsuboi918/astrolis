#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
mkdir -p web/public
trap 'rm -f web/public/astrolis-demo.wasm web/public/wasm_exec.js' EXIT

GOOS=js GOARCH=wasm go build -o web/public/astrolis-demo.wasm ./cmd/astrolis-wasm
goroot=$(go env GOROOT)
wasm_exec="$goroot/lib/wasm/wasm_exec.js"
if [[ ! -f "$wasm_exec" ]]; then
  wasm_exec="$goroot/misc/wasm/wasm_exec.js"
fi
cp "$wasm_exec" web/public/wasm_exec.js
VITE_DEMO_MODE=true VITE_BASE_PATH="${VITE_BASE_PATH:-./}" npm --prefix web run build -- --outDir dist-demo
