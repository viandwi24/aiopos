# Spec modul: Pembelian dan supplier (`inventory.purchasing`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/purchasing` (paket `purchasing`, API publik di `purchasing/api`) |
| Fitur | MOD-07 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `inventory.purchasing` |
| Migrasi | `db/migrations/0035_purchasing.sql`, `db/migrations/0051_purchasing_returns.sql` (PAR-13) |
| Rujukan | `docs/decisions/0007-no-delete-transactions.md`, `docs/decisions/0008-stock-as-ledger.md`, `docs/architecture/module-system.md`, `docs/specs/stock.md`, `docs/specs/modules/fnb-recipes.md`, `docs/architecture/events.md` bagian 6 |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik membeli barang dari supplier dan tahu: apa yang dipesan, apa yang sudah datang, berapa harga belinya, dan berapa hutang yang harus dibayar kapan. Barang yang datang menambah stok otomatis. Barang yang dikembalikan ke supplier mengurangi stok dan hutang (atau jadi nota kredit), harga pokok bisa mengikuti rata-rata bergerak, daftar supplier bisa diimpor dan diekspor, dan ada laporan pembelian per periode. Kasir tidak berubah: modul ini hanya ada di admin.

## Prinsip

1. **Mati secara bawaan, tanpa pengaturan wajib.** Sebelum modul dinyalakan tidak ada yang berubah di stok, kasir, maupun admin. Setelah dinyalakan, pemilik cukup menambah satu supplier lalu satu pembelian. Tidak ada langkah awal, tidak ada pengaturan yang harus diisi.
2. **Bilangan bulat.** Uang adalah rupiah bulat (`int64`). Jumlah barang jadi adalah teks desimal dengan paling banyak tiga angka (sama dengan stok inti), dihitung dalam seperseribu satuan; jumlah bahan baku bilangan bulat. Total baris = `harga satuan × jumlah`, dibulatkan ke rupiah (setengah naik) satu kali per baris. Tidak ada float.
3. **Buku yang hanya bertambah.** Penerimaan, baris penerimaan, dan pembayaran tidak pernah diubah atau dihapus (aturan keras 3, ADR-0007). Pembelian, retur, dan tagihan juga tidak dihapus: pembelian dibatalkan, bukan dihapus; retur yang salah sebelum dikirim dibatalkan, setelah dikirim tidak bisa diubah. Pemakaian nota kredit hanya bertambah. Stok yang keluar karena retur adalah baris gerakan baru (`purchase_return`), bukan perubahan baris `purchase`.
4. **Stok lewat inti.** Barang masuk menjadi gerakan stok `purchase` (positif) lewat `core/stock/api` dalam transaksi yang sama dengan penerimaan; tidak ada jalan lain ke stok. Satu baris penerimaan menulis paling banyak satu gerakan (kunci sumber `ref_line_id` = id baris penerimaan), jadi kiriman ulang tidak menggandakan stok.
5. **Harga beli tidak dikirim ke perangkat.** Tidak ada entitas modul ini di `change_log`, sinkron, atau bootstrap kasir (harga pokok hanya di server dan admin).
6. **Id dari klien.** Supplier, pembelian, penerimaan, dan pembayaran memakai UUIDv7 dari klien; id yang sama dikirim ulang menjawab hasil yang sama tanpa menulis dua kali.

## Data

| Tabel | Isi |
|---|---|
| `purchase_suppliers` | Supplier: nama (unik per usaha tanpa beda huruf besar kecil di antara yang tidak diarsipkan), kontak, telepon, alamat, catatan, `term_days` (tempo bayar bawaan, 0 = langsung), `archived_at`. Tidak dihapus, hanya diarsipkan. |
| `purchase_orders` | Pembelian: nomor `PO-00001` (per usaha, dari server), supplier, outlet tujuan, `status`, tanggal perkiraan, catatan, `total` (jumlah baris yang dipesan). |
| `purchase_order_lines` | Baris: `item_kind` (`variant` atau `ingredient`), `item_id`, nama dan satuan saat dipesan (salinan), `qty` (seperseribu), `received` (jumlah sudah diterima, bertambah saat terima), `unit_cost`. |
| `purchase_receipts`, `purchase_receipt_lines` | Penerimaan barang: nomor `GR-00001`, total, apakah harga pokok diubah; baris menyimpan jumlah, harga satuan, dan total baris. Append-only (trigger `forbid_change`). |
| `supplier_bills` | Hutang: satu per penerimaan yang totalnya > 0. `amount`, `paid` (jumlah pembayaran, ditulis dalam transaksi yang sama dengan pembayaran; `paid <= amount`), `due_date`. |
| `supplier_payments` | Pembayaran: nominal > 0, metode `cash`, `transfer`, atau `credit` (potongan dari nota kredit, bukan kas), waktu bayar, catatan, pelaku. Append-only. |
| `purchasing_settings` | Pengaturan per usaha: `cost_method` `last` (bawaan) atau `average`. Tanpa baris = `last`. |
| `purchasing_variant_costs` | Rata-rata bergerak per varian: `average_cost` (rupiah, setengah naik), `last_cost`, `qty_milli` (stok semua outlet sesudah penerimaan itu), penerimaan terakhir. Hanya ditulis bila metode `average`. |
| `purchase_returns`, `purchase_return_lines` | Retur ke supplier: nomor `PR-00001`, supplier, outlet, `status` (`draft`, `sent`, `cancelled`), `settlement` (`bill` atau `credit`, terisi saat dikirim), `total`; baris menyimpan varian, nama saat diretur, jumlah, harga satuan, total baris. Tidak dihapus. |
| `supplier_credits`, `supplier_credit_uses` | Nota kredit supplier `NK-00001`: satu per retur terkirim yang bernilai > 0, `amount`, `used` (bertambah dalam transaksi yang sama dengan tiap pemakaian, `used <= amount`). Pemakaian append-only: nota, tagihan, pembayaran `credit` yang dibuatnya, nominal. |

