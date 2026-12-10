# Spec: Laporan

| | |
|---|---|
| Kode | `apps/api/internal/core/reports` |
| Fitur | CORE-31, CORE-32 |
| Rujukan | `docs/architecture/data-model.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Pemilik tahu penjualan dan kas hari ini dari HP, dan angkanya saling cocok.

## Invarian

1. Rentang tanggal mengikuti zona waktu usaha.
2. Refund dihitung pada tanggal refund.
3. Laporan menandai perangkat yang belum sinkron.

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

## Fitur

### CORE-31 · Lima laporan standar

| Laporan | Isi utama |
|---|---|
| Ringkasan penjualan | Penjualan kotor, diskon, refund, penjualan bersih, pajak, biaya layanan, jumlah transaksi, rata-rata, laba kotor (jika harga modal diisi) |
| Penjualan per produk | Jumlah terjual, nilai, diskon, laba kotor per varian dan kategori |
| Per metode bayar | Jumlah dan nilai per metode, termasuk kasbon |
| Shift dan kasir | Per shift: kas seharusnya, kas dihitung, selisih. Per kasir: transaksi, nilai, batal, refund |
| Kasbon | Per pelanggan: total, terbayar, sisa, jatuh tempo, keterlambatan |

**Aturan bisnis**
1. Rentang tanggal mengikuti zona waktu usaha.
2. Refund dihitung pada tanggal refund.
3. Semua laporan bisa diekspor ke .xlsx dan .csv.
4. Laba kotor = subtotal setelah diskon, sebelum pajak dan biaya layanan, dikurangi modal.

**Kriteria terima**
- [x] Angka di kelima laporan cocok satu sama lain untuk rentang yang sama, diuji dengan data contoh tetap (`apps/api/cmd/api/reports_standard_integration_test.go`).
- [ ] Laba kotor tidak berubah jika pajak atau biaya layanan diubah, dan berkurang jika diskon bertambah.

**Ringkasan penjualan di server (`GET /v1/reports/sales-summary`, #150).**
- Izin `report.view` (pemilik, manajer). Supervisor yang hanya boleh melihat laporan shift sendiri mendapat 403, karena ringkasan satu shift belum ada. Data dibatasi usaha oleh RLS; `outlet_id` menyempitkan ke satu outlet. Cakupan outlet (#143, `auth.OutletScope.Filter`): anggota yang dibatasi tanpa `outlet_id` hanya menerima jumlah outlet miliknya (tanpa outlet = nol, bukan seluruh usaha); `outlet_id` di luar cakupan 403 `outlet_out_of_scope`.
- Yang dihitung: pesanan lunas (`paid`, juga yang kemudian `partially_refunded` atau `refunded`), pada hari ia ditutup di tablet (`closed_at`) menurut zona waktu usaha; pesanan batal tidak. `refunds` dihitung pada hari refund (`refunds.created_at`) di outlet yang me-refund: nilai baris yang dikembalikan, dijumlah dari `refund_lines` (`amount`, dikurangi `tax_amount` bila harga pesanan sudah termasuk pajak; biaya layanan dan pajak yang ikut kembali tidak masuk, seperti `net_sales`). Baris refund, bukan kepala `refunds`, supaya laporan per produk membaca baris yang sama dan angkanya selalu cocok. Hari refund bisa punya `net_sales` negatif. `from` dan `to` ikut dihitung, paling lama 366 hari. Pesanan yang dikirim ulang sudah satu baris di server, jadi angkanya tidak berubah.
- `gross_sales` = harga baris sebelum diskon apa pun. `discounts` = diskon baris + diskon pesanan. `net_sales` = `gross_sales` - `discounts` - `refunds`, dan untuk pesanan mode harga sudah termasuk pajak dikurangi pajak yang ada di dalam harga. `tax` dan `service_charge` ditampilkan terpisah. `total_sales` = total yang ditagih (dengan layanan, pajak, pembulatan). `average_order` = `net_sales` / `order_count`, dibulatkan setengah ke atas. `payment_count` = pembayaran `captured` pada pesanan itu. `gross_profit` (aturan 4) = untuk baris yang punya harga modal (`order_lines.cost_snapshot`, modal per satuan saat dijual): nilai bersih baris dikurangi pajak di dalam harga dikurangi `cost_snapshot` × jumlah (dibulatkan); refund mengurangi nilai baris yang dikembalikan dan menambah kembali modalnya, pada hari refund. Baris tanpa harga modal tidak ikut dan dihitung di `lines_without_cost`; tak satu baris pun punya modal = `gross_profit` null. Hanya untuk izin `report.view_profit` (selain itu null). Angkanya sama dengan total laporan per produk. `gross_profit_hidden_reason` menjelaskan null-nya: `permission` (tanpa `report.view_profit`) atau `missing_cost` (tak satu baris pun punya modal); null bila laba ada.
- `series`: satu entri per hari lokal dari `from` sampai `to` (`{date, net_sales, orders}`), hari tanpa penjualan atau refund bernilai 0, dengan aturan hari yang sama (penjualan pada hari ditutup, refund pada hari refund). Jumlah seluruh `net_sales` dan `orders` sama dengan `net_sales` dan `order_count` ringkasan. Admin web menggambarnya sebagai garis tren di tab Ringkasan.
- `devices_not_synced` (invarian 3, CORE-32): perangkat aktif di outlet yang dihitung yang push terakhirnya (`device.heartbeat` dihitung; belum pernah push = waktu pasang) lebih tua dari 15 menit yang lalu dan lebih awal dari akhir rentang, sehingga mungkin masih memegang penjualan rentang itu. Ditulis `{kode outlet}-{kode perangkat}` (`KMG-K1`), urut. Perangkat yang dipasang setelah rentang berakhir atau yang sudah push setelahnya tidak disebut; perangkat dicabut tidak disebut (kirimannya ditahan untuk ditinjau). 15 menit adalah asumsi (`docs/PROJECT.md`), di kode `reports/api.DefaultNotSyncedAfter`.
- Contoh: Rp18.000 + Rp20.000, pajak 11% di atas harga: `gross_sales` 38.000, `tax` 4.180, `net_sales` 38.000, `total_sales` 42.180.
- Batas v1: `tax`, `service_charge`, dan `total_sales` tidak dikurangi refund (tetap pada hari penjualan). Pada mode harga sudah termasuk pajak yang juga memajaki biaya layanan, pajak atas biaya layanan ikut dikurangkan dari `net_sales` (selisih kecil; belum dipisah per baris). Pembulatan tidak masuk angka mana pun kecuali `total_sales`.

**Shift dan riwayat transaksi di server (US-093, US-102).** Bagian "Shift dan kasir" dimulai dengan `GET /v1/shifts` dan `GET /v1/shifts/{id}` (kas seharusnya per komponen, kas dihitung, selisih; `docs/specs/cash.md` "Baca shift untuk pemilik") dan riwayat `GET /v1/orders`, `GET /v1/orders/{id}` (`docs/specs/sales.md` CORE-34). Ringkasan per kasir ada di laporan "Shift dan kasir" di bawah.

**Empat laporan lainnya (`GET /v1/reports/sales-by-product`, `/payment-methods`, `/shifts-cashiers`, `/receivables`).** Izin, rentang (`from`, `to`, paling lama 366 hari), cakupan outlet, kesalahan, dan `devices_not_synced` sama dengan ringkasan. Semua menghitung pesanan yang sama dengan ringkasan (kueri di `apps/api/queries/reports/standard.sql`; filter harus tetap sama dengan `SalesTotals`).
- Per produk: per varian dan kategori saat dijual (`order_lines.category_id`; nama kategori dan produk yang sekarang). `qty`, `refunded_qty`, `gross_sales`, `discounts` (diskon baris + bagian diskon pesanan), `refunds` (dari `refund_lines`, hari refund), `tax_inside_price`, `net_sales` = kotor - diskon - refund - pajak dalam harga, `gross_profit`, `lines_without_cost`. Pajak dalam harga sebuah pesanan (mode harga sudah termasuk pajak, `orders.tax_total`) dibagi ke baris aktifnya menurut nilai bersih (baris bebas pajak tidak dapat, kecuali semua baris bebas pajak), secara kumulatif sehingga jumlahnya tepat `tax_total`. Ini atribusi laporan, bukan hitungan pesanan. `categories` = jumlah varian per kategori; `totals` = ringkasan (kotor, diskon, refund, bersih, laba kotor sama).
- Per metode bayar: per `method_code` (nama dan jenis dari `payment_methods`, termasuk kasbon `receivable`): `payment_count`/`amount` = pembayaran `captured` pesanan yang dihitung; `refund_count`/`refunded` = `refund_payments` refund dalam rentang; `net` = `amount` - `refunded`; `collected_count`/`collected` = pelunasan kasbon (pembayaran dengan `receivable_id`) yang dibayar dalam rentang. `totals.amount` = `total_sales` ringkasan bila setiap pesanan dibayar pas.
- Shift dan kasir: `shifts` = shift yang dibuka dalam rentang (seperti `GET /v1/shifts`) dengan kas awal, kas seharusnya, kas dihitung, selisih (dua yang terakhir dan kas seharusnya null tanpa `shift.view_expected`), dan penjualan selesai di shift itu. `cashiers` per anggota: `order_count`/`total_sales` = pesanan yang dihitung yang ia tutup (`closed_by`, atau pembuatnya); `void_count` = pesanan yang ia batalkan dalam rentang (`voided_at`); `voided_lines` = baris yang ia batalkan dari pesanan yang tidak dibatalkan; `void_amount` = harga kotor semua baris yang ia batalkan; `refund_count`/`refund_amount` = refund yang ia buat dalam rentang (uang kembali, `refunds.total`). Jumlah semua kasir = `order_count` dan `total_sales` ringkasan; `refund_amount` = `refunded` laporan metode bayar bila uang yang keluar sama dengan hitungan server.
- Kasbon: kasbon yang dibuat dalam rentang (`receivables.created_at`, hari lokal), per pelanggan, keadaannya sekarang: `total`, `paid`, `written_off`, `outstanding` (sisa yang masih terbuka), `next_due_date`, `overdue` dan `days_overdue` (dari jatuh tempo tertua yang belum lunas) terhadap `as_of` = hari ini di zona usaha. Outlet kasbon = outlet pesanannya. Kasbon dibuat oleh `order.complete` dengan pembayaran kasbon dan dilunasi lewat `receivable.payment` atau admin (`docs/specs/customers.md`); `paid` = `paid_amount` (paling banyak nilai kasbon, kelebihan bayar tidak ikut), `written_off` = sisa saat dihapusbukukan.

**Ekspor (US-132, aturan 3): `GET /v1/reports/{report}/export?format=xlsx|csv`** dengan `report` salah satu `sales-summary`, `sales-by-product`, `payment-methods`, `shifts-cashiers`, `receivables`, dan `from`, `to`, `outlet_id` seperti laporannya. Isinya sama dengan JSON untuk pemanggil yang sama (angka yang disembunyikan tetap kosong). .xlsx: satu sheet per tabel (judul kolom tebal, uang sebagai angka berformat `#,##0`), baris "Total" di akhir. .csv: koma, UTF-8; laporan dengan beberapa tabel menulis judul tabel lalu tabelnya, dipisah satu baris kosong; teks yang diawali `=`, `+`, `-`, `@` diberi awalan `'` supaya tidak dibaca sebagai rumus. Nama berkas `laporan-{report}-{from}-{to}.{format}`. Laporan atau format tidak dikenal 400.

