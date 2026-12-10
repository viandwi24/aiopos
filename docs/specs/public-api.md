# Spec: API publik dan webhook untuk pihak ketiga

| | |
|---|---|
| Kode | `apps/api/internal/core/integrations` (permukaan di `integrations/api`), handler `apps/api/internal/http/integrations_handlers.go` dan `apps/api/internal/http/publicapi_handlers.go`; admin `apps/web/src/lib/integrations` |
| Fitur | Tahap 3 (`docs/delivery/roadmap.md` bagian 7: "API publik dan webhook untuk pihak ketiga"), `docs/architecture/module-system.md` bagian 1, `docs/architecture/events.md` bagian 5 |
| Migrasi | `db/migrations/0042_public_api.sql` |
| Rujukan | `docs/architecture/api-conventions.md` bagian 11, `docs/architecture/security.md`, `docs/architecture/auth-and-roles.md` (izin `integration.manage`), panduan pengembang `docs/integrations/public-api.md` |

Spec adalah kontrak perilaku. Mengubah perilaku di sini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik usaha menyambungkan usahanya ke sistem lain (toko online, akuntansi eksternal, dasbor, gudang) tanpa menulis modul di dalam aplikasi: **membaca** data lewat API publik dengan kunci API, dan **diberi tahu** lewat webhook saat sesuatu terjadi. Semuanya dari satu layar, Pengaturan > Integrasi, tanpa pengaturan wajib: tidak ada kunci dan tidak ada webhook sampai pemilik membuatnya, dan selama itu tidak ada yang berubah di kasir.

Versi 1 sengaja kecil dan **hanya membaca**. Tidak ada endpoint tulis untuk pihak ketiga.

## Invarian

1. **Usaha dari kunci, bukan dari permintaan.** `business_id` selalu diambil dari baris kunci API di server. Header `X-Business-Id`, parameter, dan badan permintaan tidak pernah dipakai. Setiap pembacaan jalan di `tenant.Tx`, jadi RLS tetap berlaku.
2. **Kunci hanya terlihat sekali.** Teks lengkap kunci dan rahasia webhook ditampilkan satu kali saat dibuat (atau diputar). Kunci API disimpan sebagai hash SHA-256 (seperti token perangkat), bersama awalan 12 karakter untuk dikenali. Rahasia webhook harus bisa dipakai menandatangani, jadi disimpan **terenkripsi** (AES-256-GCM, kunci turunan `WEBHOOK_SECRET` yang terpisah dari `SESSION_SECRET`, dengan id kunci di dalam tiap rahasia tersimpan), tidak pernah di log, tidak pernah dikembalikan lagi oleh API.
3. **Kunci dicabut = langsung mati.** Pencabutan berlaku pada permintaan berikutnya. Kunci tidak pernah dihapus (baris tetap ada untuk jejak audit).
4. **Hak sempit.** Setiap kunci membawa daftar scope. Tanpa scope, jawabannya 403 `insufficient_scope`. Harga pokok dan laba **tidak pernah** keluar lewat API publik di v1. Nama dan nomor HP pelanggan hanya dengan scope `customers.read`.
5. **Webhook tidak pernah memblokir kasir.** Pengiriman jalan di job latar dari tabel antrean sendiri; kegagalan webhook tidak menyentuh transaksi inti atau pelanggan kejadian lain.
6. **Tidak menyentuh jaringan internal.** Server hanya memanggil `https` (kecuali `http://localhost` di lingkungan dev), memblokir alamat privat, loopback, link-local, metadata cloud dan sejenisnya **setelah DNS di-resolve, pada saat menyambung**, tidak mengikuti pengalihan (redirect), dan membatasi waktu serta ukuran jawaban.
7. **Setiap pengiriman bisa diperiksa.** Pemilik melihat tiap pengiriman, percobaannya, kode jawaban, dan bisa mengirim ulang. Isi jawaban penerima tidak disimpan (hanya kode status dan kode galat singkat).
8. **Tercatat.** Membuat dan mencabut kunci, mengubah webhook, memutar rahasia, mengirim ulang, penonaktifan otomatis, dan pemakaian kunci yang ditolak (dicabut, scope kurang) masuk log audit usaha.

## Gotcha