Semua tabel punya `business_id` dan RLS paksa. Migrasi 0035 juga melebarkan daftar `ref_type` buku bahan baku (`fnb_ingredient_movements`) dengan `purchase_receipt`. Migrasi 0051 melebarkan daftar alasan gerakan stok (`stock_movements.reason`) dengan `purchase_return` dan metode `supplier_payments` dengan `credit`; migrasi stok berikutnya wajib memuat kedua nilai itu bila menulis ulang daftarnya.

## Aturan

### Tahap pembelian

`draft` → `ordered` → `partial` (sebagian diterima) → `received` (semua diterima) → `closed`; atau `cancelled`.

1. **Draf** boleh diubah seluruhnya (supplier, outlet, tanggal, catatan, semua baris), baris boleh kosong.
2. **Pesan** (`place`): butuh minimal satu baris dan supplier tidak diarsipkan. Sesudahnya baris tidak bisa diubah (409 `order_not_draft`). Memesan yang sudah dipesan menjawab 200 tanpa perubahan.
3. **Batal**: hanya `draft` atau `ordered` yang belum punya penerimaan. Yang sudah ada penerimaan 409 `order_not_cancellable` (gunakan **Tutup**). Membatalkan yang sudah dibatalkan menjawab 200.
4. **Tutup**: hanya `partial` atau `received`; menandai sisa barang tidak akan datang. Setelah ditutup tidak ada penerimaan lagi.
5. Penerimaan hanya untuk `ordered` dan `partial` (409 `order_not_receivable` selain itu).

### Terima barang

