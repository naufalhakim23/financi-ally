#!/bin/sh
# Nightly Postgres dump for the prod stack. Run from the repo root by cron:
#   15 3 * * * cd /srv/financi-ally && docker/backup.sh >> backups/backup.log 2>&1
#
# Keeps BACKUP_KEEP_DAYS (default 14) of dumps in ./backups, and copies each one
# off the server when BACKUP_REMOTE is set (any rclone remote, e.g. r2:fa-backups).
# A dump that only lives on the VPS dies with the VPS.
set -eu
# Read single keys, never source: MAIL_FROM's "<...>" is a redirect to sh.
conf() { sed -n "s/^$1=//p" .env.prod 2>/dev/null | tail -1; }
user=$(conf POSTGRES_USER); db=$(conf POSTGRES_DB)
remote=$(conf BACKUP_REMOTE); keep=$(conf BACKUP_KEEP_DAYS)
dir=backups
mkdir -p "$dir"
out="$dir/fa-$(date +%F-%H%M).dump"

# Custom format (-Fc): compressed, and pg_restore can pick single tables.
docker compose -f docker/compose.prod.yml --env-file .env.prod \
  exec -T postgres pg_dump -U "${user:-financially}" -Fc "${db:-financially}" > "$out.tmp"
mv "$out.tmp" "$out" # a failed dump never replaces a good name

if [ -n "$remote" ]; then
  rclone copy "$out" "$remote"
fi
find "$dir" -name 'fa-*.dump' -mtime +"${keep:-14}" -delete
echo "$(date -u +%FT%TZ) ok $out $(wc -c < "$out") bytes"
