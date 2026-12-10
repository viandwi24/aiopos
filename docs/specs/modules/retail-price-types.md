# Spec modul: Tipe pelanggan dan harga (`retail.price_types`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/pricetypes` (API publik di `pricetypes/api`); kasir `apps/pos/src/lib/modules/pricetypes`; admin `apps/web/src/lib/pricetypes` |
| Fitur | PAR-07 (`docs/plans/active/parity-kasirpintar.md`) |
| Kunci modul | `retail.price_types`, nama "Tipe pelanggan dan harga", mati bawaan |
| Migrasi | `db/migrations/0048_price_types.sql` |
| Rujukan | `docs/architecture/module-system.md`, `docs/specs/customers.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik membuat tipe pelanggan (Umum, Reseller, Grosir, Member) dan menetapkan harga per tipe pada produk. Pelanggan punya satu tipe. Saat pelanggan dipilih di keranjang, harga baris mengikuti tipenya. Tanpa pelanggan, tanpa tipe, atau tanpa harga tipe untuk produk itu: harga biasa.

## Aturan

1. **Uang tidak disentuh.** Harga tipe hanya menjadi `unit_price` baris (masukan `computeOrder`); tidak ada vektor uang baru.
2. **Prioritas harga: harga tipe, lalu harga outlet (PKG-01), lalu harga varian.** Dicatat sebagai asumsi di `docs/PROJECT.md`.
3. Harga tipe menggantikan harga varian, bukan diskon. Berlaku untuk satuan dasar saja (harga per tipe per satuan tambahan adalah batas v1; baris `retail.units` dengan faktor selain 1 tidak diperiksa server).
4. Satu pelanggan satu tipe. Tipe tidak dihapus, hanya diarsipkan; nama unik di antara tipe aktif tanpa membedakan huruf besar kecil; paling banyak 20 tipe aktif. Tipe diarsipkan: pelanggannya kembali ke harga biasa.
5. Tipe diambil saat pelanggan dipasang di keranjang dan tetap sampai pelanggan diganti. Mengganti pelanggan menghitung ulang baris yang belum disimpan (lewat `reprice` kasir); mengganti ke pelanggan tanpa tipe mengembalikan harga biasa. Pemilik mengubah tipe pelanggan di tengah transaksi tidak mengubah baris. Baris tagihan terbuka yang sudah tersimpan dan baris yang sudah dibayar tidak berubah.
6. **Kasir tanpa langkah tambahan.** Kepala keranjang (slot `cashier.order_header`) menampilkan satu chip "Harga <tipe>" hanya bila pelanggan punya tipe. Modul mati: potongan kode tidak dimuat dan kait harga tidak terpasang.
7. **Penanda penjualan.** Perangkat menulis mutasi `retail.price_types.tag` (`order_id`, `type_id`) tepat setelah `order.complete` dalam transaksi lokal yang sama. Server menyimpan satu baris `pricetypes_order_tags` per pesanan (append-only, nama tipe saat itu, hasil periksa). Pesanan tidak diubah (ADR-0007), jadi penanda ini ada di tabel modul, bukan di `orders.ext`: inti tidak punya kait `ext` untuk modul dan pesanan tidak diperbarui di tempat.
8. **Verifikasi harga di server.** Setiap baris aktif satuan dasar yang variannya punya harga untuk tipe harus berharga persis itu. Selisih atau tipe pada pesanan tanpa pelanggan: hasil `needs_review` dengan kode `price_unverified` (tampil di "Perlu ditinjau"); penjualan tetap tersimpan. Baris tanpa harga tipe tidak diperiksa. Ditolak: `unknown_order` (pesanan belum di server), `unknown_type`, `module_inactive`, `invalid_payload`. Kirim ulang atau perangkat kedua: tanda pertama berlaku.

## Data

`pricetypes_types`, `pricetypes_variant_prices` (mengosongkan harga mengarsipkan baris supaya tablet tahu), `pricetypes_customer_types` (tipe pelanggan; **bukan** kolom `customers.type_id`: modul tidak menulis tabel inti dan inti tidak membacanya; menyimpang dari rencana PAR-07 dengan sengaja), `pricetypes_order_tags`. Semua dengan `business_id` dan RLS. Entitas sinkron: `price_type`, `price_type_price`, `price_type_customer` (id = id pelanggan; tanpa tipe datang `type_id` null). Kasir: tabel lokal `price_types`, `price_type_prices`, `price_type_customers`.

## API admin (`/v1/price-types/*`, tag `price-types`)

Tipe dan harga: izin `catalog.manage`. Tipe pelanggan: `customer.manage`. Modul mati: 409 `module_not_active`. Daftar dan buat/ubah tipe; matriks harga (`GET /prices`, `PUT /prices`); ekspor matriks (kolom `SKU`, `Produk`, `Varian`, `Harga normal`, `harga:<tipe>`) yang juga templat impor; impor harga (`/prices/imports`: sel kosong tidak mengubah, `-` mengosongkan, satu baris salah membatalkan semua, `dry_run`); tipe beberapa pelanggan; set tipe satu pelanggan; impor tipe pelanggan (`/customers/imports`: kolom `nomor HP` atau `nama`, dan `tipe`; tidak membuat pelanggan). Impor tipe pelanggan berdiri sendiri, bukan kait di impor pelanggan inti, supaya internal `core/customers` tidak tersentuh.

## Admin web

`/admin/tipe-harga`: tab Tipe (tambah, ubah nama, arsipkan), tab Harga (matriks dengan sel yang bisa diedit, unduh dan impor Excel), tab Pelanggan (impor tipe, tetapkan tipe per pelanggan lewat pencarian di daftar pelanggan inti).

## Batas v1

Harga per tipe hanya satuan dasar; tipe tidak berlaku untuk saluran online (kait harga modul lain: yang terdaftar lebih dulu menang); impor pelanggan inti tidak punya kolom `tipe`.

## Data demo

3 tipe (Umum, Reseller, Grosir), harga tipe untuk 10 produk (Reseller sekitar 10% di bawah harga normal, Grosir sekitar 15%), 6 pelanggan bertipe (2 Reseller, 2 Grosir, 1 Umum, 1 tanpa tipe).