1. Pengguna mengisi jumlah yang tiba **sekarang** per baris (bukan total) dan, bila beda dari pesanan, harga satuan. Melebihi sisa pesanan: 422 `receive_exceeds_ordered`. Kelebihan kiriman supplier dicatat lewat penyesuaian stok, bukan penerimaan.
2. Dalam **satu transaksi**: baris `purchase_order_lines.received` naik; penerimaan dan barisnya ditulis; stok barang jadi bertambah di outlet pembelian (gerakan `purchase`, catatan "Pembelian GR-xxxxx"); bahan baku bertambah (lihat bawah); tagihan dibuat bila total > 0; status pembelian menjadi `partial` atau `received`; kejadian `purchase.received` ditulis. Gagal di mana pun membatalkan semuanya.
3. Barang jadi harus produk yang **melacak stok** (422 `variant_not_tracked` saat dipesan).
4. **Bahan baku (opsional).** Bila `fnb.recipes` aktif, baris boleh bahan baku (`kind: ingredient`). Penerimaannya menjadi gerakan bahan `receive` (ref `purchase_receipt`, id gerakan = id baris penerimaan) lewat penghubung yang dipasang `cmd/api` ke `recipes/api.PurchaseReceiver`. Modul resep mati: 422 `ingredients_not_available`. Jumlah harus bulat (g, ml, pcs); harga satuan per satuan terkecil. Bila modul resep dimatikan sesudah bahan dipesan, menerima baris bahan itu ditolak dengan kode yang sama (menyalakan lagi mengembalikan semuanya).
5. **Harga pokok (HPP) dan metode.** Harga satuan tiap baris tercatat di penerimaan. Metode ditentukan pengaturan usaha `cost_method` (keputusan Q19: hanya dua metode; FIFO dan LIFO tidak dibangun):
   - **`last` (bawaan, harga beli terakhir).** Bila penerima mencentang **Perbarui harga pokok** (`update_cost`, bawaan tidak), harga pokok varian (`product_variants.cost`) menjadi harga beli terakhir (harga satuan baris > 0); untuk bahan baku `cost_per_k` menjadi harga satuan × 1000 (dilewati bila melebihi batas `MaxCostPerK`). Alasan kotak centang: harga pokok memengaruhi laba penjualan berikutnya (`cost_snapshot`), jadi perubahan harus pilihan sadar. Tidak ada baris di `purchasing_variant_costs`.
   - **`average` (rata-rata bergerak).** Memilih metode ini adalah pilihan sadarnya: setiap penerimaan barang jadi memperbarui harga pokok varian tanpa kotak centang (kotak itu tidak berlaku untuk barang jadi; bahan baku tetap mengikuti kotak centang dan harga beli terakhir). Rumus per baris, urut menurut baris penerimaan (varian yang sama di dua baris dihitung dua kali berurutan):
     `rata-rata baru = (stok × harga pokok sekarang + jumlah terima × harga satuan) / (stok + jumlah terima)`, dalam bilangan bulat rupiah **dibulatkan setengah naik**, dihitung dengan bilangan bulat besar (tanpa float, tanpa luapan). `stok` = jumlah di semua outlet sebelum penerimaan (minus dianggap 0); `harga pokok sekarang` = `product_variants.cost` (bila kosong, rata-rata tersimpan di `purchasing_variant_costs`). Tanpa harga pokok, tanpa stok, atau stok 0: hasilnya harga satuan penerimaan. Barang gratis (harga satuan 0) tidak mengubah harga pokok. Hasilnya ditulis ke `product_variants.cost` dan `purchasing_variant_costs.average_cost` (dengan `last_cost` dan `qty_milli`) dalam transaksi yang sama dengan penerimaan; `cost_updated` penerimaan menjadi true. Retur ke supplier tidak mengubah rata-rata (barang keluar dengan harga pokok yang sedang berlaku). Mengedit harga pokok varian secara manual di katalog berlaku sebagai dasar penerimaan berikutnya.
   - **Vektor rata-rata** (diuji di `costs_test.go`, bilangan di kolom jumlah dalam seperseribu satuan di kode): tanpa harga pokok, 10 pcs harga 1.000 menjadi 1.000. 10 pcs @1.000 di rak, terima 10 @1.200 menjadi **1.100**. Lalu 20 @1.100 di rak, terima 20 @1.300 menjadi **1.200**. 1 @1.000 di rak, terima 1 @1.001: 1.000,5 menjadi **1.001** (setengah naik). 3 @1.000 di rak, terima 4 @1.100: 1.057,14 menjadi **1.057**. 1 @1.000 di rak, terima 2 @1.001: 1.000,67 menjadi **1.001**. 2,5 @1.000 di rak, terima 1,5 @1.400 menjadi **1.150**. Stok minus atau nol: harga satuan penerimaan.
   - **Mengganti metode tidak menulis ulang riwayat**: penerimaan, harga pokok yang sudah tercatat di penjualan lama (`cost_snapshot`), dan rata-rata tersimpan tetap. Hanya penerimaan berikutnya yang mengikuti metode baru. Pergantian tercatat di log audit (`purchasing.cost_method_changed`). `cost_snapshot` baris pesanan memakai harga pokok terkini seperti sebelumnya.
6. **Hutang.** Tagihan = total penerimaan, jatuh tempo = tanggal terima (zona waktu usaha) + `term_days` supplier, atau `due_date` yang diisi. Nomor tagihan = nomor penerimaan. Total 0 (barang gratis, harga satuan 0) tidak membuat tagihan.
7. Idempotensi: `receipt_id` yang sama dikirim ulang menjawab pembelian apa adanya (tidak menulis apa pun lagi); `receipt_id` milik pembelian lain 409 `receipt_id_taken`.

### Hutang supplier

1. **Bayar** per tagihan: nominal bulat > 0, metode `cash` atau `transfer`, waktu bayar (bawaan sekarang), catatan. Melebihi sisa hutang 422 `payment_exceeds_balance`. Pembayaran menambah `supplier_bills.paid` dalam transaksi yang sama (baris tagihan dikunci, jadi dua pembayaran bersamaan tidak melewati sisa) dan menerbitkan `supplier_payment.created`.
2. Pembayaran tidak bisa diubah atau dibatalkan di v1; salah catat dikoreksi di modul akuntansi atau lewat catatan. (Batas yang diketahui.)
3. **Status tagihan**: `paid` (lunas), `overdue` (belum lunas dan `due_date` sebelum hari ini menurut zona waktu usaha), `open`. `days_overdue` = selisih hari.
4. **Daftar umur hutang** (`GET /purchasing/bills`): belum lunas dulu, urut jatuh tempo (tertua di atas). Ringkasan (`GET /purchasing/payables/summary`): total hutang, yang lewat jatuh tempo, yang jatuh tempo dalam 7 hari, dan kelompok umur: belum jatuh tempo, 1-30, 31-60, 61-90, lebih dari 90 hari.
5. Pembayaran tunai **tidak** masuk kas shift kasir (admin tidak punya shift). Jurnalnya ditangani modul akuntansi lewat kejadian.
6. Potongan dari nota kredit (lihat Retur) tercatat sebagai pembayaran berjenis `credit`: menambah `paid` seperti pembayaran lain, tetapi bukan kas, jadi **tidak** menerbitkan `supplier_payment.created`. Pembayaran lewat `POST /bills/{id}/payments` tetap hanya `cash` dan `transfer`.

