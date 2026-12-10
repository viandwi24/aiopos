# Spec: Pelanggan dan kasbon

| | |
|---|---|
| Kode | `apps/api/internal/core/customers` |
| Fitur | CORE-30, CORE-20, PAR-04 |
| Rujukan | `docs/architecture/security.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Pelanggan dan utangnya tercatat dengan persetujuan dan jejak.

## Invarian

1. Nomor HP pelanggan opsional dan unik per usaha.
2. Kasbon tidak dihapus; hanya dilunasi atau dihapusbukukan dengan persetujuan pemilik.

## Gotcha

- Pemilik tabel di database uji Docker bisa superuser dan melewati RLS walau `force`; tes isolasi pelanggan dan kasbon memakai `pos_app` (`customers.New(tenant.New(d.App))`), bukan koneksi pemilik.
- `receivables_guard` menolak hapus dan perubahan fakta kasbon; `cmd/seed` (wipe) mematikannya bersama pemicu `forbid_change`.

## Fitur

### CORE-30 · Pelanggan

**Aturan bisnis**
1. Nama wajib; nomor HP dan catatan opsional. Nomor HP unik per usaha.
2. Pelanggan bisa dipilih atau dibuat dari layar kasir.
3. Riwayat belanja dan kasbon per pelanggan bisa dilihat.
4. Menyimpan nomor HP pelanggan memerlukan persetujuan lisan pelanggan; layar menampilkan pengingat singkat. Lihat `docs/architecture/security.md` bagian 5.

**Kriteria terima**
- [ ] Mencari pelanggan dengan sebagian nama atau nomor menampilkan hasil dalam 300 ms dengan 5.000 pelanggan.

### CORE-20 · Kasbon

**Tujuan.** Mencatat utang pelanggan, kebiasaan umum di warung dan toko.

**Aturan bisnis**
1. Kasbon adalah metode bayar yang mewajibkan pelanggan terpilih (CORE-30) dan tanggal jatuh tempo.
2. Pesanan dengan kasbon berstatus lunas dari sisi penjualan; utangnya dicatat sebagai piutang pelanggan.
3. Pelunasan bisa sebagian (cicilan) atau penuh, dengan metode apa pun. Pelunasan tunai masuk ke shift yang sedang terbuka.
4. Batas kasbon per pelanggan bisa diatur. Melewati batas memerlukan persetujuan supervisor.
5. Kasbon yang jatuh tempo muncul di beranda pemilik.
6. Kasbon tidak bisa dihapus; bisa dihapusbukukan dengan alasan dan persetujuan pemilik.

**Kriteria terima**
- [ ] Laporan kasbon menampilkan per pelanggan: total, sudah dibayar, sisa, jatuh tempo, dan hari terlambat.
- [ ] Pelunasan sebagian tercetak di struk dengan sisa kasbon.
- [ ] Pelunasan bisa dicatat saat offline.

## Server (migrasi 0020, `apps/api/internal/core/customers`)

**Pelanggan dari kasir: mutasi `customer.upsert`** (skema `CustomerUpsertPayload`).
- Payload `{id, name?, phone?, note?}`; `id` UUIDv7 dari perangkat. Pelanggan baru wajib `name` (paling panjang 100, spasi dirapikan). Untuk pelanggan yang ada hanya kolom yang dikirim yang berubah.
- Aturan bentrok (offline-sync.md bagian 5): kolom per kolom, perubahan terbaru menang menurut waktu mutasi (`created_at`, sudah dikoreksi selisih jam perangkat); `customers.field_at` menyimpan waktu nilai tiap kolom. Seri dimenangkan yang tiba belakangan.
- Nomor HP dinormalkan ke angka berawalan 0 (`+62 812-...`, `62812...`, `0812...` sama). `phone` null atau "" menghapus nomor. Nomor yang sudah dipakai pelanggan lain tidak disimpan: disimpan di `phone_conflict` dan jawabannya `needs_review` `phone_taken`; admin memutuskan dengan mengisi nomor (`PATCH`), yang juga mengosongkan `phone_conflict`, atau memindahkan nomor dari pemegangnya dengan `POST /v1/customers/{id}/phone/take {from_customer_id}`: satu transaksi mengosongkan nomor pemegang, memasangnya di pelanggan ini, mengosongkan `phone_conflict`, menulis `change_log` untuk keduanya dan audit `customer.phone_given` (pemegang, data `to_customer_id`) dan `customer.phone_taken` (penerima, data `from_customer_id`), tanpa nomornya. Pemegang tanpa nomor 422 `customer_phone_missing`; penerima yang menunggu nomor lain di `phone_conflict` 409 `customer_phone_conflict_changed`. Izin `customer.manage`.
- Ditolak: `invalid_payload`, `wrong_scope`, `unknown_actor`, `customer_id_taken` (id milik usaha lain). Ditinjau: `phone_taken`, `actor_disabled`, `actor_permission` (tanpa `customer.manage`).

**Pelanggan di tablet: entitas `customer`** (skema `DeviceCustomer`: `id, name, phone, note, receivable_limit, updated_at`), cakupan seluruh usaha, yang diarsipkan tiba sebagai `archive`. Pencarian di tablet dilakukan lokal.
- **Batas 20.000** (`customers/api.MaxDeviceCustomers`, offline-sync.md bagian 2; diputuskan, menunggu konfirmasi user, lihat `docs/PROJECT.md`). Selama pelanggan aktif usaha paling banyak 20.000, semuanya dikirim. Di atasnya tablet menyimpan: (1) **selalu** setiap pelanggan dengan kasbon terbuka (walau jumlahnya sendiri melewati batas), lalu (2) pelanggan yang paling baru aktif, yaitu waktu terbaru antara penjualan terakhirnya dan perubahan terakhirnya, sampai batas. Sisanya tidak dikirim, baik di bootstrap maupun pull; perubahan pelanggan di luar batas tiba sebagai `archive`. Pelanggan yang sudah ada di tablet dan tergeser keluar batas tetap ada di tablet sampai ia berubah. Kasir tetap bisa membuat pelanggan baru offline; pelanggan lain dicari online lewat `GET /v1/customers`.
- Kasbon baru menulis `change_log` pelanggannya juga, sehingga tablet yang belum menyimpan pelanggan itu menerimanya bersama kasbonnya.

**Kasbon di penjualan (`order.complete`, `docs/specs/sales.md`).**
- `customer_id` di `order` menautkan penjualan ke pelanggan (aturan CORE-30 nomor 2). Pelanggan yang tidak dikenal server: tanpa kasbon penjualan disimpan tanpa tautan dan ditandai `customer_unknown`; dengan kasbon ditolak `unknown_customer`.
- Pembayaran dengan metode jenis `receivable` (kode `receivable`, "Kasbon", ditambahkan ke semua usaha oleh migrasi 0020) adalah kasbon: wajib `customer_id` di `order` (`customer_required`) dan `due_date` YYYY-MM-DD di pembayaran itu, tidak sebelum hari penjualan dan paling lama dua tahun (`due_date_required`). Paling banyak satu per penjualan (`receivable_multiple`). Pelanggan yang sudah diarsipkan ditolak `customer_archived`. Kasbon yang lebih besar dari total pesanan (total hitungan server) ditolak `receivable_over_total`: utang untuk lebih dari yang dijual bukan uang yang sudah diterima. **Id kasbon = id pembayaran kasbon**; perangkat memakainya untuk pelunasan offline. Kasbon untuk pesanan yang sudah punya kasbon ditolak `receivable_id_taken`.
- Pesanan lunas dari sisi penjualan (aturan 2): pembayaran kasbon ikut `paid_total`, dan satu baris `receivables` dibuat (`amount` = nominal pembayaran kasbon).
- Batas (aturan 4): `customers.receivable_limit` (null = tanpa batas). Melewati batas = sisa kasbon terbuka pelanggan saat diterapkan server + kasbon ini > batas. Baris pelanggan dikunci (`SELECT … FOR UPDATE` di transaksi penjualan) sebelum sisa dibaca, jadi dua penjualan kasbon serentak untuk pelanggan yang sama diperiksa bergantian dan tidak bisa sama-sama lolos dengan ruang batas yang sama. Perangkat memeriksa batas offline dari entitas `receivable` dan `customer`; server memeriksa ulang. Pelaku dengan `receivable.over_limit` boleh sendiri; selain itu mutasi harus membawa persetujuan `receivable.over_limit` (`target_id` = id kasbon, `docs/specs/staff.md`). Tanpa persetujuan sah kasbon tetap disimpan dengan `over_limit = true` dan ditandai `receivable_over_limit` (barang sudah keluar). Pelaku tanpa `receivable.create` ditandai `actor_permission`.

**Kasbon di tablet: entitas `receivable`** (skema `DeviceReceivable`: `id, customer_id, order_id, order_number, outlet_id, amount, paid_amount, outstanding, due_date, created_at`), kasbon terbuka seluruh usaha (pelanggan bisa melunasi di outlet mana pun). Kasbon yang lunas atau dihapusbukukan tiba sebagai `archive`.

**Pelunasan dari kasir: mutasi `receivable.payment`** (skema `ReceivablePaymentPayload`, aturan 3, kriteria "bisa dicatat saat offline").
- Payload `{customer_id?, shift_id?, payments: [{id, receivable_id, method_code, amount, tendered?, change_due?, reference?, created_at?}]}`, 1 sampai 20 pembayaran, satu per kasbon yang dilunasi (sebagian atau penuh). Membagi satu uang ke beberapa kasbon dilakukan perangkat (disarankan jatuh tempo tertua dulu), masing-masing dengan id sendiri.
- Metode tunai atau manual usaha (`unsupported_payment` selain itu). Tunai wajib `tendered` dan `change_due`; `amount` = yang masuk ke kasbon. Pelunasan tunai masuk shift perangkat (`shift_id`; shift yang belum dikenal server disimpan di `ext.claimed_shift_id`, seperti penjualan) dan dihitung di kas seharusnya sebagai `receivable_cash` (`docs/specs/cash.md`).
- Tepat sekali per id pembayaran: id yang sama dalam mutasi lain tidak mencatat lagi; id yang dipakai untuk hal lain ditolak `payment_id_taken`.
- Uang sudah diterima, jadi pelunasan melebihi sisa (`repayment_over`) atau untuk kasbon yang sudah lunas/dihapusbukukan (`receivable_closed`) tetap dicatat penuh dan ditandai; `paid_amount` tidak pernah melebihi `amount`. `customer_id` yang bukan pelanggan kasbon itu ditandai `customer_mismatch`. Kasbon tidak dikenal ditolak `unknown_receivable`.
- Kasbon menjadi `paid` otomatis saat `paid_amount` mencapai `amount` (data-model.md bagian 3). Kejadian (`docs/architecture/events.md`): `receivable.created` saat kasbon dibuat, `receivable.payment_received` per pelunasan, `receivable.written_off` saat dihapusbukukan.

**Admin** (izin di `routepolicy.go`; cakupan outlet = outlet penjualan kasbon):
- `GET /v1/customers?q&with_debt&phone_conflicts&include_archived&cursor&limit`, `POST /v1/customers`, `GET/PATCH /v1/customers/{id}`, `POST /v1/customers/{id}/archive`. Baca: `customer.manage` atau `report.view`; ubah: `customer.manage`; mengatur `receivable_limit`: `receivable.over_limit` (403 `receivable_limit_forbidden`). Nomor HP ganda 409 `customer_phone_taken`. Rincian memuat kasbon (200 terbaru) dan 50 penjualan terakhir (aturan 3).
- `GET /v1/receivables?status&customer_id&overdue&due_on_or_before&outlet_id&cursor&limit` (US-113: `overdue=true` = terbuka dan jatuh tempo sebelum hari ini di zona usaha; urut jatuh tempo), `GET /v1/receivables/{id}` (dengan pelunasan).
- `POST /v1/receivables/{id}/payments` (`customer.manage`): pelunasan dari admin, tunai atau manual, paling banyak sisa (422 `repayment_exceeds_outstanding`); kasbon tertutup 409 `receivable_closed`. Pelunasan tunai dari admin tidak masuk laci mana pun (tanpa shift).
- `POST /v1/receivables/{id}/write-off` (`receivable.write_off`, hanya pemilik; aturan 6): alasan wajib (paling panjang 200), sisa disimpan di `written_off_amount`. Tidak ada yang dihapus.
- Setiap perubahan admin menulis `audit_log` (aksi pelanggan dibuat, diubah, diarsipkan; kasbon dilunasi dan dihapusbukukan; nama aksinya di `core/customers/service.go`) dan `change_log`.

**Jejak dan larangan hapus (invarian 2).** `receivables` tidak bisa dihapus dan faktanya (pelanggan, pesanan, nilai, jatuh tempo, pembuat, penyetuju) tidak bisa diubah; `paid_amount` hanya naik dan status keluar dari `open` sekali (pemicu `receivables_guard`). Pelunasan adalah baris `payments` (tidak bisa dihapus). `customers` tidak bisa dihapus (diarsipkan).

**Laporan.** Laporan kasbon (`/v1/reports/receivables`) dan ringkasan pemilik (`receivables_due`) membaca tabel ini dan kini berisi data nyata (`docs/specs/reports.md`).

**Di kasir (`apps/pos`, US-110 sampai 112).**
- Pelanggan dan kasbon terbuka dibaca dari tabel lokal (entitas `customer` dan `receivable`) dengan outbox di atasnya: kasbon dari penjualan yang belum terkirim langsung dihitung, pelunasan yang belum terkirim langsung mengurangi sisa. Cari nama atau sebagian nomor HP (`+62`, `62`, `0` sama) tanpa internet.
- Pelanggan baru dari kasir: nama wajib (paling panjang 100), nomor HP opsional dan tidak boleh sama dengan pelanggan lain di tablet; layar mengingatkan persetujuan lisan (aturan 4). Ditulis sebagai `customer.upsert` dan langsung bisa dipakai. Setelah "Kirim struk" ke nomor yang diketik, kasir bisa memilih "Simpan sebagai pelanggan" (`receipts.md` CORE-22 aturan 3).
- Pelanggan di keranjang dikirim sebagai field `customer_id` pada pesanan dan tercetak di struk (nama saja, tanpa nomor HP). Pelanggan yang diarsipkan admin dilepas dari keranjang sebelum bayar, dengan pemberitahuan.
- Kasbon di layar bayar: wajib pelanggan, jatuh tempo bawaan 7 hari (hari ini sampai 2 tahun), nominal paling banyak sisa tagihan, paling banyak satu per penjualan; bisa digabung dengan metode lain. Di atas batas: pemegang `receivable.over_limit` langsung, selain itu PIN supervisor (persetujuan di amplop, `target_id` = id kasbon). Struk mencantumkan "Kasbon" dan jatuh tempo.
- "Bayar kasbon": sebagian atau penuh, dibagi ke kasbon dengan jatuh tempo paling lama dulu (satu pembayaran per kasbon). Tunai wajib shift terbuka, kembalian ada di bagian terakhir (`tendered - change_due = amount`), laci terbuka sekali; metode lain tanpa shift dengan referensi opsional. Nominal di atas sisa kasbon ditolak di tablet. Struk pelunasan bernomor `PL-` + akhir id pembayaran dan mencetak "Sisa kasbon".
- Jawaban server yang ditolak atau ditinjau untuk pelanggan dan kasbon tampil sebagai pemberitahuan kasir dengan kata-kata yang jelas.

**Belum ada (dicatat):** menggabungkan dua pelanggan, menghapus/menyamarkan data pelanggan atas permintaan (security.md bagian 5), refund penjualan kasbon yang mengurangi kasbon (refund kini tetap uang keluar manual), dan mengubah jatuh tempo.

## Impor, ekspor, dan laporan pelanggan (PAR-04, migrasi 0046)

Pindahan dari aplikasi kasir lain membawa daftar pelanggan lewat Excel; pemilik melihat laporan belanja per pelanggan. Izin impor dan ekspor `customer.manage`; laporan `report.view`.

**Impor: `POST /v1/customers/imports`** (multipart: `file`, `mode`, `dry_run`, `on_existing`; `GET /v1/customers/imports/template?format=xlsx|csv`). Kode `core/customers/import.go`, pembaca berkas `platform/sheetfile` (aturan sama dengan impor produk: .xlsx atau .csv, CSV UTF-8 dengan pemisah koma, titik koma, atau tab, 2 MB, paling banyak 5.000 baris, baris 1 judul, nomor baris di laporan = nomor baris di Excel).
- Kolom (judul dikenali juga dalam nama lain seperti `No. HP`, `Telepon`, `Keterangan`): `nama` (wajib, paling panjang 100), `nomor hp`, `catatan` (paling panjang 500), `batas kasbon` (rupiah bulat: `500000`, `500.000`, `Rp 500.000`). Kolom lain diabaikan.
- Nomor HP dinormalkan seperti `customer.upsert` (`NormalizePhone`: `0812`, `+62 812`, `62812` sama). Tambahan khusus berkas: sel angka tanpa 0 di depan yang diawali 8 (Excel membuang 0) dibaca sebagai `08...`. Bukan nomor HP: kesalahan `invalid_phone` pada kolom `nomor hp`.
- Nomor sama di dua baris berkas: baris kedua ditolak `duplicate_in_file`. Baris tanpa nomor yang namanya sama (huruf besar kecil diabaikan) dengan baris tanpa nomor sebelumnya juga ditolak.
- Pelanggan yang sudah ada: baris dengan nomor yang sudah dipegang pelanggan (yang diarsipkan juga) adalah pelanggan itu; baris tanpa nomor cocok dengan pelanggan tanpa nomor yang namanya sama. `on_existing=skip` (bawaan) melewatinya; `update` menerapkan hanya sel yang diisi (nama, catatan, batas kasbon; sel kosong tidak menghapus apa pun); pelanggan yang diarsipkan tetap diarsipkan (berkas impor tidak punya kolom status, jadi tidak ada yang memulihkan diam-diam); baris yang tidak mengubah apa pun tetap `skip`. Mengimpor berkas yang sama dua kali tidak membuat pelanggan ganda dan tidak menulis `change_log`.
- Kasbon tidak pernah disentuh: impor tidak membuat, mengubah, atau melunasi kasbon, dan tidak mengubah sisa kasbon.
- Kolom `batas kasbon` berisi nilai hanya bila pelaku punya `receivable.over_limit` (sama dengan `POST /v1/customers`); selain itu kesalahan `limit_forbidden` pada barisnya.
- `all_or_nothing` (bawaan API): satu baris salah membatalkan semuanya (`committed: false`); `valid_only`: baris yang benar tetap masuk (layar admin memakai ini sebagai bawaan). `dry_run` hanya memeriksa. Jawaban: jumlah baris, benar, dibuat, diperbarui, dilewati, `errors` (`row`, `column`, `code`, `message`) dan `rows` (aksi per baris). Satu transaksi; pelanggan baru dan yang diubah masuk `change_log` sehingga tablet menerimanya.
- Yang disimpan: baris `customer_imports` (berkas sha256, mode, `on_existing`, jumlah, pelaku; hanya ditambah, trigger `forbid_change`, RLS) dan audit `customers.imported` (jumlah saja, tanpa nomor). Impor percobaan tidak menulis apa pun.
- Kesalahan berkas: 422 `import_file_invalid`, 422 `import_too_many_rows`, 413 berkas terlalu besar.

**Ekspor: `GET /v1/customers/export?format=xlsx|csv&include_archived`**. Kolom `nama`, `nomor hp`, `catatan`, `batas kasbon` (sama dengan templat, jadi berkas bisa diimpor kembali) lalu `sisa kasbon` dan `status` (aktif atau diarsipkan). Tanpa `phone_conflict`, `field_at`, id, atau data internal lain. Nomor HP adalah data pribadi: setiap ekspor menulis audit `customers.exported` (jumlah baris dan format). CSV menolak rumus (teks berawalan `=`, `+`, `-`, `@` diberi tanda petik, kecuali nomor telepon `+` diikuti angka saja, supaya ekspor tetap bisa diimpor kembali).

**Laporan: `GET /v1/reports/customers?from&to&outlet_id&sort`** dan `GET /v1/reports/customers/export?...&format` (kode `core/reports/customers.go`; izin, rentang, zona waktu, cakupan outlet, dan batas riwayat paket seperti laporan lain; ekspor tidak dibatasi paket). Satu baris per pelanggan yang punya penjualan lunas atau refund dalam rentang:
- `order_count`, `total_spent`: pesanan `paid`, `partially_refunded`, `refunded` yang ditutup (`closed_at`) dalam rentang, di outlet cakupan. Pesanan batal tidak dihitung. `total_spent` = jumlah `total` pesanan, sama dengan jumlah `total` dari `GET /v1/orders?customer_id` untuk pesanan yang sama.
- `refunds`: nilai refund (`refunds.total`) yang dibuat dalam rentang di outlet cakupan, dikurangkan pada hari refund walau pesanannya dari hari lain. `net_spent = total_spent - refunds` (bisa negatif bila hanya ada refund).
- `average_order = total_spent / order_count`, dibulatkan setengah ke atas; 0 tanpa transaksi.
- `last_visit_at`: penjualan lunas terakhir seluruh waktu dalam cakupan outlet; `outstanding`: sisa kasbon terbuka sekarang dalam cakupan outlet (outlet pesanannya).
- `sort`: `spent` (bawaan, belanja bersih terbesar), `orders`, `last_visit`, `outstanding` (terbesar atau terbaru dulu), `name` (A ke Z); seri menurut nama lalu id. Baris `totals` menjumlahkan semuanya.
- Penjualan tanpa pelanggan tidak muncul.

**Admin**: tombol Impor dan Ekspor di `/admin/pelanggan` (ekspor mengikuti kotak "arsip"), halaman `/admin/pelanggan/impor` (unduh templat, pilih berkas, Periksa menampilkan angka, tabel kesalahan per baris dan kolom, lalu Simpan; pengingat persetujuan nomor HP, CORE-30 aturan 4, selalu tampil di halaman itu), tab "Pelanggan" di `/admin/laporan/pelanggan` dengan ekspor xlsx dan csv.

**Kriteria terima (PAR-04)**
- [x] Berkas contoh (nama dan HP) bisa diimpor; impor ulang tidak ganda; nomor tidak valid ditolak dengan nomor baris dan kolom (`TestCustomerImport`).
- [x] Impor 1.000 baris di bawah 30 detik (`TestCustomerImportThousandRows`: sekitar 0,7 detik).
- [x] Laporan pelanggan cocok dengan jumlah `GET /v1/orders?customer_id` dan sisa kasbon (`TestCustomerReport`).
- [x] Impor tidak mengubah kasbon yang ada.

## Data demo

Untuk PAR-25 (seed demo): 60 pelanggan di usaha demo, 10 di antaranya dengan kasbon terbuka (nilai dan jatuh tempo bervariasi, dua terlambat), 6 dengan batas kasbon, beberapa tanpa nomor HP, satu diarsipkan; belanja tersebar di 30 hari supaya laporan pelanggan berisi (pelanggan setia dengan banyak transaksi, satu dengan refund). Berkas contoh impor di `docs/demo/pelanggan-impor.csv` dan `docs/demo/pelanggan-impor.xlsx`: 30 baris berkolom `nama`, `nomor hp`, `catatan`, `batas kasbon`, termasuk beberapa gaya nomor (`0812`, `+62 812`, `62812`), dua baris salah yang disengaja (nomor huruf, nomor kembar) agar penguji melihat laporan kesalahan, dan satu nama yang sudah ada di seed untuk melihat "dilewati".

## PAR-23 · Kartu member QR (S8, migrasi 0063)

Kode: `apps/api/internal/core/customers/member.go`, kueri `SetMemberToken` di `queries/customers/customers.sql`; admin `apps/web/src/lib/customers/member-card.svelte` (halaman detail pelanggan); kasir `apps/pos/src/lib/cashier/member-card.ts` dan `routes/kasir/+page.svelte`.

**Aturan**
1. `POST /v1/customers/{id}/member-card` (izin `customer.manage`) membuat token acak 128 bit (URL-safe, 22 karakter; bukan nomor HP) dan menyimpan hanya SHA-256 hex-nya di `customers.member_token_hash` (unik per usaha) dan `member_token_set_at`. Token hanya ada di jawaban itu: salinan database tidak bisa mencetak kartu. Membuat lagi mengganti hash, jadi kartu yang dicetak sebelumnya berhenti cocok ("bisa diganti"). Pelanggan yang diarsipkan ditolak 422; usaha lain 404. Audit `customer.member_card_issued` (tanpa token).
2. Isi QR adalah `member:` + token. Halaman admin menampilkan QR sekali (cetak berukuran kartu bank 85,6 x 54 mm); mencetak ulang berarti membuat kartu baru.
3. Hash ikut entitas sinkron `customer` (`DeviceCustomer.member_hash`, `change_log` ditulis saat kartu dibuat). Kasir menghitung SHA-256 dari token hasil pindai dan mencocokkannya dengan pelanggan di tablet, jadi bekerja tanpa jaringan. Token tidak pernah disimpan di tablet. Pelanggan yang di luar batas 20.000 pelanggan tablet tidak dikenali (toast "Kartu member tidak dikenal di tablet ini").
4. Pindai lewat pemindai kunci atau kamera yang sudah ada; kode berawalan `member:` tidak masuk jalur barcode produk, melainkan memilih pelanggan seperti pemilih pelanggan (`engine.setCustomer`). Tanpa kartu, alur kasir tidak berubah dan tidak ada ketukan tambahan.

**Tes**: `cmd/api/par23_member_card_integration_test.go` (hanya hash tersimpan, hash sampai ke tablet, ganti kartu mengubah hash, token tidak ada di audit, usaha lain dan pelanggan diarsipkan ditolak); `apps/pos/src/lib/cashier/member-card.test.ts` (bentuk kode, hash, pencocokan, baris sinkron).

**Data demo (untuk PAR-25)**: tiga pelanggan demo dengan kartu member: seed memanggil `IssueMemberCard` dan mencatat token QR (`member:` + token) di keluaran seed, hanya untuk usaha demo, supaya penguji bisa mencetak atau menampilkan QR untuk dipindai.
