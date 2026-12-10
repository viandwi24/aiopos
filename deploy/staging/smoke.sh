#!/bin/sh
# Smoke staging, BACA-SAJA: dijalankan sebelum tiap putaran uji #95.
# Pemakaian:  deploy/staging/smoke.sh        (dari klon repo, supaya commit main bisa dibaca)
# Hanya GET dan OPTIONS (preflight) tanpa kredensial dan tanpa mengirim data; tidak menulis apa pun
# di server. Satu-satunya berkas yang ditulis adalah berkas sementara di $TMPDIR.
#
# Yang diperiksa:
#   1. /health menjawab 200 dan `commit` sama dengan main (git ls-remote origin main).
#   2. Preflight CORS dari origin admin dan kasir ke API diizinkan; origin asing tidak mendapat izin.
#   3. pos-admin dan pos-kasir menjawab 200 sebagai HTML dan semua aset yang dirujuk (js, css,
#      manifest, ikon) menjawab 200 dengan tipe bukan HTML (HTML berarti fallback SPA menutupi 404).
#   4. Rute /v1 utama menjawab 401 tanpa token.
#   5. Rute publik paritas (struk, toko online, pesan QR, broadcast) menjawab kode wajar tanpa token:
#      token/slug contoh yang tidak ada harus 404 (atau 400/410), tidak 401, tidak 5xx, dan halaman
#      web publiknya tidak 5xx.
#
# Variabel (semua opsional):
#   API_URL, ADMIN_URL, KASIR_URL   alamat staging (default: tiga host staging)
#   EXPECT_COMMIT                   commit yang diharapkan; tanpa ini dibaca dari `git ls-remote origin main`
#   SKIP_COMMIT=1                   lewati perbandingan commit (hanya cek /health)
#   SMOKE_WAIT=detik                tunggu /health sehat paling lama sekian detik (default 0; berbatas, bukan polling bebas)
# Keluar 0 bila semua OK, 1 bila ada yang GAGAL, 2 bila salah pakai. PERINGATAN tidak menggagalkan.
set -u

api=${API_URL:-https://int-localhouse-oxkeith-server-pos-api.viandwi24.com}
admin=${ADMIN_URL:-https://int-localhouse-oxkeith-server-pos-admin.viandwi24.com}
kasir=${KASIR_URL:-https://int-localhouse-oxkeith-server-pos-kasir.viandwi24.com}
api=${api%/}; admin=${admin%/}; kasir=${kasir%/}
wait_s=${SMOKE_WAIT:-0}
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/smoke.XXXXXX") || exit 2
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM

command -v curl >/dev/null 2>&1 || { echo "smoke: curl tidak ada" >&2; exit 2; }
case $wait_s in ''|*[!0-9]*) echo "smoke: SMOKE_WAIT harus angka detik" >&2; exit 2 ;; esac

ok=0; bad=0; warn=0
pass() { ok=$((ok + 1)); echo "OK        $1"; }
fail() { bad=$((bad + 1)); echo "GAGAL     $1"; }
note() { warn=$((warn + 1)); echo "PERINGATAN $1"; }

# get <url> <berkas-tubuh> <berkas-header> [curl args...]: cetak kode HTTP (000 bila tak tersambung).
get() {
  u=$1; b=$2; h=$3; shift 3
  curl -sS -m 15 -o "$b" -D "$h" -w '%{http_code}' "$@" "$u" 2>/dev/null || true
}
header() { tr -d '\r' <"$2" | grep -i "^$1:" | tail -n 1 | cut -d: -f2- | sed 's/^ *//'; }

# ---- 1. /health dan commit ---------------------------------------------------------------
echo "# 1. /health dan commit ($api)"
waited=0
while :; do
  code=$(get "$api/health" "$tmp/health" "$tmp/health.h")
  [ "$code" = 200 ] && break
  [ "$waited" -ge "$wait_s" ] && break
  sleep 5; waited=$((waited + 5))
done
if [ "$code" != 200 ]; then
  fail "/health menjawab $code (harap 200); staging mungkin sedang deploy atau mati"
  commit=
else
  pass "/health 200"
  body=$(cat "$tmp/health")
  st=$(printf '%s' "$body" | sed -n 's/.*"status" *: *"\([^"]*\)".*/\1/p')
  commit=$(printf '%s' "$body" | sed -n 's/.*"commit" *: *"\([^"]*\)".*/\1/p')
  if [ "$st" = ok ]; then pass "status ok"; else fail "status \"$st\" (harap ok)"; fi
  case $commit in
    [0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]*) ;;
    *) fail "commit di /health \"$commit\" bukan sha (image dibuat tanpa GIT_SHA?)"; commit= ;;
  esac
