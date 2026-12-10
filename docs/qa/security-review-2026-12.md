# Tinjauan keamanan internal, Desember 2026 (US-162)

Tanggal: 9 Desember 2026. Kode: commit `3662956` ditambah perubahan kerja belum di-commit. Penilai: agen yang menulis perbaikan di bawah, jadi tinjauan ini bukan pemeriksaan oleh pihak yang tidak terlibat; perbaikan kecil sebaiknya dibaca ulang oleh agen `review` terpisah (`.claude/skills/review`).

Dasar: `docs/architecture/security.md` bagian 6, baris "Sebelum pilot: tinjauan keamanan internal menyeluruh terhadap daftar di bagian 2". Bagian 3 (kriptografi) dan 4 (log) ikut diperiksa. Uji penetrasi pihak ketiga (baris terakhir bagian 6) tetap diperlukan sebelum peluncuran umum dan tidak digantikan dokumen ini.

Metode: membaca kode dan migrasi, memeriksa katalog database yang berjalan (`pg_class`, `pg_trigger`, hak tabel peran `pos_app`), `grep` untuk pola berbahaya, dan menjalankan tes yang ada. Tidak ada serangan aktif yang dijalankan. Alat pemindai kerentanan (`govulncheck`, `gosec`) tidak ada di mesin ini dan tidak dipasang (lihat O-1, O-2).

## Ringkasan

- 12 ancaman di bagian 2: 8 terkendali, 4 terkendali sebagian (2, 8, 10, 11). Satu kontrol yang dijanjikan belum ada sama sekali: pemberitahuan login dari perangkat baru (bagian dari ancaman 8).
- Diperbaiki dalam tinjauan ini: 3 hal kecil (F-1 sampai F-3).
- Butir terbuka: 12, tidak ada yang menghalangi pilot dengan beberapa usaha terpilih; O-1, O-3, O-5 sebaiknya selesai sebelum pilot meluas, dan O-8 sebelum peluncuran umum.
- Tidak ditemukan: kebocoran antar usaha, SQL dari teks bebas, `{@html}` tanpa sanitasi, rahasia di repositori, atau jalur API untuk menghapus transaksi.

## Hasil per ancaman (bagian 2)

