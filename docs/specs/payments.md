# Spec: Pembayaran

| | |
|---|---|
| Kode | `apps/api/internal/core/payments` |
| Fitur | CORE-16, CORE-17, CORE-18, CORE-19, CORE-38, US-064, PKG-03 |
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

### CORE-38 · Piti sebagai gateway bawaan dan modul Piti milik sendiri

**Tujuan.** Pemilik mengaktifkan QRIS dari dalam aplikasi tanpa mengurus kunci API: usaha didaftarkan sebagai sub-merchant Piti di bawah akun platform, mengisi verifikasi dan rekening, lalu kasir langsung bisa menerima QRIS dinamis. Usaha yang sudah punya akun Piti menyalakan modul "Piti milik sendiri" dan memasukkan kuncinya. Keputusan: ADR-0023. Sumber API: `docs/research/piti-gateway.md`. Rencana: `docs/plans/active/CORE-38-piti-gateway.md`.

**Aturan bisnis**
1. Dua kode penyedia, satu adaptor (`core/payments/provider/piti*.go`): `piti` (kunci platform di lingkungan server `PITI_API_KEY` dan `PITI_WEBHOOK_SECRET`, usaha bertindak sebagai sub-merchant lewat header `Piti-Merchant`) dan `piti_own` (kunci milik usaha). Keduanya `AccountBound`: registry menyimpan satu cetakan per kode; alur tagihan memakai instans yang diikat ke akun usaha (`payment_provider_accounts`). Cetakan tanpa akun menolak membuat tagihan (`ErrNotConfigured`), jadi tagihan tidak pernah jalan tanpa akun.
2. QRIS ke Piti hanya bila usaha punya akun aktif. Rute yang disimpan ke penyedia yang belum siap ditolak (422 `payment_account_not_ready`, "QRIS Piti belum aktif untuk usaha ini..."); tagihan yang tetap memakai rute seperti itu gagal dengan kode dan pesan yang sama (bukan `payment_provider_unavailable`). `piti_own` juga butuh modul `payments.piti_own` menyala.
3. Akun `piti` aktif bila sub-merchant `live`, atau `sandbox` dengan kunci platform mode uji (`lbp_test_`, alur demo dan staging). `suspended` di Piti menonaktifkan akun. Jenis bawaan `mandiri` (usaha sendiri adalah badan atau perorangan sendiri); `cabang` hanya untuk outlet akun induk dan tidak bisa didaftarkan dari aplikasi.
4. Tagihan QRIS: `POST /v1/payments` dengan `Idempotency-Key` dan `reference` sama dengan id tagihan kita, `method: qris`, `expires_in` dari kedaluwarsa tagihan (dijepit 60 sampai 86400 detik). Nominal QRIS 1.000 sampai 10.000.000 (batas Bank Indonesia di docs Piti); di luar itu ditolak sebelum dikirim. `provider_ref` adalah id pembayaran Piti (`pay_...`), `qr_payload` adalah `qris.content`. Id Piti tidak bisa diturunkan dari id kita, jadi adaptor bukan `RefDeriver` dan cadangan setelah timeout tetap mati. Piti tidak punya pembatalan tagihan: `Cancel` dan `CancelTombstone` mati, tagihan yang belum dibayar kedaluwarsa sendiri.
5. Pemetaan galat Piti (docs bagian 5): 401 dan 403 adalah gagal pasti ("tidak terkonfigurasi", cadangan boleh); 400, 404, 413, 422, 429, 502 `payment_unavailable` dan 409 selain `idempotency_in_progress` adalah penolakan (gagal pasti); 409 `idempotency_in_progress`, 500, batas waktu dan putus sambungan adalah tidak pasti. 429 dengan `Retry-After` sampai 2 detik ditunggu satu kali, lebih lama tidak (gagal pasti).
6. Cek status: `POST /v1/payments/{id}/check` (Piti membatasi satu kali per 5 detik per pembayaran). Refund: antarmuka opsional `Refunder` (`POST /v1/payments/{id}/refunds`, `Idempotency-Key` = id baris `payment_provider_refunds`) dan `RefundQuerier` (`GET /v1/payments/{id}/refunds`). Refund kasir untuk bagian QRIS yang dibayar lewat `piti` atau `piti_own` ikut diminta ke Piti setelah mutasi `refund.create` diterapkan, lewat event `refund.created`, antrean `payment_provider_refunds`, dan pekerja (`docs/architecture/payments.md` bagian 5, aturan 4 sampai 6): refund kasir tidak pernah menunggu atau gagal karena Piti; status mulai `queued`, jadi `pending` selama Piti memprosesnya (refund live diproses manual dan diambil dari saldo belum cair), lalu `succeeded`; kegagalan sementara diulang dengan kunci yang sama, penolakan pasti atau yang tak selesai menjadi `needs_attention` dengan audit `payment.provider_refund_attention`. Nominal dibagi ke tagihan QRIS pesanan itu (paling lama dulu) sebesar yang belum diminta; bagian tunai atau metode lain tidak diminta. Tidak ada perhitungan rupiah baru: angka refund tetap dari `sales/money`.
7. Pencairan: `FetchSettlement` memakai `GET /v1/settlements` (hanya yang `paid`), `GET /v1/settlements/{id}/payments` dan `GET /v1/payments?paid_gte&paid_lt` untuk waktu bayar. Kotor = `amount`, biaya = `-fee` (Piti menulis biaya negatif), bersih = kotor - biaya; semuanya angka Piti, server tidak menghitung biaya. Baris yang hanya memuat refund dilewati; refund tidak dikurangkan dari baris (model kita satu baris per pembayaran).
8. Webhook: platform `POST /v1/webhooks/payments/piti` (alamat bersama; usaha dicari dari tagihan yang dirujuk, lalu "data.business_id" notifikasi harus sama dengan `merchant_ref` akun usaha itu, bila tidak disimpan di inbox dengan alasannya dan tidak diterapkan); milik sendiri `POST /v1/webhooks/payments/piti/{account_id}` (rahasia akun itu dibuka dari database, tagihan harus milik usaha akun itu, id notifikasi disimpan per akun). Tanda tangan `LayerbeatPay-Signature: t=...,v1=...` = HMAC-SHA256 atas `t.isi`, toleransi 5 menit, banding waktu-tetap, boleh beberapa nilai `v1`. notifikasi "payment.paid" menjadi `captured`, "payment.expired" menjadi `expired`; `paid_late` dan nominal beda menjadi pembayaran yatim lewat jalur yang ada. Jenis lain (`refund.*`, `merchant.*`, `webhook.test`, yang tak dikenal) disimpan di inbox dan dijawab 200 tanpa efek. Notifikasi yang beradu dengan pencatatan tagihan kita dijawab 503 supaya Piti mengulang.
9. Kunci milik usaha (modul `payments.piti_own`, mati bawaan, hanya bila server punya `PAYMENT_CREDENTIALS_KEY`): kunci API dan rahasia webhook disegel AES-256-GCM (paket `internal/platform/secretbox`) dengan id kunci untuk rotasi (`PAYMENT_CREDENTIALS_KEY_ID`, kunci lama di `PAYMENT_CREDENTIALS_OLD_KEYS`). Hanya 4 karakter terakhir kunci API keluar dari server; kunci tidak pernah dicatat di log, audit, atau jawaban. Menyimpan kunci menguji koneksi ke Piti (`GET /v1/webhooks`; 404 `no_webhook` tetap berarti kunci sah); akun `active` hanya bila uji lolos dan rahasia webhook tersimpan. Piti yang tidak terjangkau tidak mengubah status akun. Menghapus kunci mengosongkan kolom dan menjadikan akun `suspended`.
10. Batas 100 sub-merchant (docs Piti) tidak memblokir: server menghitung dari `GET /v1/merchants` setelah mendaftar dan menulis log peringatan (JSON, tanpa data pribadi) bila jumlahnya 90 atau lebih; penolakan Piti sampai ke pemilik sebagai 422 `piti_rejected` dengan teks Piti.