### Retur ke supplier (PAR-13)

Dokumen `PR-00001`: `draft` → `sent`, atau `cancelled` dari draf. Baris hanya barang jadi (varian yang melacak stok; bahan baku tidak diretur di v1).

1. **Draf** boleh diubah seluruhnya (supplier, outlet, catatan, semua baris) dan belum menyentuh stok maupun hutang. Harga satuan baris yang kosong diisi harga penerimaan terakhir varian itu dari supplier yang sama (0 bila belum pernah). Supplier yang sudah diarsipkan masih boleh menerima retur; varian yang diarsipkan masih boleh diretur.
2. **Kirim** (`send`, dengan `settlement`), dalam **satu transaksi** (gagal di mana pun membatalkan semuanya):
   - Gerakan stok `purchase_return` negatif per baris di outlet retur lewat `core/stock/api` (`PurchaseReturner`); `ref_type` `purchase_return`, `ref_id` retur, `ref_line_id` id baris, jadi kiriman ulang tidak menggandakan. Stok outlet kurang dari yang diretur (dijumlah per varian): 422 `insufficient_stock`, tidak ada yang ditulis; stok tidak pernah menjadi minus karena retur. Opname berjalan di outlet: 409 `count_in_progress` (alasan sama dengan menerima barang).
   - Nota kredit `NK-00001` senilai total retur (bila total > 0), dengan nomor yang mengikuti nomor retur.
   - `settlement` `bill` (potong hutang): nota langsung dipakai melunasi tagihan **terbuka supplier itu di outlet retur**, jatuh tempo tertua dulu, masing-masing paling banyak sisanya; sisa nilai yang tidak habis tetap menjadi nota kredit terbuka. `settlement` `credit`: seluruh nilai tetap nota kredit.
   - Kejadian `purchase_return.sent` dan baris audit `purchasing.return_sent`.
3. Retur yang sudah dikirim dijawab apa adanya bila dikirim ulang (cara penyelesaian yang berbeda diabaikan); tidak bisa diganti atau dibatalkan (409 `return_not_draft`); **pemicu basis data** `purchase_returns_guard` (migrasi 0067) membekukan retur yang sudah `sent` atau `cancelled`: header (supplier, outlet, catatan, total, status, tanggal) tidak bisa diubah dan baris tidak bisa ditambah, diubah, atau dihapus kecuali induknya masih `draft` (galat P0001), jadi pembekuan berlaku juga bagi kode lain atau SQL langsung; salah kirim dikoreksi dengan penerimaan atau penyesuaian stok. Retur kosong 422 `return_empty`. Draf dibatalkan lewat `cancel` (tercatat di audit); tidak ada hapus.
4. **Nota kredit** dipakai membayar tagihan berikutnya supplier yang sama (`POST /bills/{id}/credits`, `id` dari klien, idempoten): dalam satu transaksi nota `used` naik, tagihan `paid` naik, satu pembayaran `credit` dan satu baris pemakaian ditulis. Melebihi sisa nota 422 `credit_exceeds_balance`; melebihi sisa hutang 422 `payment_exceeds_balance`; beda supplier 422 `credit_supplier_mismatch`; id yang sama dengan isi lain 409 `payment_id_taken`. Daftar nota: `GET /credits` (bawaan hanya yang masih ada sisanya).
5. Cakupan outlet: retur dan nota kredit mengikuti outlet retur (di luar cakupan dijawab 404 atau tidak muncul di daftar; membuat retur di outlet di luar cakupan 403).
6. Retur dijurnal oleh modul akuntansi (PAR-21, `docs/specs/modules/finance-accounting.md`): Hutang supplier lawan Persediaan sebesar total retur, lewat kejadian `purchase_return.sent` atau Susulkan. Pemakaian nota kredit tidak dijurnal lagi (sudah di jurnal retur).

### Impor dan ekspor supplier (PAR-13)