fi

want=${EXPECT_COMMIT:-}
if [ -z "$want" ] && [ -z "${SKIP_COMMIT:-}" ]; then
  want=$(cd "$here" && git ls-remote origin refs/heads/main 2>/dev/null | cut -c1-40)
  case $want in [0-9a-f]*) ;; *) want= ;; esac
fi
if [ -n "${SKIP_COMMIT:-}" ]; then
  note "perbandingan commit dilewati (SKIP_COMMIT)"
elif [ -z "$want" ]; then
  note "commit main tidak terbaca (tidak ada akses git ke origin); isi EXPECT_COMMIT=<sha>"
elif [ -n "$commit" ]; then
  s=$(printf '%.7s' "$commit"); w=$(printf '%.7s' "$want")
  case $want in
    "$commit"*) pass "commit staging $s = main" ;;
    *) case $commit in
         "$want"*) pass "commit staging $s = main" ;;
         *) fail "commit staging $s berbeda dari main $w (deploy belum selesai, atau staging tertinggal)" ;;
       esac ;;
  esac
fi

# ---- 2. CORS -----------------------------------------------------------------------------
echo "# 2. Preflight CORS ke $api/v1/sync/bootstrap"
for pair in "admin $admin" "kasir $kasir"; do
  name=${pair%% *}; origin=${pair#* }
  code=$(get "$api/v1/sync/bootstrap" "$tmp/c" "$tmp/c.h" -X OPTIONS -H "Origin: $origin" \
    -H "Access-Control-Request-Method: GET" -H "Access-Control-Request-Headers: authorization,x-business-id")
  acao=$(header access-control-allow-origin "$tmp/c.h")
  acac=$(header access-control-allow-credentials "$tmp/c.h")
  acah=$(header access-control-allow-headers "$tmp/c.h" | tr 'A-Z' 'a-z')
  if [ "$code" != 204 ]; then
    fail "origin $name: preflight $code (harap 204); CORS_ALLOWED_ORIGINS belum memuat $origin?"
  elif [ "$acao" != "$origin" ]; then
    fail "origin $name: Access-Control-Allow-Origin \"$acao\" (harap $origin)"
  elif [ "$acac" != true ]; then
    fail "origin $name: Access-Control-Allow-Credentials \"$acac\" (harap true)"
  else
    case $acah in
      *authorization*x-business-id*|*x-business-id*authorization*) pass "origin $name diizinkan (204, credentials, header Authorization dan X-Business-Id)" ;;
      *) fail "origin $name: Access-Control-Allow-Headers tidak memuat Authorization dan X-Business-Id" ;;
    esac
  fi
done
code=$(get "$api/v1/sync/bootstrap" "$tmp/c" "$tmp/c.h" -X OPTIONS -H "Origin: https://asing.invalid" \
  -H "Access-Control-Request-Method: GET")
acao=$(header access-control-allow-origin "$tmp/c.h")
if [ "$code" = 000 ]; then fail "origin asing: tidak tersambung"
elif [ -n "$acao" ]; then fail "origin asing mendapat Access-Control-Allow-Origin \"$acao\" (harap kosong)"
else pass "origin asing tidak diizinkan (jawaban $code tanpa Access-Control-Allow-Origin)"; fi