**Server** (migrasi 0071; kode `core/payments`: `accounts*.go`, `webhook.go`, `registry.go`; handler `internal/http/payment_piti_handlers.go`; modul `internal/modules/pitiown`):
- Izin semua `settings.manage`; menyimpan atau menghapus kunci meminta kata sandi yang baru dimasukkan. Modul mati: 409 `module_not_active`.
- Platform: `GET|POST /v1/payments/piti/merchant` (status; daftar, 201 baru atau 200 sudah ada), `POST .../merchant/refresh`, `GET|PATCH .../merchant/verification`, `POST .../merchant/documents` (multipart `kind` dan `file`; PDF/JPEG/PNG, 5 MB, akta 15 MB; jenis dibaca dari isi; tidak disimpan di sini), `PUT .../merchant/payout-account`, `POST .../merchant/submit`, `POST .../merchant/agreement-link`.
- Milik sendiri: `GET|POST|DELETE /v1/payments/piti/own` (status, siapkan alamat webhook, hapus kunci), `PUT .../own/keys`, `POST .../own/test`.
- `GET /v1/payments/routes` menambah `account_bound` dan `account_ready` per penyedia. `GET /v1/payments/provider-refunds` (`settings.manage`, saringan `status`): refund ke penyedia beserta statusnya (aturan 6).
- Admin web (hanya pemilik, `settings.manage`): `/admin/pembayaran/digital` (Lainnya, "Pembayaran digital"): kartu status (belum aktif, data belum lengkap, menunggu verifikasi, perlu tanda tangan perjanjian, menunggu pengaktifan, aktif, ditolak dengan catatan Piti, ditangguhkan), langkah Daftar, Data, Dokumen, Rekening, Kirim, Perjanjian, Aktif, tombol "Perbarui status" (`merchant/refresh`), dan rute QRIS (penyedia yang belum siap tampil nonaktif dengan alasannya, sama di tab Penyedia QRIS pada Cocokkan pembayaran). Dokumen diperiksa di browser dengan batas server (PDF/JPEG/PNG, 5 MB, akta 15 MB); NIK dan nomor rekening hanya lewat badan permintaan dan nomor rekening tampil tersamar. Tautan tanda tangan dikirim Piti ke email penanda tangan; layar hanya meminta pengiriman. Tidak ada angka biaya atau teks hukum di layar. `/admin/pembayaran/digital/piti-sendiri`: modul mati menjelaskan dan menautkan ke Modul; menyala menampilkan alamat webhook, isian kunci (password, hanya 4 karakter terakhir kembali), "Uji koneksi" dan hapus kunci dengan konfirmasi.
- Audit: `payment.piti_merchant_created`, `payment.piti_merchant_updated` (nama kolom saja), `payment.piti_merchant_submitted`, `payment.piti_agreement_requested`, `payment.piti_keys_saved` (4 karakter terakhir), `payment.piti_keys_removed`.

