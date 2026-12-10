# Spec: Katalog

| | |
|---|---|
| Kode | `apps/api/internal/core/catalog` |
| Fitur | CORE-08, CORE-09, CORE-10 |
| Rujukan | `docs/architecture/data-model.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Pemilik memasukkan produk secepat mungkin; transaksi lama tidak pernah berubah.

## Invarian

1. Produk baru hanya wajib nama dan harga.
2. Baris pesanan menyimpan salinan nama dan harga; mengubah katalog tidak mengubah transaksi lama.
3. Produk yang pernah terjual diarsipkan, tidak dihapus.

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

## Fitur

### CORE-08 · Katalog: kategori, produk, varian

**Tujuan.** Pemilik bisa memasukkan produk secepat mungkin.

**Aturan bisnis**
1. Produk baru hanya wajib nama dan harga jual. SKU dibuat otomatis jika kosong. Kategori, harga modal, barcode, dan foto opsional.
2. Setiap produk punya minimal satu varian. Produk tanpa varian memakai satu varian bawaan yang tidak ditampilkan di kasir.
3. Harga jual dan harga modal disimpan per varian.
4. Jenis produk: barang (stok dilacak) atau jasa (stok tidak dilacak). Pelacakan stok bisa dimatikan per produk.
5. Produk bisa ditandai bebas pajak.
   Produk juga bisa ditandai "Kena biaya tambahan bertanda" (`fee_flag`) untuk biaya yang dibatasi hanya untuk barang bertanda (PAR-16, `docs/specs/sales.md` CORE-13). Impor dan ekspor berkas produk memuat kolom satuan bila modul Satuan aktif (`docs/specs/modules/retail-units.md`).
6. Produk yang sudah pernah terjual tidak dihapus, hanya diarsipkan. Transaksi lama tetap menampilkan nama dan harga saat terjual.
7. Perubahan katalog dilakukan saat online dan sampai ke perangkat kasir lewat sinkron.
8. Data katalog di perangkat (unduhan awal dan pull) tidak memuat harga pokok (`cost`) varian; harga pokok hanya terbaca lewat API admin.

**Kriteria terima**
- [ ] Produk dengan hanya nama dan harga bisa disimpan dan langsung muncul di kasir setelah sinkron.
- [ ] Mengubah harga tidak mengubah transaksi yang sudah terjadi.
- [ ] Produk yang diarsipkan hilang dari kasir tetapi tetap muncul di laporan periode lama.
- [ ] Mengetik SKU yang sudah dipakai menampilkan peringatan sebelum disimpan.

**API (issue #22).** Kontrak di `docs/architecture/openapi.yaml` (tag `catalog`), kode di `apps/api/internal/core/catalog`.
- Kategori: `GET/POST /v1/categories`, `PATCH /v1/categories/{id}`. Produk: `GET/POST /v1/products`, `GET/PATCH /v1/products/{id}`. Varian: `POST /v1/products/{id}/variants`, `PATCH .../variants/{vid}`.
- Id dibuat klien (UUID). Membaca boleh semua anggota dan perangkat; menulis butuh izin `catalog.manage` (pemilik, manajer) dan hanya lewat admin (online).
- Tidak ada DELETE: `archived: true` mengarsipkan, `archived: false` memulihkan. Varian aktif terakhir dari produk aktif tidak bisa diarsipkan (`last_active_variant`, 422). Produk yang semua variannya diarsipkan tidak bisa dipulihkan dengan kode yang sama; pulihkan satu varian dulu.
- Ubah produk atau varian memakai `If-Match` dari ETag bacaan terakhir; yang sudah berubah ditolak 412. ETag produk ikut berubah saat varian berubah.
- `PATCH` membedakan kolom tidak dikirim (tidak berubah) dari `null` (kosongkan: `category_id`, `cost`, `barcode`).
- SKU dipakai bersama oleh varian aktif dan yang diarsipkan; bentrok memberi `sku_taken` (409). `GET /v1/products?sku=` mencari SKU persis (termasuk yang diarsipkan) untuk peringatan sebelum simpan.
- Sinkron: setiap perubahan menulis `change_log` dengan entity `category` atau `product` (op `upsert`, atau `archive` saat diarsipkan). Produk membawa semua variannya, jadi perubahan varian dicatat sebagai `product`.

### CORE-09 · Opsi tambahan (modifier)

**Tujuan.** Ukuran, level gula, tambahan topping, dan sejenisnya dicatat di setiap pesanan.

**Aturan bisnis**
1. Opsi dikelompokkan dalam grup, misalnya "Level gula". Grup punya batas pilih minimum dan maksimum. Minimum 1 berarti wajib.
2. Setiap opsi punya tambahan harga, boleh nol.
3. Satu grup bisa dipasang ke banyak produk.
4. Nama dan harga opsi disalin ke baris transaksi saat dipilih.

**Kriteria terima**
- [ ] Produk dengan grup wajib tidak bisa masuk keranjang sebelum grup itu dipilih.
- [ ] Total baris sama dengan (harga varian + jumlah harga opsi) × jumlah, dikurangi diskon baris.
- [ ] Opsi tampil di struk dan di riwayat transaksi.

**API (US-023).** Kontrak di `docs/architecture/openapi.yaml` (tag `catalog`).
- Grup: `GET/POST /v1/modifier-groups`, `GET/PATCH /v1/modifier-groups/{id}`. Opsi: `POST /v1/modifier-groups/{id}/options`, `PATCH .../options/{option_id}`. Pasang ke produk: `PUT /v1/products/{id}/modifier-groups` dengan `{"group_ids": [...]}` (urutan = urutan di kasir, `[]` melepas semua, `If-Match` = ETag produk).
- Membaca boleh semua anggota dan perangkat; menulis butuh `catalog.manage`. Id grup dan opsi dibuat klien. Tidak ada DELETE: `archived` untuk grup dan opsi.
- Batas: `0 ≤ min_select ≤ max_select`, `1 ≤ max_select ≤ 50`; paling banyak 50 opsi per grup dan 20 grup per produk; `price_delta` rupiah bulat 0 sampai batas harga. `min_select` tidak boleh melebihi jumlah opsi aktif: membuat grup, mengubah batas, atau mengarsipkan opsi yang melanggarnya ditolak `modifier_min_exceeds_options` (422), supaya produk dengan grup wajib selalu bisa dijual.
- Grup yang diarsipkan hilang dari `modifier_group_ids` semua produknya (dan dari perangkat) sampai dipulihkan. Mengganti grup sebuah produk dengan `PUT` menghapus pasangan lama termasuk pasangan ke grup yang sedang diarsipkan.
- Sinkron: entity `modifier_group` (op `upsert`/`archive`) membawa opsinya, sehingga perubahan opsi dicatat sebagai perubahan grup. Data di perangkat hanya memuat opsi aktif: `{id, name, min_select, max_select, sort, archived, options: [{id, name, price_delta, sort}], updated_at}`. Unduhan awal mengirim grup sebelum produk. Memasang, melepas, mengarsipkan, atau memulihkan grup juga mencatat `product` untuk produk yang memakainya.

### CORE-10 · Impor produk dari Excel

**Tujuan.** Toko dengan ratusan barang tidak mengetik satu per satu.

**Aturan bisnis**
1. Format .xlsx dan .csv dengan templat yang bisa diunduh dari admin.
2. Kolom: nama, varian, harga jual, harga modal, kategori, SKU, barcode, stok awal, lacak stok.
3. Impor diproses di server. Baris yang salah dilaporkan per nomor baris; baris yang benar tetap diimpor hanya jika pengguna memilih "impor yang valid saja".
4. Batas MVP: 5.000 baris per berkas.

**Kriteria terima**
- [ ] Berkas dengan 1.000 baris selesai dalam kurang dari 30 detik.
- [ ] Laporan kesalahan menyebut nomor baris, kolom, dan alasannya.
- [ ] Mengimpor berkas yang sama dua kali tidak membuat produk ganda jika SKU diisi.

**API (US-024).** `POST /v1/products/imports` (multipart: `file`, `mode`, `dry_run`, `on_existing`, `outlet_id`; butuh `catalog.manage`) dan `GET /v1/products/imports/template?format=xlsx|csv`.
- Diproses langsung dalam satu transaksi (bukan di belakang), jawabannya laporan: `committed`, jumlah `created`/`updated`/`skipped`, `errors` (`row`, `column`, `code`, `message`) dan `rows` (`action` per baris). Nomor baris sama dengan nomor baris di Excel; baris 1 adalah judul. Baris kosong dilewati. Lebih dari 5.000 baris ditolak seluruhnya (`import_too_many_rows`); berkas yang tidak terbaca atau tanpa kolom `nama` dan `harga jual` ditolak `import_file_invalid`. Ukuran berkas paling besar 2 MB (batas badan permintaan).
- `mode`: `all_or_nothing` (bawaan) tidak menyimpan apa pun bila ada satu baris salah; `valid_only` ("impor yang valid saja") menyimpan baris yang benar. `dry_run: true` memeriksa dan melaporkan tanpa menyimpan. Setiap impor yang menyimpan dicatat di `product_imports`.
- Judul kolom dibaca tanpa membedakan huruf besar, tanda `*` dan keterangan dalam kurung diabaikan, dan beberapa nama Inggris diterima (`name`, `price`, `cost`, `category`, `stock`). Kolom lain diabaikan. CSV harus UTF-8; pemisah `,`, `;`, atau tab dikenali dari baris judul.
- Harga rupiah bulat: `15000`, `15.000`, `Rp 15.000`, `15,000`, `15000,00`. Sen, tanda minus, atau huruf ditolak (`not_rupiah`), tidak dibulatkan. `lacak stok`: ya/tidak (kosong = ya). `stok awal`: angka ≥ 0, paling banyak 3 desimal.
- Baris dengan `nama` sama (huruf besar diabaikan) adalah satu produk; bila lebih dari satu baris, setiap baris wajib mengisi `varian` yang berbeda. Baris pertama menjadi varian bawaan dan menentukan kategori serta lacak stok produknya. Semua produk impor berjenis barang.
- SKU kosong dibuat otomatis. SKU yang sama dua kali di berkas ditolak pada baris kedua. Baris yang SKU-nya sudah ada dilewati (`on_existing: skip`, bawaan) atau harga jual, harga modal, dan barcodenya diperbarui (`update`; baris tanpa perubahan tetap `skip`). Inilah yang membuat impor ulang tidak membuat produk ganda. Baris baru dari produk yang SKU lainnya sudah ada ditambahkan sebagai varian baru produk itu.
- Kategori dicocokkan dengan nama kategori aktif; yang belum ada dibuat.
- `stok awal` hanya untuk varian yang baru dibuat: ditulis sebagai gerakan `initial` (rujukan `product_import`) di outlet `outlet_id`, atau outlet aktif satu-satunya; bila outlet aktif lebih dari satu dan `outlet_id` kosong, impor ditolak `import_outlet_required`. Stok awal pada produk dengan lacak stok "tidak" ditolak (`stock_untracked`).
- Produk dan kategori baru sampai ke perangkat lewat `change_log` seperti tambah produk biasa.

### Harga per outlet (PKG-01, paket Tumbuh)

Migrasi 0034, tabel `variant_outlet_prices` (usaha, outlet, varian, `price`). Kode: `apps/api/internal/core/catalog/outlet_prices.go` dan `sync.go`.

**Aturan bisnis**
1. Penimpaan itu opsional per varian dan outlet. Tanpa baris, outlet menjual dengan harga varian (`product_variants.price`). Mengubah harga varian mengubah semua outlet yang tidak punya penimpaan.
2. Perangkat hanya menerima harga efektif outletnya: unduhan awal dan pull entitas `product` memakai penimpaan outlet perangkat bila ada, kalau tidak harga varian. Bentuk JSON tidak berubah (`variants[].price`), dan harga outlet lain tidak pernah dikirim ke perangkat.
3. Menetapkan atau menghapus penimpaan menulis `change_log` dengan `outlet_id` outlet itu saja, sehingga hanya perangkat outlet itu yang menarik produknya lagi. Mengubah harga varian tetap menulis `change_log` tanpa outlet (semua perangkat menarik ulang, masing-masing mendapat harga outletnya).
4. Hitungan uang tidak berubah: harga satuan baris adalah masukan `sales/money`, dan tablet mengirim harga yang ia unduh. Laporan memakai harga terjual (`order_lines`), bukan penimpaan sekarang. Pesanan lama tidak berubah (aturan 2 CORE-08 di atas). Karena itu tidak ada vektor uang baru.
5. Harga rupiah bulat 0 sampai batas harga (422 `out_of_range`). Cakupan outlet berlaku: outlet di luar cakupan 403 `outlet_out_of_scope`, outlet tak dikenal, diarsipkan, atau milik usaha lain 404.
6. Perubahan dicatat di log audit: `catalog.outlet_price_set` dan `catalog.outlet_price_cleared`. Menghapus penimpaan yang tidak ada tidak menulis apa pun.

**API.** `GET /v1/products/{product_id}/outlet-prices`, `PUT /v1/products/{product_id}/variants/{variant_id}/outlet-prices/{outlet_id}` `{price}`, `DELETE` pada alamat yang sama (204). Izin `catalog.manage`. Admin web: halaman Produk memperlihatkan kolom harga per outlet dan tombol "Atur harga outlet" hanya bila usaha punya lebih dari satu outlet aktif. Import produk (CORE-10) tidak mengisi harga outlet (asumsi, `docs/PROJECT.md`).


### PAR-05 · Ekspor, impor edit, dan aksi massal produk

Pemilik mengekspor semua produk, mengeditnya di Excel, mengimpornya kembali, atau memilih banyak produk dan mengubahnya sekaligus. Tanpa migrasi. Tidak ada yang dihapus.

**Ekspor.** `GET /v1/products/export?format=xlsx|csv&include_archived` (izin `catalog.manage`, yang juga melihat modal). Satu baris per varian, kolom: `id` (ID varian), `nama`, `varian`, `harga jual`, `harga modal`, `kategori`, `sku`, `barcode`, `lacak stok`, `min stok`, `status` (`aktif` atau `arsip`; arsip bila produk atau varian diarsipkan). `stok awal` tidak diekspor: stok sekarang ada di Stok, dan stok awal hanya berlaku untuk varian baru.

**Impor edit** (`POST /v1/products/imports` dengan `on_existing: update_all`). Baris dicocokkan ke varian lewat kolom `id` atau `sku` (`id` menang; `sku` yang berbeda dari milik id itu ditolak `sku_mismatch`; id tidak dikenal `not_found`, tidak pernah membuat produk baru). Baris tanpa id dan SKU baru tetap dibuat seperti impor biasa. Yang diperbarui: nama, kategori (dibuat bila belum ada), harga jual, harga modal, barcode, `min stok`, dan `status`. Aturan:
- Sel kosong berarti "biarkan" (modal, barcode, kategori, min stok), jadi berkas hanya bisa mengisi nilai, tidak mengosongkannya. Nama varian tidak diubah impor.
- Nama dan kategori milik produk: baris-baris satu produk harus sepakat (`name_conflict`, `category_conflict`). `min stok` pada produk tanpa lacak stok ditolak `stock_untracked`.
- Status dibaca per produk: bila semua varian aktif ditandai `arsip`, produk diarsipkan (varian tidak diubah); bila tidak, produk aktif dan tiap varian mengikuti barisnya. Memulihkan produk butuh paling sedikit satu varian aktif (`last_active_variant`).
- Baris yang tidak mengubah apa pun `skip`: ekspor lalu impor ulang tanpa edit menghasilkan nol perubahan dan tidak menyimpan apa pun.
- Tiap perubahan harga menulis audit `product.price_changed` (`old`, `new`, `source: import`, `import_id`) per varian, dan satu `product.import_applied` per impor. Produk yang berubah masuk `change_log` (`archive` bila diarsipkan) supaya tablet menerimanya.

**Aksi massal.** `POST /v1/products/bulk` `{ids, action, payload}`, `action` salah satu `archive`, `restore`, `set_category` (`category_id` atau null), `price_adjust` (`mode` `percent` persen bulat atau `amount` rupiah bertanda, `value`; dibulatkan setengah menjauhi nol; hasil negatif atau melebihi batas ditolak per produk `invalid_price`), `set_min_stock` (`min_stock` atau null; hanya produk berlacak stok). Paling banyak 500 id (`bulk_too_many`), dalam satu transaksi; hasil per id: `changed`, `unchanged`, atau `error` dengan kode (`not_found`, `last_active_variant`, `invalid_price`, `stock_untracked`). Audit `product.bulk_<aksi>` satu per panggilan, dan `product.price_changed` per varian untuk `price_adjust`. Tanpa `If-Match`.

**Admin web.** `/admin/produk/massal` (ekspor, tautan Impor hasil edit ke `/admin/produk/impor?edit=1`, tabel pilih banyak dan bilah aksi), tautan "Ubah massal" dari halaman Produk.

**Bukti tes.** `apps/api/cmd/api/par05_products_http_integration_test.go`: ekspor lalu impor ulang nol perubahan; edit harga menghasilkan pembaruan dan audit; 500 produk diubah harganya dalam kurang dari 5 detik; tidak ada produk terhapus.

#### Data demo (untuk PAR-25)

Satu produk dengan dua varian (Kopi Susu: Reguler 18.000 modal 7.000 min stok 5, Large 22.000), satu produk diarsipkan, satu produk dengan kategori dan barcode. Berkas contoh hasil ekspor yang diedit (satu harga naik, satu produk diarsipkan, satu min stok): `docs/demo/produk-ekspor-diedit.csv`, diimpor dengan "Impor hasil edit".

## Foto produk (PAR-01)

Produk punya foto opsional: `products.image_file_id` menunjuk berkas jenis `product_image` milik usaha yang sama (kunci asing gabungan dan pemicu yang memeriksa jenis dan status aktif; pelanggaran menjadi 422 `validation_failed` pada kolom `image_file_id`). Dipasang dan dilepas lewat `PATCH /v1/products/{id}` (`image_file_id`, null melepas) dengan izin `catalog.manage`; perubahan menggeser `updated_at` dan menulis `change_log` produk seperti perubahan lain. `GET /v1/products` dan data sinkron membawa `image_file_id`; gambarnya diambil lewat `GET /v1/files/{id}/thumb`. Produk tanpa foto tampil persis seperti sebelumnya di admin dan di tile kasir; tile hanya menambah thumbnail kecil bila foto ada dan tidak menambah ketukan. Aturan unggah, ukuran, kuota dan penyimpanan: `docs/specs/platform.md` "Penyimpanan berkas".

## Barcode dan label (PAR-15)

Tanpa migrasi dan tanpa endpoint baru: barcode sudah menjadi kolom varian (`barcode`, CORE-08). Semua pembuatan gambar terjadi di klien admin.

**Format.** Fungsi murni di `packages/ui/barcode` (tanpa dependensi; QR memakai pembuat matriks struk `packages/ui/print/qr.ts`, mode byte, koreksi M, sampai versi 10):
- **EAN-13**: 12 angka + angka periksa (bobot 3 dan 1 dari kanan; jumlah ditambah angka periksa habis dibagi 10). Pola kiri L atau G menurut angka pertama, kanan R, 95 modul. Nilai yang angka periksanya salah ditolak (`bad_check`), bukan diperbaiki diam-diam.
- **EAN-8**: 7 angka + angka periksa, 67 modul.
- **Code 128**: kumpulan B untuk ASCII 32 sampai 126; seluruh nilai yang hanya angka dan berpanjang genap memakai kumpulan C (dua angka satu simbol). Simbol periksa = (nilai awal + jumlah nilai simbol x posisi) mod 103. Panjang gambar = 11 modul x (awal + data + periksa) + 13 modul penutup. Paling banyak 40 karakter. Nilai di luar ASCII 32 sampai 126 ditolak.
- **QR**: isi teks apa pun yang muat versi 10.
- "Otomatis" memilih EAN-13 atau EAN-8 bila isi barcode angka dengan angka periksa benar, selain itu Code 128.

**Barcode internal.** Tombol "Buatkan barcode internal" pada varian tanpa barcode membuat EAN-13 berawalan 2 (awalan yang disediakan GS1 untuk pemakaian di toko) dengan 11 angka acak dan angka periksa. Keunikan per usaha diperiksa lewat pencarian `GET /v1/products?q=<kode>&include_archived=true` (sama dengan peringatan SKU): kode yang sudah dipakai sebagai barcode atau SKU varian mana pun dilewati, sampai 5 percobaan (`barcode_unavailable` bila semuanya terpakai). Server tidak memaksa keunikan barcode, jadi balapan sangat jarang dua pengguna memilih kode yang sama; akibatnya hanya pencarian kasir menemukan dua varian. Kode disimpan dengan `PATCH` varian (dengan ETag produk).

**Halaman `/admin/produk/label`** (izin `catalog.manage`, tautan "Cetak label" di halaman Produk):
- Pilih produk (semua varian aktifnya masuk daftar) atau hapus varian dari daftar; jumlah salinan per varian (bilangan bulat 1 sampai 500; satu kali cetak paling banyak 500 label).
- Ukuran kertas bawaan: gulungan 58 mm (label 58 x 30 mm, satu per halaman), stiker 33 x 15 mm (satu per halaman), A4 3 x 8 (24 label 70 x 37,125 mm per halaman).
- Isi label: nama, harga, barcode (dicentang bebas). Isi barcode = barcode varian, atau SKU bila barcode kosong. Jenis barcode: otomatis atau dipaksa satu jenis; nilai yang tidak cocok dengan jenis paksaan ditandai di daftar dan tercetak sebagai kotak teks bertanda, bukan batang.
- Cetak lewat dialog cetak peramban: dokumen HTML berukuran `@page` templat dicetak dari bingkai tersembunyi (CSS halaman admin tidak ikut). Pengguna mematikan header dan footer dan memakai skala 100%.
- Unduh PNG per varian (gambar SVG digambar ulang ke kanvas, 6 piksel per modul).

**Pembuat varian dua atribut.** Di sheet produk admin (hanya saat mengubah produk yang sudah ada), "Buat dari dua atribut": dua daftar nilai (pisah koma, titik koma, atau baris baru; nilai kembar tanpa memandang huruf besar diabaikan), harga jual dan modal opsional untuk semua, awalan SKU opsional. Hasilnya satu baris varian baru per pasangan, bernama "Merah / S" (urutan: tiap nilai kedua di bawah nilai pertama), ditambahkan ke daftar baris sheet dan baru dibuat saat Simpan, dengan panggilan `POST /products/{id}/variants` yang sama dengan varian buatan tangan. Aturan: paling banyak 100 kombinasi (`too_many`); nama yang sudah ada di produk ditolak; awalan SKU memberi `AWALAN-1`, `AWALAN-2`, melompati SKU yang sudah dipakai baris lain di sheet, dan tanpa awalan SKU dikosongkan agar server membuatnya unik; SKU yang bentrok dengan produk lain ditolak server (`sku_taken`) dan ditampilkan pada barisnya. Varian bawaan produk tetap ada (arsipkan bila tidak dipakai). Model varian tidak berubah (CORE-08).

**Bukti tes.** `packages/ui/barcode/barcode.test.ts` (angka periksa EAN-13 dan EAN-8 pada contoh bertanda, modul EAN, tabel Code 128 lengkap, simbol periksa `PJJ123C`, panjang modul, penolakan karakter); `apps/web/src/lib/labels/*.test.ts` (templat, salinan, batas, kode internal dengan API tiruan, HTML cetak); `apps/web/src/lib/catalog/variant-generator.test.ts` (3 x 3 = 9, batas 100, SKU unik).

#### Data demo (untuk PAR-25)

Sepuluh produk berbarcode: delapan dengan EAN-13 valid (angka periksa dihitung, misalnya `5901234123457`, `4006381333931`), satu dengan EAN-8 `96385074`, satu dengan barcode internal berawalan 2; dua produk lain tanpa barcode untuk mencoba "Buatkan barcode internal". Satu produk bervarian 3 x 3, misalnya Kaos dengan Warna Merah, Biru, Hijau dan Ukuran S, M, L (sembilan varian, harga 50.000, modal 30.000).
