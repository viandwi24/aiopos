# Spec: Pembayaran

| | |
|---|---|
| Kode | `apps/api/internal/core/payments` |
| Fitur | CORE-16, CORE-17, CORE-18, CORE-19, US-064, PKG-03 |
| Rujukan | `docs/architecture/payments.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Kasir melihat metode; server memilih penyedia.

## Invarian

1. Satu pembayaran = satu catatan dengan metode, nominal, dan `shift_id` sendiri.
2. Webhook masuk inbox dulu, diverifikasi tanda tangannya, dan idempoten.
3. Pembayaran QRIS tanpa pesanan aktif menjadi pembayaran yatim, tidak dibuang.
4. Rekonsiliasi tidak pernah mengubah pembayaran, tagihan, atau baris pencairan; penyelesaian selisih adalah baris catatan baru (PKG-03).
5. Satu tagihan QRIS tidak pernah punya dua tagihan yang sama-sama bisa dibayar di penyedia berbeda (aturan cadangan, PKG-03).

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

## Fitur

### CORE-16 · Pembayaran tunai

**Aturan bisnis**
1. Tombol cepat: Uang pas, dan tiga nominal pecahan terdekat di atas total.
2. Numpad untuk nominal lain. Kembalian dihitung otomatis.
3. Pembayaran tunai masuk ke shift laci yang sedang terbuka di perangkat itu. Jika tidak ada shift terbuka, kasir diminta membukanya (CORE-25).
4. Laci kas terbuka otomatis setelah pembayaran tunai jika laci terhubung.

**Kriteria terima**
- [ ] Nominal yang kurang dari total tidak bisa diselesaikan sebagai pembayaran tunai penuh, tetapi bisa menjadi bagian pembayaran campuran.
- [ ] Kembalian tercatat di pembayaran dan dihitung dalam kas seharusnya.
- [ ] Total Rp47.500 menampilkan Uang pas dan hingga tiga nominal berbeda di atasnya (contoh: 50.000 dan 100.000; maksimal tiga, hanya yang berbeda). Aturan nominal cepat (diasumsikan, dikonfirmasi user nanti): total dibulatkan ke atas ke kelipatan Rp5.000, Rp10.000, Rp50.000, dan Rp100.000; hasil yang berbeda diurutkan naik, diambil sampai tiga yang terkecil. Karena itu Rp47.500 hanya menghasilkan 50.000 dan 100.000.
- [ ] Bayar Rp100.000 untuk total Rp47.500 mencatat kembalian Rp52.500.
- [ ] Tanpa shift terbuka, kasir diminta membuka shift sebelum bayar tunai.
- [ ] `order.paid` dan `payment.captured` ditulis ke outbox (`docs/architecture/events.md`).

### CORE-17 · QRIS dinamis

**Aturan bisnis**
1. Kasir memilih QRIS. Perangkat meminta tagihan ke server, server meminta ke penyedia, lalu kode QR tampil dengan nominal tepat.
2. Status berubah otomatis saat penyedia memberi notifikasi. Jika notifikasi terlambat, perangkat menanyakan status setiap 3 detik selama tagihan berlaku.
3. Tagihan berlaku [N] menit sesuai ketentuan penyedia. Nilai bawaan di mock: 15 menit, bisa diatur (konfigurasi); nilai penyedia nyata diisi saat penyedia dipilih (Q3). Setelah itu kedaluwarsa dan kasir bisa membuat ulang.
4. Kasir bisa membatalkan tagihan yang belum dibayar.
5. QRIS tidak tersedia saat offline. Tombolnya dinonaktifkan dengan keterangan "Butuh internet".
6. Pembayaran yang masuk setelah tagihan dibatalkan atau kedaluwarsa tidak hilang: dicatat sebagai pembayaran yatim dan muncul di daftar rekonsiliasi admin.

**Server** (migrasi 0026, `core/payments`: `intents.go`, `webhook.go`, `orphans.go`, adaptor di `core/payments/provider`):
1. Penyedia dipilih lewat `PAYMENT_PROVIDER`. Hanya ada `mock` (simulator; default di dev, di staging hanya dengan `PAYMENT_MOCK_WEBHOOK_SECRET`, ditolak di production) dan `none` (QRIS mati: `POST /payment-intents` 503 `payment_provider_unavailable`). Adaptor nyata ditambah saat Q3 diputuskan; rinciannya tidak ditulis dari ingatan.
2. Metode `qris` (jenis `qris`) ada di setiap usaha sejak 0026 dalam keadaan **mati**; pemilik menyalakannya di Metode bayar, lalu tablet menerimanya lewat sinkron.
3. `POST /v1/payment-intents` (perangkat, online): `{id, order_id, method_code, amount, actor_id}`; `id` dibuat perangkat dan menjadi kunci idempotensi (isi sama → tagihan sama, 200; isi beda → 409 `payment_intent_conflict`). Metode harus `qris` yang aktif (422 `payment_method_unsupported`), pelaku anggota aktif (422 `unknown_actor`). Jawaban: `qr_payload`, `expires_at` (`PAYMENT_INTENT_TTL`, bawaan 15 menit), `status`. Panggilan ke penyedia di luar transaksi, batas 5 detik; gagal → intent `failed` dan 503.
4. `GET /v1/payment-intents/{id}` (cadangan tiap 3 detik) dan `POST .../cancel` (hanya `pending` → `cancelled`; status lain dijawab apa adanya). `pending` yang lewat `expires_at` dibaca sebagai `expired`.
5. `POST /v1/webhooks/payments/{provider}` tanpa sesi. Disimpan dulu di `payment_webhook_inbox` (unik per penyedia dan id notifikasi: duplikat 200 tanpa efek). Tanda tangan salah atau kedaluwarsa: 401, disimpan dengan `signature_valid = false`. Tanda tangan salah tidak menyimpan apa pun (hanya log tanpa isi). Satu alamat IP dibatasi 300 permintaan per menit (429). Notifikasi untuk `provider_ref` yang belum dikenal dijawab 503 dan baris inbox dibiarkan belum diproses, supaya kiriman ulang id yang sama tetap diterapkan (notifikasi bisa mendahului penyimpanan `provider_ref`). Usaha ditentukan dari intent yang dirujuk `provider_ref` lewat kebijakan baca `payment_intent_provider_lookup`, tidak pernah dari isi notifikasi. `paid` → `captured` dengan `captured_amount` dari penyedia; `failed`/`expired` menutup intent `pending`. Setiap perubahan status mengirim SSE `payment_intent.status` `{"intent_id","status"}` ke perangkat pembuat saja.
6. Format mock (milik kita, bukan penyedia nyata): body `{"event_id","provider_ref","status":"paid|failed|expired","amount","occurred_at"}`, header `X-Mock-Signature: t=<detik unix>,v1=<hex HMAC-SHA256(secret, "<t>.<body>")>`, toleransi waktu 5 menit. Simulator dev: `POST /v1/payments/mock/simulate {intent_id, outcome: paid|failed|expired, amount?}` (izin `settings.manage`, hanya dengan `mock`, selain itu 404) membuat notifikasi bertanda tangan dan memprosesnya lewat jalur webhook yang sama; tombolnya ada di admin `/admin/pembayaran` tab Tagihan QRIS.
7. Penjualan: pembayaran `method_code` berjenis `qris` di `order.complete` atau `order.add_payment` wajib membawa `intent_id`. Server menerima hanya bila intent itu milik usaha ini, dibuat untuk pesanan dan outlet yang sama dengan pembayaran (jika tidak: `qris_intent_invalid`), `captured`, `captured_amount` sama dengan `amount`, belum dipakai pembayaran lain, dan belum diselesaikan pemilik sebagai yatim; intent lalu ditandai dipakai (`payment_id`) di transaksi yang sama, dan baris `payments` menyimpan `intent_id`, `provider_code`, dan `reference` = `provider_ref` bila kasir tidak mengisi. Selain itu ditolak: `qris_intent_invalid` (tanpa intent, tidak dikenal, belum dibayar, nominal beda) atau `qris_intent_used`. Kiriman ulang pembayaran yang sama lolos.

**Kriteria terima**
- [x] Notifikasi yang sama diterima dua kali tidak menghasilkan dua pembayaran.
- [x] Notifikasi dengan tanda tangan tidak valid ditolak dan dicatat.
- [x] Pembayaran yatim muncul di admin dalam 1 menit (dibayar setelah batal/kedaluwarsa atau nominal beda: langsung).
- [x] Satu tagihan QRIS hanya bisa melunasi satu pembayaran.

### US-064 · Pembayaran yatim

**Aturan bisnis**
1. Pembayaran yatim = uang QRIS yang diterima penyedia tetapi tidak dipakai penjualan: dibayar setelah tagihan dibatalkan atau kedaluwarsa (`paid_after_close`), nominal penyedia berbeda (`amount_mismatch`), atau tidak dipakai penjualan dalam `PAYMENT_ORPHAN_AFTER` (`not_attached`, bawaan 30 menit, memberi waktu tablet yang sempat offline). Dua yang pertama juga menerbitkan kejadian `payment.orphaned`.
2. Admin `/admin/pembayaran` (`GET /v1/payments/orphans`, izin `report.view`, cakupan outlet) menampilkan yang belum dan sudah diselesaikan.
3. Pemilik (`settings.manage`) menyelesaikan sekali: **tautkan ke pesanan** (`POST .../{intent_id}/link {order_id, note?}`; pesanan `open` atau `paid`, dan `paid_total` + nominal penyedia tidak boleh melebihi `total`, jika tidak `order_overpaid`; membuat baris `payments` QRIS tanpa shift dengan nominal penyedia, menambah `paid_total`, kejadian `payment.captured`, audit `payment.orphan_linked`) atau **sudah dikembalikan di luar aplikasi** (`POST .../refunded-outside {note}`, catatan wajib; tidak ada uang yang dicatat; audit `payment.orphan_refunded_outside`). Penyelesaian disimpan di `payment_orphan_resolutions` (hanya-tambah). Setelah diselesaikan, penjualan dari tablet tidak bisa memakai intent itu lagi (`qris_intent_used`).

**Kriteria terima**
- [x] Uang yang dibayar setelah tagihan dibatalkan muncul sebagai yatim dan bisa ditautkan ke pesanan.
- [x] Menautkan atau menandai dikembalikan tercatat di log audit dan tidak bisa diulang.

### CORE-18 · Metode manual

**Tujuan.** Mencatat pembayaran yang diproses di luar aplikasi, misalnya EDC bank atau transfer.

**Aturan bisnis**
1. Metode bawaan: Kartu (EDC), Transfer. Pemilik bisa menambah metode manual dengan nama sendiri.
2. Kasir bisa mengisi nomor referensi (opsional).
3. Metode manual tidak memengaruhi kas di laci.

**Server** (US-061, US-065): tabel `payment_methods` per usaha (`code` tetap, `name`, `kind` = `cash`/`qris`/`manual`/`receivable`, `enabled`, `sort`). Setiap usaha mulai dengan `cash` (Tunai), `card` (Kartu (EDC)), `transfer` (Transfer) (migrasi 0013, juga untuk usaha lama), dan sejak migrasi 0020 `receivable` (Kasbon, jenis `receivable`, aktif; CORE-20, `docs/specs/customers.md`). Nama saja (`{code, name, kind, enabled}`) untuk menamai kode di transaksi, shift, kasbon, dan laporan: `GET /v1/payment-methods/names` (izin `settings.manage`, `report.view`, atau `report.view_own_shift`). Pemilik (`settings.manage`) mengelolanya di `GET/POST /v1/payment-methods`, `PATCH /v1/payment-methods/{method_code}` (nama, aktif), dan `PUT /v1/payment-methods/order` (urutan). Metode baru selalu `manual`; kodenya dibuat dari nama dan tidak memakai `cash`, `qris`, atau `receivable`. Paling banyak 20 metode (`payment_method_limit`), minimal satu aktif (`payment_method_last_enabled`). Setiap perubahan menulis audit dan `change_log`; tablet menerima metode aktif sebagai entitas `payment_method` (`{id, code, name, kind, sort}`), metode yang dimatikan tiba sebagai `archive`. Penjualan dengan metode yang sudah dimatikan saat tablet offline tetap diterima dan ditandai `method_disabled` (`docs/specs/sales.md`).

**Kriteria terima**
- [ ] Metode yang dinonaktifkan tidak muncul di layar bayar, tetapi transaksi lama tetap menampilkannya.

### CORE-19 · Pembayaran campuran

**Aturan bisnis**
1. Satu pesanan bisa dibayar dengan beberapa pembayaran dalam metode apa pun, sampai total terpenuhi.
2. Pesanan berstatus lunas hanya jika jumlah pembayaran yang berhasil sama dengan atau lebih dari total. Kelebihan hanya boleh pada tunai, sebagai kembalian.
3. Setiap pembayaran adalah catatan terpisah, sehingga refund bisa diarahkan ke metode tertentu (CORE-24).
4. Perangkat menghitung pembagian dengan `settlePayments(total, tenders)` dari `@pos/contracts` (kembar `money.Settle`, vektor V8 dan V9): pembayaran diterapkan berurutan; tunai paling banyak sebesar sisa tagihan dan selebihnya kembalian; non-tunai diambil seperti dimasukkan, dan kelebihannya (`excess`) tidak boleh diizinkan layar bayar. Semua pembayaran dikirim bersama di satu `order.complete` (`docs/specs/sales.md`); server menjumlahkan `amount` dan menandai `payment_short` atau `payment_over`.

**Kriteria terima**
- [ ] Rp20.000 tunai ditambah Rp59.920 QRIS melunasi pesanan Rp79.920.
- [ ] Jika QRIS gagal di tengah, pembayaran tunai yang sudah dicatat tetap ada dan sisa tagihan ditampilkan.
- [ ] Pesanan dengan pembayaran campuran bisa direfund.

### PKG-03 · Gateway pembayaran kedua dan rekonsiliasi

**Tujuan.** Usaha Tumbuh memilih penyedia utama dan cadangan untuk QRIS, lalu mencocokkan data pencairan penyedia dengan penjualan. Paket: Tumbuh. Modul billing belum punya pemeriksaan fitur (hanya batas jumlah dan rentang laporan, `docs/specs/billing.md`), jadi tidak ada gerbang; pemasangannya nanti di `Routing.Set` dan impor pencairan.

**Aturan bisnis**
1. Penyedia terdaftar di server: `mock` (`PAYMENT_PROVIDER`) dan `mock2` (`PAYMENT_MOCK2_ENABLED`). Kasir tetap melihat satu tombol QRIS.
2. Pemilik menyetel rute QRIS: penyedia utama, cadangan (boleh kosong), dan `fallback_on` (`failure` bawaan, atau `failure_or_timeout`). Tanpa rute dipakai penyedia bawaan server. Penyedia harus terdaftar dan berkapabilitas QRIS dinamis; cadangan tidak boleh sama dengan utama.
3. Aturan cadangan dan pencegahan tagihan ganda: `docs/architecture/payments.md` bagian 6. Ringkasnya: cadangan hanya saat pembuatan; gagal pasti boleh; hasil tidak pasti hanya bila `failure_or_timeout` dan adaptor dapat membatalkan tagihan pertama dengan pasti; tagihan yang sudah berhasil dibuat tidak pernah dipindah; setiap percobaan tercatat di `payment_intent_attempts`.
4. Pencairan diimpor dari berkas CSV atau ditarik lewat adaptor (`FetchSettlement`). Biaya adalah angka dari penyedia; bersih harus sama dengan kotor dikurangi biaya (baris yang tidak sama membuat seluruh impor ditolak, 422 `settlement_invalid`, dengan nomor baris). Paling banyak 5.000 baris per impor.
5. Pencocokan per (penyedia, `provider_ref`): `matched`, `amount_mismatch`, `missing_in_pos`, `missing_in_provider`, dan `unsettled` (belum tercakup impor, bukan selisih). Cakupan sebuah impor = rentang `paid_at` terkecil sampai terbesar di berkas, atau rentang yang diminta pada tarik API.
6. Mock: `mock` menyelesaikan pencairan H+1 dan `mock2` H+2 menurut tanggal Asia/Jakarta (aturan tiruan, bukan penyedia nyata). Daftar pencairan tiruan dibuat dari notifikasi `paid` milik usaha itu di `payment_webhook_inbox`; biayanya hanya angka `fee` yang dibawa notifikasi (simulator menerima `fee` opsional, kosong berarti 0). Server tidak mengisi biaya.
7. Selisih diselesaikan dengan catatan (`POST /v1/payments/reconciliation/notes`, hanya-tambah, dengan tautan opsional ke tagihan, pembayaran, atau pesanan). Tidak ada yang mengubah pembayaran. Tautan harus sama dengan yang dipegang baris rekonsiliasinya (jika tidak `reconciliation_link_invalid`); kiriman ulang dengan `id` dan isi yang sama mengembalikan catatan pertama, `id` yang sama dengan isi lain `409`.
8. Batas impor: `paid_at` setiap baris dalam 1 tahun terakhir dan tidak lebih dari 1 hari ke depan, dan baris dalam satu berkas berjarak paling jauh 93 hari (jendela batch menentukan apa yang disebut "tidak ada di penyedia", jadi tidak boleh melebar tanpa batas).
8. Akun yang dibatasi outlet tidak boleh memakai rekonsiliasi dan laporan pencairan (cakupan seluruh usaha; 403 `outlet_out_of_scope`).

**Server** (migrasi 0041; kode `core/payments`: `registry.go`, `routing.go`, `settlement.go`, `reconcile.go`, `reconcile_export.go`):
- `GET /v1/payments/routes` (`settings.manage`): penyedia terdaftar dengan kapabilitasnya, penyedia bawaan, dan rute tiap metode QRIS. `PUT /v1/payments/routes/{method_code}` `{primary, fallback, fallback_on}` (`settings.manage`; `primary` kosong menghapus rute; audit `payment.route_changed`).
- `POST /v1/payments/settlements/import` (`settings.manage`, `{provider_code, csv}`, paling besar 1 MB) dan `POST /v1/payments/settlements/pull` `{provider_code, from, to}`; jawaban `{batch_id, inserted, duplicates, conflicts[]}`. `GET /v1/payments/settlements/batches` (`report.view`).
- `GET /v1/payments/reconciliation` (`report.view`; saringan `provider_code`, `status`, `from`, `to`, `limit`, `offset`) dengan ringkasan jumlah per status. `GET /v1/payments/reconciliation/export?format=xlsx|csv`. `POST /v1/payments/reconciliation/notes`.
- `GET /v1/payments/settlement-report` (`report.view`; `provider_code`, `from`, `to` atas tanggal cair); ekspornya `GET /v1/payments/reconciliation/export?report=settlement`. `GET /v1/payments/intents/{intent_id}/attempts` (`report.view`) memperlihatkan percobaan membuat tagihan.
- Format CSV pencairan (milik kami): baris pertama `provider_ref,paid_at,settlement_date,gross,fee,net`; `paid_at` RFC 3339, `settlement_date` `YYYY-MM-DD`, tiga angka bulat rupiah tanpa pemisah ribuan.
- Format mock2 (milik kami): notifikasi `{"id","charge","state":"settled|failed|expired","amount_idr","fee_idr","time"}` dengan header `X-Mock2-Timestamp: <detik unix>` dan `X-Mock2-Signature: v2=<base64 HMAC-SHA256(secret, "<t>|<body>")>`, toleransi 5 menit, rahasia `PAYMENT_MOCK2_WEBHOOK_SECRET`.
- Layar admin `/admin/rekonsiliasi`: tab Rekonsiliasi, Laporan pencairan, Impor, Rute penyedia.

**Kriteria terima**
- [x] Dua usaha bisa memakai penyedia utama berbeda untuk QRIS yang sama.
- [x] Penyedia utama gagal pasti: tagihan memakai cadangan dengan id yang sama; hasil tidak pasti tanpa `failure_or_timeout` tidak memakai cadangan; tidak pernah ada dua tagihan hidup.
- [x] Notifikasi `mock2` bertanda tangan benar diterima dan yang salah ditolak; `mock` tidak bisa menandatangani untuk `mock2`.
- [x] Mengimpor berkas yang sama dua kali tidak menambah baris.
- [x] Lima status pencocokan muncul sesuai definisi; selisih tidak mengubah pembayaran.
- [x] Data pencairan dan catatan satu usaha tidak terlihat usaha lain (RLS).

## MDR: tabel tarif manual dan laporan biaya (PAR-23, L1 dan L13, migrasi 0069)

MDR (biaya yang dipotong bank atau penyedia dari pembayaran kartu dan QRIS) adalah angka kontrak pemilik. **Tabel ini kosong secara bawaan dan tidak pernah diisi sistem** (aturan keras 8, aturan 13 rencana paritas); teks bantuan memakai contoh netral dan tidak pernah menjadi isi kolom.

1. `payment_mdr_rates` (RLS): per metode bayar usaha (`method_code`), `pct_bp` (basis poin dari jumlah pembayaran, 0 sampai 10000, 100 = 1%), `fixed_amount` (rupiah per transaksi, 0 sampai Rp1 miliar), `effective_from` (tanggal lokal), catatan, pembuat. Tunai dan kasbon ditolak (422 `mdr_invalid`), metode yang tidak dikenal 404 `payment_method_not_found`. Persen 0 dan biaya tetap 0 sah: "tanpa MDR sejak tanggal itu".
2. **Tidak pernah diubah atau dihapus** (pemicu `forbid_change`; ADR-0007). Tarif baru = baris baru dengan `effective_from` lebih akhir, sehingga **hari-hari lampau tetap memakai tarif lamanya**. Tarif sebuah hari adalah baris dengan `effective_from` terbesar yang tidak lewat hari itu; pada tanggal yang sama baris yang dibuat paling akhir menang (cara membetulkan salah ketik). Kirim ulang `id` UUID yang sama mengembalikan baris itu.
3. `GET /v1/payment-mdr` (izin `report.view` atau `settings.manage`) dan `POST /v1/payment-mdr` (izin `settings.manage`, pemilik; audit `payment_mdr.added`). Admin: Pengaturan, tab Pembayaran, bagian "Tarif MDR" (metode non-tunai, persen, biaya tetap, tanggal berlaku, riwayat dengan penanda "Berlaku").
4. **Laporan** `GET /v1/reports/mdr?from&to&outlet_id` (izin `report.view`; halaman Laporan, tab "Biaya MDR"): pembayaran `captured` dalam rentang selain tunai dan kasbon, menurut hari lokal pembayaran (zona waktu usaha) dan cakupan outlet, per hari dan metode dan per metode: jumlah pembayaran, **kotor**, **perkiraan MDR**, **bersih** (kotor dikurangi MDR), dan `unrated_amount` (bagian kotor yang diterima pada hari tanpa tarif; dihitung tanpa biaya dan halaman menyuruh pemilik mengisi tarif). Refund tidak mengembalikan MDR; angka pasti ada di laporan bank. Tidak ada ekspor atau ringkasan ponsel pemilik untuk MDR (belum).
5. **Pembulatan** (satu-satunya hitungan, `MdrOf` di `core/reports/mdr.go`; hanya laporan, tidak menyentuh `sales/money`, pesanan, atau struk, jadi tidak ada vektor uang baru): `MDR satu pembayaran = lantai((jumlah x pct_bp + 5000) / 10000) + fixed_amount`, **setengah ke atas, per pembayaran, ke rupiah bulat**, perkalian dengan lebar penuh; biaya tetap dikenakan per transaksi. Contoh: Rp1.375 pada 1% = 13,75 jadi Rp14; ditambah biaya tetap Rp250 = Rp264. Jumlah nol atau negatif tidak dikenai biaya. Pembayaran sejumlah sama pada hari dan metode yang sama dihitung sekali lalu dikali jumlahnya (hasil sama dengan menjumlah satu per satu).

### Data demo (MDR, untuk PAR-25)

Tabel MDR contoh berlabel "contoh" (catatan "contoh"): satu metode manual bernama "Kartu debit" dengan 0,7% dari lima hari lalu dan 1% + Rp250 dari hari ini, supaya laporan menampilkan dua tarif; usaha lain tetap kosong.

## Bunyi QRIS lunas di kasir (PAR-19)

Saat panel QRIS kasir menerima status lunas (`captured`), tablet memainkan dua nada pendek (988 Hz lalu 1319 Hz, sekitar 0,3 detik, dibuat dengan Web Audio; tanpa berkas bunyi dan tanpa jaringan). Pengaturan perangkat `qris_sound`, bawaan hidup, disimpan lokal di perangkat (`localStorage` `pos.qris_sound`) dan diubah di halaman Perangkat kasir; bukan pengaturan usaha, tidak disinkronkan, tidak mengubah alur uang. Bila peramban memblokir audio atau tidak mendukungnya, bunyi dilewati tanpa galat.

## Data demo (PAR-19, untuk PAR-25)

Pembayaran QRIS tiruan di staging: pesanan demo dengan QRIS yang lunas lewat simulator; bunyi hidup bawaan pada tablet demo.