- Kunci yang tidak dikenal sama sekali tidak bisa dicatat di log audit (usaha tidak diketahui). Itu hanya dihitung dan dicatat di log aplikasi tanpa kunci.
- `last_used_at` hanya diperbarui paling sering sekali per menit per kunci, supaya setiap permintaan tidak menjadi tulisan DB.
- Batas laju per kunci dihitung di memori per instance API (seperti batas lain di `docs/architecture/api-conventions.md` bagian 8). Dengan beberapa instance batas efektifnya kelipatan; cukup untuk melindungi dari kunci yang lepas kendali.
- Webhook dikirim **paling sedikit sekali** dan **tanpa jaminan urutan**. Penerima harus idempoten memakai `id` kejadian dan memakai `occurred_at` untuk urutan.
- Rotasi kunci rahasia webhook: isi `WEBHOOK_SECRET` baru dan `WEBHOOK_SECRET_KEY_ID` baru, dan taruh pasangan lama di `WEBHOOK_SECRET_OLD_KEYS` (`id:rahasia,id:rahasia`). Rahasia lama tetap terbuka; yang baru memakai kunci baru. Membuang pasangan lama membuat rahasia yang disegel dengannya tak terbaca (`secret_unreadable`, tidak dihitung ke penonaktifan otomatis; pemilik memutar rahasia endpoint). Memutar `SESSION_SECRET` tidak berpengaruh. Tanpa `WEBHOOK_SECRET` di luar dev, endpoint tidak bisa dibuat atau diputar (503 `webhooks_not_configured`); kunci API tetap jalan.
- Jangan menambah kunci `token`, `secret`, `phone` pada payload kejadian: ditolak `events.Publish` (`docs/architecture/events.md` bagian 2).

## Fitur

### Kunci API

Format: `pak_` diikuti 43 karakter acak (256 bit, base64url). Awalan yang dilihat di daftar: 12 karakter pertama (`pak_AbCd1234`).

| Kolom | Arti |
|---|---|
| `name` | Nama bebas pemilik (misalnya "Toko online"), 1 sampai 80 karakter |
| `scopes` | Daftar scope di bawah, minimal satu |
| `rate_limit_per_min` | Batas permintaan per menit, bawaan 120, bisa 10 sampai 1.200 |
| `last_used_at` | Pemakaian terakhir (diperbarui paling sering sekali per menit) |
| `revoked_at` | Waktu dicabut; kosong = aktif |

Maksimal 20 kunci aktif per usaha. Membuat dan mencabut hanya oleh pemilik (`integration.manage`); **membuat** meminta kata sandi baru (sensitif), mencabut tidak.

Scope v1 (semuanya hanya baca):

| Scope | Membuka |
|---|---|
| `catalog.read` | Produk, varian, kategori (tanpa harga pokok) |
| `orders.read` | Daftar dan detail transaksi (tanpa nama staf, tanpa harga pokok). Nama dan ID pelanggan pada transaksi hanya muncul bila kunci juga punya `customers.read` |
| `customers.read` | Pelanggan (nama, nomor HP, catatan, kasbon tersisa) |
| `stock.read` | Saldo stok per varian dan outlet |
| `reports.read` | Ringkasan penjualan harian (tanpa laba kotor) |

Tidak ada scope tulis di v1 (misalnya `stock.adjust`): ditunda sampai ada kebutuhan nyata dan ulasan keamanan terpisah.

### Permukaan API publik

Awalan `/v1/public-api`, kunci dikirim sebagai `Authorization: Bearer pak_...`. Kunci tidak berlaku di endpoint lain, dan token perangkat atau sesi tidak berlaku di sini (403 `wrong_credential_kind`).

| Endpoint | Scope | Isi |
|---|---|---|
| `GET /v1/public-api/products` | `catalog.read` | Produk dengan varian. Parameter: `category_id`, `q`, `include_archived`, `limit`, `cursor` |
| `GET /v1/public-api/orders` | `orders.read` | Transaksi, terbaru dulu. Parameter: `status`, `from`, `to` (tanggal usaha), `outlet_id`, `limit`, `cursor` |
| `GET /v1/public-api/orders/{order_id}` | `orders.read` | Satu transaksi dengan baris, pembayaran, refund |
| `GET /v1/public-api/customers` | `customers.read` | Pelanggan. Parameter: `q`, `limit`, `cursor` |
| `GET /v1/public-api/stock/levels` | `stock.read` | Saldo stok. Parameter: `outlet_id`, `variant_id`, `low_only`, `limit`, `cursor` |
| `GET /v1/public-api/reports/daily-sales` | `reports.read` | Ringkasan penjualan per hari. Parameter: `from`, `to` (`YYYY-MM-DD`, paling banyak 93 hari) |

