# deploy

Konfigurasi lingkungan. Status: **staging** disiapkan di Dokploy (project `lunar-axel-apps`); pratinjau dan produksi belum ada (produksi butuh persetujuan user). Rancangan: `docs/engineering/ci-cd-and-environments.md`.

## Isi

| Berkas | Untuk |
|---|---|
| `compose.yaml` (akar) | Postgres 18 untuk lokal (Docker) |
| `deploy/staging/compose.yaml` | Stack staging: `db`, `api`, dan (profil `web`) `web`, `pos` |
| `apps/api/Dockerfile` | Go multi-stage ke distroless; versi dan commit ditanam; `/healthcheck` untuk HEALTHCHECK |
| `apps/web/Dockerfile` | SvelteKit di Bun |
| `apps/pos/Dockerfile`, `apps/pos/nginx.conf` | Statis di nginx dengan fallback SPA |
| `.gitea/workflows/ci.yml` | CI (bukan deploy) |
| `deploy/staging/backup.md` + `backup.sh`, `restore-check.sh`, `db-counts.sh` | Backup Postgres dan uji restore |
| `deploy/staging/smoke.sh` | Smoke staging baca-saja sebelum putaran uji (bagian "Smoke staging") |
| `deploy/production-checklist.md` | Syarat sebelum produksi |

## Lokal

```
bun run setup     # dependensi, hook git, .env dari .env.example
bun run dev       # db (sudah jalan / Docker / Postgres lokal) + api, web, pos
```

`bun run dev` memilih database: (1) sudah ada yang listen di `DATABASE_URL`, (2) `docker compose up -d --wait db`, (3) Postgres 18 di `.tools/` tanpa Docker (di bawah). Mesin baru: setup sekitar 30 detik dan unduhan Postgres sekitar 15 MB, jauh di bawah 15 menit.

### Postgres 18 tanpa sudo dan tanpa Docker

Untuk mesin atau server tanpa Docker (termasuk workspace agent). Memakai biner Postgres 18 yang dikemas zonky dari Maven Central; sha1 diverifikasi. Tidak ada layanan sistem, tidak menyentuh apa pun di luar repo, hanya mendengarkan `127.0.0.1`.

```
bun run db:local start     # unduh ke .tools/pg18 (sekali), init .tools/pgdata, jalankan
bun run db:local status
bun run db:local stop
bun run db:local reset     # hapus data lokal; start berikutnya membuat database kosong
```

- Role, password, dan database semuanya `pos` (khusus lokal), sama dengan `.env.example`. Port diambil dari `DATABASE_URL` (default 5432).
- Perlu `unzip` dan `tar` dengan dukungan xz. Linux x64/arm64 dan macOS x64/arm64.
- Tanpa soket Unix (hanya TCP `127.0.0.1`), jadi jalan juga di sandbox yang melarang pembuatan soket.
- Distribusi ini tidak menyertakan `psql`. Dari TypeScript pakai `new Bun.SQL(DATABASE_URL)`, dari Go pakai driver biasa.
- Di CI, Postgres datang dari service container, bukan dari skrip ini.

## Staging (Dokploy)

Compose: `deploy/staging/compose.yaml`. Tidak ada port host yang dibuka; Dokploy mengarahkan domain ke service dan port internal.

| Service | Port internal | Healthcheck | Aktif |
|---|---|---|---|
| `db` (postgres:18, volume `pgdata`) | 5432 (tidak diekspos) | `pg_isready` | selalu |
| `api` | 8080 | `GET /health` (200, JSON `status`, `version`, `commit`) | selalu |
| `web` | 3000 | `GET /` | profil `web` |
| `pos` | 8080 | `GET /health` (nginx) | profil `web` |

