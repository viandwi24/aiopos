# Spec: Keuangan sederhana

| | |
|---|---|
| Kode | `apps/api/internal/core/reports` (`finance.go`, `api/finance.go`), tabel `finance_*` (migrasi 0045) |
| Fitur | PAR-03 (`docs/plans/active/parity-kasirpintar.md`) |
| Rujukan | `docs/specs/reports.md`, `docs/specs/cash.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Pemilik mencatat pemasukan dan pengeluaran lain di luar shift (sewa, listrik, gaji, belanja bahan tanpa pesanan pembelian) per kategori, lalu melihat Laba Rugi sederhana dan nilai persediaan tanpa modul akuntansi.

## Invarian

1. Catatan keuangan tidak pernah diubah atau dihapus (pemicu `forbid_change`). Koreksi adalah baris baru: entri pembalik (`voids_entry_id`) yang menyalin jenis, kategori, jumlah, outlet, dan tanggal catatan asli, sehingga keduanya saling meniadakan pada rentang yang sama. Satu catatan dibalik paling banyak sekali; entri pembalik tidak bisa dibalik lagi.
2. Jumlah selalu rupiah bulat di atas nol (`bigint`, tanpa desimal). Entri pembalik dihitung sebagai minus jumlahnya.
3. Jenis catatan mengikuti jenis kategorinya (kunci asing komposit `(business_id, category_id, kind)`).
4. Laba bersih = laba kotor − pengeluaran lain + pemasukan lain. Penjualan bersih dan laba kotor di Laba Rugi adalah angka ringkasan penjualan dan laporan per produk untuk rentang yang sama, bukan hitungan kedua.
5. Setiap catat dan batal ditulis ke log audit dan diumumkan sebagai `finance.entry_recorded` dalam transaksi yang sama.

## Gotcha

- Catatan tanpa outlet (`outlet_id` null) milik seluruh usaha: ikut hanya saat tidak ada saringan outlet. Akun yang dibatasi ke sebagian outlet tidak melihatnya dan tidak boleh mencatatnya.
- Pembatal tanpa alasan ditolak: alasan menjadi `note` entri pembalik.
- `sales_without_cost` bukan kesalahan: itu penjualan bersih baris tanpa harga modal, yang ikut `net_sales` tetapi tidak ikut HPP dan laba kotor (aturan laba kotor `docs/specs/reports.md`). Tanpa baris itu, penjualan bersih − HPP = laba kotor, selisih paling banyak beberapa rupiah karena laba kotor dibulatkan per varian sedangkan `sales_without_cost` dijumlah tepat lalu dibulatkan sekali.

## Fitur

### PAR-03 · Keuangan sederhana, Laba Rugi, nilai persediaan

**Tujuan.** Pengganti buku kas sederhana: catat uang yang keluar dan masuk di luar kasir, lihat untung bersih bulan ini.

**Aturan bisnis**
1. Kategori: `finance_categories` (nama, jenis `income` atau `expense`, `archived_at`). Setiap usaha mulai dengan Sewa, Listrik dan air, Gaji, Bahan dan belanja, Transport, Lain-lain (pengeluaran) dan Pemasukan lain (pemasukan); usaha lama diisi oleh migrasi 0045, usaha baru oleh pemicu pada `business_settings`. Nama unik per usaha (huruf besar kecil tidak dibedakan, jenis apa pun). Kategori tidak dihapus; kategori yang diarsipkan tidak menerima catatan baru.
2. Catatan: `finance_entries` (jenis, kategori, `amount` > 0, `occurred_on` tanggal lokal usaha, `note` sampai 300 karakter, pencatat, `outlet_id` boleh kosong). `occurred_on` tidak boleh di masa depan menurut zona waktu usaha dan tidak boleh sebelum 1 Januari 2000 (422 `too_old`; catatan tidak bisa diubah, jadi tanggal ngawur tidak boleh masuk). `id` UUIDv7 dari klien; mengirim ulang id yang sama mengembalikan catatan tersimpan dan tidak menulis apa pun (tanpa baris audit atau kejadian kedua).
3. Batal: `POST /v1/finance/entries/{id}/void` menulis entri pembalik dengan `reason` (wajib) sebagai catatannya. 404 bila catatan tidak ada atau di luar cakupan outlet akun; 409 bila sudah dibalik atau ia sendiri entri pembalik. Mengirim ulang permintaan yang sama (id pembalik sama) mengembalikan entri pembalik tersimpan.
4. Cakupan outlet: akun yang mencakup semua outlet boleh mencatat untuk outlet mana pun atau untuk seluruh usaha; akun terbatas wajib memilih outlet dalam cakupannya (`outlet_out_of_scope` 403 untuk outlet lain, `outlet_required` 422 tanpa outlet). Daftar dan laporan: tanpa `outlet_id`, akun terbatas hanya menerima catatan outletnya.
5. Laba Rugi (`GET /v1/reports/profit-loss?from&to&outlet_id`): `net_sales` = `SalesSummary.net_sales`; `cogs` (HPP) = modal (`cost_snapshot` × qty, dibulatkan) baris terjual yang punya modal dikurangi modal baris yang direfund pada rentang (kueri `CostOfGoodsSold`, filter sama dengan `SalesTotals`); `gross_profit` = laba kotor ringkasan (0 bila tak satu baris pun punya modal); `sales_without_cost` = penjualan bersih (nilai baris dikurangi pajak di dalam harga, dikurangi refund barisnya) baris tanpa modal, dihitung langsung (kueri `SalesWithoutCost`), bukan hasil pengurangan; `lines_without_cost`; `other_expenses` dan `other_income` = jumlah catatan menurut `occurred_on` (entri dikurangi pembaliknya) per jenis, dengan rincian per kategori; `net_profit` = `gross_profit − other_expenses + other_income`. Tanpa `report.view_profit`: `cogs`, `gross_profit`, `sales_without_cost`, dan `net_profit` null (`gross_profit_hidden_reason: permission`); angka lain tetap tampil.
6. Nilai persediaan (`GET /v1/reports/stock-value?outlet_id`): per varian yang stoknya dilacak dan tidak diarsipkan, per outlet yang punya saldo: `on_hand × cost` dibulatkan setengah ke atas. Varian tanpa modal ditandai `has_cost: false`, bernilai 0, dan dihitung di `variants_without_cost`. Saldo negatif ikut dan mengurangi total, jadi `total` = jumlah `value` semua baris. Tanpa `report.view_profit`: `cost`, `value`, `total` null. Ini stok sekarang; rentang tanggal tidak berpengaruh.
7. Ekspor: `GET /v1/finance/entries/export` (daftar; pembalik bernilai negatif, kolom Status "Dibatalkan" atau "Pembalik"), serta `profit-loss` dan `stock-value` di `GET /v1/reports/{report}/export`. .xlsx dan .csv.
8. Izin: membaca daftar, kategori, dan kedua laporan `report.view`; mencatat, membatalkan, menambah kategori `finance.manage` (pemilik, manajer). Kejadian `finance.entry_recorded` (payload: `entry_id`, `kind`, `category_id`, `amount`, `occurred_on`, `voids_entry_id`, `outlet_id`) bisa dilanggani modul (mis. akuntansi); tugas ini tidak membuat pelanggannya. Audit: `finance.entry_recorded`, `finance.entry_voided`, `finance.category_created`.
9. Admin web: `/admin/keuangan` (daftar, catat cepat, batalkan dengan alasan, ekspor; ringkasan pemasukan dan pengeluaran dibaca dari Laba Rugi), `/admin/laporan/laba-rugi` dan `/admin/laporan/nilai-stok`. Ketiganya ada sebagai tab di Laporan; menu admin tidak bertambah.

**Kriteria terima**
- [x] Laba bersih = laba kotor − pengeluaran lain + pemasukan lain, dan angka penjualan bersih serta laba kotor sama dengan ringkasan dan laporan per produk (`TestFinanceProfitLossMatchesSalesReports`).
- [x] Catatan tidak bisa diubah atau dihapus oleh `pos_app` maupun pemilik tabel; pembatalan menghasilkan net nol dan tidak bisa diulang (`TestFinanceEntriesAreNeverChanged`).
- [x] Nilai persediaan sama dengan jumlah saldo × modal; varian tanpa modal ditandai (`TestFinanceStockValue`).
- [x] Cakupan outlet dan isolasi usaha (`TestFinanceOutletScopeAndIsolation`); angka laba disembunyikan tanpa `report.view_profit`.

## Data demo

Untuk PAR-25 (usaha demo, bulan berjalan; kategori bawaan sudah ada): 12 catatan, dengan tanggal tersebar di bulan berjalan sampai hari ini:
- Sewa Rp3.500.000 (tanggal 1); Listrik dan air Rp650.000 dan Rp180.000 (tanggal 5 dan 12); Gaji Rp1.800.000 dan Rp1.600.000 (tanggal 25, dua orang); Bahan dan belanja Rp420.000, Rp275.000, Rp310.000; Transport Rp90.000; Lain-lain Rp45.000.
- Pemasukan lain Rp250.000 (sewa tempat parkir) dan Rp125.000 (jual kardus bekas).
- Satu catatan dibalik: Bahan dan belanja Rp275.000 dibatalkan dengan alasan "salah catat jumlah", lalu dicatat ulang Rp310.000 (jadi 12 catatan asli ditambah 1 entri pembalik).
- Stok dengan modal terisi untuk sebagian besar varian dan satu varian tanpa modal, supaya Nilai persediaan menampilkan penanda "Tanpa modal".