xlsx atau csv lewat `platform/sheetfile` (batas 2.000 baris, berkas 2 MB). Kolom templat: `nama` (wajib, 80), `kontak` (80), `telepon` (30), `alamat` (200), `catatan` (200), `tempo bayar (hari)` (0 sampai 365, kosong = 0). Judul kolom bahasa lain yang umum dikenali (misalnya `supplier`, `no hp`, `termin`). Supplier dikenali dari **nama** (huruf besar kecil diabaikan, yang diarsipkan ikut dicocokkan): yang sudah ada dilewati (`on_existing: skip`) atau, dengan `update`, sel yang diisi diperbarui (hanya supplier yang belum diarsipkan), jadi mengimpor berkas yang sama dua kali tidak membuat ganda. Nama dobel di berkas ditolak pada baris kedua. `all_or_nothing` (bawaan) membatalkan semua bila ada baris salah; `valid_only` memasukkan baris yang benar; `dry_run` hanya memeriksa. Impor yang tersimpan dan setiap ekspor tercatat di audit. Impor tidak menyentuh pembelian, tagihan, atau hutang. Ekspor memuat kolom templat lalu hutang berjalan, lewat jatuh tempo, dan status (jadi bisa diimpor kembali).

### Laporan pembelian (PAR-13)

`GET /purchasing/report?from&to&supplier_id&group_by` (`supplier` bawaan, `day`, `month`) dan `/report/export` (xlsx, csv). Per kelompok: jumlah dan total penerimaan (**pembelian**, angka yang sama dengan total pembelian yang diterima di daftar pembelian), jumlah dan nilai retur terkirim (**retur**), dan **bersih** = pembelian − retur. Tanggal menurut zona waktu usaha, kedua ujung termasuk, bawaan 1 bulan ini sampai hari ini, paling lama 366 hari (422 `invalid_report`); penerimaan dihitung pada hari diterima, retur pada hari dikirim. Per supplier ada juga `owed` (hutang berjalan sekarang, tanpa periode). Hanya outlet dalam cakupan pemanggil.

### Faktur dari foto (PAR-22)

Pemilik mengunggah foto atau PDF faktur supplier; sebuah **pembaca faktur** mengubahnya menjadi draf baris (nama, jumlah, satuan, harga); pemilik **meninjau** dan memetakan tiap baris ke barang di katalognya; lalu **membuat draf pembelian**. Tidak ada langkah yang otomatis: draf bacaan tidak pernah menjadi pembelian tanpa orang menekan "Buat draf pembelian", dan pembelian itu sendiri berstatus `draft`, jadi tidak ada stok, penerimaan, atau hutang yang berubah. Memesan dan menerimanya sama seperti pembelian biasa (`purchasing.manage`).

**Pembaca di balik antarmuka.** Antarmuka Go `invoiceai.Provider` (`internal/modules/purchasing/invoiceai`) dengan dua implementasi: `mock` dan `none`, dipilih lewat `INVOICE_AI_PROVIDER` (dev bawaan `mock`; di luar dev bawaan `none`; produksi menolak `mock`). Pembaca nyata dan biayanya adalah keputusan Q27: **belum ada**, dan tidak ada API pembaca nyata yang ditulis atau dipanggil. Tiruan tidak membaca gambar; ia menghasilkan draf yang **pasti sama untuk berkas yang sama** dari SHA-256 berkas ditambah nama supplier dan barang usaha itu sendiri (3 sampai 6 baris, kadang satu baris "Biaya kirim (contoh)" yang tak cocok dengan barang mana pun, nama ditulis dengan huruf besar atau kecil berbeda dari katalog). Halaman admin menampilkan label **"Mode uji (tiruan)"** selama pembacanya tiruan. Dengan `none`, unggahan dijawab 503 `invoice_ai_disabled`.

**Berkas.** Memakai penyimpanan PAR-01 (`internal/platform/storage`, kunci acak per usaha, sama dengan foto produk) dan kuota yang sama (dihitung bersama foto dan logo). Jenis ditentukan dari isi, bukan nama atau tipe yang dikirim. **Gambar** JPEG atau PNG: batas ukuran dan batas 12 juta piksel foto produk, diproses ulang (EXIF hilang), disimpan penuh dan sebagai gambar kecil. **PDF**: batas sendiri 5 MB (`MaxInvoicePDFBytes`), dikenali dari tanda `%PDF-` di awal berkas, disimpan **apa adanya dan tidak pernah dibuka, dirender, atau diubah oleh server** (tanpa dependensi baru); dikirim balik hanya sebagai unduhan (`Content-Disposition: attachment`, `nosniff`, CSP `sandbox`). SVG, WebP, HTML, teks, dan lainnya ditolak 422 `unsupported_type`; terlalu besar 413; kuota habis 409 `storage_quota_exceeded`; penyimpanan mati 503 `storage_disabled`. Berkas faktur tersimpan di tabel sendiri `purchasing_invoice_scans` (bukan di tabel `files`), tidak ada yang dihapus.