**Demo tanpa kunci asli.** `PITI_FAKE=true` (hanya dev) menyalakan server Piti tiruan di proses API (`provider/pitifake`, bentuk dari docs Piti) di port loopback acak; kunci dan rahasia dev otomatis. Alur: `POST /v1/payments/piti/merchant` (sub-merchant tiruan `sandbox`, akun langsung aktif), `PUT /v1/payments/routes/qris` `{primary: "piti"}`, kasir membuat tagihan, lalu `POST /v1/payments/mock/simulate` menandatangani notifikasi berbentuk Piti dan mengirimnya lewat jalur webhook asli. Untuk `piti_own` di dev: nyalakan modul `payments.piti_own`, `POST /v1/payments/piti/own`, `PUT .../own/keys` dengan kunci `lbp_test_...` apa saja dan rahasia `whsec_...` apa saja (server tiruan menerima kunci apa pun).

**Tidak termasuk (tahap berikut).** VA, kartu, tautan bayar, bagi hasil (`parent_fee`) dan split, sinkron status sub-merchant lewat notifikasi `merchant.*` (sekarang lewat `refresh`), polling `QueryStatus` berkala, dan status refund penyedia di layar kasir dan notifikasi `refund.*` (status lewat polling).

**Perbaikan dari tinjauan independen (`docs/qa/review-core38-piti.md`, migrasi 0072).**
- Refund ke Piti: yang sementara (429, 5xx, galat jaringan, 422 `insufficient_balance`, 409 `idempotency_in_progress`) dicoba ulang dengan backoff dan kunci yang sama sampai 7 hari sejak dibuat, baru `needs_attention`. Penolakan pasti (400, 403, 404, 422 selain saldo) langsung `needs_attention` dengan tanda `definite`. Refund yang Piti jawab `failed` membuat baris percobaan baru (kolom `attempt`, kunci baru, baris lama menjadi `retried`) otomatis sampai 5 percobaan. Pemilik bisa mengulang: `POST /v1/payments/provider-refunds/{id}/retry` (`settings.manage`): yang penolakan pasti membuat baris percobaan baru dengan Idempotency-Key baru (kunci lama akan mengulang penolakan), yang lain diantrikan ulang dengan kunci yang sama; audit `payment.provider_refund_retry`. Daftar `GET /v1/payments/provider-refunds` mengembalikan `{data, needs_attention}`; angka itu untuk lencana. 409 `provider_refund_not_retryable` bila baris tidak dalam status yang bisa diulang.
- Rahasia tersimpan terikat ke tempatnya: data tambahan terautentikasi AES-GCM = id kunci, `business_id`, id akun, dan nama kolom (`api_key` atau `webhook_secret`). Ciphertext yang disalin ke akun lain atau kolom lain gagal dibuka.
- Akun `piti_own` baru `active` bila kunci diterima Piti, alamat webhook di Piti sama dengan alamat akun, rahasia webhook terisi, dan uji kirim Piti ("POST /v1/webhooks/test") dijawab 2xx oleh endpoint kami (membuktikan rahasia cocok). Kunci hanya-baca baru ketahuan lewat 403 `read_only_key` dari uji kirim itu (Piti tidak mengekspos jenis izin kunci). `connection` memuat `secret_verified` dan pesan Indonesia yang tepat per alasan. Server dev tiruan (`PITI_FAKE`) melewati pemeriksaan alamat dan uji kirim.
- Akun belum siap dan rute: menghapus kunci milik sendiri menghapus rute QRIS yang menunjuk `piti_own` (audit `payment.route_changed`, `reason` `keys_removed`), sehingga metode kembali ke bawaan server. Tidak ada rute-ulang diam-diam saat tagihan dibuat: bila rute tetap menunjuk akun yang belum siap, kasir mendapat 422 `payment_account_not_ready` dengan pesan yang menyebut "Lainnya > Pembayaran digital" dan boleh memilih metode lain.
- Status pembayaran yang notifikasinya hilang: job `payments.poll_pending` (tiap menit) menanyakan ke Piti ("POST /v1/payments/{id}/check", paling cepat 1 kali per 5 detik per tagihan, jauh di bawah batas 120 per menit) tagihan `piti` dan `piti_own` yang pending lebih dari 60 detik; poll kasir `GET /v1/payment-intents/{id}` melakukan hal yang sama. Hasil "paid" lewat jalur `apply` yang sama dengan notifikasi (idempoten; nominal = nominal tagihan, Piti hanya membukukan nominal pas).
- Sub-merchant: notifikasi "merchant.verification.approved", "merchant.verification.rejected", "merchant.agreement.signed" dan "merchant.live" memicu pembacaan merchant dari Piti; usaha dicari dari baris akun kita (`merchant_ref`), bukan dari isi notifikasi. Job `payments.refresh_merchants` (tiap 30 menit) membaca sub-merchant yang belum final sebagai jaring pengaman (bentuk amplop notifikasi merchant tidak dijelaskan lengkap di docs Piti). Perubahan status ditulis ke audit `payment.piti_merchant_status_changed`. Tagihan yang ditolak Piti dengan 403 account_suspended langsung menandai akun `suspended` (sekali, dengan audit `payment.piti_merchant_status_changed`, `reason` `charge_refused_account_suspended`; pengulangan tidak menulis audit lagi). Kunci hanya-baca: docs Piti hanya menyebut 403 read_only_key pada tulis dan tidak punya panggilan baca yang menunjukkan izin kunci, jadi aktivasi memakai uji kirim webhook (aman, hanya mengirim peristiwa uji) sebagai probe tulis; tidak ada cara lain yang terdokumentasi.
- QR yang mati dalam beberapa menit: `qris.expires_at` Piti disimpan sebagai `qr_expires_at` pada tagihan (`expires_at` tetap jendela penjualan 15 menit). `POST /v1/payment-intents/{intent_id}/renew-qr` (perangkat kasir, tanpa isi) memanggil "POST /v1/payments/{id}/qris" dan mengembalikan tagihan dengan `qr_payload` dan `qr_expires_at` baru; Piti memberi QR yang sama bila sisa umurnya lebih dari 30 detik; QR lama yang sudah dibayar tetap dikreditkan sekali. 409 `qr_not_renewable` bila tagihan bukan `pending`, belum punya tagihan di penyedia, atau penyedianya tidak punya pembaruan QR. Jawaban tagihan yang sudah dibayar apa adanya (`captured`).
- Rekening pencairan: `PUT /v1/payments/piti/merchant/payout-account` meminta kata sandi yang baru dimasukkan (403 `reauth_required`), diaudit `payment.piti_payout_account_changed` dengan bank dan 4 digit terakhir, 409 `payout_account_dashboard` dari Piti dijelaskan sebagai "ubah lewat dashboard Piti".
- Kuota 100 sub-merchant: mendaftar butuh pengguna yang masuk dengan email atau telepon terverifikasi (403 `piti_contact_unverified`), paling banyak 3 sub-merchant per akun pengguna (dihitung dari `registered_by_user`, lintas usaha) dan 5 percobaan per jam (422 `piti_registration_limit`); semua tercatat di audit pembuatan. Peringatan log pada 90 dari 100 tetap.
- Produksi menolak `PITI_API_KEY` berawalan "lbp_test_" dan kunci milik sendiri mode uji (akun tetap `pending`). Akun tak dikenal dan tanda tangan salah di alamat per-akun sama-sama 401. Alamat platform punya batas laju sendiri (6000 per menit) terpisah dari batas per-IP 300 per menit.
- Notifikasi platform harus memuat sub-merchant (data.business_id) yang sama dengan `merchant_ref` usaha pemilik tagihan. Tagihan yang belum tercatat provider_ref-nya dicari dari "data.reference" (= id tagihan kita), disimpan, lalu diterapkan; tagihan yang benar-benar tidak dikenal dijawab 503 supaya Piti mengulang, dan setelah 30 menit dijawab 200 dengan inbox bertanda "tagihan tidak dikenal" (tidak ada uang yang diterapkan; rekonsiliasi tetap bisa melihatnya).
- Tarik pencairan berhenti membaca daftar pencairan ketika "settle_date" lebih tua dari hari bayar paling awal di rentang.