**Laporan pencairan dan rekonsiliasi (PKG-03)** dimiliki `docs/specs/payments.md`, bukan endpoint `/v1/reports/*`: izin `report.view` dengan cakupan seluruh usaha, ekspor .xlsx/.csv memakai aturan yang sama dengan ekspor di atas (uang sebagai angka, awalan `'` untuk teks berawalan rumus).

### CORE-32 · Ringkasan di HP pemilik

**Aturan bisnis**
1. Satu layar: penjualan bersih hari ini dan perbandingannya dengan hari yang sama minggu lalu, jumlah transaksi, rata-rata, laba kotor, produk terlaris, stok menipis, kasbon jatuh tempo, selisih kas shift terakhir.
2. Data sedekat mungkin dengan waktu nyata, dengan keterangan waktu sinkron terakhir tiap perangkat.

**Kriteria terima**
- [ ] Jika ada perangkat yang belum sinkron lebih dari 15 menit, layar menampilkan peringatan bahwa angkanya mungkin belum lengkap.

**Server (`GET /v1/reports/owner-summary?date=&outlet_id=`, US-131).** Satu permintaan untuk satu layar (hemat untuk 3G). `date` bawaan hari ini di zona usaha. Izin `report.view`, cakupan outlet seperti ringkasan.
- `today` dan `last_week` (hari yang sama tujuh hari sebelumnya): `net_sales`, `order_count`, `average_order`, `gross_profit` (null tanpa `report.view_profit`), sama dengan ringkasan penjualan satu hari itu. Persentase perbandingan dihitung di layar.
- `top_products`: 5 varian dengan penjualan bersih terbesar hari itu (dari laporan per produk).
- `low_stock`: paling banyak 10 varian yang dilacak stoknya, tidak diarsipkan, dengan `stock_balances.on_hand` ≤ `product_variants.min_stock` di outlet aktif (varian tanpa saldo stok tidak muncul).
- `receivables_due`: jumlah dan sisa kasbon terbuka yang jatuh tempo pada `date` atau sebelumnya.
- `last_closed_shift`: shift yang terakhir ditutup; `variance` null tanpa `shift.view_expected`.
- `devices`: perangkat aktif dengan `last_sync_at` (push terakhir, null bila belum pernah) dan `stale` (lebih dari 15 menit, nilai yang sama dengan `devices_not_synced`); `devices_not_synced` seperti ringkasan untuk hari itu.