| # | Ancaman | Kontrol yang dijanjikan | Bukti di kode | Hasil |
|---|---|---|---|---|
| 1 | Usaha A melihat data usaha B | RLS `FORCE`, kunci asing komposit, konteks dari token, tes isolasi per tabel | Katalog: 50 tabel RLS aktif dan dipaksa; 8 tabel tanpa RLS ada di daftar `exempt` dengan alasan dan diuji (`apps/api/internal/platform/tenant/isolation_integration_test.go` gagal bila tabel baru tidak punya RLS). Hanya `device_pairing_codes` dan `payment_webhook_inbox` punya `business_id` tanpa RLS (O-6). `business_id` dari principal (`internal/http/authmw.go`), bukan dari badan permintaan. Kunci asing komposit `(business_id, id)` di pesanan, baris, pembayaran. API berjalan sebagai `pos_app` (bukan superuser, tanpa `BYPASSRLS`) | **Terkendali**, sisa O-6 |
| 2 | Kasir menghapus transaksi | Tidak ada hapus, batal dan refund beralasan dan disetujui, pemicu DB, log audit | OpenAPI hanya punya satu operasi `DELETE` (melepas tanda tagihan terbuka). Pemicu `forbid_change` pada 19 tabel (orders, payments, order_lines, refunds, cash_movements, stock_movements, audit_log, approvals, dan lainnya). Namun `pos_app` punya hak `DELETE` dan `UPDATE` pada semua tabel, dan tabel `shifts`, `receivables`, `payment_intents`, `sync_receipts`, `sync_held_mutations` tanpa pemicu | **Sebagian** (O-5) |
| 3 | Kasir memakai PIN orang lain | PIN unik, ganti kasir cepat, kunci otomatis, laporan per kasir | PIN harus unik di usaha (`core/staff/staff.go`, `uniqueHash`); hash argon2id per PIN | **Terkendali** (kunci otomatis dan batas percobaan ada di sisi perangkat; lihat O-9) |
| 4 | Tablet dicuri | Cabut dari admin, token tidak berlaku, data lokal dihapus saat tersambung | Perangkat dicabut menjawab 401 `device_revoked` kecuali push; push perangkat dicabut ditahan untuk ditinjau, tidak diterapkan (`RevokedOK` di `routepolicy.go`, tes `TestRevokedDevicePushIsHeldNotApplied`) | **Terkendali** |
| 5 | Webhook palsu menandai QRIS lunas | Tanda tangan, cocokkan nominal dan `provider_ref`, inbox unik | `core/payments/webhook.go`: tanda tangan HMAC dengan `hmac.Equal` dan toleransi waktu 5 menit (`provider/mock.go`); nominal berbeda atau pembayaran terlambat menjadi yatim, bukan lunas; produksi menolak `PAYMENT_PROVIDER=mock`. Penyedia sungguhan belum ada, jadi kontrol ini baru terbukti terhadap penyedia tiruan | **Terkendali untuk tiruan**; ulangi saat penyedia sungguhan masuk |
| 6 | Tebak kode pasang | 6 digit, 10 menit, sekali pakai, batas per IP | `auth/pairing.go`: 6 digit dari `crypto/rand` tanpa bias, disimpan sebagai HMAC berkunci, `expires_at` dan `used_at` diperiksa, aturan batas 5 percobaan per 10 menit per alamat (`limiter.go`) | **Terkendali** |
| 7 | Tebak struk digital | Token 128 bit, bukan ID, tanpa nomor HP | `core/receipts`: token 22 karakter base64url (128 bit), hanya hash yang disimpan, tabel `receipt_links` tak bisa diubah (pemicu); halaman publik memakai `noindex`, `no-store`, `no-referrer` (`apps/web/src/hooks.server.ts`) | **Terkendali** |
| 8 | Pengambilalihan akun pemilik | Batas login, OTP pemulihan, pemberitahuan login perangkat baru, sesi bisa dicabut | Batas login 5 per 15 menit dengan jeda berlipat, OTP 3 per 10 menit (`auth/limiter.go`); reset password mencabut semua sesi (`accounts.go`). **Tidak ada** pemberitahuan login perangkat baru (O-3) dan tidak ada daftar sesi yang bisa dicabut satu per satu (O-4) | **Sebagian** |
| 9 | Injeksi SQL | Query lewat `sqlc` berparameter | Satu-satunya SQL dinamis: `core/sync/review.go` (filter daftar tinjauan); semua nilai lewat `$n`, hanya potongan kondisi tetap yang digabung. `Sprintf` pada SQL tidak ditemukan di tempat lain | **Terkendali** |
| 10 | XSS di admin | Escape Svelte, CSP ketat, tanpa `{@html}` tanpa sanitasi | `{@html` tidak ada di `apps/*/src` maupun `packages/*/src`. CSP tidak ada sebelum tinjauan ini; sekarang laporan-saja (F-1, O-7) | **Sebagian** |
| 11 | Dependensi berbahaya | Pemindaian di CI, versi dikunci, pembaruan rutin | `bun.lock` dan `go.sum` terkunci. Tidak ada pemindaian kerentanan di `ci.yml`; baru dirancang di `nightly.yml` (O-1) | **Sebagian** |
| 12 | Rahasia di repositori | Pemindaian di CI, rahasia di secret manager | `gitleaks` memindai seluruh riwayat di `ci.yml`; `.env` di `.gitignore`; konfigurasi produksi menolak rahasia sesi pendek dan OTP tetap tanpa nilai | **Terkendali** |

## Kriptografi dan rahasia (bagian 3)

