#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."

if ! psql --version >/dev/null 2>&1; then
    sudo apt-get update && sudo apt-get install -y postgresql-client
fi
if [[ -f web/package.json ]]; then
    npm --prefix web ci
    npm --prefix web run build
fi
if [[ -f go.mod ]]; then
    go build -o bin/astrolis ./cmd/astrolis
    DATABASE_URL="$MIGRATION_DATABASE_URL" ./bin/astrolis migrate
    ./bin/astrolis import --workspace default --workspace-name "東京・マルチクラウド検証ワークスペース" --snapshot working --file examples/hybrid-overlapping-nat.yaml
fi