### Beberapa outlet (PKG-01, paket Tumbuh)

Kode: `apps/api/internal/core/reports/outlets.go`. Tanpa migrasi dan tanpa hitungan uang baru.

**Aturan bisnis**
1. **Gabungan sudah ada**: semua laporan tanpa `outlet_id` menjumlahkan seluruh outlet dalam cakupan akun; dengan `outlet_id` menyempit ke satu outlet (`docs/specs/tenancy.md`, CORE-31 di atas). PKG-01 menambah perbandingannya.
2. **`GET /v1/reports/outlet-comparison?from=&to=&outlet_id=`** (izin `report.view`, rentang dan cakupan outlet seperti ringkasan): satu baris per outlet dalam cakupan dengan `order_count`, `gross_sales`, `discounts`, `refunds`, `net_sales`, `tax`, `service_charge`, `total_sales`, `average_order`, `gross_profit` (null tanpa `report.view_profit` atau tanpa modal), `receivables_outstanding`, dan `payments` per metode (`amount`, `net`). `totals` adalah jumlah semua baris (`outlet_id` null). Setiap baris dihitung oleh kode laporan yang sama (ringkasan penjualan, metode bayar, kasbon) untuk satu outlet, jadi `totals` selalu sama dengan laporan gabungan untuk rentang dan cakupan yang sama. Outlet yang diarsipkan dan tanpa kegiatan di rentang itu tidak muncul.
3. **Ringkasan pemilik** (`GET /v1/reports/owner-summary`) membawa `by_outlet`: penjualan bersih dan jumlah transaksi hari itu per outlet aktif, hanya bila lebih dari satu outlet dalam cakupan dan `outlet_id` tidak diminta; selain itu kosong. Jumlah `net_sales` per outlet sama dengan `today.net_sales`.
4. Usaha satu outlet (atau staf yang cakupannya satu outlet) tidak melihat perbandingan, kolom outlet, atau `by_outlet`: admin menyembunyikannya bila outlet aktif kurang dari dua.
5. Laporan yang sudah ada tidak berubah: Penjualan per produk, Metode bayar, Shift dan kasir, dan Kasbon tetap memakai filter `outlet_id`; perbandingannya per outlet dibaca dari `outlet-comparison` (penjualan, metode bayar, kasbon) dan dari kolom outlet pada daftar shift. Ekspor perbandingan belum ada (asumsi, `docs/PROJECT.md`).