Aturan umum: halaman memakai kursor (`limit` bawaan 50, maksimum 200, `next_cursor` atau `null`); uang bilangan bulat rupiah; waktu RFC 3339 UTC; kesalahan problem+json. Kunci selalu mencakup seluruh usaha (semua outlet). Kunci tidak sah atau dicabut: 401 `api_key_invalid` (sama untuk keduanya, supaya tidak jadi alat menebak). Scope kurang: 403 `insufficient_scope`. Lewat batas: 429 `rate_limited` dengan `Retry-After`. Semua jawaban membawa `X-RateLimit-Limit` dan `X-RateLimit-Remaining`.

### Webhook keluar

Pemilik mendaftarkan **endpoint**: URL, deskripsi opsional, dan jenis kejadian. Maksimal 10 endpoint per usaha.

Jenis kejadian publik v1 (nama sama dengan `docs/architecture/events.md`, daftar publik ditetapkan terpisah): `order.paid`, `order.voided`, `refund.created`, `stock.low`, `receivable.created`, `shift.closed`. customer.created belum ada karena inti belum menerbitkannya.

Bentuk badan (JSON), dikirim `POST` dengan `Content-Type: application/json`:

```json
{
  "id": "uuid kejadian (sama untuk semua percobaan)",
  "type": "order.paid",
  "version": 1,
  "business_id": "uuid",
  "outlet_id": "uuid | null",
  "occurred_at": "2026-12-09T03:31:07Z",
  "data": { }
}
```

`data` adalah payload kejadian apa adanya (ID dan nilai, tanpa PIN, token, atau nomor HP).

Header:

| Header | Isi |
|---|---|
| `X-POS-Event` | Jenis kejadian |
| `X-POS-Delivery` | ID pengiriman (tetap sama pada percobaan ulang dan pengiriman ulang) |
| `X-POS-Timestamp` | Detik Unix saat percobaan ini ditandatangani |
| `X-POS-Signature` | `v1=` diikuti heksadesimal HMAC-SHA256 dari `<timestamp>.<badan mentah>` dengan rahasia endpoint |
| `User-Agent` | `POS-Webhooks/1` |

Penerima memverifikasi: hitung ulang HMAC atas teks `X-POS-Timestamp` + `.` + badan mentah, bandingkan dengan waktu konstan, dan tolak bila selisih waktu dengan jam penerima lebih dari **5 menit** (jendela anti-ulang). Tanda tangan dihitung ulang tiap percobaan, jadi percobaan ulang selalu segar. Contoh kode ada di `docs/integrations/public-api.md`.

Rahasia: `whsec_` + 43 karakter acak. Ditampilkan sekali saat endpoint dibuat atau saat **Putar rahasia**; rahasia lama langsung berhenti dipakai.

Pengiriman:

1. Pelanggan inti `integrations.webhooks` (modul `""`, selalu aktif) menerima kejadian dari outbox dan, dalam transaksinya sendiri, membuat satu baris pengiriman `pending` per endpoint aktif yang berlangganan jenis itu (unik per endpoint dan kejadian, jadi kirim ulang dari outbox tidak menggandakan).
2. Job `webhooks.deliver` (setiap 5 detik) mengambil pengiriman yang jatuh tempo, menyewa baris itu 2 menit (`next_attempt_at` digeser) di transaksi singkat, memanggil URL **di luar transaksi**, lalu mencatat hasilnya di transaksi kedua.
3. Berhasil = status 2xx dalam 10 detik. Selain itu gagal: `http_<kode>`, `timeout`, `connect_failed`, `blocked_address`, `redirect_not_followed`, `secret_unreadable`.
4. Gagal: percobaan ulang dengan jeda berlipat dua: 30 detik, 1, 2, 4, 8, 16, 32 menit, dan menjadi `dead` pada percobaan ke-8. `dead` tidak dicoba lagi sampai pemilik menekan **Kirim ulang**.
5. **Penonaktifan otomatis**: 20 percobaan gagal berturut-turut pada satu endpoint (reset oleh satu keberhasilan) menonaktifkannya (`disabled_reason` = `auto_failures`), dengan entri audit. Pemilik mengaktifkannya lagi dari layar (hitungan gagal direset). Pengiriman yang tertunda ikut tertahan selama endpoint nonaktif.
6. **Kirim ulang** (satu pengiriman, status apa pun yang sudah selesai atau gagal): status kembali `pending`, jatuh tempo sekarang, hitungan percobaan direset ke nol.
7. **Tes**: tombol "Kirim tes" mengirim kejadian `ping` (`{"data":{"message":"ping"}}`) ke satu endpoint saat itu juga lewat jalur yang sama (log pengiriman ikut tercatat).

