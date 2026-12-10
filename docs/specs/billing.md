# Spec: Langganan, masa coba, dan batas paket

| | |
|---|---|
| Kode | `apps/api/internal/core/billing` |
| Fitur | Penagihan langganan dan masa coba (roadmap Tahap 2), batas paket gratis |
| Rujukan | `docs/product/pricing-and-packaging.md`, `docs/architecture/module-system.md` bagian 4, `docs/architecture/payments.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik melihat paketnya, pemakaian terhadap batas, masa coba yang tersisa, dan tagihan; bisa mencoba Tumbuh atau modul 14 hari lalu membayar bila cocok. Penjualan di kasir tidak pernah terhenti dan data tidak pernah terkunci.

## Invarian

1. **Harga belum ditetapkan (Q8).** Tidak ada harga Tumbuh atau modul di migrasi, seed, atau kode. Harga adalah data (`billing_plans.price_per_outlet`, `billing_module_prices.price`) yang diisi admin platform; `null` atau 0 berarti "harga belum ditetapkan" dan tidak ada tagihan yang bisa dibuat untuknya (409 `price_not_set`). Paket Gratis Rp0.
2. **Batas bersifat lunak.** Batas hanya menolak **membuat yang baru** (outlet, pengguna aktif, perangkat kasir) dan **melihat laporan lebih lama dari batas**. Tidak pernah menolak penjualan, sinkron, atau ekspor, dan tidak pernah mengunci atau menghapus data yang sudah ada. Usaha yang sudah melewati batas (misalnya data pilot) tetap berjalan; hanya penambahan berikutnya yang ditolak.
3. **Faktur tidak diubah atau dihapus.** `billing_invoices` hanya meninggalkan `issued` sekali (menjadi `paid` atau `void`); `billing_invoice_payments` hanya bertambah. Uang selalu bilangan bulat rupiah. Pemicu database menolak ubah dan hapus.
4. **Pembayaran idempoten.** Satu faktur dibayar satu kali (unik per faktur) dan satu kejadian penyedia diproses satu kali (unik per penyedia dan id kejadian). Notifikasi ganda atau faktur yang sudah dibayar tidak mengubah apa pun.
5. **Hanya penyedia tiruan (mock).** Tidak ada gerbang pembayaran nyata; adapter nyata adalah berkas baru yang memenuhi `provider.Provider` setelah penyedia dipilih (jangan menulis detail API penyedia dari ingatan, aturan keras 8).
6. Semua pembacaan dan penulisan data usaha lewat `tenant.Tx`; id usaha dari sesi. Satu-satunya jalan masuk tanpa usaha adalah webhook bertanda tangan, yang mencari usaha lewat fungsi `billing_invoice_business` (SECURITY DEFINER, mengembalikan satu id usaha untuk satu referensi faktur).

## Fitur

### Saklar penegakan (`BILLING_ENFORCE`)

Harga belum diputuskan (Q8), jadi penegakan **mati secara bawaan** (`BILLING_ENFORCE=false`). Mati: masa coba dan batas paket hanya memberi tahu. Spanduk 3 hari dan pemakaian terhadap batas tetap tampil di Langganan (dan `GET /v1/billing` membawa `enforced: false`), tetapi tidak ada yang ditolak: batas outlet, pengguna, perangkat, dan rentang laporan lolos; modul yang masa cobanya habis tetap menyala (juga di tablet, tanpa tanggal akhir) dan bisa dinyalakan lagi tanpa `module_payment_required` atau `module_price_not_set`. Faktur dan simulator tetap bekerja bila harga diisi. Menyala (`true`): semua aturan di bawah berlaku apa adanya. Satu saklar untuk seluruh server; menyalakannya setelah harga ditetapkan tidak mengubah data, hanya mulai menolak.

### Paket dan batas

Sumber angka: `billing_plans` (satu baris per paket, `null` = tanpa batas). Nilai awal paket **Gratis** adalah rekomendasi Q7 (asumsi di `docs/PROJECT.md`): 1 outlet aktif, 2 pengguna aktif (termasuk pemilik), 2 perangkat kasir aktif per outlet, laporan 12 bulan. **Tumbuh**: tanpa batas, masa coba 14 hari, harga per outlet per bulan belum ditetapkan.

Paket efektif sebuah usaha:

| Keadaan | Paket efektif |
|---|---|
| Ada langganan, masa coba berjalan (`trial_ends_at` di depan) | Tumbuh |
| Ada langganan, dibayar (`paid_until` di depan) | Tumbuh |
| Ada langganan tetapi coba dan bayar sudah lewat | Gratis (hitung lazim, tanpa menunggu job) |
| Tanpa baris langganan | Sesuai `businesses.plan` tanpa tanggal akhir (usaha pilot dan demo tidak rusak) |

Pembacaan paket efektif lazim seperti `ActiveKeys`; `businesses.plan` diselaraskan saat langganan berubah dan saat layar Langganan dibuka.

### Di mana batas dipasang

| Batas | Tempat | Galat |
|---|---|---|
| Outlet aktif | `POST /v1/outlets`, `POST /v1/outlets/{id}/restore` | 409 `plan_outlet_limit` |
| Pengguna aktif (anggota berstatus aktif, pemilik dihitung) | `POST /v1/staff`, dan `PATCH /v1/staff/{id}` yang mengaktifkan kembali | 409 `plan_user_limit` |
| Perangkat kasir aktif per outlet (peran `cashier`, belum dicabut) | Pemasangan perangkat: `POST /v1/devices/pair`, `POST /v1/devices/enroll` | 409 `plan_device_limit` |
| Riwayat laporan | Tampilan laporan standar dan ringkasan penjualan (`GET /v1/reports/*`): awal rentang lebih tua dari batas bulan | 422 `plan_report_range` |

Setiap galat membawa kalimat Indonesia yang menyebut batas dan mengarahkan ke **Langganan** (`/admin/langganan`) untuk menaikkan paket. Tidak dibatasi: ekspor laporan (CSV dan xlsx), ekspor seluruh data (CORE-36), riwayat transaksi, sinkron, dan penjualan.

Pemeriksaan berjalan di transaksi yang sama dengan penulisan (`Limits.Check(ctx, tx, ...)` dari `core/billing/api`). Pemeriksaan pengguna dan perangkat mengunci baris usaha (`select ... for update`) sebelum menghitung, seperti batas outlet, sehingga dua permintaan serentak tidak sama-sama mengambil slot terakhir. Dengan `BILLING_ENFORCE` mati pemeriksaan ini tidak menolak apa pun.

`FREE_PLAN_MAX_OUTLETS` (konfigurasi lama) hanya dipakai bila layanan billing tidak dipasang; selama billing ada, batas outlet Gratis adalah `billing_plans.max_outlets`.

### Masa coba

1. **Tumbuh**: `POST /v1/billing/plan/trial` memulai 14 hari (`billing_plans.trial_days`). Sekali per usaha (409 `trial_already_used`); ditolak bila Tumbuh sedang berjalan (409 `plan_already_active`).
2. **Modul**: penyalaan pertama lewat `POST /v1/modules/{key}/enable` adalah masa coba 14 hari (`billing_module_prices.trial_days`, bawaan 14). Sekali per usaha dan modul.
3. **Berakhir**: modul kembali `disabled` kecuali sudah dibayar (module-system.md bagian 4 langkah 4, sudah dihitung lazim oleh `ActiveKeys`); Tumbuh kembali ke Gratis. Data tidak dihapus.
4. **Pemberitahuan 3 hari sebelumnya**: `GET /v1/billing` memuat `notices` untuk setiap masa coba yang berakhir dalam 3 hari (`days_left` 0 sampai 3, dibulatkan ke atas). Admin menampilkannya sebagai spanduk di semua layar admin dan di beranda pemilik; tidak ada email atau WA (tahap ini). Pemberitahuan dihitung dari data, tidak disimpan.
5. **Menyalakan lagi setelah coba habis** (perubahan atas module-system.md bagian 4 catatan): bila sudah ada masa coba yang terpakai dan modul belum dibayar, `enable` ditolak 409 `module_payment_required` (harga sudah ditetapkan, buat tagihan lewat Langganan) atau 409 `module_price_not_set` (harga belum ditetapkan). Modul yang sudah dibayar (`business_modules.paid_until` di depan) menyala tanpa tagihan baru. Modul yang menyala sebelum penagihan ada (tanpa coba, tanpa `paid_until`) tetap bisa dinyalakan dan dimatikan seperti dulu.
6. `business_modules.paid_until` yang lewat dihitung `disabled` oleh `ActiveKeys` dan `DeviceModules`, seperti coba yang lewat.

### Langganan, faktur, pembayaran

- `billing_subscriptions`: satu baris per usaha, dibuat oleh coba atau pembayaran pertama (`plan`, `trial_ends_at`, `trial_used`, `paid_until`, `outlets_billed`).
- **Faktur** (`billing_invoices`): `kind` `plan` (subjek `grow`, jumlah = harga per outlet x jumlah outlet aktif saat faktur dibuat) atau `module` (subjek = kunci modul, harga per modul). Satu bulan per faktur. Nomor `INV-<tahun><bulan>-<6 hex id>`. Satu faktur terbuka (`issued`) per usaha, jenis, dan subjek: meminta lagi mengembalikan faktur yang sama (200; baru 201), kecuali faktur itu basi: lebih tua dari 14 hari atau jumlahnya beda dari hitungan sekarang (harga atau jumlah outlet berubah). Faktur basi dibatalkan (audit `billing.invoice_expired`) dan faktur baru diterbitkan. Tidak ada kedaluwarsa lain: faktur terbuka yang tidak diminta ulang tetap terbuka.
- **Penyedia** (`core/billing/provider`): `CreateInvoice` mengembalikan referensi penyedia dan `ParseWebhook` memverifikasi tanda tangan. Hanya `Mock` (`BILLING_PROVIDER=mock`, bawaan di dev dan staging; ditolak di production oleh konfigurasi sampai adapter nyata ada). Tanda tangan mock: header `X-Mock-Signature: t=<detik>,v1=<HMAC-SHA256 hex dari "<t>.<badan>">` dengan `BILLING_MOCK_WEBHOOK_SECRET`; toleransi waktu 5 menit. Format ini karangan kami untuk simulator, bukan format penyedia mana pun.
- **Webhook**: `POST /v1/webhooks/billing/{provider}` (publik, dibatasi per alamat, 64 KB). Badan `{event_id, provider_ref, status: "paid", amount, occurred_at}`. Urutan: tanda tangan (gagal: 401 `invalid_signature`, tidak ada yang tersimpan) -> cari usaha lewat referensi -> kunci faktur -> bila event yang sama sudah tercatat tidak mengubah apa pun (200) -> bila faktur sudah `paid` oleh event lain atau `void`, atau jumlahnya beda, notifikasi sahih itu **disimpan** di `billing_unmatched_payments` (append-only, satu baris per event, alasan `invoice_void`, `invoice_paid`, `amount_mismatch`) dengan audit `billing.payment_unmatched`; jawabannya 200, kecuali jumlah beda yang tetap 422 `amount_mismatch` (uangnya mungkin sudah pindah di penyedia, jadi tidak boleh hilang diam-diam). Baris ini tampil di Langganan bagian "Pembayaran yang belum cocok" agar pemilik mengurusnya dengan penyedia (pengembalian atau faktur baru); aplikasi tidak memperpanjang apa pun dari baris ini -> tulis pembayaran, faktur `paid`, perpanjang `paid_until` satu bulan dari yang lebih akhir antara sekarang dan `paid_until` lama (Tumbuh: `billing_subscriptions`; modul: `business_modules` menjadi `active` lewat `Modules.ApplyPaid`), serta audit `billing.invoice_paid`, semuanya satu transaksi.
- **Simulator "Tandai dibayar"**: `POST /v1/billing/mock/simulate` (`billing.manage`) membuat notifikasi bertanda tangan dan memprosesnya lewat jalur webhook yang sama; 404 `simulator_disabled` bila penyedia bukan mock.
- **Batal**: `POST /v1/billing/invoices/{id}/void` hanya untuk faktur `issued` (faktur lunas tidak bisa dibatalkan; koreksi = faktur baru).
- Perpanjangan otomatis dan pengingat jatuh tempo belum ada: pemilik membuat faktur baru dari Langganan (asumsi di `docs/PROJECT.md`).

### API

Izin `billing.manage` (hanya pemilik, `docs/architecture/auth-and-roles.md`) untuk semua kecuali webhook.

| Operasi | Hasil |
|---|---|
| `GET /v1/billing` | `BillingOverview`: paket (keadaan, sisa hari coba, harga atau "belum ditetapkan"), batas, pemakaian, modul (status, coba, harga), `notices`, 10 faktur terbaru, penyedia |
| `POST /v1/billing/plan/trial` | 200 `BillingOverview` |
| `POST /v1/billing/plan/checkout` | 201 atau 200 `BillingInvoice` |
| `POST /v1/billing/modules/{module_key}/checkout` | 201 atau 200 `BillingInvoice` (404 `module_unknown`, 409 `module_dependency_missing`) |
| `GET /v1/billing/invoices` | `{items}` terbaru dulu, paling banyak 50 |
| `GET /v1/billing/invoices/{invoice_id}` | `BillingInvoice` |
| `POST /v1/billing/invoices/{invoice_id}/void` | 200 `BillingInvoice` |
| `POST /v1/billing/mock/simulate` | 200 `BillingInvoice` setelah dibayar |
| `POST /v1/webhooks/billing/{provider}` | 200 `{received: true}` |

Kode galat: `price_not_set` (409), `trial_already_used` (409), `plan_already_active` (409), `invoice_not_found` (404), `invoice_not_open` (409), `module_payment_required` (409), `module_price_not_set` (409), `plan_outlet_limit`, `plan_user_limit`, `plan_device_limit` (409), `plan_report_range` (422), `invalid_signature` (401), `amount_mismatch` (422), `simulator_disabled` (404), `provider_unknown` (404).

### Layar admin: Langganan (`/admin/langganan`)

Sederhana, satu halaman, pemilik saja: kartu paket saat ini (nama, keadaan, sisa hari coba, tombol "Coba 14 hari" atau "Berlangganan Tumbuh"; bila harga belum ditetapkan tombol bayar mati dengan teks "Harga belum ditetapkan"), pemakaian terhadap batas (batang sederhana), daftar modul sebagai ringkasan (status, harga, sisa hari) dengan tombol "Aktifkan" atau "Perpanjang" hanya untuk membayar; menyalakan modul dan memulai masa coba dilakukan di satu tempat saja, halaman Modul (`/admin/modul`), yang menyebut masa coba sebelum tombol ditekan dan, selama `BILLING_ENFORCE` mati, menyatakan terus terang bahwa semua modul gratis selama masa uji coba aplikasi, daftar faktur dengan "Tandai dibayar" (hanya bila penyedia mock). Spanduk "Masa coba X berakhir dalam N hari" di semua layar admin dan di beranda pemilik, dengan tautan ke Langganan.

### Kriteria terima

- [ ] Paket Gratis menolak outlet kedua, pengguna ketiga, perangkat kasir ketiga di satu outlet, dan laporan lebih lama dari 12 bulan, dengan kalimat Indonesia dan arah ke Langganan; penjualan dan ekspor tidak terpengaruh.
- [ ] Usaha demo (paket grow tanpa langganan) dan usaha yang sudah melewati batas tidak rusak.
- [ ] Coba Tumbuh dan coba modul 14 hari, sekali per usaha; berakhir otomatis; pemberitahuan 3 hari sebelumnya.
- [ ] Tanpa harga, tidak ada faktur (409 `price_not_set`) dan tidak ada angka rupiah yang tampil.
- [ ] Faktur dibayar lewat webhook bertanda tangan atau simulator; notifikasi ganda, tanda tangan salah, dan jumlah salah tidak mengubah faktur; faktur tidak bisa diubah atau dihapus.
- [ ] Usaha A tidak bisa membaca atau membayar faktur usaha B (RLS, diuji sebagai `pos_app`).

- Modul `sales.storefront` (Toko online, PAR-18) memakai aturan harga yang sama: tidak ada harga di kode atau migrasi; `billing_module_prices` untuk kunci itu diisi admin platform (Q8), kosong berarti "harga belum ditetapkan".

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini._

### Struktur bundel langganan (PAR-23, B4, migrasi 0063)

Tabel global `billing_bundles` (`months` 2 sampai 60, `discount_bps` basis poin potongan dari total bulanan, null = belum ditetapkan), hanya SELECT untuk `pos_app` seperti `billing_plans`, terdaftar di `exempt` tes isolasi dan `configTables` dbtest. **Tidak ada baris di migrasi**: durasi dan potongan adalah data yang diisi admin platform setelah Q8 dijawab, bukan angka bawaan.

1. `GET /v1/billing` memuat `bundles` hanya untuk bundel yang potongannya sudah ditetapkan; selama kosong, layar Langganan tidak menampilkan apa pun tentang bundel (bagian tidak ditampilkan).
2. Tiap bundel membawa `quote` bila harga Tumbuh sudah ditetapkan (selain itu null): `list` = harga per outlet x outlet aktif sekarang x bulan, `discount` = `list` x `discount_bp` / 10.000 dibulatkan setengah ke atas, `total` = `list` - `discount`, `per_month` = `total` / bulan dibulatkan setengah ke atas (`billing.QuoteBundle`, uji `bundle_test.go`).
3. Faktur beberapa bulan dan perpanjangan `paid_until` lebih dari satu bulan belum ada; menunggu Q8. Faktur tetap satu bulan per faktur.

**Tes**: `cmd/api/par23_bundles_integration_test.go` (kosong bila tanpa data, `pos_app` tidak bisa menulis, bundel tanpa potongan tidak ditawarkan, tanpa harga tanpa hitungan, hitungan dengan harga uji).

**Data demo (untuk PAR-25)**: tidak ada bundel di seed (angka belum diputuskan); penguji mengisi dua baris lewat database dengan angka uji berlabel "contoh" bila ingin melihat tampilannya.