**Kriteria terima**
- [x] Jumlah baris `outlet-comparison` sama dengan ringkasan penjualan gabungan dan metode bayar gabungan untuk rentang yang sama (`cmd/api/multi_outlet_integration_test.go`).


### PAR-03 · Laba Rugi dan nilai persediaan

Dua laporan baru memakai kueri dan filter yang sama dengan ringkasan: `GET /v1/reports/profit-loss` (penjualan bersih, HPP, laba kotor, pengeluaran lain, pemasukan lain, laba bersih; `net_sales` dan `gross_profit` sama dengan ringkasan dan laporan per produk untuk rentang yang sama) dan `GET /v1/reports/stock-value` (stok sekarang × modal per varian dilacak). Keduanya `report.view`, angka laba dan modal `report.view_profit`, ekspor lewat `/reports/{report}/export` (`profit-loss`, `stock-value`). Aturan lengkap, catatan keuangan yang mendasari Laba Rugi, dan kriteria terima: `docs/specs/finance.md`.

### PAR-08 · Laporan tambahan: kategori, refund dan batal, pengunjung, poin, promosi

Kode: `apps/api/internal/core/reports/extra.go` (kategori, refund dan batal, pengunjung), `apps/api/internal/modules/loyalty/reports.go` (poin dan promosi, dibaca lewat `loyalty/api`), kueri di `queries/reports/extra.sql` dan `queries/loyalty/reports.sql`. Tanpa migrasi (indeks `orders_closed`, `refunds_created`, `orders_voided` dari 0016 dan 0018 sudah cukup; pengelompokan jam dihitung dari baris yang sudah disaring rentang) dan tanpa hitungan uang baru. Semua hanya membaca dan memakai filter yang sama dengan ringkasan: pesanan `paid`, `partially_refunded`, `refunded` yang `closed_at`-nya dalam rentang hari lokal usaha, pada outlet dalam cakupan akun. Izin `report.view`, rentang paling lama 366 hari, riwayat sesuai paket (ekspor tidak dibatasi), seperti CORE-31.