**Alur.**
1. `POST /invoice-scans` (multipart `file`, `id` UUIDv7 opsional): modul harus menyala; berkas diperiksa, pembaca dipanggil, hasilnya disimpan sebagai `ready` (atau `failed` bila tak ada baris yang terbaca: pemilik boleh mengisi barisnya sendiri; pembaca yang mati sama sekali dijawab 503 `invoice_reader_failed` dan tidak menyimpan apa pun). Server menebak pemetaan (nama sama setelah dinormalkan, atau kata yang cocok paling banyak) dan supplier; tebakan ditandai `suggested` sampai pemilik menyimpan tinjauan. Berkas yang persis sama dengan faktur sebelumnya ditandai `duplicate_of`. Id yang sama dikirim lagi mengembalikan faktur yang tersimpan.
2. `PUT /invoice-scans/{scan_id}`: simpan supplier, nomor, tanggal, dan baris (nama, jumlah, satuan, harga, `kind` dan `item_id`, `skip`). Hanya mengubah faktur itu.
3. `POST /invoice-scans/{scan_id}/order` (`order_id` UUIDv7, `outlet_id`, `expected_date`, `note`): membuat **draf pembelian** lewat jalur yang sama dengan `POST /orders` (validasi barang, outlet, cakupan, nomor PO) dalam satu transaksi dengan penandaan faktur `converted`. Syarat: supplier terpilih (422 `invalid_invoice`), tiap baris yang tidak dilewati sudah dipetakan (422 `invoice_unmapped`), minimal satu baris (422 `order_empty`). `order_id` yang sama dikirim lagi mengembalikan pembelian yang sudah dibuat; id yang sudah milik pembelian lain 409 `order_id_taken`. Catatan bawaan "Dari faktur <nomor>" (ditambah "(mode uji)" untuk tiruan).
4. `POST /invoice-scans/{scan_id}/discard`: faktur dan berkasnya tetap, hanya keluar dari daftar kerja.
`converted` dan `discarded` bersifat akhir (pemicu `purchasing_invoice_scans_guard`): tidak bisa diubah, dan satu faktur hanya jadi satu pembelian (409 `invoice_not_ready`). Hasil bacaan asli (`result`) tidak pernah diubah; yang disunting pemilik adalah salinan kerja (`lines`).

**Izin.** Izin baru `purchasing.invoice_ai` (pemilik dan manajer) untuk semua jalur `/invoice-scans`; tanpa izin ini jawabannya 403. Modul mati: 409 `module_not_active`. Faktur dan berkasnya milik satu usaha (RLS); faktur usaha lain dijawab 404 seperti tidak ada.

### Cakupan outlet

Pembelian dan tagihan mengikuti outlet pembelian. Daftar hanya menampilkan outlet dalam cakupan pemanggil; pembelian atau tagihan di luar cakupan dijawab 404, membuat pembelian di outlet di luar cakupan 403 `outlet_out_of_scope`. Supplier milik usaha (tidak per outlet).

## Izin

Satu izin baru `purchasing.manage` (pemilik dan manajer; `docs/architecture/auth-and-roles.md` bagian 4) untuk semua jalur modul. PAR-22 menambah `purchasing.invoice_ai` (pemilik dan manajer) untuk unggah, tinjau, dan buat draf pembelian dari faktur foto. `business_id` selalu dari sesi, tidak dari badan permintaan. Perangkat kasir tidak punya jalur ke modul ini. Menyalakan atau mematikan modul: `module.manage` (sudah ada).

## Kejadian

| Kejadian | Arah | Catatan |
|---|---|---|
| `purchase.received` | diterbitkan | Tiap penerimaan; payload di `docs/architecture/events.md` bagian 6; untuk modul akuntansi |
| `supplier_payment.created` | diterbitkan | Tiap pembayaran hutang; idem |
| `purchase_return.sent` | diterbitkan | Tiap retur yang dikirim (PAR-13); payload di `docs/architecture/events.md` bagian 6 |
| `stock.movement_recorded` | diterbitkan inti | Dari gerakan `purchase` dan `purchase_return` barang jadi (bukan modul ini) |
| (tidak ada) | dibaca | Modul ini tidak berlangganan kejadian apa pun |

## API

Kontrak di `docs/architecture/openapi.yaml`, tag `purchasing`. Semua di bawah `/v1/purchasing`.

