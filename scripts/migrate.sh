
#!/usr/bin/env bash

set -euo pipefail

# Resolve project root.
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

cd "$ROOT_DIR"

# Load environment variables.
if [[ -f ".env" ]]; then
    set -a
    source .env
    set +a
else
    echo "Error: .env file not found"
    exit 1
fi

# Validate DATABASE_URL.
if [[ -z "${DATABASE_URL:-}" ]]; then
    echo "Error: DATABASE_URL is not configured"
    exit 1
fi

# Validate migration CLI.
if ! command -v migrate &> /dev/null; then
    echo "Error: golang-migrate CLI is not installed"
    exit 1
fi

# Default action.
ACTION="${1:-up}"

echo "Running migration: $ACTION"

migrate \
    -path "$ROOT_DIR/migrations" \
    -database "$DATABASE_URL" \
    "$ACTION"

echo "Migration completed successfully."