Aturan tambahan (tinjauan gelombang 9): pengiriman yang terpotong karena server berhenti tidak dicatat dan tidak dihitung; ping yang gagal dan `secret_unreadable` tidak dihitung ke penonaktifan otomatis; **Kirim ulang** ditolak (409 `delivery_pending`) selama pengiriman itu sedang disewa pekerja (`leased_until`), jadi tidak pernah ada dua percobaan bersamaan; satu alamat yang mengirim lebih dari 30 kunci tak dikenal per menit ditolak 429 sebelum pencarian (kunci sah tidak dihitung); SSRF juga memblokir rentang IPv6 penerjemah IPv4 (`64:ff9b::/96`, `64:ff9b:1::/48`, `2002::/16`, `2001::/32`, `::/96`).

Pengiriman disimpan 90 hari (pembersihan belum dibangun; dicatat sebagai pekerjaan operasional).

### Admin: Pengaturan > Integrasi

Dua tab di `/admin/pengaturan/integrasi`: **Kunci API** (daftar dengan awalan, scope, terakhir dipakai, status; tombol Buat kunci dengan nama dan kotak centang scope; kunci tampil sekali dengan tombol salin; Cabut dengan konfirmasi) dan **Webhook** (daftar endpoint dengan status; formulir URL dan kejadian; rahasia tampil sekali; Putar rahasia; Aktifkan atau Nonaktifkan; Kirim tes; log pengiriman per endpoint dengan Kirim ulang). Hanya pemilik (`integration.manage`).

### API admin

Semua dengan sesi pemilik dan `X-Business-Id` (izin `integration.manage`). Yang mengeluarkan rahasia dan mengubah rute (buat kunci, buat endpoint, putar rahasia) sensitif: 403 `reauth_required`.

| Endpoint | Fungsi |
|---|---|
| `GET /v1/integrations/options` | Daftar scope dan jenis kejadian dengan label |
| `GET /v1/integrations/api-keys` | Daftar kunci (tanpa rahasia) |
| `POST /v1/integrations/api-keys` | Buat kunci; jawaban memuat `secret` satu kali |
| `POST /v1/integrations/api-keys/{key_id}/revoke` | Cabut kunci |
| `GET /v1/integrations/webhooks` | Daftar endpoint |
| `POST /v1/integrations/webhooks` | Buat endpoint; jawaban memuat `secret` satu kali |
| `PATCH /v1/integrations/webhooks/{webhook_id}` | Ubah URL, deskripsi, kejadian, status (`active` atau `disabled`) |
| `POST /v1/integrations/webhooks/{webhook_id}/rotate-secret` | Putar rahasia |
| `POST /v1/integrations/webhooks/{webhook_id}/test` | Kirim kejadian `ping` |
| `GET /v1/integrations/webhooks/{webhook_id}/deliveries` | Log pengiriman (kursor), dengan percobaan terakhir |
| `POST /v1/integrations/webhook-deliveries/{delivery_id}/resend` | Kirim ulang |

Kode galat: 422 `webhook_url_invalid` (bukan https, alamat privat, terlalu panjang, berisi kredensial), 422 `scope_unknown`, 422 `event_unknown`, 409 `limit_reached` (terlalu banyak kunci atau endpoint), 404 `api_key_not_found`, 404 `webhook_not_found`, 404 `delivery_not_found`, 409 `already_revoked`.

### Izin

`integration.manage`: hanya pemilik (`docs/architecture/auth-and-roles.md`). Membuat kunci memberi akses baca ke data usaha, jadi tidak dibagikan ke manajer di v1.

### Batas yang diketahui

- Hanya baca; tidak ada scope tulis, tidak ada webhook customer.created, tidak ada harga pokok.
- Batas laju per instance, di memori.
- Pengiriman tidak berurutan; pembersihan pengiriman lama belum ada.
- Rahasia webhook memakai `WEBHOOK_SECRET` (bukan `SESSION_SECRET`).
- Satu kunci mencakup seluruh usaha; pembatasan per outlet belum ada.
