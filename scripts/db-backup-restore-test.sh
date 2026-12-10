#!/bin/sh
# US-166: uji backup dan restore dari ujung ke ujung terhadap Postgres di Docker (dev lokal atau CI).
#
#   scripts/db-backup-restore-test.sh                 # kontainer pos-platform-db-1, database pos
#   DB_CONTAINER=nama DB_NAME=pos PGUSER=pos scripts/db-backup-restore-test.sh
#
# Langkah: (1) pg_dump database sumber (hanya membaca) dengan deploy/staging/backup.sh,
# (2) pulihkan ke database KOSONG baru dengan deploy/staging/restore-check.sh (checksum, hitungan baris,
# hak pos_app), (3) periksa RLS di hasil pulih dengan deploy/staging/rls-check.sh dan bandingkan
# jumlah tabel dan kebijakan RLS dengan sumber, (4) buang database sementara dan berkas backup.
# Database sumber tidak pernah diubah. Keluar 0 hanya bila semuanya lulus.
set -eu

c=${DB_CONTAINER:-pos-platform-db-1}
src=${DB_NAME:-pos}
user=${PGUSER:-pos}
scratch=${RESTORE_DB:-pos_restore_test_$$}
dir=$(CDPATH= cd -- "$(dirname -- "$0")/../deploy/staging" && pwd)
work=/tmp/backup-restore-test-$$

[ "$scratch" != "$src" ] || { echo "RESTORE_DB tidak boleh sama dengan database sumber" >&2; exit 2; }
docker exec "$c" true >/dev/null 2>&1 || { echo "kontainer $c tidak berjalan" >&2; exit 2; }

cleanup() {
  docker exec -e PGUSER="$user" "$c" psql -X -q -d postgres -c "drop database if exists \"$scratch\"" >/dev/null 2>&1 || true
  docker exec "$c" rm -rf "$work" >/dev/null 2>&1 || true
}
trap cleanup EXIT

# Semua perintah di dalam kontainer memakai soket lokal: tanpa kata sandi.
run() { docker exec -e PGUSER="$user" -e PGDATABASE="$src" "$c" "$@"; }

start=$(date +%s)
tar -C "$dir" -cf - backup.sh db-counts.sh restore-check.sh rls-check.sh | docker exec -i "$c" sh -c "mkdir -p $work/bin && tar -xf - -C $work/bin"

echo "== 1. backup ($src di $c)"
run sh "$work/bin/backup.sh" "$work/backups"
dump=$(run sh -c "ls $work/backups/*.dump")

echo "== 2. restore ke database kosong baru ($scratch), bandingkan hitungan baris dan hak pos_app"
docker exec -e PGUSER="$user" -e PGDATABASE="$src" -e RESTORE_DB="$scratch" -e KEEP=1 "$c" sh "$work/bin/restore-check.sh" "$dump"

echo "== 3. RLS di hasil pulih"
run sh "$work/bin/rls-check.sh" "$scratch"
a=$(run sh "$work/bin/rls-check.sh" "$src" | grep '^_rls_')
b=$(run sh "$work/bin/rls-check.sh" "$scratch" | grep '^_rls_')
if [ "$a" != "$b" ]; then
  echo "GAGAL: katalog RLS berbeda antara sumber dan hasil pulih" >&2
  printf 'sumber:\n%s\npulih:\n%s\n' "$a" "$b" >&2
  exit 1
fi
printf '%s\n' "$b"

echo "== LULUS: backup, restore, hitungan, hak pos_app, dan RLS sama dengan sumber ($(( $(date +%s) - start )) detik)"