| Operasi | Jalur |
|---|---|
| Daftar, tambah supplier | `GET`, `POST /suppliers` (id dari klien, `Idempotency-Key`) |
| Ubah, arsipkan supplier | `PATCH /suppliers/{supplier_id}` |
| Daftar, buat draf | `GET`, `POST /orders` |
| Baca, ganti draf | `GET`, `PUT /orders/{order_id}` |
| Pesan, terima, batal, tutup | `POST /orders/{order_id}/place`, `/receive`, `/cancel`, `/close` |
| Hutang | `GET /bills?status=open\|overdue\|paid\|all&supplier_id`, `GET /bills/{bill_id}` |
| Bayar | `POST /bills/{bill_id}/payments` |
| Ringkasan | `GET /payables/summary` |
| Pengaturan (PAR-13) | `GET`, `PUT /settings` (`cost_method`) |
| Retur (PAR-13) | `GET`, `POST /returns`, `GET`, `PUT /returns/{return_id}`, `POST /returns/{return_id}/send`, `/cancel` |
| Nota kredit (PAR-13) | `GET /credits`, `POST /bills/{bill_id}/credits` |
| Impor dan ekspor supplier (PAR-13) | `POST /suppliers/imports`, `GET /suppliers/imports/template`, `GET /suppliers/export` |
| Laporan (PAR-13) | `GET /report`, `GET /report/export` |
| Faktur dari foto (PAR-22) | `GET /invoice-scans/config`, `GET`, `POST /invoice-scans`, `GET`, `PUT /invoice-scans/{scan_id}`, `GET /invoice-scans/{scan_id}/file`, `/thumb`, `POST /invoice-scans/{scan_id}/order`, `/discard` |

Kesalahan: `module_not_active` (409), `not_found`, `bill_not_found` (404), `supplier_name_taken`, `supplier_id_taken`, `supplier_has_open_items`, `order_id_taken`, `order_not_draft`, `order_not_receivable`, `order_not_cancellable`, `order_not_closable`, `receipt_id_taken`, `payment_id_taken` (409), `invalid_supplier`, `invalid_order`, `invalid_receipt`, `invalid_payment`, `order_empty`, `item_unknown`, `variant_not_tracked`, `ingredients_not_available`, `supplier_archived`, `outlet_invalid`, `receive_exceeds_ordered`, `payment_exceeds_balance` (422). PAR-13: `return_id_taken`, `return_not_draft` (409), `credit_not_found` (404), `invalid_return`, `return_empty`, `insufficient_stock`, `invalid_credit_use`, `credit_exceeds_balance`, `credit_supplier_mismatch`, `invalid_settings`, `invalid_report`, `import_file_invalid`, `import_too_many_rows`, `invalid_format` (422). PAR-22: `invoice_not_ready`, `invoice_id_taken` (409), `invalid_invoice`, `invoice_unmapped`, `unsupported_type`, `too_many_pixels` (422), `payload_too_large` (413), `invoice_ai_disabled`, `invoice_reader_failed`, `storage_disabled` (503), `storage_quota_exceeded` (409).

## Tampilan (admin)

Menu "Pembelian" hanya muncul bila modul aktif dan pengguna punya `purchasing.manage`, dengan tiga halaman: **Pembelian** (daftar menurut tahap, editor draf dengan baris barang, tombol Pesan, Terima barang, Batalkan, Tutup), **Supplier** (daftar dengan hutang berjalan, tambah dan ubah dalam satu lembar), dan **Hutang supplier** (daftar umur hutang, ringkasan kelompok umur, Bayar). Kartu beranda `owner.home_cards` `PurchasingDueCard` "Hutang jatuh tempo" (hanya bila modul aktif): jumlah dan nominal yang lewat jatuh tempo, dan yang jatuh tempo dalam 7 hari. PAR-13 menambah: halaman **Retur** (`/admin/pembelian/retur`: daftar, editor draf dengan baris barang dan stok yang tersedia, tombol Kirim dengan pilihan "Potong hutang supplier" atau "Simpan sebagai nota kredit", daftar nota kredit dan tombol "Pakai nota kredit" di tagihan), halaman **Laporan** (`/admin/pembelian/laporan`: periode, supplier, kelompok per supplier, hari, atau bulan, unduh xlsx dan csv), tombol **Impor** dan **Ekspor** di halaman Supplier (impor: pilih berkas, periksa dulu, lalu simpan; templat bisa diunduh), dan lembar **Pengaturan pembelian** dengan pilihan metode harga pokok (Harga beli terakhir atau Rata-rata bergerak, dengan contoh hitungan; bentuknya meniru pengaturan Kasir Pintar). Saat metode rata-rata, kotak "Perbarui harga pokok" di Terima barang disembunyikan dan diganti keterangan. Bahasa Indonesia sederhana, tanpa langkah wajib. PAR-22 menambah halaman **Faktur AI** (`/admin/pembelian/faktur-ai`, bagian tab Pembelian): label "Mode uji (tiruan)" bila pembacanya tiruan, unggah foto atau PDF, daftar faktur menurut status, dan panel tinjauan (gambar kecil atau unduh PDF, supplier, nomor, tanggal, outlet, baris dengan pilihan barang yang ditandai "Saran", kotak Lewati, total, tombol Simpan tinjauan, Buat draf pembelian, Buang faktur). Teks di panel menegaskan bahwa stok belum berubah. Tidak ada tampilan kasir.

## Batas yang diketahui

