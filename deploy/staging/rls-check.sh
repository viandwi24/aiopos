#!/bin/sh
# Setelah restore: buktikan bahwa isolasi tenant (RLS) masih bekerja di database hasil pulih.
# Pemakaian: PGHOST=... PGUSER=... deploy/staging/rls-check.sh <nama_database>
#   (peran yang dipakai harus superuser/BYPASSRLS, sama dengan restore-check.sh)
# Dua bagian:
#   1. katalog: berapa tabel RLS aktif, RLS dipaksa (FORCE), dan berapa kebijakan; dicetak sebagai
#      "_rls_tables", "_rls_forced", "_rls_policies" supaya bisa dibandingkan dengan sumber.
#   2. fungsional, sebagai pos_app (peran API): tanpa konteks usaha tabel tampak kosong; dengan konteks
#      usaha lain tidak ada baris milik usaha A; dengan konteks usaha A hanya baris A yang tampak.
# Hanya membaca (semua dalam transaksi yang di-rollback). Keluar 0 bila semua benar.
set -eu

db=${1:?pemakaian: rls-check.sh <database>}
q() { psql -X -At -v ON_ERROR_STOP=1 -d "$db" "$@"; }

printf '_rls_tables\t%s\n' "$(q -c "select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace where n.nspname = 'public' and c.relkind = 'r' and c.relrowsecurity")"
printf '_rls_forced\t%s\n' "$(q -c "select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace where n.nspname = 'public' and c.relkind = 'r' and c.relforcerowsecurity")"
printf '_rls_policies\t%s\n' "$(q -c "select count(*) from pg_policies where schemaname = 'public'")"

# Tabel usaha yang punya data: orders bila ada, kalau tidak businesses.
biz=$(q -c "select business_id from orders group by 1 order by count(*) desc limit 1")
table=orders
col=business_id
if [ -z "$biz" ]; then
  biz=$(q -c "select id from businesses order by created_at limit 1")
  table=businesses
  col=id
fi
[ -n "$biz" ] || { echo "rls-check: database tidak punya usaha; tidak ada yang bisa diperiksa" >&2; exit 1; }
other=$(q -c "select gen_random_uuid()")
want=$(q -c "select count(*) from public.$table where $col = '$biz'")

# Satu sesi, satu transaksi; set_config lokal-transaksi seperti yang dilakukan tenant.Tx.
out=$(q <<SQL
begin;
set local role pos_app;
select 'none', count(*) from public.$table;
select set_config('app.business_id', '$other', true) \\g /dev/null
select 'other', count(*) from public.$table where $col = '$biz';
select set_config('app.business_id', '$biz', true) \\g /dev/null
select 'own', count(*) from public.$table where $col = '$biz';
select 'seen', count(*) from public.$table;
rollback;
SQL
)
get() { printf '%s\n' "$out" | awk -F'|' -v k="$1" '$1 == k { print $2 }'; }
none=$(get none)
oth=$(get other)
own=$(get own)
seen=$(get seen)

fail=0
[ "$none" = 0 ] || { echo "rls-check: GAGAL, tanpa konteks usaha pos_app melihat $none baris di $table" >&2; fail=1; }
[ "$oth" = 0 ] || { echo "rls-check: GAGAL, konteks usaha lain melihat $oth baris milik usaha $biz" >&2; fail=1; }
[ "$own" = "$want" ] || { echo "rls-check: GAGAL, konteks usaha sendiri melihat $own dari $want baris" >&2; fail=1; }
[ "$seen" = "$want" ] || { echo "rls-check: GAGAL, konteks usaha sendiri melihat $seen baris (hanya boleh milik usaha itu: $want)" >&2; fail=1; }
[ "$want" -gt 0 ] || { echo "rls-check: GAGAL, usaha uji tidak punya baris di $table" >&2; fail=1; }
[ "$fail" = 0 ] || exit 1
echo "rls-check: LULUS ($table: tanpa konteks $none, usaha lain $oth, usaha sendiri $own dari $want)"
