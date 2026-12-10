# Spec modul: Satuan dan grosir (`retail.units`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/units` (API publik di `units/api`); stok `apps/api/internal/core/stock/units.go`; kasir `apps/pos/src/lib/modules/units` dan titik sambung `apps/pos/src/lib/cashier/{line-price,unit-hooks}.ts`; admin `apps/web/src/lib/units` |
| Fitur | PAR-06 (`docs/plans/active/parity-kasirpintar.md`) |
| Kunci modul | `retail.units`, nama "Satuan dan grosir", mati bawaan |
| Migrasi | `db/migrations/0047_units.sql` |
| Rujukan | `docs/architecture/module-system.md`, `docs/architecture/offline-sync.md`, `docs/specs/stock.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Satu barang dijual dalam beberapa satuan (pcs, dus, karung) dengan faktor konversi ke satuan dasar dan harga per satuan, plus harga grosir bertingkat menurut jumlah. Stok selalu dalam satuan dasar.

## Aturan

1. **Angka bulat.** Jumlah dan faktor dalam seperseribu (`12000` = 12); rupiah bulat; pembulatan setengah ke atas. Faktor 0,001 sampai 100.000. Konversi dan pemilihan tingkat ada di `units/convert.go` dan `packages/contracts/src/units/convert.ts`, keduanya lulus `packages/contracts/test-vectors/stock-units/convert.json`. Rumus total pesanan tidak berubah: harga satuan terpilih hanya menjadi `unit_price` baris (masukan `computeOrder`), sehingga tidak ada vektor uang baru dan vektor lama tidak berubah.
2. **Satuan.** Tiap varian punya satuan dasar bernama (mis. pcs) dan nol atau lebih satuan tambahan (nama, faktor, harga, barcode opsional). Nama satuan unik per varian; barcode tidak boleh sama dengan barcode varian atau satuan lain di bisnis. Menghapus pengaturan mengarsipkan baris (tablet diberi tahu lewat sinkron); penjualan lama tidak berubah.
3. **Harga bertingkat.** Satuan dasar dan tiap satuan tambahan boleh punya tingkat `min_qty` ke harga satuan. Jumlah di baris memilih tingkat tertinggi yang tercapai (`min_qty` <= jumlah); di bawah tingkat pertama berlaku harga satuan itu sendiri. Contoh: mie 1 pcs Rp3.500, mulai 12 pcs Rp3.300; 12 pcs memakai harga grosir.
4. **Stok dalam satuan dasar.** Menjual 2 dus berfaktor 12 mengurangi 24 pcs. Struk dan riwayat menampilkan "2 dus", bukan 24. Pesanan inti tidak diubah (ADR-0007): satuan baris disimpan di `units_order_lines` (append-only), dan selisih stok dicatat modul sebagai gerakan stok tambahan dengan alasan `unit_sale` (`unit_return` untuk refund, proporsional jumlah yang dikembalikan). Gerakan penjualan inti tetap mengurangi jumlah baris (2); modul menambah selisih (24 - 2 = 22), sehingga totalnya 24.
5. **Kasir.** Modul mati: tidak ada kode modul yang dimuat, tidak ada kait yang terpasang, jumlah ketukan tidak berubah. Modul menyala: produk tanpa satuan tambahan ditambahkan dengan satu ketukan seperti biasa; produk dengan satuan tambahan membuka pilihan satuan (slot `cashier.product_unit_picker`), satu ketukan memilih satuan. Memindai barcode satuan langsung menambah baris dalam satuan itu. Baris dengan satuan berbeda adalah baris berbeda. Mengubah jumlah menghitung ulang tingkat harga. Harga tipe pelanggan (`retail.price_types`) hanya berlaku untuk baris satuan dasar; baris satuan tambahan tidak dihitung ulang saat pelanggan diganti.
6. **Penanda penjualan.** Perangkat menulis mutasi `retail.units.lines` (`order_id`, `lines[]` berisi `line_id`, `unit_id`, `unit_name`, `unit_factor_milli`) tepat setelah `order.complete` dalam transaksi lokal yang sama. Server menyimpan satuan per baris dan mengurangi stok sesuai aturan 4. Ditolak: pesanan belum di server, modul mati, muatan tidak valid, baris bukan milik pesanan, faktor tidak cocok dengan satuan yang tercatat. Harga baris diperiksa terhadap harga satuan dan tingkat di server; selisih menjadi `needs_review` dengan kode `price_unverified` dan penjualan tetap tersimpan.
7. **Offline dan terlambat.** Kasir menghitung dari salinan lokal entitas `variant_units`. Bila pengaturan satuan baru tiba di server setelah penjualan, stok dikoreksi saat mutasi diproses (gerakan stok terlambat diberi catatan). Penjualan dengan satuan yang sudah dihapus tetap memakai faktor yang tercatat di baris.
8. **Entitas sinkron `variant_units`** (id = id varian): `base_unit`, `base_tiers[]`, `units[]` (`id`, `name`, `factor_milli`, `price`, `barcode`, `tiers[]`). Kasir: tabel lokal `variant_units` (versi data modul 7).

## API admin (`/v1/units/variants`, tag `units`)

`GET /units/variants` (daftar varian bersatuan), `GET|PUT|DELETE /units/variants/{variant_id}`. Izin `catalog.manage`. Modul mati: 409 `module_not_active`. Kode kesalahan: `units_invalid`, `units_barcode_taken`, `units_not_found`.

## Admin web

`/admin/satuan` (butir menu hanya saat modul menyala): daftar barang bersatuan dengan jumlah satuan dan tingkat harga, cari barang untuk diatur, sheet untuk satuan dasar, satuan tambahan, dan tingkat harga.

## Batas v1 dan penyimpangan dari rencana

- Harga tipe pelanggan hanya satuan dasar. Harga grosir (tingkat) tidak berubah per outlet.

## Bagian Satuan di sheet produk, impor dan ekspor, harga per outlet

1. **Sheet produk.** Saat modul aktif dan anggota punya hak `catalog.manage`, sheet produk punya bagian "Satuan": per varian, ringkasan satuan dasar dan satuan tambahan (faktor, harga) dan tombol "Atur satuan" yang membuka lembar satuan yang sama dengan `/admin/satuan`. Modul mati: bagian itu tidak ada.
2. **Kolom impor dan ekspor.** Berkas produk (xlsx/csv) punya kolom opsional `satuan dasar`, lalu tiga pasang `satuan N`, `faktor N`, `harga satuan N` (N = 1 sampai 3). Faktor boleh desimal sampai tiga angka (`5,5`). Kolom hanya dibaca bila modul aktif; modul mati: kolom diabaikan dan ekspor tidak memuatnya. Sel kosong berarti tidak ada perubahan: baris tanpa sel satuan tidak menyentuh satuan; baris yang mengisi satuan harus lengkap (satuan dasar, nama, faktor, harga) atau ditolak dengan kolom yang salah disebut. Pada mode "perbarui yang ada", satuan dicocokkan menurut nama (tanpa beda huruf besar): yang cocok diubah faktor dan harganya, yang baru ditambah, yang tidak ada di berkas dibiarkan. Harga grosir (tingkat), barcode satuan dan harga outlet tidak disentuh berkas. Ekspor lalu impor ulang berkas yang sama tidak mengubah apa pun.
3. **Harga per outlet.** Satuan tambahan boleh punya harga lain di satu outlet (`units_outlet_prices`; migrasi 0068). Lembar satuan menampilkan satu isian per outlet bila usaha punya dua outlet atau lebih; isian kosong berarti outlet memakai harga satuan. Perangkat sebuah outlet menerima harga outlet itu pada entitas `variant_units`, dan pemeriksaan harga di server memakai harga yang sama (harga lain ditandai `price_unverified`). `PUT` yang tidak menyertakan `outlet_prices` membiarkan harga outlet yang ada; daftar (boleh kosong) menggantinya.
- Stok dalam satuan dasar yang pecahan (gram dari kg) didukung lewat faktor kecil; stok minimal tetap bilangan bulat satuan dasar sesuai spec stok.

## Data demo

5 barang bersatuan, dua di antaranya dengan harga grosir:

| Barang | Satuan dasar | Satuan lain | Grosir |
|---|---|---|---|
| Mie Instan Goreng | pcs (Rp3.500) | dus = 40 pcs (Rp135.000) | pcs: mulai 12 Rp3.300 |
| Beras Premium | kg (Rp14.000) | karung = 25 kg (Rp340.000) | kg: mulai 5 Rp13.500 |
| Minyak Goreng | liter (Rp18.000) | jeriken = 5 liter (Rp85.000) | - |
| Air Mineral 600 ml | botol (Rp3.000) | dus = 24 botol (Rp60.000) | - |
| Gula Pasir | kg (Rp16.000) | karung = 50 kg (Rp760.000) | - |
