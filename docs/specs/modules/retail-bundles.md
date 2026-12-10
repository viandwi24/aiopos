# Spec modul: Paket (`retail.bundles`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/bundles` (API publik di `bundles/api`); stok `apps/api/internal/core/stock/bundles.go`; admin `apps/web/src/lib/bundles` dan `apps/web/src/routes/(admin)/admin/paket` |
| Fitur | PAR-17 (`docs/plans/active/parity-kasirpintar.md`) |
| Kunci modul | `retail.bundles`, nama "Paket", mati bawaan |
| Migrasi | `db/migrations/0061_retail_bundles.sql`, `db/migrations/0066_bundle_versions_imei_transfer.sql` (versi isi) |
| Rujukan | `docs/architecture/module-system.md`, `docs/specs/stock.md`, `docs/decisions/0007-no-delete-transactions.md`, `docs/decisions/0008-stock-as-ledger.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Satu produk jual "Paket Hemat" terdiri dari beberapa varian dengan jumlah tertentu, dengan harga paket sendiri. Kasir menjualnya seperti produk biasa (satu baris, satu harga, tidak ada langkah baru); stok setiap isi berkurang di server saat penjualan lunas.

## Invarian

1. Kasir tidak menjalankan kode modul untuk menjual: paket adalah produk katalog biasa. Jumlah ketukan penjualan tidak berubah (produk, Bayar, Uang pas = 3).
2. Gerakan stok isi hanya baris baru di buku stok (ADR-0008); tidak ada gerakan yang diubah atau dihapus. Pesanan dan baris pesanan inti tidak disentuh (ADR-0007).
3. Penjualan tidak pernah ditolak karena stok isi; stok boleh minus.
4. Modul mati: tidak ada salinan isi dan tidak ada gerakan (dispatcher tidak mengirim kejadian ke modul mati); admin menjawab 409 `module_not_active`; data paket tetap untuk dinyalakan lagi.
5. Uang tidak berubah: harga paket adalah harga varian produk paket di katalog dan masuk `sales/money` seperti harga lain. Tidak ada vektor uang baru.

## Aturan

1. **Paket adalah produk bertanda paket.** Tanda ada di tabel modul `bundles_products` (bukan kolom inti). Produknya dibuat di katalog (admin `/admin/paket` membuatnya sekalian) dengan **`track_stock` mati**: stok paket sendiri tidak dilacak, sehingga inti tidak mengurangi apa pun untuk baris paket. Menyimpan paket dari produk yang melacak stok ditolak (`bundles_invalid`), dan sebaliknya katalog menolak menyalakan "Lacak stok" pada produk yang masih jadi paket aktif (409 `bundle_track_stock`), supaya stok tidak terpotong dua kali (paket dan isinya). Setelah paket dilepas, produknya biasa lagi.
2. **Isi.** `bundles_items`: varian hidup dari produk lain, jumlah bulat 1 sampai 1000 per paket, 1 sampai 30 isi, satu varian sekali per paket (naikkan jumlahnya). Paket tidak boleh berisi paket, tidak boleh berisi produknya sendiri, dan produk yang sudah jadi isi paket lain tidak bisa dijadikan paket. Simpan paket berjalan satu per satu per bisnis (kunci penasihat transaksi dan kunci baris `bundles_products`), sehingga dua simpan bersamaan tidak bisa saling bersarang. Isi diganti seluruhnya pada tiap simpan (konfigurasi, bukan fakta). **Varian beresep ditolak** (`bundles_invalid`): isi yang punya resep `fnb.recipes` tidak memotong bahan bakunya karena resep hanya jalan dari baris pesanan produk itu sendiri, jadi paket belum bisa berisi menu beresep (resep yang ditambahkan ke isi sesudah paket disimpan tidak dicek; yang terpotong hanya stok barangnya). **Varian bersatuan (`retail.units`)** boleh: jumlah isi selalu dalam satuan dasar varian, sama dengan buku stok.
3. **Versi isi dan salinan saat jual.** Tiap simpan atau pelepasan paket menulis satu **versi isi** yang tidak bisa diubah: `bundles_versions` (nomor versi per produk, `valid_from` yang selalu naik, `removed` untuk pelepasan) dan `bundles_version_items` (isi pada versi itu), keduanya hanya-tambah (pemicu `forbid_change`, P0001) dan ber-RLS. `bundles_items` tetap salinan "sekarang" yang dibaca sinkron dan admin. Saat `order.paid` tiba di server, modul memilih versi yang berlaku pada **`orders.created_at`** (waktu perangkat; penjualan offline membawanya sendiri): versi terakhir dengan `valid_from` sama atau sebelum waktu itu; bila pesanan lebih tua dari versi pertama (jam kasir mundur atau produk baru jadi paket sesudahnya) dipakai versi pertama; versi `removed` berarti tidak ada isi yang dipotong. Isi versi itu disalin ke `bundles_order_lines` (append-only: baris pesanan, varian isi, jumlah per paket, modal isi saat salinan dibuat atau kosong). Akibatnya penjualan offline yang tiba terlambat sesudah paket diubah tetap memotong isi LAMA (isi saat dijual), tidak ada lagi penyalinan di muka saat paket diubah, dan refund memakai salinan yang sama (aturan 5). Paket yang isinya ditulis langsung ke `bundles_items` tanpa lewat layanan (data demo) dan belum punya versi memakai isi sekarang. Migrasi 0066 mengisi versi 1 untuk paket yang sudah ada. Kunci `ext["retail.bundles"]` di baris pesanan **tidak dipakai**; salinan di tabel modul menggantikannya karena `engine.ts` dan `cart.ts` tidak diubah (PAR-16 pemiliknya).
4. **Stok isi.** Untuk tiap isi berstok dilacak: gerakan `bundle_sale` sebesar `jumlah per paket x jumlah paket terjual` (negatif) ke outlet pesanan, id gerakan diturunkan dari baris salinan sehingga kejadian terkirim ulang menulis nol baris. Isi yang tidak dilacak, tidak ada, atau diarsipkan dilewati. Gerakan melewati jalur inti (`recordSalesMovement`), jadi opname dan sinkron terlambat bekerja seperti penjualan biasa.
5. **Refund proporsional.** `refund.created` dengan "kembalikan ke stok" menyala menulis `bundle_return` (positif) sebesar `jumlah per paket x jumlah paket yang di-refund` dengan isi dari salinan penjualan (angka bulat dalam seperseribu: refund 1 dari 2 paket mengembalikan tepat setengahnya, refund 0,5 paket mengembalikan setengah tiap isi, dan refund parsial kedua menambah bagiannya sendiri), ke **outlet penjualan** (`orders.outlet_id`, tempat isi diambil), bukan outlet perangkat refund; sama dengan inti. Refund tanpa "kembalikan ke stok" tidak mengembalikan apa pun, sama seperti inti. Refund penuh memulihkan semua isi. Pembatalan baris atau pesanan lunas tidak ada (ADR-0007), jadi tidak ada gerakan batal.
6. **Modal paket.** Per baris terjual, modal tiap isi disalin ke `bundles_order_lines.unit_cost` (snapshot). Modal baris di inti (`order_lines.cost_snapshot`) tetap modal varian paket di katalog; sheet paket mengisinya dengan jumlah modal isi saat paket dibuat. Pratinjau modal (`cost_total`, `cost_complete`) di admin dihitung dari modal isi sekarang; isi tanpa modal tidak dihitung dan ditandai `cost_complete: false`.
7. **Laporan.** Laporan per produk menampilkan paket sebagai baris sendiri (satu produk, harganya sendiri); isi **tidak digandakan** di laporan penjualan karena penjualan isi tidak tercatat sebagai baris pesanan. Pengurangan stok isi terlihat di riwayat stok dengan alasan "Isi paket".
8. **Sisa paket (info).** `available` = paket yang masih bisa dibuat dari isi dengan stok terendah (stok semua outlet dibagi jumlah per paket, dibulatkan ke bawah, 0 bila minus); kosong bila tak ada isi yang dilacak. Hanya tampilan di admin; tidak memblokir penjualan.
9. **Entitas sinkron `bundle`** (id = id produk paket): `components[]` berisi `variant_id` dan `qty`; tanpa modal dan stok. Paket yang dilepas tiba sebagai `archive`. Kasir tidak butuh entitas ini untuk menjual.
10. **Isi tampil di kasir dan struk.** Kasir menyimpan entitas `bundle` di tabel lokal `bundle` (versi data modul 10, versi basis data lokal 18). Dengan modul menyala, slot `cashier.line_actions` menampilkan di bawah baris paket satu baris kecil abu-abu "isi: 2× Kopi, 1× Roti Bakar" (jumlah per paket, nama seperti baris keranjang: produk lalu nama varian bila ada; tanpa ketukan tambahan). Struk cetak (ESC/POS) dan struk web membawa baris yang sama di bawah nama paket lewat baris keterangan struk yang sudah ada (`options`): di kasir lewat kait `registerReceiptLineDetails` (`cashier/print/receipt-lines.ts`, hanya menjawab saat modul menyala), di struk publik lewat penyedia `receipts.WithLineNotes` (`bundles.ReceiptNotes`) yang membaca salinan `bundles_order_lines`, jadi mengubah paket sesudahnya tidak mengubah struk. Penjualan yang salinannya belum diproses server (kejadian belum jalan) menampilkan struk web tanpa baris isi sampai diproses. Isi yang varian atau produknya tidak dikenal perangkat dilewati. Tidak ada kontrak API baru.

## API admin (`/v1/bundles`, tag `bundles`)

`GET /bundles` (daftar paket dengan isi, `available`, `cost_total`), `GET|PUT|DELETE /bundles/{product_id}`. `PUT` mengganti seluruh isi dan menjadikan produk sebuah paket; `DELETE` melepasnya (diarsipkan; penjualan lama tetap menyimpan isinya). Izin `catalog.manage` (tidak ada kode izin baru). Modul mati: 409 `module_not_active`. Kode kesalahan: `bundles_invalid`, `bundles_not_found`.

## Admin web

`/admin/paket` (butir menu hanya saat modul menyala): daftar paket (isi, harga, modal isi, sisa), sheet untuk membuat paket baru (nama, harga, isi dengan cari barang dan jumlah, pratinjau modal) atau mengubah isi paket yang ada. Nama dan harga paket yang ada diubah di halaman Produk.

## Batas v1 dan penyimpangan dari rencana

- **Kasir tidak menampilkan sisa isi terendah.** Kasir tidak menyimpan saldo stok lokal sama sekali, jadi sisa komponen tidak bisa dihitung di perangkat tanpa entitas stok baru.
- Salinan isi diambil di server saat `order.paid` diproses dari versi isi yang berlaku pada `created_at` pesanan (aturan 3), bukan di perangkat saat jual. Jam kasir yang salah ikut menentukan versi (batas yang sama dengan semua penjualan offline). Belum ada tampilan riwayat versi di admin; versinya tersimpan di basis data.
- Pembatalan baris pesanan terbuka tidak mengurangi apa pun (belum lunas, tidak ada salinan).
- Satu paket tidak bersarang; harga outlet dan tipe pelanggan memakai aturan harga produk biasa.

## Data demo

3 paket (stok isi dilacak dan terisi supaya "sisa" terlihat):

| Paket | Harga | Isi |
|---|---|---|
| Paket Hemat | Rp25.000 | 2 Kopi Susu, 1 Roti Bakar |
| Paket Sarapan | Rp18.000 | 1 Roti Bakar, 1 Teh Manis |
| Paket Keluarga | Rp60.000 | 4 Kopi Susu, 2 Roti Bakar, 2 Teh Manis |

Produk paket dibuat tanpa pelacakan stok; isi memakai produk demo yang ada.
