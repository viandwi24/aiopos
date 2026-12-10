# Spec: Stok

| | |
|---|---|
| Kode | `apps/api/internal/core/stock` |
| Fitur | CORE-28, CORE-29 |
| Rujukan | `docs/decisions/0008-stock-as-ledger.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Stok benar walaupun dua perangkat menjual barang yang sama saat offline.

## Invarian

1. Stok adalah jumlah gerakan; gerakan hanya bertambah (ADR-0008).
2. Penjualan tidak diblokir oleh stok kurang.
3. Satu baris sumber (baris pesanan untuk jual atau batal, baris refund, varian dalam satu opname) menghasilkan paling banyak satu gerakan, berapa kali pun kejadiannya dikirim ulang.

## Gotcha

- Gerakan dari penjualan ditulis oleh pelanggan kejadian `stock/ledger`, bukan oleh `core/sales`. Tes yang memeriksa stok setelah `order.complete` harus menjalankan dispatcher dulu (`settle` di `apps/api/cmd/api`).
- `created_at` gerakan adalah waktu kejadian (lunas, refund, mulai opname), bukan waktu server mencatat (`recorded_at`). Opname menghitung selisih dari `created_at`, jadi penjualan offline yang terlambat sinkron tetap masuk hitungan yang benar.

## Cara kerja

Kode: `apps/api/internal/core/stock` (gerakan di `ledger.go`, reaksi kejadian di `events.go`, admin di `service.go` dan `counts.go`, mutasi di `sync.go`). Migrasi 0021. Tabel `stock_movements`, `stock_balances`, `stock_counts`, `stock_count_lines` (sejak 0001).

- **Buku gerakan.** Setiap gerakan menyimpan `qty_delta` (desimal 3 angka, teks di API, tidak pernah pecahan biner), `reason` (`sale`, `void`, `refund`, `adjustment_in`, `adjustment_out`, `opname`, `initial`, `opname_late_sync`, dan dari modul: `marketplace_sale`, `marketplace_return`, `unit_sale`, `unit_return`, `purchase_return`, `bundle_sale`, `bundle_return`), `adjust_reason` untuk penyesuaian, rujukan (`ref_type` = `order`, `refund`, `adjustment`, `stock_count`, `product_import`; `ref_id`; `ref_line_id`), pelaku (`created_by`), perangkat, catatan, `created_at`, `recorded_at`. `stock_balances` ditambah dalam transaksi yang sama dengan gerakan. Gerakan tidak bisa diubah atau dihapus (trigger sejak 0002).
- **Kejadian yang dibaca** (satu pelanggan inti `stock/ledger`, selalu aktif, urutan per usaha dijaga dispatcher): `order.paid` → satu gerakan `sale` (minus) per baris aktif yang produknya `track_stock`, ke outlet pesanan; `order.voided` / `order.line_voided` → gerakan `void` (plus) untuk baris batal yang pernah mengurangi stok; `refund.created` dengan `restock` benar → gerakan `refund` (plus) per baris refund yang penjualannya mengurangi stok, ke outlet penjualan. Id gerakan diturunkan dari sumbernya dan indeks unik `(business_id, reason, ref_line_id)` menolak gerakan kedua.
- **Opname dan sinkron terlambat** (migrasi 0024; diputuskan, menunggu konfirmasi user, lihat `docs/PROJECT.md`). Penjualan, batal, atau refund yang terjadi (waktu perangkat) sebelum opname dimulai tetapi baru tiba di server setelah opname itu selesai tidak ada di saldo sistem opname, padahal rak yang dihitung sudah mencerminkannya; tanpa koreksi barangnya terkurangi dua kali. Saat pelanggan `stock/ledger` mencatat gerakan seperti itu, ia juga mencatat gerakan `opname_late_sync` dengan jumlah lawannya, bertanggal waktu mulai opname, `ref_type` `stock_count`, `ref_id` opname, `ref_line_id` = id gerakan yang terlambat, dan catatan yang menjelaskannya. Opname yang dipakai: opname `completed` paling awal di outlet itu yang menghitung varian itu dan dimulai pada atau sesudah waktu gerakan. Satu koreksi per gerakan (indeks unik alasan + `ref_line_id`), berapa kali pun kejadiannya dikirim ulang. Gerakan aslinya tetap ada; keduanya tampil di riwayat. Supaya tidak ada celah dengan opname yang sedang diselesaikan, gerakan penjualan mengunci (`FOR SHARE`) opname outlet itu yang dimulai sesudahnya sebelum menulis, dan menyelesaikan opname mengunci opname itu (`FOR UPDATE`) sebelum membaca buku. Penyesuaian dari perangkat (`stock.adjust`) belum mendapat koreksi ini.
- **Kejadian yang diterbitkan:** `stock.movement_recorded` untuk setiap gerakan baru (`movement_id`, `variant_id`, `qty_delta`, `reason`, `on_hand`), dan `stock.low` saat gerakan itu membuat saldo turun melewati `min_stock` atau di bawah nol (`variant_id`, `on_hand`, `min_stock`, `negative`), sekali per penyeberangan, bukan setiap gerakan di bawahnya.
- **Gerakan marketplace** (modul Marketplace, migrasi 0039, `docs/specs/modules/sales-marketplace.md`). Lewat API publik `stock/api` (`ExternalSaleRecorder`, implementasi `marketplace.go`) modul menulis `marketplace_sale` (minus, pesanan marketplace) dan `marketplace_return` (plus, pembatalannya) dalam transaksinya sendiri, `ref_type` `marketplace_order`, `ref_id` pesanan modul, `ref_line_id` id baris pesanan modul (indeks unik alasan + `ref_line_id` menolak yang kedua). Varian yang tidak dilacak, diarsipkan, atau tidak ada dilewati (pesanan marketplace tidak pernah ditolak karena stok; stok boleh minus). Gerakan ini lewat jalur yang sama dengan penjualan kasir, jadi aturan opname dan sinkron terlambat berlaku juga.
- **Admin** (`docs/architecture/openapi.yaml`, tag `stock`): `GET /stock/levels`, `GET /stock/movements` (izin `stock.adjust` atau `report.view`), `POST /stock/adjustments`, `PUT /stock/variants/{variant_id}/min-stock`, `GET|POST /stock/counts`, `GET /stock/counts/{id}`, `PUT /stock/counts/{id}/lines`, `POST /stock/counts/{id}/finish`, `POST /stock/counts/{id}/cancel` (izin `stock.adjust`). Cakupan outlet berlaku (outlet di luar cakupan 403, opname di luar cakupan 404). Penyesuaian, batas minimum, mulai/selesai/batal opname ditulis ke log audit (aksi stock.adjusted, stock.min_stock_set, stock.count_started, stock.count_finished, stock.count_cancelled). `GET /stock/levels` membawa `category_id` produk per baris dan menyaring dengan `category_id`; `GET /stock/movements` mencari dengan `q` (bagian nama produk, varian, atau SKU, tanpa beda huruf besar kecil).
- **Pemeriksaan saldo harian (ADR-0008).** Job pemeriksaan saldo (`stock.BalanceCheckJob`, proses API, setiap 24 jam dan sekali saat mulai) membandingkan `stock_balances.on_hand` dengan jumlah `stock_movements.qty_delta` per outlet dan varian di setiap usaha (daftar usaha hanya berupa id dari fungsi `scan_business_ids()` (SECURITY DEFINER milik pemilik tabel), migrasi 0025, `docs/architecture/multitenancy.md` bagian 3; pemeriksaan tiap usaha di `tenant.Tx`). Bila berbeda: satu baris log server tingkat error dan satu entri audit `stock.balance_mismatch` per usaha per putaran (jumlah pasangan dan paling banyak 20 contoh `{outlet_id, variant_id, on_hand, movements_total}`). Job tidak memperbaiki saldo: selisih berarti bug atau perubahan di luar buku gerakan dan harus diperiksa orang.
- **Perangkat:** mutasi `stock.adjust` `{ id, variant_id, qty_delta, reason, note?, created_at? }` (skema `StockAdjustPayload`) di outlet perangkat. Butuh izin `stock.adjust` dari pelaku atau persetujuan di amplop (`target_id` = id gerakan). Ditolak: `invalid_payload`, `unknown_actor`, `unknown_variant`, `variant_not_tracked`, `movement_id_taken`, kode persetujuan. Perlu ditinjau: `actor_disabled`, `actor_outlet`, `approver_changed`. Id yang sama dikirim ulang lewat mutasi lain dijawab `applied` tanpa gerakan kedua.
- **Tablet belum menerima stok.** Tidak ada entitas stok di pull; layar kasir tidak menampilkan sisa stok (spec tidak memintanya). Lihat `docs/PROJECT.md`.

## Fitur

### CORE-28 · Stok dasar

**Aturan bisnis**
1. Stok disimpan sebagai riwayat gerakan, bukan angka yang ditimpa. Stok saat ini adalah jumlah semua gerakan.
2. Penjualan mengurangi stok saat pesanan lunas. Batal dan refund dengan pilihan kembalikan ke stok menambahnya kembali.
3. Penjualan tidak diblokir jika stok tidak cukup. Stok boleh minus, ditandai, dan muncul di beranda pemilik.
4. Batas stok minimum per varian. Stok di bawah batas muncul sebagai peringatan.
5. Setiap gerakan mencatat alasan, pelaku, dan rujukan (pesanan, refund, penyesuaian).
6. Hanya produk dengan lacak stok (`track_stock`, bawaan benar untuk barang dan salah untuk jasa) yang punya gerakan. Mematikan lacak stok tidak menghapus riwayat; penjualan berikutnya tidak bergerak.
7. Stok per outlet: penjualan mengurangi outlet pesanannya, refund mengembalikan ke outlet penjualan.
8. Peringatan (beranda pemilik `low_stock`, `GET /stock/levels?alerts_only=true`): saldo di bawah nol, atau saldo di bawah atau sama dengan `min_stock`. Varian tanpa `min_stock` hanya muncul saat minus (`min_stock` dibaca 0 di beranda).

**Kriteria terima**
- [x] Riwayat stok per varian menampilkan setiap gerakan dengan pelaku dan rujukan.
- [x] Penjualan offline di dua perangkat menghasilkan stok yang benar setelah sinkron (setiap penjualan satu gerakan, dijumlahkan; tidak ada angka yang ditimpa).

### CORE-29 · Penyesuaian dan stock opname

**Aturan bisnis**
1. Penyesuaian: tambah atau kurang dengan alasan (barang masuk, rusak, hilang, koreksi). Kode: `received` hanya menambah, `damaged` dan `lost` hanya mengurangi, `correction` keduanya.
2. Opname: pengguna memasukkan jumlah fisik; sistem mencatat gerakan selisihnya. Opname mencatat waktu mulai; penjualan setelah waktu itu tidak dihitung dalam selisih.
3. Satu opname `draft` per outlet. Selisih = jumlah fisik − saldo menurut gerakan dengan `created_at` sampai waktu mulai; gerakan opname bertanggal waktu mulai, sehingga saldo akhir = jumlah fisik + gerakan sesudah mulai. Gerakan bertanggal sebelum mulai yang baru tiba setelah opname selesai dibatalkan dengan gerakan `opname_late_sync` (bagian "Opname dan sinkron terlambat"). Varian yang tidak dihitung tidak bergerak. Opname dibatalkan tidak menulis gerakan; opname tidak pernah dihapus.

**Kriteria terima**
- [x] Opname yang menghasilkan selisih membuat satu gerakan per varian dengan alasan `opname`.

### Transfer stok antar outlet (PKG-01, paket Tumbuh)

Migrasi 0034: `stock_transfers`, `stock_transfer_lines`, `stock_transfer_receipts`. Kode: `apps/api/internal/core/stock/transfers.go`. Alasan gerakan `transfer_out` dan `transfer_in` sudah ada di buku sejak 0001; `ref_type` `transfer`, `ref_id` = transfer.

**Aturan bisnis**
1. Transfer adalah dokumen: `draft` (baris boleh diganti) → `sent` → `received`, atau `cancelled` dari draf. Nomor `TRF-00001` urut per usaha. Dokumen tidak pernah dihapus; penerimaan tidak pernah diubah (trigger). Jumlah stok yang sebenarnya tetap hanya di buku gerakan (ADR-0008).
2. **Kirim** menulis satu gerakan `transfer_out` (minus) per baris di outlet asal, dalam satu transaksi dengan perubahan status. Pengiriman tidak diblokir oleh stok kurang: stok boleh minus dan tampil sebagai peringatan, seperti penjualan (invarian 2). Kirim ulang transfer yang sudah terkirim menjawab dokumennya tanpa menulis apa pun.
3. **Terima** menulis satu gerakan `transfer_in` (plus) per baris yang diterima di outlet tujuan. Boleh sebagian dan boleh berkali-kali: setiap permintaan membawa `receipt_id` (UUIDv7 dari klien) dan jumlah yang diterima sekarang. Transfer menjadi `received` bila semua baris lengkap, atau saat penerima menutup dengan `close_short` (sisa dianggap hilang di jalan: sudah keluar dari asal, tidak masuk ke mana pun, tampil sebagai `short_qty`; tidak ada gerakan ketiga, kekurangan itu bukan stok di outlet mana pun). Jumlah melebihi yang dikirim ditolak (422 `receive_exceeds_sent`).
4. **Idempoten.** Id gerakan diturunkan dari sumbernya (transfer + varian untuk keluar, penerimaan + varian untuk masuk) dan indeks `stock_movements_source_line` menolak gerakan kedua; `receipt_id` yang sama menjawab dokumen apa adanya. Membuat transfer dengan id yang sama dan isi sama menjawab dokumen yang sama; isi lain 409 `transfer_id_taken`.
5. **Batal** hanya dari draf (tidak ada gerakan untuk dibalik). Yang sudah terkirim tidak bisa dibatalkan (409 `transfer_not_cancellable`): terima, atau tutup dengan `close_short`. Selisih yang sudah terjadi dikoreksi dengan penyesuaian atau opname.
6. Hanya varian yang dilacak stoknya; outlet asal dan tujuan berbeda (422 `transfer_same_outlet`), aktif (`outlet_archived` bila diarsipkan sebelum kirim atau terima), dan milik usaha yang sama. Paling banyak 500 baris.
7. Cakupan outlet: transfer terlihat bila outlet asal atau tujuannya dalam cakupan; membuat, mengganti baris, mengirim, dan membatalkan butuh outlet asal dalam cakupan, menerima butuh outlet tujuan (403 `outlet_out_of_scope`; di luar keduanya 404). Izin `stock.transfer` (pemilik, manajer); membaca juga untuk `report.view`.
8. Audit: `stock.transfer_created`, `stock.transfer_updated`, `stock.transfer_sent`, `stock.transfer_received`, `stock.transfer_cancelled`. Riwayat gerakan menampilkan nomor transfer sebagai rujukan.
9. Kasir tidak menerima transfer (bukan bagian PKG-01); transfer hanya di admin web.

**API** (tag `stock`): `GET|POST /v1/stock/transfers`, `GET /v1/stock/transfers/{id}`, `PUT .../lines`, `POST .../send`, `POST .../receive`, `POST .../cancel`.

**Kriteria terima**
- [x] Untuk setiap varian: jumlah `transfer_out` = jumlah `transfer_in` + `short_qty`; saldo setiap outlet = jumlah gerakannya (`cmd/api/multi_outlet_integration_test.go`).
- [x] Kirim dua kali, terima dengan `receipt_id` sama dua kali, dan buat dengan id sama dua kali tidak menulis gerakan kedua.


### PAR-05 · Impor stok dari Excel

`POST /v1/stock/imports` (multipart: `file`, `outlet_id`, `mode` `all_or_nothing`|`valid_only`, `dry_run`; izin `stock.adjust`, outlet harus dalam cakupan) dan `GET /v1/stock/imports/template`. Satu outlet per berkas, maksimal 5.000 baris dan 2 MB, diproses dalam satu transaksi. Kolom: `sku` (atau `barcode` bila SKU kosong), `jumlah fisik` atau `selisih` (tepat satu per baris), `catatan`.
- `jumlah fisik` = hasil hitung rak: gerakan = jumlah itu dikurangi stok sistem saat impor disimpan. `selisih` = gerakan itu sendiri (boleh negatif). Baris yang selisihnya nol `skip`. Baris saldo varian yang dipakai dikunci (`for update`) sebelum stok sistem dibaca, jadi penjualan yang masuk bersamaan tidak membuat hasil berbeda dari hitungan fisik. Berkas dengan baris `selisih` yang sama persis (sha256) untuk outlet yang sama ditolak 409 dalam 10 menit setelah impor sebelumnya (klik ganda, retry); berkas `jumlah fisik` tidak dibatasi karena hasilnya sama bila diulang.
- Setiap varian yang berbeda mendapat satu gerakan baru `adjustment_in` atau `adjustment_out` (alasan penyesuaian `correction`, `ref_type` `stock_import`, `ref_id` = `import_id`, catatan baris atau "Impor stok"). Tidak ada gerakan yang diubah atau dihapus (ADR-0007); stok rendah dan negatif diumumkan seperti penyesuaian biasa.
- Baris salah dilaporkan per nomor baris: `not_found`, `ambiguous_barcode`, `archived`, `variant_not_tracked`, `duplicate_in_file`, `ambiguous`, `required`, `invalid`. `all_or_nothing` tidak menulis apa pun bila ada baris salah; `dry_run` melaporkan sebelum, selisih, sesudah tanpa menulis. Satu audit `stocks.imported` per impor.
- Admin web: `/admin/stok/impor` (tab Impor di bagian Stok).

#### Data demo (untuk PAR-25)

Berkas stok contoh dengan dua baris (satu `jumlah fisik`, satu `selisih`) untuk dua produk berlacak stok di outlet utama.

### PAR-23 · Transfer langsung: kirim dan terima otomatis (C6)

`POST /v1/stock/transfers/{id}/send-receive` (izin `stock.transfer`) mengirim draf lalu menerimanya penuh dalam satu transaksi: gerakan `transfer_out` di outlet asal dan `transfer_in` di outlet tujuan, tetap dokumen TRF dengan satu penerimaan (catatan "Terima otomatis") dan entri audit yang sama dengan dua langkah manual, ditambah `stock.transfer_direct`. Kode: `core/stock/transfers.go` (`SendReceiveTransfer`, memakai `sendIn` dan `receiveIn` yang sama dengan langkah manual).

**Aturan**
1. Kedua outlet harus dalam cakupan akun (selain itu 403 `outlet_out_of_scope`, tanpa gerakan); karena itu hanya akun yang mengelola kedua outlet yang bisa melewati langkah terima. Transfer antar outlet selalu antar outlet satu usaha.
2. Kirim ulang tidak menulis dua kali (id penerimaan diturunkan dari id transfer); yang sudah diterima dijawab 200 apa adanya, yang dibatalkan 409 `transfer_not_draft`, yang kosong 422 `transfer_empty`. Draf yang sudah dikirim manual diselesaikan dengan menerima sisanya.
3. Admin: tombol "Kirim dan terima otomatis" di halaman transfer berstatus draf, dengan konfirmasi. Tanpa migrasi.

**Tes**: `cmd/api/par23_direct_transfer_integration_test.go` (saldo kedua outlet, dua gerakan, kirim ulang, audit, cakupan satu sisi, dibatalkan, usaha lain).

**Data demo (untuk PAR-25)**: satu transfer langsung antara dua outlet demo (mis. 12 kaleng kopi dari outlet utama ke cabang) dan satu transfer dua langkah untuk dibandingkan.
