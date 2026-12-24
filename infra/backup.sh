#!/usr/bin/env bash
# VaboBD database backup (REQUIREMENT.md §15.3, docs/backup-restore.md).
#
# pg_dump of the Supabase PostgreSQL database to a timestamped gzip file,
# optional off-site upload, and local retention pruning.
#
# Environment:
#   DATABASE_URL            required (real run). Never printed. Use the direct
#                           or session-pooler connection, not the transaction
#                           pooler (port 6543) — pg_dump needs a real session.
#   BACKUP_DIR              default ./backups
#   BACKUP_RETENTION_DAYS   default 14 (local files older than this are pruned)
#   BACKUP_DRY_RUN=1        print the plan and exit; no connect, no writes
#   Upload (optional, first configured wins):
#     RCLONE_REMOTE         e.g. b2:vabobd-backups/db   (needs rclone binary)
#     B2_BUCKET + B2_KEY_ID + B2_APPLICATION_KEY + B2_ENDPOINT
#                           (needs aws CLI; S3-compatible upload to B2)
#     BACKUP_S3_BUCKET      (needs aws CLI + standard AWS_* env)
#
# The dump contains password hashes and encrypted payout payloads: keep
# BACKUP_DIR and any upload bucket private. This script never prints
# DATABASE_URL or any credential.
set -euo pipefail
umask 077

BACKUP_DIR="${BACKUP_DIR:-./backups}"
BACKUP_RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-14}"
DRY_RUN=0
[ "${BACKUP_DRY_RUN:-0}" = "1" ] && DRY_RUN=1

case "$BACKUP_RETENTION_DAYS" in
  ''|*[!0-9]*)
    echo "backup: BACKUP_RETENTION_DAYS must be a positive integer" >&2
    exit 2
    ;;
esac
if [ "$BACKUP_RETENTION_DAYS" -lt 1 ]; then
  echo "backup: BACKUP_RETENTION_DAYS must be at least 1" >&2
  exit 2
fi

# Decide the upload target from configuration only (no secret values shown).
upload_kind="none"
if [ -n "${RCLONE_REMOTE:-}" ]; then
  upload_kind="rclone"
elif [ -n "${B2_BUCKET:-}" ] && [ -n "${B2_KEY_ID:-}" ] && [ -n "${B2_APPLICATION_KEY:-}" ] && [ -n "${B2_ENDPOINT:-}" ]; then
  upload_kind="b2"
elif [ -n "${BACKUP_S3_BUCKET:-}" ]; then
  upload_kind="s3"
fi

timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
filename="vabobd-${timestamp}.sql.gz"
target="${BACKUP_DIR}/${filename}"

if [ "$DRY_RUN" = "1" ]; then
  echo "backup dry-run plan (nothing will be connected to or written):"
  if [ -n "${DATABASE_URL:-}" ]; then
    echo "  source:      DATABASE_URL is set (value not shown)"
  else
    echo "  source:      DATABASE_URL is NOT set (a real run would fail)"
  fi
  echo "  dump:        pg_dump --no-owner --no-privileges | gzip > ${target}"
  echo "  checksum:    ${target}.sha256"
  case "$upload_kind" in
    rclone) echo "  upload:      rclone copy to the configured RCLONE_REMOTE" ;;
    b2)     echo "  upload:      aws s3 cp to B2 bucket '${B2_BUCKET}' via B2_ENDPOINT" ;;
    s3)     echo "  upload:      aws s3 cp to s3://${BACKUP_S3_BUCKET}/" ;;
    none)   echo "  upload:      none configured (local backup only)" ;;
  esac
  echo "  retention:   prune vabobd-*.sql.gz (+ .sha256) in ${BACKUP_DIR} older than ${BACKUP_RETENTION_DAYS} day(s)"
  exit 0
fi

if [ -z "${DATABASE_URL:-}" ]; then
  echo "backup: DATABASE_URL is not set" >&2
  exit 2