Profil `web` dinyalakan dengan `COMPOSE_PROFILES=web` di environment Dokploy, setelah `apps/web` dan `apps/pos` punya skrip `build` (issue #10). Kontrak build: `apps/web` menghasilkan `build/index.js` (dijalankan `bun`, mendengar di `$PORT`), `apps/pos` menghasilkan folder `build/` statis.

### Variabel lingkungan staging (nama saja; nilai hanya di Dokploy/Vault)

| Nama | Dipakai oleh | Wajib | Catatan |
|---|---|---|---|
| `POSTGRES_PASSWORD` | db, api, seed | ya | acak, huruf dan angka saja (masuk ke `DATABASE_URL`): `openssl rand -hex 24` |
| `SESSION_SECRET` | api | ya | acak, minimal 32 byte: `openssl rand -base64 32` |
| `OTP_FIXED_CODE` | api | ya | kode OTP mock staging (mis. 6 angka, `openssl rand -hex 3` lalu ubah ke angka); hanya di Dokploy, tidak ada default di kode atau repo |
| `PUBLIC_BASE_URL` | api | ya | URL https publik API |
| `PUBLIC_API_URL` | web, pos | hanya profil `web` | sama dengan URL publik API; dibakar saat build (build web/pos gagal bila kosong; compose tidak memintanya saat profil mati) |
| `PUBLIC_WEB_URL` | pos | tidak | URL publik `apps/web` tanpa garis miring di akhir; tautan struk digital kasir menjadi `{PUBLIC_WEB_URL}/struk/{token}` (CORE-22). Dibakar saat build; default `http://localhost:5174` (hanya untuk lokal) |
| `VITE_POS_PRINTER_SIM` | pos | tidak | default kosong (mati). `1` = printer simulasi dan pratinjau struk di kasir, tanpa katalog demo; dibakar saat build, jadi ubah lalu deploy ulang. Tidak menguji printer sungguhan (#15). Struk tersimpan di memori tab: cetak dan lihat struk di sesi tab yang sama (muat ulang mengosongkan pratinjau) |
| `VITE_POS_BENCH` | pos | tidak | default kosong (mati). `1` = halaman tersembunyi `/bench/pin` untuk mengukur kecepatan cek PIN di tablet sungguhan (#21); halaman dan worker-nya menambah sekitar 24 KB ke `_app` dan hanya ada dengan flag ini. Dibakar saat build: nyalakan, deploy, ukur, lalu kosongkan dan deploy ulang. Tidak ada tautan ke halaman ini dari aplikasi |
| `CORS_ALLOWED_ORIGINS` | api | ya, bila web/pos dipakai | daftar origin dipisah koma, persis (tanpa garis miring akhir): origin `apps/web` (admin, halaman toko, struk, pesan QR) dan origin `apps/pos`. Kosong = browser di host lain ditolak |
| `LOG_LEVEL` | api | tidak | default `info` |
| `DEVICE_IDLE_DAYS` | api | tidak | default `3` (asumsi, perlu konfirmasi, #128): hari tanpa push/pull sebelum daftar perangkat pos-admin menandainya diam |
| `SYNC_FUTURE_TOLERANCE` | api | tidak | durasi Go (mis. `10m`, 1s sampai 24h), default `10m`: batas jam perangkat yang lebih maju sebelum sinkron menandai `clock_skew` |
| `MAX_BUSINESSES_PER_ACCOUNT` | api | tidak | default `10` (asumsi, perlu konfirmasi, #19), 1 sampai 1000: usaha yang boleh dimiliki satu akun; lewat itu 422 `business_limit` |
| `FREE_PLAN_MAX_OUTLETS` | api | tidak | default `1` (asumsi, perlu konfirmasi, #19), 1 sampai 100: outlet aktif pada paket gratis; lebih dari itu 409 `plan_outlet_limit` |
| `TRUSTED_PROXY_HOPS` | api | tidak | default `2` di staging (Cloudflare, lalu Traefik): alamat klien untuk batas percobaan pasang adalah entri ke-2 dari kanan `X-Forwarded-For`. Lihat "Alamat klien" di bawah |
| `CLIENT_IP_HEADER` | api | tidak | default kosong. Isi (mis. `CF-Connecting-IP`) hanya bila origin tidak bisa dijangkau tanpa lewat proxy itu |
| `PAYMENT_PROVIDER` | api | tidak | `mock` (simulator QRIS, CORE-17) atau `none` (QRIS mati). Default: `mock` di dev; di staging `mock` hanya bila `PAYMENT_MOCK_WEBHOOK_SECRET` diisi, selain itu `none`; production menolak `mock`. Penyedia nyata menunggu Q3 |
| `PAYMENT_MOCK_WEBHOOK_SECRET` | api | dengan `mock` di staging | acak, minimal 16 byte; menandatangani webhook mock dan simulator. Default hanya di dev |
| `PAYMENT_INTENT_TTL` | api | tidak | default `15m` (asumsi), 1m sampai 24h: masa berlaku tagihan QRIS |
| `PAYMENT_ORPHAN_AFTER` | api | tidak | default `30m` (asumsi), 1m sampai 24h: uang QRIS yang belum dipakai penjualan selama ini masuk daftar pembayaran yatim |
| `OTP_MODE` | api | tidak | kosong: bawaan kode untuk staging (kode tetap dari `OTP_FIXED_CODE`) |
| `PAYMENT_MOCK2_ENABLED`, `PAYMENT_MOCK2_WEBHOOK_SECRET` | api | tidak | gateway tiruan kedua untuk uji rute dan rekonsiliasi (PKG-03); secret acak minimal 16 byte |
| `BILLING_PROVIDER`, `BILLING_MOCK_WEBHOOK_SECRET` | api | tidak | `mock` untuk uji penagihan dan masa coba; secret acak minimal 16 byte |
| `BILLING_ENFORCE` | api | tidak | default `false`: tagihan dan batas hanya informasi (pilot gratis) |
| `ONLINE_ORDERS_PROVIDER`, `ONLINE_ORDERS_MOCK_WEBHOOK_SECRET` | api | tidak | `mock` untuk modul pesanan online |
| `BROADCAST_PROVIDER`, `BROADCAST_MOCK_WEBHOOK_SECRET`, `BROADCAST_WEB_BASE_URL` | api | tidak | `mock` untuk broadcast WhatsApp; base URL = URL publik `apps/web` |
| `BROADCAST_TOKEN_SECRET`, `BROADCAST_TOKEN_KEY_ID`, `BROADCAST_TOKEN_OLD_KEYS` | api | bila broadcast dipakai | secret acak minimal 32 byte, berbeda dari `SESSION_SECRET` |
| `MARKETPLACE_PROVIDER`, `MARKETPLACE_MOCK_WEBHOOK_SECRET` | api | tidak | `mock` untuk modul marketplace |
| `SHIPPING_PROVIDER`, `SHIPPING_MOCK_WEBHOOK_SECRET` | api | tidak | `mock` (kurir tiruan, tarif contoh) atau `none` untuk modul toko online |
| `INVOICE_AI_PROVIDER` | api | tidak | pembaca faktur modul pembelian (PAR-22): `mock` (hasil bacaan contoh dari isi berkas, label "Mode uji (tiruan)"; dev bawaan, ditolak di produksi) atau `none` (bawaan di luar dev; unggah faktur dijawab 503). Tanpa rahasia. Butuh `STORAGE_DRIVER` selain `none`. Penyedia nyata belum ada (Q27) |
| `ACCOUNTING_SYNC_PROVIDER`, `ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET` | api | tidak | `mock` untuk sambungan akuntansi eksternal tiruan (PAR-21; layar menampilkan "Mode uji (tiruan)"); secret acak minimal 16 byte. Di staging `mock` hanya bila secret diisi; production menolak `mock` |
| `ACCOUNTING_SYNC_SECRET`, `ACCOUNTING_SYNC_SECRET_KEY_ID` | api | bila sambungan akuntansi dipakai | kunci tersendiri untuk mengenkripsi kunci akses sambungan, minimal 32 byte, berbeda dari `SESSION_SECRET`; tanpa ini sambungan tidak bisa disimpan (409 `accounting_sync_not_configured`). Default hanya di dev |
| `STORAGE_DRIVER`, `STORAGE_LOCAL_DIR`, `STORAGE_MAX_BYTES` | api | tidak | foto produk dan logo (PAR-01): `local` (volume `files`, default di staging dan dev), `s3` atau `none` (unggahan mati; default di luar dev bila tidak diisi). `STORAGE_LOCAL_DIR` default `/var/lib/pos-files` di staging; `STORAGE_MAX_BYTES` batas per berkas (default 2 MB) |
| `S3_ENDPOINT`, `S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` | api | dengan `STORAGE_DRIVER=s3` | bucket yang kompatibel S3 (alamat gaya path); kunci akses adalah rahasia, hanya di Dokploy |
| `WEBHOOK_SECRET`, `WEBHOOK_SECRET_KEY_ID`, `WEBHOOK_SECRET_OLD_KEYS` | api | bila webhook keluar dipakai | secret acak minimal 32 byte, berbeda dari `SESSION_SECRET` dan secret broadcast |
| `DEVICE_ROLE_LIMIT` | api | tidak | batas tablet non-kasir per peran per outlet, default 10 |
| `METRICS_TOKEN` | api | tidak | token untuk endpoint metrik; kosong = mati |
| `APP_VERSION`, `GIT_COMMIT` | api (build arg) | tidak | ditanam ke `/health`. Kalau `GIT_COMMIT` kosong, Dockerfile membaca SHA dari `.git` konteks build (`scripts/git-sha.sh`); fallback `unknown` |
| `COMPOSE_PROFILES` | compose | tidak | `web` untuk menyalakan web dan pos; tambah `seed` (`web,seed`) hanya saat menjalankan seed demo, lalu kembalikan ke `web` (lihat `apps/api/cmd/seed/README.md`) |
| `SEED_COMMAND` | seed | tidak | `apply` (default), `reset`, atau `wipe` |
| `SEED_ACCOUNT_PASSWORD`, `SEED_PIN_*`, `SEED_DEVICE_TOKEN` | seed | hanya saat profile `seed` | rahasia seed demo; tanpa default, compose tidak mewajibkannya saat profile `seed` mati |

Tetap di dalam compose (bukan rahasia): `PORT=8080`, `DATABASE_URL` (dirangkai dari `POSTGRES_PASSWORD`), `DATABASE_APP_ROLE=pos_app`, `MIGRATE_ON_START=true`. Variabel S3 dari `.env.example` belum dipakai di staging. Pembayaran hanya punya penyedia `mock` (variabel `PAYMENT_*` di atas); kunci penyedia nyata ditambahkan saat penyedia dipilih (Q3), hanya kunci sandbox.

### Mock untuk penguji (nyalakan semuanya di staging)

Semua penyedia nyata belum ada; staging memakai tiruan agar penguji bisa mencoba setiap fitur paritas. Isi di Dokploy (nilai rahasia dibuat dengan `openssl rand -base64 24`, minimal 16 byte; yang bertanda 32 dengan `openssl rand -base64 32`, dan semuanya berbeda satu sama lain):

| Variabel | Nilai | Rahasia pendamping |
|---|---|---|
| `PAYMENT_PROVIDER` | `mock` | `PAYMENT_MOCK_WEBHOOK_SECRET` (16) |
| `BILLING_PROVIDER` | `mock` | `BILLING_MOCK_WEBHOOK_SECRET` (16) |
| `ONLINE_ORDERS_PROVIDER` | `mock` | `ONLINE_ORDERS_MOCK_WEBHOOK_SECRET` (16) |
| `BROADCAST_PROVIDER` | `mock` | `BROADCAST_MOCK_WEBHOOK_SECRET` (16), `BROADCAST_TOKEN_SECRET` (32), `BROADCAST_TOKEN_KEY_ID` (mis. `k1`), `BROADCAST_WEB_BASE_URL` (URL web) |
| `MARKETPLACE_PROVIDER` | `mock` | `MARKETPLACE_MOCK_WEBHOOK_SECRET` (16) |
| `SHIPPING_PROVIDER` | `mock` | `SHIPPING_MOCK_WEBHOOK_SECRET` (16) |
| `ACCOUNTING_SYNC_PROVIDER` | `mock` | `ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET` (16), `ACCOUNTING_SYNC_SECRET` (32), `ACCOUNTING_SYNC_SECRET_KEY_ID` (mis. `k1`) |
| `INVOICE_AI_PROVIDER` | `mock` | tanpa rahasia; butuh `STORAGE_DRIVER=local` |
| `STORAGE_DRIVER` | `local` | tanpa rahasia; berkas di volume `files` (`/var/lib/pos-files`) |
| `WEBHOOK_SECRET`, `WEBHOOK_SECRET_KEY_ID` | (32), `k1` | untuk webhook keluar dan API publik |

Volume `files`: image api membuat `/var/lib/pos-files` milik pengguna `nonroot` (65532); volume bernama baru mewarisi pemilik itu, jadi unggahan bisa ditulis dan tetap ada antar deploy (volume tidak dihapus oleh redeploy; jangan pakai "hapus volume" di Dokploy).

### Checklist deploy staging paritas

Urutan untuk database kosong maupun yang sudah ada. Satu orang, tanpa kenal kode.

1. Di Dokploy (project `lunar-axel-apps`, compose `deploy/staging/compose.yaml`) isi variabel wajib: `POSTGRES_PASSWORD`, `SESSION_SECRET`, `OTP_FIXED_CODE`, `PUBLIC_BASE_URL`, `PUBLIC_API_URL` (sama dengan `PUBLIC_BASE_URL`), `PUBLIC_WEB_URL`, `CORS_ALLOWED_ORIGINS` (origin web dan pos, dipisah koma), `TRUSTED_PROXY_HOPS=2`.
2. Isi variabel mock dari tabel "Mock untuk penguji" di atas. Tanpa `*_PROVIDER=mock` fitur terkait menjawab "tidak aktif".
3. Isi variabel seed (`SEED_ACCOUNT_PASSWORD`, `SEED_PIN_*`, `SEED_DEVICE_TOKEN`; nilai dan formatnya di `apps/api/cmd/seed/README.md`). Atur `COMPOSE_PROFILES=web,seed`.
4. Deploy. API menerapkan migrasi otomatis (`MIGRATE_ON_START=true`) sampai `0063_small_batch` sebelum menerima lalu lintas; `/health` hijau menandakan selesai. Bila gagal, baca log `api`: kegagalan migrasi menghentikan start.
5. Seed berjalan satu kali sebagai container `seed` pada deploy langkah 4 (`SEED_COMMAND=apply`). Baca lognya sampai selesai tanpa galat.
6. Kembalikan `COMPOSE_PROFILES=web` (matikan `seed`) lalu deploy ulang supaya seed tidak berjalan lagi.
7. Jalankan `PGHOST=... PGUSER=pos deploy/staging/rls-check.sh pos` terhadap database staging (peran pemilik tabel; tambahkan `PGPASSWORD` lewat environment shell, bukan di berkas). Ini membuktikan RLS untuk semua tabel termasuk migrasi 0043 sampai 0063. Harus keluar 0.
8. Jalankan `SMOKE_WAIT=120 deploy/staging/smoke.sh`. Harus keluar 0. Skrip juga memeriksa rute publik tanpa token: struk, ulasan struk (hanya lewat web), halaman toko online, pesan QR, tautan broadcast; masing-masing menjawab 404 untuk token contoh, bukan 401 atau 5xx.
9. Buka admin web dan masuk dengan akun seed; coba satu fitur per modul (panduan penguji: `docs/demo/staging-parity-checklist.md`).

Rollback: deploy ulang image/commit sebelumnya (migrasi hanya menambah, jadi skema baru tetap kompatibel). Bila data seed rusak: `SEED_COMMAND=reset`, `COMPOSE_PROFILES=web,seed`, deploy, lalu kembalikan ke `web`. Pemulihan database: `deploy/staging/backup.md`.

### Variabel yang belum ada di .env.example

Agen tidak boleh membaca atau mengubah `.env.example`, jadi daftar ini disusun dari variabel yang dibaca API (`apps/api/internal/platform/config/config.go`); manusia perlu memeriksanya dan menambahkan yang belum ada. Perintah cek (menampilkan nama yang dibaca API tapi tidak ada di `.env.example`, juga bila dikomentari):

```
grep -oE '"[A-Z][A-Z0-9_]{3,}"' apps/api/internal/platform/config/config.go | tr -d '"' | sort -u > /tmp/cfg.txt
grep -oE '^#? ?[A-Z][A-Z0-9_]+=' .env.example | tr -d '# =' | sort -u > /tmp/ex.txt
comm -13 /tmp/ex.txt /tmp/cfg.txt
```

Kandidat yang ditambahkan pada gelombang 1 sampai 5 (kemungkinan besar belum ada; tambahkan tiap nama dengan nilai kosong atau contoh dev): `PAYMENT_MOCK2_ENABLED`, `PAYMENT_MOCK2_WEBHOOK_SECRET`, `PAYMENT_INTENT_TTL`, `PAYMENT_ORPHAN_AFTER`, `BILLING_PROVIDER`, `BILLING_MOCK_WEBHOOK_SECRET`, `BILLING_ENFORCE`, `FREE_PLAN_MAX_OUTLETS`, `MAX_BUSINESSES_PER_ACCOUNT`, `DEVICE_IDLE_DAYS`, `SYNC_FUTURE_TOLERANCE`, `ONLINE_ORDERS_PROVIDER`, `ONLINE_ORDERS_MOCK_WEBHOOK_SECRET`, `BROADCAST_PROVIDER`, `BROADCAST_MOCK_WEBHOOK_SECRET`, `BROADCAST_WEB_BASE_URL`, `BROADCAST_TOKEN_SECRET`, `BROADCAST_TOKEN_KEY_ID`, `BROADCAST_TOKEN_OLD_KEYS`, `MARKETPLACE_PROVIDER`, `MARKETPLACE_MOCK_WEBHOOK_SECRET`, `SHIPPING_PROVIDER`, `SHIPPING_MOCK_WEBHOOK_SECRET`, `INVOICE_AI_PROVIDER`, `ACCOUNTING_SYNC_PROVIDER`, `ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET`, `ACCOUNTING_SYNC_SECRET`, `ACCOUNTING_SYNC_SECRET_KEY_ID`, `WEBHOOK_SECRET`, `WEBHOOK_SECRET_KEY_ID`, `WEBHOOK_SECRET_OLD_KEYS`, `DEVICE_ROLE_LIMIT`, `METRICS_TOKEN`, `STORAGE_DRIVER`, `STORAGE_LOCAL_DIR`, `STORAGE_MAX_BYTES`, `S3_ENDPOINT`, `S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY`. Tanpa entri di compose dan tidak perlu di `.env.example`: `MIGRATIONS_DIR` (diisi image).

### Alamat klien dan batas percobaan pasang

`POST /v1/devices/pair` menghitung 5 kode salah per 10 menit per alamat klien (IPv6 dihitung per blok /64). Jalur publik staging: klien → Cloudflare → cloudflared (tunnel) → Traefik → api. Cloudflare menulis alamat klien ke `X-Forwarded-For` dan Traefik menambahkan alamat cloudflared, jadi alamat klien adalah entri ke-2 dari kanan: `TRUSTED_PROXY_HOPS=2`.

`CLIENT_IP_HEADER` dikosongkan di staging. Traefik juga terbuka langsung di LAN (port 80), jadi siapa pun di jaringan lokal bisa memanggil origin dengan `Host` sendiri dan memalsukan `CF-Connecting-IP`; header itu hanya aman bila origin tertutup.

Salah setel: terlalu tinggi, klien bisa memilih alamatnya sendiri; terlalu rendah, semua klien berbagi satu hitungan sehingga 5 kode salah mengunci semua tablet.

**Celah yang diterima (staging):** penyerang dari dalam LAN masih bisa memalsukan `X-Forwarded-For` lewat Traefik dan menghindari batas 5 percobaan. **Produksi wajib** menutup origin (hanya lewat Cloudflare/cloudflared) atau membuat Traefik memercayai hanya cloudflared (`forwardedHeaders.trustedIPs`), sebelum `CLIENT_IP_HEADER` boleh diisi.

Pembuktian setelah deploy (Bima): dua klien dari egress berbeda mendapat hitungan terpisah, dan satu klien tetap mendapat 429 setelah 5 salah.

### Smoke staging (sebelum tiap putaran uji #95)

```
deploy/staging/smoke.sh
```

Dijalankan dari klon repo (supaya commit `main` terbaca lewat `git ls-remote origin main`). Hanya `GET` dan `OPTIONS`, tanpa kredensial dan tanpa data yang dikirim, tidak menjadwalkan apa pun; hanya butuh `curl`. Keluar 0 bila semua OK, 1 bila ada yang GAGAL. Peringatan tidak menggagalkan.

| Cek | OK bila | Bila GAGAL |
|---|---|---|
| `/health` dan commit | 200, `status` ok, `commit` sama dengan `main` | Deploy belum selesai atau staging tertinggal: tunggu, ulangi (`SMOKE_WAIT=120` menunggu paling lama 2 menit); bila tetap, lapor ke Keith |
| Preflight CORS admin dan kasir | 204, `Access-Control-Allow-Origin` = origin itu, credentials true; origin asing tidak diizinkan | `CORS_ALLOWED_ORIGINS` di Dokploy belum memuat origin itu (lewat Keith) |
| pos-admin dan pos-kasir | halaman 200 HTML dan semua aset (js, css, manifest, ikon) 200 dan bukan HTML | Image web/pos rusak atau tidak lengkap; lapor ke Keith dengan aset yang disebut |
| `/v1` tanpa token | `sync/bootstrap`, `auth/session`, `businesses`, `outlets`, `devices`, `staff`, `products`, `categories`, `stream` menjawab 401 | Rute terbuka tanpa token (serius, lapor Arka) atau rute berubah |

Variabel opsional: `EXPECT_COMMIT=<sha>` (bila tidak ada akses git ke origin), `SKIP_COMMIT=1`, `SMOKE_WAIT=detik`, `API_URL`, `ADMIN_URL`, `KASIR_URL`. Skrip ini bukan pengganti uji #95: ia hanya memastikan staging sehat dan versinya benar sebelum uji manual dimulai. Yang tidak dicakup: login, pairing, dan semua rute yang butuh token atau menulis data.

### Migrasi

Staging memakai `MIGRATE_ON_START=true`: API menerapkan migrasi yang belum jalan saat start, sebelum menerima lalu lintas (kontrak untuk issue #8; aturan migrasi: `docs/engineering/ci-cd-and-environments.md` bagian 4). Rollback: deploy ulang image sebelumnya; migrasi selalu kompatibel ke belakang.

### Deploy otomatis dari `main`

Dokploy mengambil repo dari Gitea dan membangun compose di atas. Deploy otomatis memakai webhook push `main` dari Gitea ke Dokploy (disiapkan Keith karena butuh akses admin Gitea dan Dokploy). Rahasia (token baca repo, kunci webhook) hanya di Dokploy atau Gitea, tidak di repo.

### Batas

Hanya project Dokploy `lunar-axel-apps`. Produksi: hanya setelah user setuju, lewat Arka.