**Batas kontrak Piti yang diketahui (OpenAPI Piti, `https://pay.piti.id/openapi.yaml`).** (1) `GET /v1/merchants/{id}/verification` tidak mengembalikan isian yang pernah dikirim ("details sent are not returned"), hanya status, `missing`, `steps`, daftar dokumen (tanpa isi), rekening pencairan bertopeng, dan catatan tinjauan; jadi formulir tidak bisa diisi ulang dari Piti, dan kami tidak menyimpan data pribadi pemilik hanya untuk itu (isian dikirim lewat `PATCH` dan tidak disimpan di database kami). (2) `key` dan `title` langkah serta teks `missing` adalah teks bebas di Piti (tanpa enum), jadi kami meneruskannya apa adanya; hanya `business_type`, `gender`, `methods`, status verifikasi, status rekening, dan status perjanjian yang berenum. (3) `bank` rekening pencairan adalah teks bebas di Piti (contoh `bca`, `bni`, `bri`, `mandiri`); tidak ada daftar kode bank resmi untuk dijadikan enum atau endpoint. (4) `POST .../agreement/sign-link` hanya mengirim tautan sekali pakai lewat email (berlaku 30 hari) dan mengembalikan objek merchant dengan `agreement` (`status`, `link_sent_at`, `link_expires_at`), bukan URL.

**Kriteria terima**
- [x] Tagihan lewat `piti` membawa `Piti-Merchant` usaha itu dan `Idempotency-Key` = id tagihan; kirim ulang tidak membuat pembayaran kedua.
- [x] Usaha tanpa akun aktif tidak bisa memilih atau memakai `piti` atau `piti_own`, dengan pesan jelas.
- [x] Notifikasi "payment.paid" bertanda tangan sah menandai tagihan `captured`; salah, basi, atau diubah ditolak 401; ganda tidak berefek; milik sub-merchant lain tidak diterapkan.
- [x] Kunci milik usaha tersimpan terenkripsi, tidak muncul di kolom lain, audit, atau jawaban; rahasia per akun memverifikasi webhook akunnya saja; usaha A tidak bisa memakai atau membaca akun B.
- [x] Biaya pencairan adalah angka Piti.
- [x] Refund penuh dan sebagian atas QRIS Piti diminta ke Piti sekali per tagihan dengan kunci idempoten tetap; pengulangan tidak menggandakan; Piti gagal atau lambat tidak menghalangi refund kasir dan ditandai untuk pemilik.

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
