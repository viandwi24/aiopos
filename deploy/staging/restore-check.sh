#!/bin/sh
# Uji restore: pulihkan backup ke database KOSONG baru, hitung baris tabel inti, bandingkan dengan hitungan saat backup.
# Pemakaian:
#   PGHOST=... PGUSER=... PGPASSWORD=... deploy/staging/restore-check.sh backups/pos-<waktu>.dump
# Database sumber (PGDATABASE, default pos) tidak disentuh. Skrip membuat database sementara RESTORE_DB
# (default pos_restore_check), menolak bila namanya sudah ada, dan menghapusnya di akhir kecuali KEEP=1.
# Keluar 0 hanya bila checksum cocok, restore tanpa galat, dan semua hitungan sama.
set -eu

dump=${1:?pemakaian: restore-check.sh <berkas.dump>}
src=${PGDATABASE:-pos}
scratch=${RESTORE_DB:-pos_restore_check}
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
counts=${dump%.dump}.counts
sum=$dump.sha256

[ "$scratch" != "$src" ] || { echo "restore-check: RESTORE_DB tidak boleh sama dengan database sumber ($src)" >&2; exit 2; }
[ -f "$dump" ] || { echo "restore-check: $dump tidak ada" >&2; exit 2; }
[ -f "$counts" ] || { echo "restore-check: $counts tidak ada (dibuat backup.sh)" >&2; exit 2; }

if [ -f "$sum" ]; then
  (cd "$(dirname "$dump")" && sha256sum -c "$(basename "$sum")") || { echo "restore-check: GAGAL checksum" >&2; exit 1; }
else
  echo "restore-check: peringatan, $sum tidak ada; checksum dilewati" >&2
fi

exists=$(psql -X -At -d postgres -c "select 1 from pg_database where datname = '$scratch'")
[ -z "$exists" ] || { echo "restore-check: database $scratch sudah ada; hapus sendiri atau pilih RESTORE_DB lain" >&2; exit 2; }

created=0
cleanup() {
  if [ "$created" = 1 ] && [ "${KEEP:-0}" != 1 ]; then
    psql -X -q -d postgres -c "drop database \"$scratch\"" >/dev/null 2>&1 || echo "restore-check: peringatan, gagal menghapus $scratch" >&2
  fi
}
trap cleanup EXIT

psql -X -q -v ON_ERROR_STOP=1 -d postgres -c "create database \"$scratch\""
created=1

pg_restore --exit-on-error --no-owner --dbname="$scratch" "$dump"

tmp=$(mktemp)
trap 'rm -f "$tmp"; cleanup' EXIT
PGDATABASE=$scratch sh "$here/db-counts.sh" > "$tmp"

if diff -u "$counts" "$tmp"; then
  echo "restore-check: LULUS, semua hitungan sama"
  cat "$tmp"
else
  echo "restore-check: GAGAL, hitungan berbeda (selisih di atas). Bila sumbernya sedang dipakai, ulangi backup lalu uji lagi." >&2
  exit 1
fi
