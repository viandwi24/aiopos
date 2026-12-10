#!/bin/sh
# Cetak "tabel<TAB>jumlah baris" untuk tabel inti, ditambah jumlah tabel di schema public.
# Pemakaian: PGHOST=... PGUSER=... PGPASSWORD=... PGDATABASE=pos deploy/staging/db-counts.sh
# Hanya membaca. Perlu peran yang melewati RLS (superuser/BYPASSRLS), kalau tidak hitungannya 0 (lihat backup.md).
set -eu

TABLES="businesses outlets users memberships devices categories products product_variants orders order_lines payments shifts sync_receipts change_log audit_log"

for t in $TABLES; do
  n=$(psql -X -At -v ON_ERROR_STOP=1 -c "select count(*) from public.$t")
  printf '%s\t%s\n' "$t" "$n"
done
n=$(psql -X -At -v ON_ERROR_STOP=1 -c "select count(*) from pg_tables where schemaname = 'public'")
printf '%s\t%s\n' "_public_tables" "$n"
# Hak tabel milik pos_app (peran API, dibuat migrasi 0003). Harus ikut terpulihkan, kalau tidak API tidak bisa memakai database hasil restore.
n=$(psql -X -At -v ON_ERROR_STOP=1 -c "select count(*) from information_schema.role_table_grants where grantee = 'pos_app' and table_schema = 'public'")
printf '%s\t%s\n' "_pos_app_grants" "$n"