**Aturan bisnis**
1. **Penjualan per kategori** (`GET /v1/reports/sales-by-category`): baris `categories` dari laporan per produk (jumlah terjual dan direfund, kotor, diskon, refund, bersih, laba kotor bila diizinkan), penjualan bersih terbesar dulu; kategori kosong tampil "Tanpa kategori". `totals` adalah total laporan per produk dan ringkasan.
2. **Refund dan batal** (`GET /v1/reports/refunds-voids`): satu entri per refund (pada hari refund, di outlet yang me-refund), per pesanan yang dibatalkan utuh, dan per baris yang dibatalkan dari pesanan yang masih terbuka (pada hari `voided_at`), terbaru dulu. Entri memuat nomor pesanan, outlet, barang (jumlah dan nilai), nilai, `reason_code` dan keterangan, pelaku (`refunds.created_by` atau `voided_by`), dan penyetuju. Nilai refund adalah uang kembali (`refunds.total`); `items_value` adalah nilai barangnya tanpa pajak di dalam harga. Nilai batal adalah jumlah kotor baris yang dibatalkan. Baris yang dibatalkan lebih dulu pada pesanan yang kemudian dibatalkan utuh masuk entri pesanan itu (sama dengan laporan kasir). `by_reason` menjumlah per jenis dan alasan, `by_actor` per anggota. Alasan refund: `returned`, `wrong_order`, `overpaid`, `other`; alasan batal: `customer_cancelled`, `wrong_input`, `out_of_stock`, `other`.
3. **Pengunjung** (`GET /v1/reports/visitors?group=hour|weekday|day|month`, bawaan `hour`): pesanan lunas dikelompokkan menurut waktu lokal usaha saat ditutup (`00` sampai `23`; `1` Senin sampai `7` Minggu; `YYYY-MM-DD`; `YYYY-MM`). Setiap kelompok dalam rentang ada (nol bila kosong). `total_sales` adalah total pesanan, `average_order` total dibagi jumlah transaksi (dibulatkan setengah ke atas). `peak` adalah kelompok dengan transaksi terbanyak (yang lebih awal bila seri; kosong bila tanpa transaksi). Zona waktu usaha menentukan jam: pesanan pukul 16.30 UTC jatuh pada 23.30 di WIB, 00.30 hari berikutnya di WITA, dan 01.30 di WIT.
4. **Poin loyalti** (`GET /v1/reports/loyalty-points`) dan **pemakaian promo** (`GET /v1/reports/promo-usage`): hanya untuk usaha dengan modul `loyalty.promo` menyala; bila mati, 409 `module_not_active`. Poin: jumlah didapat, dipakai, ditarik (refund), dikembalikan, dan penyesuaian pada rentang (dari buku poin, menurut `created_at`), perubahan bersih, poin yang dipegang pelanggan sekarang beserta nilainya (nilai tukar program), dan baris per pelanggan. Poin tidak punya outlet, jadi hanya pemegang `report.view` dengan akses ke semua outlet yang membacanya (selain itu 403). Promo: per promo (diskon dengan alasan `modul:promo:<id>`) pada pesanan yang dihitung ringkasan: jumlah pesanan, diskon, dan nilai pesanan; pesanan dengan dua promo muncul di kedua baris, `totals` menghitung tiap pesanan sekali, dan `totals.discount` tidak melebihi `discounts` ringkasan.
5. **Ekspor**: tiap laporan punya `/export?format=xlsx|csv` (`laporan-sales-by-category`, `laporan-refunds-voids`, `laporan-visitors-{group}`, `laporan-loyalty-points`, `laporan-promo-usage`), isi sama dengan laporan JSON, aturan ekspor CORE-31 (uang sebagai angka di xlsx, penangkal rumus di csv).
6. **Admin**: tab Kategori, Refund dan batal, dan Pengunjung di `/admin/laporan` (tanpa butir menu baru). Laporan poin dan promo belum punya tab (hanya API dan ekspor).

