#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_PID=""

load_env() {
  local env_file="$1"
  while IFS= read -r line || [[ -n "$line" ]]; do
    line="${line%$'\r'}"
    [[ -z "$line" || "$line" =~ ^[[:space:]]*# ]] && continue
    [[ "$line" != *=* ]] && continue
    local key="${line%%=*}"
    local val="${line#*=}"
    key="${key#"${key%%[![:space:]]*}"}"
    key="${key%"${key##*[![:space:]]}"}"
    if [[ "$val" =~ ^\"(.*)\"$ ]]; then
      val="${BASH_REMATCH[1]}"
    elif [[ "$val" =~ ^\'(.*)\'$ ]]; then
      val="${BASH_REMATCH[1]}"
    fi
    export "$key=$val"
  done < "$env_file"
}

cleanup() {
  trap - EXIT INT TERM
  if [[ -n "$BACKEND_PID" ]] && kill -0 "$BACKEND_PID" 2>/dev/null; then
    echo ""
    echo "Stopping BackEnd (PID $BACKEND_PID)..."
    kill "$BACKEND_PID" 2>/dev/null || true
    wait "$BACKEND_PID" 2>/dev/null || true
  fi
}
trap cleanup EXIT INT TERM

echo "==> [1/4] Setting up BackEnd environment..."
cd "$ROOT_DIR/BackEnd"
[ -f .env ] || cp .env.example .env
load_env .env

echo "==> [2/4] Starting Docker services & running migrations/seeds..."
docker compose up -d
until docker exec hotel-postgres pg_isready -U "${POSTGRES_USER:-hotel}" -d "${POSTGRES_DB:-hotel_management}" >/dev/null 2>&1; do
  sleep 1
done
make migrate-up
make bootstrap
make seed-demo

echo "==> [3/4] Starting BackEnd API (http://localhost:8080)..."
go run ./cmd/api &
BACKEND_PID=$!

echo "==> [4/4] Starting FrontEnd (http://localhost:5173)..."
cd "$ROOT_DIR/FrontEnd"
[ -f .env ] || cp .env.example .env
[ -d node_modules ] || npm install
npm run dev