| Hal | Janji | Hasil |
|---|---|---|
| Password akun | argon2id, tinjau tiap tahun | `DefaultArgon`: 19 MiB, 2 iterasi, 1 jalur (batas bawah rekomendasi OWASP). Hash menyimpan parameternya dan ada `NeedsRehash`. Jadwalkan tinjauan parameter Desember 2027 |
| PIN staf | argon2id, salt per staf, ~200 ms di perangkat acuan | `PINArgon`: 8 MiB, 2 iterasi. **Waktu 200 ms di tablet acuan belum diukur** (O-9) |
| Token perangkat, sesi | 256 bit acak, hanya hash SHA-256 | `NewDeviceToken`: 32 byte `crypto/rand`; hash hex SHA-256 disimpan. Sesuai |
| Kode pasang | 6 digit acak, disimpan sebagai hash | HMAC berkunci (lebih kuat dari hash polos) |
| Transport | TLS 1.2 ke atas, HSTS di domain web | TLS adalah pengaturan di tepi (proxy/Dokploy), tidak bisa diperiksa dari repositori. HSTS sekarang dikirim aplikasi bila URL publik `https` (F-1) |
| Data di DB | Enkripsi disk dari penyedia | Tidak bisa diperiksa dari repositori; masuk daftar syarat produksi |
| Rahasia aplikasi | Secret manager, dirotasi, tidak di log | Konfigurasi dibaca dari lingkungan; `Config.LogValue` mencatat bidang yang dipilih, tidak memuat `SessionSecret`, `MetricsToken`, atau rahasia webhook. Rotasi: belum ada prosedur tertulis (O-11) |

## Log dan audit (bagian 4)

- Larangan isi log: tidak ditemukan log password, PIN, token, kode pasang, atau isi webhook mentah. `grep` pada panggilan `slog` yang menyebut `phone|token|pin|otp|password|body` hanya menemukan log OTP tiruan, yang menulis kode hanya di luar produksi (produksi menolak mode itu, `config.go`) dan nomor disamarkan lewat `Masked()`.
- Log akses mencatat pola rute, bukan URL, query, header, atau badan (`httpx.AccessLog`).
- Kolom wajib `observability.md` bagian 1 (`business_id`, `device_id`) belum ada di log akses; ditambahkan (F-2).
- Log audit tak bisa diubah (pemicu `audit_log_append_only`). Akses tim dukungan tercatat (`support_access_grants`, `core/platform`).

## Diperbaiki dalam tinjauan ini

| # | Temuan | Perbaikan | Berkas |
|---|---|---|---|
| F-1 | API dan web tidak mengirim `Strict-Transport-Security`, `Content-Security-Policy`, perlindungan bingkai | API: `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'` dan HSTS bila `https`. Web: `x-content-type-options`, `x-frame-options: DENY`, `permissions-policy`, HSTS bila `https`, dan **CSP laporan-saja** (SvelteKit menulis skrip sebaris, jadi memberlakukannya butuh uji tiap layar; lihat O-7). Aplikasi kasir statis: tiga header yang sama di `nginx.conf` untuk setiap `location` | `apps/api/internal/http/server.go`, `apps/web/src/hooks.server.ts`, `apps/pos/nginx.conf` |
| F-2 | Log akses tanpa `business_id` dan `device_id` (diwajibkan `observability.md`) | `httpx.Fields` diisi middleware autentikasi, dicatat oleh `AccessLog`. Hanya id, tidak ada data pribadi | `internal/platform/httpx/context.go`, `middleware.go`, `internal/http/authmw.go` |
| F-3 | (Pengantar US-163) Titik akhir metrik baru adalah permukaan serangan baru | `GET /metrics` tertutup bawaan: tanpa `METRICS_TOKEN` menjawab 404; dengan token wajib `Authorization: Bearer`, dibandingkan waktu-konstan; token minimal 16 karakter; label hanya pola rute dan nama kode, tidak ada id atau teks bebas; tes `internal/http/metrics_test.go` | `internal/http/metrics.go`, `internal/platform/metrics` |

## Butir terbuka

Urutan menurut perkiraan risiko. "Ukuran" adalah perkiraan kerja: S (hitungan jam), M (satu sampai tiga hari), L (lebih).