**Rekonsiliasi (diuji di `cmd/api/reports_extra_integration_test.go`)**
- Jumlah baris kategori dan `totals` sama dengan total laporan per produk dan ringkasan (kotor, diskon, refund, bersih), juga setelah barang dipisah ke dua kategori.
- `totals` refund dan batal sama dengan `shifts-cashiers`: jumlah refund, nilai refund, pesanan batal, baris batal, nilai batal; `refund_items_value` sama dengan `refunds` ringkasan.
- Refund dihitung pada hari refund: penjualan dua hari lalu yang direfund hari ini muncul di laporan hari ini, tidak di hari penjualan.
- Pengunjung: jumlah dan total tiap pengelompokan sama dengan `order_count` dan `total_sales` ringkasan; jam, hari dalam minggu, dan tanggal benar untuk WIB, WITA, dan WIT.
- Promo: `totals.discount` sama dengan `discounts` ringkasan bila hanya promo yang memberi diskon; poin: bersih = didapat + dipakai + ditarik + dikembalikan + penyesuaian = saldo pelanggan.

**Kriteria terima**
- [x] Jumlah per kategori sama dengan total per produk.
- [x] Laporan pengunjung menyebut jam tersibuk.
- [x] Semua dapat diekspor (xlsx dan csv).

**Data demo (untuk PAR-25)**: pesanan lunas tersebar di jam dan hari berbeda (paling ramai sekitar jam 12 dan jam 18, lebih sepi pada hari kerja pagi), produk di sedikitnya tiga kategori, dua sampai tiga refund (alasan berbeda, satu disetujui supervisor) dan beberapa pembatalan (satu pesanan utuh, satu baris) oleh dua kasir; untuk usaha demo dengan modul Loyalti dan promo: satu promo diskon yang dipakai pada sedikitnya lima pesanan dan beberapa pelanggan dengan poin didapat dan dipakai.

