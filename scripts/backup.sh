#!/usr/bin/env bash
set -euo pipefail
umask 077

if (( $# > 1 )); then
    printf 'Usage: %s [backup-directory]\n' "$0" >&2
    exit 2
fi

repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
backup_dir="${1:-"$repo_dir/backups"}"
mkdir -p -- "$backup_dir"
backup_dir="$(cd -- "$backup_dir" && pwd)"
compose=(docker compose --project-directory "$repo_dir" -f "$repo_dir/docker-compose.prod.yml")

timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
scratch="$(mktemp "$backup_dir/.mride-pgdump-$timestamp.XXXXXX")"
trap 'rm -f -- "$scratch"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

"${compose[@]}" exec -T postgres sh -ec '
    export PGPASSWORD="${POSTGRES_PASSWORD:-}"
    exec pg_dump --no-password -Fc -U "$POSTGRES_USER" -d "$POSTGRES_DB"
' > "$scratch"
if [[ ! -s "$scratch" ]]; then
    printf 'Database backup is empty\n' >&2
    exit 1
fi
"${compose[@]}" exec -T postgres pg_restore --list < "$scratch" > /dev/null

archive="$backup_dir/mride-pgdump-$timestamp-${scratch##*.}.dump"
# Publish only a validated archive. Linking refuses an existing destination.
ln -- "$scratch" "$archive"
find "$backup_dir" -maxdepth 1 -type f -name 'mride-pgdump-????????T??????Z-??????.dump' \
    -mtime +13 -exec rm -f -- {} +
printf '%s\n' "$archive"
