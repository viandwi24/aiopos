#!/bin/sh
# Backup logis Postgres: satu berkas .dump (format custom), checksum, dan hitungan baris tabel inti.
# Pemakaian (di dalam kontainer db, atau di mana pun ada pg_dump 18 dan PG* terisi):
#   PGHOST=... PGUSER=... PGPASSWORD=... PGDATABASE=pos deploy/staging/backup.sh [folder_keluaran]
# Tidak menjadwalkan apa pun dan tidak mengubah database. Rahasia hanya lewat variabel PG*, tidak pernah di argumen.
set -eu
umask 077

here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
out=${1:-${BACKUP_DIR:-./backups}}
db=${PGDATABASE:-pos}
ts=$(date -u +%Y%m%dT%H%M%SZ)
base="$out/pos-$ts"

mkdir -p "$out"
[ ! -e "$base.dump" ] || { echo "backup: $base.dump sudah ada" >&2; exit 1; }

# Hitungan diambil tepat sebelum dump supaya bisa dibandingkan saat uji restore.
PGDATABASE=$db sh "$here/db-counts.sh" > "$base.counts"
pg_dump --format=custom --compress=6 --no-owner --dbname="$db" --file="$base.dump.part"
mv "$base.dump.part" "$base.dump"
(cd "$out" && sha256sum "pos-$ts.dump" > "pos-$ts.dump.sha256")

echo "backup: $base.dump ($(wc -c < "$base.dump") byte)"
echo "backup: checksum $base.dump.sha256, hitungan $base.counts"
