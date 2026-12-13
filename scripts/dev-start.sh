#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."

if [[ ! -x ./bin/astrolis ]]; then
    go build -o bin/astrolis ./cmd/astrolis
fi
if [[ "${1:-}" == "--background" ]]; then
    if ! curl -fsS http://127.0.0.1:8080/healthz >/dev/null 2>&1; then
        nohup ./bin/astrolis serve >/tmp/astrolis-serve.log 2>&1 &
    fi
    for ((i = 0; i < 15; i++)); do
        if curl -fsS http://127.0.0.1:8080/healthz >/dev/null 2>&1; then
            echo 'Astrolis を起動しました: http://127.0.0.1:8080/'
            exit 0
        fi
        sleep 1
    done
    echo 'Astrolis の起動を確認できませんでした。/tmp/astrolis-serve.log を確認してください。' >&2
    exit 1
fi
exec ./bin/astrolis serve