| # | Temuan | Risiko | Ukuran | Usulan |
|---|---|---|---|---|
| O-1 | Tidak ada pemindaian kerentanan dependensi di CI PR | Sedang | S | `nightly.yml` sudah memuat `bun audit` dan `govulncheck` (versi dikunci) tetapi belum pernah dijalankan karena belum ada runner. Jalankan sekali dengan tangan, lalu pindahkan ke `ci.yml` bila hasilnya bersih |
| O-2 | Tidak ada linter keamanan Go (`gosec`/`staticcheck`) yang dijanjikan "setiap PR" | Sedang | S | Tambah ke `ci.yml` dengan versi dikunci; saat ini hanya `go vet` |
| O-3 | Tidak ada pemberitahuan login dari perangkat baru (kontrol ancaman 8) | Sedang | M | Butuh saluran pengiriman (OTP/WhatsApp penyedia) yang sekarang hanya tiruan. Catat saat penyedia masuk; sementara ada catatan masuk di log audit usaha (`auth.login`) |
| O-4 | Pemilik tidak bisa melihat dan mencabut sesi aktif satu per satu | Rendah | M | Endpoint daftar dan cabut sesi (tabel `sessions` sudah ada); logout dan reset password sudah mencabut |
| O-5 | `pos_app` boleh `DELETE`/`UPDATE` tabel catatan uang yang tak diproteksi pemicu: `shifts`, `receivables`, `payment_intents`, `sync_receipts`, `sync_held_mutations` | Sedang | M | Migrasi baru yang menambah pemicu `forbid_change` (hapus dilarang; ubah hanya kolom status yang diizinkan), dengan tes. Perlu keputusan kolom mana yang boleh berubah; tidak dikerjakan di sini karena menyentuh banyak domain |
| O-6 | `payment_webhook_inbox` dan `device_pairing_codes` punya `business_id` tanpa RLS | Rendah | M | Keduanya dicari sebelum usaha diketahui. Opsi: kebijakan baca khusus seperti `payment_intent_provider_lookup` di migrasi 0026, dan pembatasan masa simpan isi webhook mentah (isi bisa memuat data pembayaran). Satu celah injeksi di handler mana pun yang berjalan sebagai `pos_app` bisa membacanya lintas usaha |
| O-7 | CSP web masih laporan-saja | Rendah | M | Aktifkan setelah satu putaran layar bersih di konsol; pakai nonce dari SvelteKit untuk menghapus `'unsafe-inline'` pada `script-src` |
| O-8 | Uji penetrasi pihak ketiga | Wajib sebelum peluncuran umum | L | Direncanakan di `security.md` bagian 6 |
| O-9 | Waktu verifikasi PIN ~200 ms di tablet acuan belum diukur; batas percobaan PIN di perangkat tidak bisa dipaksa server | Rendah | S | Ukur di tablet acuan (US-160). Risiko hash PIN di perangkat sudah diterima di `security.md` bagian 3, tinjau ulang sebelum Tahap 3 |
| O-10 | Batas percobaan login: "periksa lalu catat" tidak atomik, beberapa percobaan ekstra bisa lolos dalam serbuan paralel | Rendah | S | Diterima dan sudah tertulis di `auth/limiter.go`; pertimbangkan kunci penasihat per subjek |
| O-11 | Tidak ada prosedur rotasi rahasia (`SESSION_SECRET`, `METRICS_TOKEN`, rahasia webhook) | Rendah | S | Tambahkan ke `docs/engineering/incident-runbook.md` bagian rotasi bila prosedur sudah diputuskan; mengganti `SESSION_SECRET` mengakhiri semua sesi |
| O-12 | Enkripsi disk dan TLS 1.2+ hanya bisa dipastikan di infrastruktur | Sedang | S | Masukkan ke daftar syarat `deploy/production-checklist.md` dan periksa saat produksi dibuat |

## Yang diperiksa ulang oleh orang kedua

Sesuai `security.md` bagian 6 ("tinjauan perubahan pada autentikasi, izin, dan pembayaran oleh dua orang"), perubahan di `authmw.go` (hanya menambah catatan log) dan header HTTP perlu dibaca satu orang lain sebelum digabung. Tidak ada perubahan pada logika izin, uang, atau pembayaran dalam tinjauan ini.