- Harga pokok hanya "harga beli terakhir" atau "rata-rata bergerak" (Q19); FIFO dan LIFO tidak dibangun. Rata-rata dihitung per varian untuk seluruh usaha (bukan per outlet), mengikuti `product_variants.cost` yang global.
- Pembayaran dan penerimaan tidak bisa dibatalkan (koreksi harga penerimaan belum ada); koreksi stok lewat penyesuaian, koreksi hutang lewat modul akuntansi. Retur ke supplier dan nota kredit ada (PAR-13), hanya untuk barang jadi; retur bahan baku belum.
- Nota kredit sisa (retur yang melebihi tagihan terbuka) tampak sebagai saldo debit di Hutang supplier; tidak ada akun piutang supplier terpisah.
- Terima lebih dari pesanan ditolak.
- Satu tagihan per penerimaan; pembayaran per tagihan (belum ada alokasi satu pembayaran ke banyak tagihan).
- Tidak ada konversi satuan beli (dus ke pcs); pemilik mengisi dalam satuan stok.
- Aksi pembelian belum masuk log audit; pelaku tercatat di pembelian, penerimaan, dan pembayaran.
- Pembayaran tunai tidak masuk kas shift.
- Pesan ke supplier (kirim WhatsApp atau cetak PO) belum ada.

## Aturan tambahan dari tinjauan gelombang 8

- Kiriman ulang `receipt_id` dengan baris atau harga lain dijawab 409 `receipt_id_taken`; isi yang sama dijawab seperti biasa (idempoten).
- Varian yang diarsipkan sesudah dipesan tetap boleh menerima barang pesanan itu (hanya produk yang tidak lagi melacak stok ditolak).
- Penerimaan ditolak 409 `count_in_progress` selama ada opname berjalan di outlet tujuan, karena opname menganggap rak sebagai kebenaran dan akan menghapus barang yang tiba di tengah hitungan. Selesaikan atau batalkan opname dulu.
- Baris stok dikunci menurut urutan id varian, supaya dua penerimaan bersamaan tidak saling buntu.
- `paid_at` pembayaran supplier: antara hari tagihan dibuat dan sekarang + 5 menit, di luar itu 422 `invalid_payment`.
- Batasan yang diketahui: harga pokok baru dari `update_cost` ikut menilai penjualan offline yang tersinkron sesudahnya (snapshot HPP diambil saat sinkron, bukan saat transaksi). Berlaku juga untuk perubahan harga pokok manual; riwayat harga pokok belum ada.

## Data demo

Untuk seed (PAR-25), modul `inventory.purchasing` menyala di usaha demo:

- 5 supplier (contoh: CV Kopi Jaya tempo 14 hari, PT Gula Manis tempo 7, UD Teh Nusantara tempo 0, Toko Susu Segar tempo 30, CV Kemasan Prima tempo 14), masing-masing dengan kontak dan telepon fiktif.
- Pembelian yang sudah dipesan dan diterima bertahap, dengan **harga beli berbeda per penerimaan untuk varian yang sama** (contoh: kopi 10 @5.000, lalu 10 @6.000, lalu 20 @7.000) supaya rata-rata bergerak terlihat.
- Metode harga pokok `average` di satu usaha demo dan `last` di yang lain.
- 2 retur terkirim: satu `bill` (memotong tagihan terbuka, misalnya 5 pcs @5.000 = 25.000) dan satu `credit` (nota kredit terbuka yang belum dipakai), ditambah satu draf retur.
- Satu tagihan lewat jatuh tempo dan satu yang jatuh tempo dalam 3 hari, supaya laporan dan kartu beranda terisi.
- **Faktur dari foto (PAR-22):** dua faktur contoh yang belum dibaca pemilik dan satu yang sudah jadi draf pembelian, memakai pembaca `mock`: satu unggahan JPEG kecil (nama berkas `faktur-kopi-jaya.jpg`) dan satu PDF kecil (`faktur-gula.pdf`, isi sederhana yang diawali `%PDF-`) lewat `UploadInvoice` dengan supplier demo, sehingga ada satu faktur `ready` dengan baris yang sebagian disarankan dan satu baris tak terpetakan, satu `ready` dari PDF, dan satu `converted` (dipetakan penuh, draf pembeliannya tidak dipesan). Variabel `INVOICE_AI_PROVIDER=mock` dan `STORAGE_DRIVER` selain `none` harus terpasang agar penguji bisa mengunggah faktur sendiri.

### Keputusan dari review gelombang 2-5 (PAR-13)

- Penerimaan di metode rata-rata mengunci varian (`product_variants for update`, urut id) sebelum membaca basis, supaya dua penerimaan bersamaan tidak saling menimpa.
- Harga satuan baris retur tidak boleh di atas harga terima tertinggi dari supplier itu; varian yang belum pernah diterima dari supplier itu hanya boleh berharga 0.
- Retur `sent`/`cancelled` tidak berubah: kueri ubah/hapus/isi baris hanya berlaku untuk draf (selain penjagaan di layanan).