# ---- 3. Halaman dan aset -----------------------------------------------------------------
# Rujukan aset diambil dari atribut href/src tag link, script, img dan dari import("...") di HTML. Alamat relatif (./x) dan
# mutlak (/x) diselesaikan terhadap halaman. Tautan eksternal dan data: dilewati.
page() {
  name=$1; base=$2
  echo "# 3. Halaman $name ($base)"
  code=$(get "$base/" "$tmp/p.html" "$tmp/p.h")
  ctype=$(header content-type "$tmp/p.h")
  if [ "$code" != 200 ]; then fail "$name: halaman utama $code (harap 200)"; return; fi
  case $ctype in *text/html*) ;; *) fail "$name: content-type \"$ctype\" (harap text/html)"; return ;; esac
  if ! grep -qi '<html' "$tmp/p.html"; then fail "$name: tubuh bukan HTML"; return; fi
  pass "$name: halaman utama 200 HTML"
  # Hanya tag link, script, dan img (tautan <a> adalah rute halaman, bukan aset).
  { tr '\n' ' ' <"$tmp/p.html" | grep -o '<\(link\|script\|img\)[^>]*>' | grep -o '\(href\|src\)="[^"]*"' | sed 's/^[a-z]*="//; s/"$//'
    grep -o 'import("[^"]*")' "$tmp/p.html" | sed 's/^import("//; s/")$//'; } |
    grep -v '^\(https\?:\|data:\|#\|mailto:\)' | grep -v '^//' | sed 's/^\.\///; s/^\///' | sort -u >"$tmp/assets"
  n=$(wc -l <"$tmp/assets" | tr -d ' ')
  if [ "$n" -eq 0 ]; then fail "$name: tidak ada rujukan aset di HTML"; return; fi
  fails=0
  while IFS= read -r a; do
    [ -n "$a" ] || continue
    code=$(get "$base/$a" "$tmp/a" "$tmp/a.h")
    ct=$(header content-type "$tmp/a.h")
    if [ "$code" != 200 ]; then fail "$name: aset /$a menjawab $code"; fails=$((fails + 1))
    else
      case $ct in *text/html*) fail "$name: aset /$a bertipe HTML (fallback SPA menutupi aset hilang)"; fails=$((fails + 1)) ;; esac
    fi
  done <"$tmp/assets"
  [ "$fails" -eq 0 ] && pass "$name: $n aset menjawab 200 dan bukan HTML"
}
page pos-admin "$admin"
page pos-kasir "$kasir"

# ---- 4. Rute /v1 tanpa token ---------------------------------------------------------------
# X-Business-Id berisi UUID nol (bukan data): API memeriksa header itu sebelum token, tanpanya
# beberapa rute menjawab 400 dan bukan 401.
echo "# 4. /v1 tanpa token ($api)"
zero=00000000-0000-0000-0000-000000000000
for p in sync/bootstrap auth/session businesses outlets devices staff products categories stream; do
  code=$(get "$api/v1/$p" "$tmp/r" "$tmp/r.h" -m 10 -H "X-Business-Id: $zero")
  if [ "$code" = 401 ]; then pass "GET /v1/$p 401"
  else fail "GET /v1/$p menjawab $code (harap 401 tanpa token)"; fi
done

# ---- 5. Rute publik tanpa token (paritas) -----------------------------------------------------
# Token dan slug di bawah sengaja tidak ada. Jawaban sehat: 404 (atau 400/410 untuk token yang
# bentuknya salah). 401 berarti rute publik salah dipasang di belakang auth; 5xx atau 000 berarti rusak.
echo "# 5. Rute publik tanpa token ($api)"
fake=smoke-tidak-ada
public_get() { # <jalur-api> <label>
  code=$(get "$api/v1$1" "$tmp/r" "$tmp/r.h" -m 10)
  case $code in
    404|400|410) pass "GET /v1$1 $code ($2)" ;;
    200) note "GET /v1$1 menjawab 200 untuk token/slug yang tidak ada ($2)" ;;
    *) fail "GET /v1$1 menjawab $code (harap 404; $2)" ;;
  esac
}
public_get "/public/receipts/$fake" "struk publik"
public_get "/public/store/$fake" "halaman toko online"
public_get "/public/store/$fake/links" "tautan toko"
public_get "/public/store-orders/$fake" "pesanan toko"
public_get "/public/qr/$fake" "pesan QR meja"
public_get "/public/broadcast/$fake" "tautan broadcast"
# Halaman web publik (apps/web): token palsu boleh 200 (halaman "tidak ditemukan") atau 404, tidak boleh 5xx.
for p in struk toko pesan pesanan-toko promo; do
  code=$(get "$admin/$p/$fake" "$tmp/w" "$tmp/w.h" -m 15)
  case $code in
    200|404) pass "GET $admin/$p/<token> $code" ;;
    *) fail "GET $admin/$p/<token> menjawab $code (harap 200 atau 404)" ;;
  esac
done

echo
echo "RINGKASAN: $ok OK, $bad GAGAL, $warn peringatan"
[ "$bad" -eq 0 ]