### PAR-16 · Laporan pajak dan biaya tambahan

Dua laporan: `GET /v1/reports/taxes` dan `GET /v1/reports/fees`, ekspor di `/reports/taxes/export` dan `/reports/fees/export` (`laporan-taxes-{from}-{to}`). Kode: `apps/api/internal/core/reports/charges.go`, kueri `queries/reports/charges.sql`. Pesanan, rentang, cakupan outlet, izin `report.view` dan riwayat paket sama dengan ringkasan; tanpa hitungan uang baru (hanya membaca `orders.charges` dan `refunds.charges`).

**Aturan bisnis**
1. Satu baris per pajak (atau biaya) menurut nama: jumlah pesanan, dasar yang dihitung (`base`, kosong bila ada pesanan satu pajak yang tidak mencatatnya), `amount` yang dipungut pada penjualan rentang, `refunded` yang dikembalikan refund pada hari refund, dan `net`.
2. `totals.amount` laporan pajak sama dengan `tax` di ringkasan penjualan untuk rentang yang sama. Pesanan dengan satu pajak dan tanpa biaya tampil sebagai satu baris bernama pajak bawaan, jadi usaha lama tetap punya laporan pajak.
3. Tarif tidak pernah ditebak: nama dan tarif adalah salinan yang dipakai pesanan. Pajak yang tarifnya berubah dalam rentang tampil dengan tarif kosong.
4. Pembelian tidak termasuk. MDR ada di laporan sendiri, `GET /v1/reports/mdr` (perkiraan dari tabel tarif manual pemilik; lihat `docs/specs/payments.md`, bagian MDR).

Admin: tab "Pajak" dan "Biaya tambahan" di `/admin/laporan`.

### PAR-23 · Dasar kas dan akrual (D2)

`GET /v1/reports/sales-summary` dan beranda pemilik menerima `basis=accrual|cash` (bawaan `accrual`, perilaku lama tidak berubah; nilai lain 400). Kode: `core/reports/service.go` (`applyCashBasis`), kueri `queries/reports/basis.sql`. Tanpa migrasi dan tanpa tarif atau angka bawaan.

**Aturan**
1. Dasar kas mengeluarkan bagian kasbon dari penjualan rentang itu (pembayaran `captured` berjenis `receivable` pada pesanan yang dihitung ringkasan, di hari pesanan ditutup) dan menambahkan pelunasan kasbon yang dibayar dalam rentang (pembayaran `captured` ber-`receivable_id`, di hari bayar, kapan pun penjualannya).
2. `net_sales`, `total_sales`, `average_order` dan `series[].net_sales` memakai angka kas; `kasbon_sold` dan `kasbon_collected` menunjukkan kedua penyesuaian (0 pada akrual); `basis` mengulang dasar yang dipakai. Jumlah transaksi, diskon, pajak, biaya layanan, refund dan laba kotor tidak berubah.
3. Jumlah `series[].net_sales` tetap sama dengan `net_sales` pada kedua dasar. Filter outlet berlaku pada kedua bagian (pelunasan ikut outlet pembayarannya).
4. Admin: pilihan "Akrual / Kas" di tab Ringkasan `/admin/laporan` dan di beranda pemilik (HP).

**Tes**: `cmd/api/par23_basis_integration_test.go` (`TestSalesSummaryCashBasis`): satu penjualan kasbon, satu tunai, satu pelunasan; kas = akrual - kasbon + pelunasan, deret sama dengan total, jumlah transaksi tidak berubah, dasar tak dikenal ditolak.

**Data demo (untuk PAR-25)**: sedikitnya satu penjualan kasbon dan satu pelunasan sebagian di hari yang sama atau berbeda dalam rentang tujuh hari, supaya kedua dasar menunjukkan angka berbeda.