fi
case "$DATABASE_URL" in
  *:6543/*|*:6543\?*)
    echo "backup: warning: DATABASE_URL looks like the transaction pooler (port 6543); pg_dump may fail — use the direct or session-pooler connection" >&2
    ;;
esac
command -v pg_dump >/dev/null 2>&1 || { echo "backup: pg_dump not found in PATH" >&2; exit 2; }
command -v gzip >/dev/null 2>&1 || { echo "backup: gzip not found in PATH" >&2; exit 2; }

mkdir -p "$BACKUP_DIR"
tmp_target="${target}.tmp.$$"
trap 'rm -f "$tmp_target"' EXIT

# --no-owner/--no-privileges: a restore into a fresh Supabase project must not
# depend on the old project's roles. Note: the connection string is briefly
# visible in this process's argv (ps) on the machine running the backup;
# libpq does not accept a connection-string URI via PGDATABASE. Run backups
# on the single-user home server, not a shared host.
pg_dump --no-owner --no-privileges --dbname="$DATABASE_URL" | gzip > "$tmp_target"

gzip -t "$tmp_target"
if [ ! -s "$tmp_target" ]; then
  echo "backup: dump is empty, refusing to keep it" >&2
  exit 1
fi
mv "$tmp_target" "$target"
trap - EXIT
if command -v sha256sum >/dev/null 2>&1; then
  (cd "$BACKUP_DIR" && sha256sum "$filename" > "${filename}.sha256")
fi
echo "backup: wrote ${target} ($(wc -c < "$target" | tr -d ' ') bytes)"

case "$upload_kind" in
  rclone)
    command -v rclone >/dev/null 2>&1 || { echo "backup: RCLONE_REMOTE set but rclone not found; local backup kept, upload FAILED" >&2; exit 1; }
    rclone copy "$target" "$RCLONE_REMOTE"
    [ -f "${target}.sha256" ] && rclone copy "${target}.sha256" "$RCLONE_REMOTE"
    echo "backup: uploaded via rclone"
    ;;
  b2)
    command -v aws >/dev/null 2>&1 || { echo "backup: B2_* set but aws CLI not found; local backup kept, upload FAILED" >&2; exit 1; }
    endpoint="$B2_ENDPOINT"
    case "$endpoint" in https://*|http://*) ;; *) endpoint="https://${endpoint}" ;; esac
    AWS_ACCESS_KEY_ID="$B2_KEY_ID" AWS_SECRET_ACCESS_KEY="$B2_APPLICATION_KEY" \
      aws s3 cp "$target" "s3://${B2_BUCKET}/${filename}" --endpoint-url "$endpoint" --only-show-errors
    if [ -f "${target}.sha256" ]; then
      AWS_ACCESS_KEY_ID="$B2_KEY_ID" AWS_SECRET_ACCESS_KEY="$B2_APPLICATION_KEY" \
        aws s3 cp "${target}.sha256" "s3://${B2_BUCKET}/${filename}.sha256" --endpoint-url "$endpoint" --only-show-errors
    fi
    echo "backup: uploaded to B2 bucket '${B2_BUCKET}'"
    ;;
  s3)
    command -v aws >/dev/null 2>&1 || { echo "backup: BACKUP_S3_BUCKET set but aws CLI not found; local backup kept, upload FAILED" >&2; exit 1; }
    aws s3 cp "$target" "s3://${BACKUP_S3_BUCKET}/${filename}" --only-show-errors
    [ -f "${target}.sha256" ] && aws s3 cp "${target}.sha256" "s3://${BACKUP_S3_BUCKET}/${filename}.sha256" --only-show-errors
    echo "backup: uploaded to s3://${BACKUP_S3_BUCKET}/"
    ;;
  none)
    echo "backup: no upload configured (set RCLONE_REMOTE, B2_*, or BACKUP_S3_BUCKET for off-site copies)"
    ;;
esac

# Local retention prune (uploaded copies are governed by bucket lifecycle).
pruned=0
while IFS= read -r -d '' old; do
  rm -f "$old" "${old}.sha256"
  pruned=$((pruned + 1))
done < <(find "$BACKUP_DIR" -maxdepth 1 -type f -name 'vabobd-*.sql.gz' \
           -mmin "+$((BACKUP_RETENTION_DAYS * 1440))" -print0)
echo "backup: pruned ${pruned} local backup(s) older than ${BACKUP_RETENTION_DAYS} day(s)"
echo "backup: done"
