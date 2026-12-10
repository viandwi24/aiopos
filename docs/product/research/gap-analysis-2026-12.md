# Analisis celah: Kasir Pintar dan Qasir terhadap produk kita

Tanggal: 10 Desember 2026. Pemilik: orkestrator (atas permintaan user: "reverse-engineer Kasir Pintar dan Qasir, bangun versi kita yang setara atau lebih baik, lengkap, siap diuji di staging secepatnya").

Rencana kerja turunan: `docs/plans/active/parity-kasirpintar.md` (kolom "Tugas" di bawah merujuk ID tugas di sana).

## 1. Sumber dan batas

| Sumber | Dipakai untuk | Batas |
|---|---|---|
| `docs/product/research/kasirpintar-backoffice-2026-12.md` (backoffice web Kasir Pintar 0.3.9, dibaca langsung 10 Des 2026) | Seluruh bagian 3 | Aplikasi kasir Kasir Pintar (Android, iOS, desktop) dan Backoffice V2 **belum dibaca**. Alur kasir mereka (cetak, layar bayar, mode) tidak ada di analisis ini |
| `docs/product/competitor-research.md` (6 Des 2026) | Bagian 4 (Qasir) | Tidak ada akun Qasir dan tidak ada aplikasi dijalankan. Hanya fakta yang tertulis di dokumen itu yang dipakai; tidak ada fakta Qasir baru di sini |
| Kode dan spec repo (`docs/specs/`, `docs/specs/modules/`, `db/migrations` 0001–0042, `apps/web/src/routes/(admin)`, `apps/pos/src`, `apps/api/internal`) | Kolom "Bukti" | Status "Ada" berarti spec dan kode ada, bukan berarti sudah diuji di perangkat nyata |

Saran: sebelum Gelombang 4 dimulai, baca aplikasi kasir Kasir Pintar (Android) dan tambahkan temuannya ke berkas riset ini. Temuan baru yang bukan celah masuk ke bagian 3 sebagai baris baru.

## 2. Cara membaca

Status:

- **Ada**: sudah ada di repo dengan bukti.
- **Sebagian**: ada tetapi lebih sempit; kolom "Bukti" menyebut apa yang kurang.
- **Belum**: tidak ada, dan akan dibangun (kolom Tugas).
- **Sengaja tidak**: keputusan produk, dengan alasan dan pengganti.
- **Butuh keputusan**: butuh keputusan bisnis, hukum, atau pihak ketiga. Tidak dibangun diam-diam; tercatat di bagian 6.

Jenis: **core** (kasir inti, tersedia di semua usaha, tidak menambah langkah bila tidak dipakai) atau **modul** (kunci modul; mati secara bawaan dan tidak menambah langkah di alur kasir saat mati, `docs/architecture/module-system.md`).

Ukuran: S = sekitar satu hari kerja agent, M = dua sampai tiga hari, L = lebih dari itu (sudah dipecah bila bisa).

Prioritas: **P1** = perlu untuk setara di staging dan umum dipakai UMKM; **P2** = penting, setelah P1; **P3** = nanti atau ceruk.

## Status pembangunan (diperbarui 10 Des 2026)

Kolom terakhir "Status kini" di setiap tabel bagian 3 menunjukkan keadaan setelah PAR-00 sampai PAR-23 selesai dibangun (belum semuanya terverifikasi di staging; lihat `docs/plans/active/parity-kasirpintar.md` bagian "Sisa pekerjaan"). Kolom "Status" asli dibiarkan sebagai keadaan awal analisis.

**Skor paritas: 93 dari 101 kemampuan Kasir Pintar yang masuk lingkup sudah ada atau dibangun.** Dari 120 baris di bagian 3, 19 baris dikeluarkan karena "Sengaja tidak" atau "Butuh keputusan" (B2, B5, B7 sampai B10, S10, S11, X6, T2, L15, L21, C8, G8, G10, G15, G17, I4, I7). Delapan baris masih "Sebagian": B4 (struktur bundel langganan, angka menunggu Q8), P9 (satuan di impor produk dan sheet produk), M8 (komisi hanya kasir penutup), L1 dan L13 (MDR belum), G2 (titik peta), I1 (QRIS nyata menunggu Q3), I6 (iOS terbatas). Kemampuan dengan penyedia tiruan (E3, I2, T5) dihitung dibangun hanya sebagai antarmuka dan tiruan; penyedia nyata menunggu keputusan Q24 dan Q27.

## 3. Kasir Pintar: kemampuan demi kemampuan

### 3.1 Model bisnis (bagian 1 riset)

| ID | Kemampuan Kasir Pintar | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| B1 | Langganan Pro dan plugin berbayar per bulan | Ada | `docs/specs/billing.md`, migrasi 0033, `/admin/langganan`; harga per modul, masa coba 14 hari. Kasir inti lengkap gratis (lebih longgar dari mereka) | core | — | — | — | Ada |
| B2 | Bayar langganan lewat deposit "Coin Premium" (QRIS, VA, e-wallet, minimarket, kartu, voucher) | Butuh keputusan | Penagihan hanya punya penyedia tiruan (`BILLING_PROVIDER=mock`). Metode bayar langganan nyata menunggu Q3 dan Q8. Kita tidak membangun saldo deposit | core | — | — | — | Butuh keputusan |
| B3 | Plugin "coba 7 hari" dan "gratis sampai tanggal" | Ada | Masa coba per modul 14 hari, bisa diubah (`billing_module_prices.trial_days`) | core | — | — | — | Ada |
| B4 | Bundel 6/12/24 bulan dengan diskon 10 sampai 26% | Butuh keputusan | Belum ada di billing. Besar diskon adalah keputusan harga (Q8) | core | S | P3 | PAR-23 (hanya struktur data, angka kosong) | Sebagian: struktur data (PAR-23); angka menunggu Q8 |
| B5 | Staf gratis 5, lebih dari itu bayar per staf | Butuh keputusan | Paket gratis kita 2 pengguna aktif (Q7, rekomendasi CTO, belum final). Menaikkan batas hanya mengubah satu nilai konfigurasi setelah diputuskan | core | — | — | — | Butuh keputusan |
| B6 | Kuota penyimpanan gambar (10 MB gratis, paket 50 sampai 1000 MB) | Belum | Belum ada unggah gambar sama sekali (`docs/specs/receipts.md` aturan 3: logo hanya tanda nama). Kita bangun penyimpanan dengan kuota teknis, tanpa paywall; angka kuota dan harga tambahan = keputusan (Q20) | core | M | P1 | PAR-01 | Dibangun (PAR-01, kuota teknis tanpa paywall) |
| B7 | Referral komisi 20%, "Nambah Cuan", misi hadiah | Butuh keputusan | Strategi pertumbuhan dan kewajiban pajak komisi; tidak ada di PRD. Tidak dibangun | — | — | — | — | Butuh keputusan |
| B8 | PPOB (pulsa, data, PLN, game, pascabayar) dengan saldo deposit | Sengaja tidak | PRD 5.2: tidak direncanakan. Butuh izin penyelenggara, saldo deposit, dan mitra. Dicatat sebagai keputusan di bagian 6 (Q22) bila nanti ingin dibuka | — | — | — | — | Sengaja tidak |
| B9 | Pinjaman modal lewat mitra (berbagi data transaksi) | Butuh keputusan | Hukum (OJK, mitra berizin) dan perlindungan data pribadi. PRD 5.2: tidak direncanakan (Q23) | — | — | — | — | Butuh keputusan |
| B10 | Bulk deposit dari pusat ke cabang | Sengaja tidak | Penagihan kita per usaha, bukan saldo per cabang | — | — | — | — | Sengaja tidak |

### 3.2 Dashboard

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| D1 | Ringkasan penjualan dan untung | Ada | CORE-32, `GET /v1/reports/owner-summary`, `/admin` dan `/owner`; ada perbandingan minggu lalu, produk terlaris, stok menipis, kasbon jatuh tempo, peringatan perangkat belum sinkron | core | — | — | — | Ada |
| D2 | Opsi "tampilkan pendapatan/untung sebelum piutang dibayar" | Belum | Laporan kita menghitung penjualan pada hari ditutup, kasbon masuk penjualan. Belum ada tampilan alternatif berbasis kas | core | S | P3 | PAR-23 | Dibangun (PAR-23) |

### 3.3 Database: barang dan jasa

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| P1 | Tambah barang atau jasa | Ada | CORE-08 (nama dan harga saja wajib), `/admin/produk`, jenis barang atau jasa, bebas pajak | core | — | — | — | Ada |
| P2 | Impor produk dari berkas | Ada | CORE-10, `POST /v1/products/imports`, templat xlsx dan csv, validasi per baris, impor ulang tidak ganda | core | — | — | — | Ada |
| P3 | Ekspor barang dan impor untuk edit massal | Sebagian | Impor ulang dengan SKU memperbarui harga jual, modal, barcode saja; tidak ada ekspor produk ke Excel (hanya `produk.csv` di zip ekspor data, CORE-36). Kurang: ekspor xlsx siap-edit, perubahan nama, kategori, min stok lewat impor | core | M | P1 | PAR-05 | Dibangun (PAR-05) |
| P4 | Ekspor barcode (C128, EAN-13, EAN-8, QR) dan Label Maker | Belum | Kolom `barcode` ada dan kasir bisa memindai (`apps/pos/src/lib/cashier/scan.ts`, `camera.ts`), tetapi tidak ada pembuatan barcode atau cetak label | core | M | P2 | PAR-15 | Dibangun (PAR-15; Code 128 belum diuji dengan pemindai nyata) |
| P5 | Manajemen bulk dan hapus terpilih | Sebagian | Tidak ada hapus (ADR-0007: arsip). Belum ada pilih banyak lalu arsipkan, pindah kategori, ubah harga atau min stok sekaligus | core | M | P1 | PAR-05 | Dibangun (PAR-05) |
| P6 | Foto barang | Belum | Tidak ada unggah gambar; tile kasir hanya teks | core | M | P1 | PAR-01 | Dibangun (PAR-01) |
| P7 | Tipe Default | Ada | CORE-08 | core | — | — | — | Ada |
| P8 | Tipe Harga (harga per tipe pelanggan) | Belum | Tidak ada tipe pelanggan. Penimpaan harga per outlet ada (PKG-01), bukan per tipe pelanggan | modul `retail.price_types` | M | P1 | PAR-07 | Dibangun (PAR-07, satuan dasar saja) |
| P9 | Tipe Multi Satuan (satuan, grosir) dan konversi satuan | Belum | PRD 5.2 menunda ("segmen sempit, ditinjau setelah pilot"); resep dan pembelian mencatat "tidak ada konversi satuan". Arahan user 10 Des 2026 membalik penundaan itu (Q18) | modul `retail.units` | L | P1 | PAR-06 | Sebagian: modul `retail.units` jalan (PAR-06); kolom satuan di impor produk dan bagian Satuan di sheet produk belum |
| P10 | Tipe Varian (1 atau 2 variasi) | Sebagian | Varian ada (nama bebas per varian, harga, modal, SKU). Belum ada pembuat varian dua dimensi (warna x ukuran) | core | S | P2 | PAR-15 | Dibangun (PAR-15) |
| P11 | Tipe Multi IMEI | Belum | PRD 5.2: segmen sempit. Butuh nomor seri per unit di stok dan penjualan | modul `retail.imei` | M | P3 | PAR-20 | Dibangun (PAR-20) |
| P12 | Tipe Paket (bundel) | Belum | Tidak ada produk komposit. Resep (`fnb.recipes`) hanya memotong bahan baku, bukan paket jual | modul `retail.bundles` | M | P2 | PAR-17 | Dibangun (PAR-17; isi paket belum di struk) |
| P13 | Tipe Bahan Baku | Ada | `fnb.recipes`, `/admin/bahan-baku`, resep per varian, HPP per menu | modul | — | — | — | Ada |
| P14 | Tipe Add On | Ada | CORE-09, grup opsi (modifier) dengan min dan maks pilih | core | — | — | — | Ada |

### 3.4 Database: stok, kategori, pelanggan, supplier

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| S1 | Manajemen stok, import dan export stok | Sebagian | `docs/specs/stock.md`: gerakan stok, penyesuaian, riwayat, `stok.csv` di zip ekspor. Stok awal lewat impor produk. Belum ada impor penyesuaian stok massal dari Excel | core | S | P2 | PAR-05 | Dibangun (PAR-05) |
| S2 | Kategori | Ada | CORE-08 | core | — | — | — | Ada |
| S3 | Stok opname (per peran) | Ada | CORE-29, izin per peran, `/admin/stok/opname` | core | — | — | — | Ada |
| S4 | Pelanggan: tambah, cari, detail | Ada | CORE-30, `/admin/pelanggan`, riwayat belanja per pelanggan (`GET /v1/orders?customer_id`), kasbon | core | — | — | — | Ada |
| S5 | Impor dan ekspor pelanggan | Sebagian | Ekspor hanya `pelanggan.csv` di zip data. Tidak ada impor pelanggan dari Excel | core | M | P1 | PAR-04 | Dibangun (PAR-04) |
| S6 | Laporan pelanggan (jumlah transaksi, total, rata-rata, terakhir datang) | Sebagian | Riwayat per pelanggan ada; tidak ada laporan agregat per pelanggan | core | S | P1 | PAR-04 | Dibangun (PAR-04) |
| S7 | Set dan impor poin pelanggan | Belum | `loyalty.promo` punya koreksi poin lewat API, tidak ada impor massal | modul `loyalty.promo` | S | P2 | PAR-12 | Dibangun (PAR-12) |
| S8 | QR code pelanggan (kartu member) | Belum | | modul `loyalty.promo` | S | P3 | PAR-23 | Dibangun (PAR-23) |
| S9 | Tipe pelanggan | Belum | lihat P8 | modul `retail.price_types` | M | P1 | PAR-07 | Dibangun (PAR-07) |
| S10 | Atur kolom tabel pelanggan | Sengaja tidak | Kerumitan tanpa nilai untuk skala kita; pencarian dan filter cukup | — | — | — | — | Sengaja tidak |
| S11 | Integrasi Blazwa (ekspor pelanggan untuk WhatsApp) | Butuh keputusan | Kita punya `crm.broadcast` dengan persetujuan (consent) dan penyedia tiruan. Menyambung ke Blazwa atau penyedia WhatsApp nyata = keputusan kontrak (Q3-serupa), tidak dari ingatan | modul `crm.broadcast` | — | — | — | Butuh keputusan |
| S12 | Supplier: tambah | Ada | `inventory.purchasing`, `/admin/pembelian/supplier` | modul | — | — | — | Ada |
| S13 | Impor dan ekspor supplier | Belum | | modul `inventory.purchasing` | S | P2 | PAR-13 | Dibangun (PAR-13) |

### 3.5 Database: diskon, pajak, biaya, laci

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| X1 | Master diskon (persen atau rupiah) | Sebagian | CORE-12: diskon manual per baris atau pesanan dengan batas per peran dan persetujuan. Tidak ada daftar diskon siap pakai (mis. "Member 10%") yang dipilih satu ketukan | core | M | P1 | PAR-02 | Dibangun (PAR-02) |
| X2 | Banyak pajak | Sebagian | CORE-13: satu tarif pajak per usaha, bebas pajak per produk. PPN plus PB1 sekaligus belum bisa | core (uang) | L | P2 | PAR-16 | Dibangun (PAR-16) |
| X3 | Modul Biaya (biaya tambahan, mis. kemasan, admin) | Sebagian | Biaya layanan persen per jenis pesanan ada. Biaya tambahan bernama, tetap atau persen, belum | core (uang) | M | P2 | PAR-16 | Dibangun (PAR-16) |
| X4 | Beberapa Cash Drawer | Ada | CORE-25: shift per laci kas (`cash_drawers`, satu per perangkat), laporan shift per laci | core | — | — | — | Ada |
| X5 | Metode HPP: Default, FIFO, LIFO, Average | Sebagian | Modal per varian (`cost`), harga beli terakhir dari pembelian, `cost_snapshot` di baris pesanan. Rata-rata bergerak belum. FIFO dan LIFO: PRD 5.2 "tidak direncanakan, terlalu teknis" | modul `inventory.purchasing` (Average) | M | P2 | PAR-13 | Dibangun (PAR-13; FIFO dan LIFO sengaja tidak) |
| X6 | FIFO dan LIFO | Sengaja tidak | Terlalu teknis untuk pengguna sasaran, butuh lapisan stok per batch. Rata-rata bergerak mencakup kebutuhan umum | — | — | — | — | Sengaja tidak |

### 3.6 Marketing

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| M1 | Promosi berjadwal (syarat dan hadiah) | Ada | `loyalty.promo`, `docs/specs/modules/loyalty-promo.md` (hari, jam, rentang tanggal, minimal belanja) | modul | — | — | — | Ada |
| M2 | Impor template dan ekspor promosi | Belum | | modul `loyalty.promo` | S | P3 | PAR-23 | Dibangun (PAR-23) |
| M3 | Poin per transaksi | Ada | `loyalty.promo`: 1 poin per kelipatan belanja, tingkat member | modul | — | — | — | Ada |
| M4 | Poin per barang atau kategori | Belum | Spec: "Tidak ada poin per produk" | modul `loyalty.promo` | M | P2 | PAR-12 | Dibangun (PAR-12) |
| M5 | Tukar poin jadi diskon persen atau rupiah | Ada | `loyalty.promo` penukaran poin sebagai diskon pesanan | modul | — | — | — | Ada |
| M6 | Tukar poin jadi barang | Belum | Spec hanya diskon | modul `loyalty.promo` | M | P2 | PAR-12 | Dibangun (PAR-12) |
| M7 | Reset poin dan aktif massal | Belum | Poin tidak kedaluwarsa (spec). Reset akan berupa baris koreksi, bukan hapus | modul `loyalty.promo` | S | P3 | PAR-12 | Dibangun (PAR-12) |
| M8 | Komisi staf (grup komisi, jadwal) | Belum | Tidak ada perhitungan komisi | modul staff-commission | M | P2 | PAR-09 | Sebagian: komisi persen per grup dan aturan (PAR-09); hanya kasir penutup, tanpa target bertingkat |

### 3.7 Transaksi

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| T1 | Penjualan: daftar, detail, cetak ulang | Ada | CORE-34, `/admin/transaksi`, riwayat di tablet dengan "SALINAN" | core | — | — | — | Ada |
| T2 | Edit, hapus transaksi | Sengaja tidak | ADR-0007 dan CORE-23/24: koreksi berupa batal (tagihan terbuka) atau refund (baris baru), tercatat di audit. Alasan: uang dan jejak. Lihat bagian 5 | — | — | — | — | Sengaja tidak |
| T3 | Pembelian (PO, terima barang, hutang) | Ada | `inventory.purchasing`, migrasi 0035 | modul | — | — | — | Ada |
| T4 | Retur pembelian | Belum | Spec pembelian: "retur ke supplier belum ada" | modul `inventory.purchasing` | M | P2 | PAR-13 | Dibangun (PAR-13) |
| T5 | AI Invoicing (foto atau PDF faktur jadi draft pembelian) | Belum | Dibangun di balik penyedia tiruan; penyedia pengenal teks nyata = keputusan biaya dan privasi (Q27) | modul `inventory.purchasing` | M | P3 | PAR-22 | Dibangun (PAR-22, penyedia tiruan) |
| T6 | Keuangan: pemasukan dan pengeluaran lain | Sebagian | CORE-26: kas masuk atau keluar hanya di dalam shift. `finance.accounting` punya jurnal manual (butuh paham akuntansi). Belum ada pencatatan sederhana per kategori di luar shift untuk usaha tanpa modul akuntansi | core | M | P1 | PAR-03 | Dibangun (PAR-03) |

### 3.8 Laporan

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| L1 | Laba Rugi (penjualan, HPP, pemasukan dan pengeluaran lain, MDR, komisi) | Sebagian | Ringkasan penjualan punya laba kotor. `finance.accounting` punya laba rugi berjurnal. Belum ada Laba Rugi sederhana di inti yang memakai pengeluaran lain (T6) | core | M | P1 | PAR-03 | Sebagian: laba rugi ada (PAR-03); MDR dan komisi belum masuk |
| L2 | Laporan keuangan (arus kas lain) | Sebagian | lihat T6 | core | — | P1 | PAR-03 | Dibangun (PAR-03) |
| L3 | Penjualan: transaksi dan data transaksi dengan multi pembayaran, tunai atau kredit | Ada | `GET /v1/reports/sales-summary`, `/payment-methods` (termasuk kasbon), `/admin/transaksi` | core | — | — | — | Ada |
| L4 | Penjualan per barang | Ada | `GET /v1/reports/sales-by-product` | core | — | — | — | Ada |
| L5 | Penjualan per kategori | Sebagian | Per produk menyertakan kategori dan jumlah varian per kategori; belum ada tampilan jumlah dan nilai per kategori | core | S | P2 | PAR-08 | Dibangun (PAR-08) |
| L6 | Bahan baku terpakai dan sisa | Ada | `fnb.recipes` riwayat dan sisa bahan | modul | — | — | — | Ada |
| L7 | Laporan pembelian | Sebagian | Halaman pembelian dan hutang ada; belum laporan ringkas per periode dan supplier | modul `inventory.purchasing` | S | P2 | PAR-13 | Dibangun (PAR-13) |
| L8 | Laporan poin (per pelanggan, penukaran, barang berpoin) | Sebagian | Admin loyalti memperlihatkan saldo dan riwayat; belum laporan periodik dan ekspor | modul `loyalty.promo` | S | P3 | PAR-08 | Dibangun (PAR-08, PAR-12) |
| L9 | Hutang dan piutang (bayar bertahap, riwayat) | Ada | Laporan kasbon (`/receivables`), `/admin/pelanggan/kasbon`, hutang supplier `/admin/pembelian/hutang` | core + modul | — | — | — | Ada |
| L10 | Modal (sisa modal stok) | Belum | Tidak ada laporan nilai persediaan (stok x modal) | core | S | P1 | PAR-03 | Dibangun (PAR-03) |
| L11 | Retur (penjualan, pembelian) | Sebagian | Refund masuk ringkasan dan kasir; belum ada laporan daftar refund dan batal dengan alasan dan pelaku. Pembelian: lihat T4 | core | S | P2 | PAR-08 | Dibangun (PAR-08) |
| L12 | Shift per cash drawer | Ada | CORE-25/27, `/admin/laporan/shift-kasir`, `/admin/shift` | core | — | — | — | Ada |
| L13 | Laporan biaya (penjualan, pembelian, MDR) | Belum | Menunggu biaya tambahan (X3); MDR menunggu tabel tarif kartu (G8) | core (uang) | S | P2 | PAR-16 | Sebagian: biaya penjualan ada (PAR-16); MDR dan biaya pembelian belum |
| L14 | Laporan pajak | Sebagian | Pajak ada di ringkasan penjualan; belum laporan per tarif | core | S | P2 | PAR-16 | Dibangun (PAR-16) |
| L15 | PPOB | Sengaja tidak | lihat B8 | — | — | — | — | Sengaja tidak |
| L16 | Pengunjung per jam, hari, bulan | Belum | Data ada (waktu tutup pesanan), laporan belum | core | S | P2 | PAR-08 | Dibangun (PAR-08) |
| L17 | Laporan promosi (transaksi berpromo, barang) | Sebagian | Diskon bertanda `modul:promo:<id>` ada di data; belum laporannya | modul `loyalty.promo` | S | P3 | PAR-08 | Dibangun (PAR-08) |
| L18 | Penilaian toko (ulasan bintang 1 sampai 5 dari struk online) | Belum | Struk digital ada (CORE-22), tanpa ulasan | core | M | P2 | PAR-10 | Dibangun (PAR-10) |
| L19 | Absensi staf (jadwal, terlambat, lembur, jarak lokasi) | Sebagian | `staff.attendance`: jadwal, terlambat, rekap, ekspor. Lembur dan lokasi belum (spec batas v1) | modul | M | P2 | PAR-14 | Dibangun (PAR-14) |
| L20 | Komisi staf | Belum | lihat M8 | modul staff-commission | — | P2 | PAR-09 | Dibangun (PAR-09) |
| L21 | Unduh laporan dengan captcha | Sengaja tidak | Kita memakai ekspor tanpa captcha, dengan password ulang untuk ekspor seluruh data (CORE-36). Captcha menghalangi pengguna sah | — | — | — | — | Sengaja tidak |
| L22 | Ekspor laporan ke xlsx dan csv | Ada | `GET /v1/reports/{report}/export` | core | — | — | — | Ada |

### 3.9 Cabang

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| C1 | Dashboard pusat harian dan bulanan | Ada | PKG-01: `GET /v1/reports/outlet-comparison?from&to`, `by_outlet` di ringkasan pemilik | core | — | — | — | Ada |
| C2 | Tambah cabang | Ada | CORE-03, `POST /v1/outlets`, batas paket | core | — | — | — | Ada |
| C3 | Salin barang dari pusat ke cabang | Ada (lebih baik) | Katalog satu untuk seluruh usaha; setiap outlet langsung memakainya, tidak ada langkah salin | core | — | — | — | Ada |
| C4 | Manajemen barang cabang | Ada | Harga per outlet (`variant_outlet_prices`), stok per outlet | core | — | — | — | Ada |
| C5 | Transfer barang dengan konfirmasi (terima semua, tolak, cek jumlah kurang) | Ada | `docs/specs/stock.md` Transfer: draf, kirim, terima sebagian berkali-kali, `close_short` untuk susut, nomor TRF | core | — | — | — | Ada |
| C6 | Transfer tanpa konfirmasi | Belum | Kita selalu pakai kirim lalu terima; opsi kirim-dan-terima-otomatis untuk satu pemilik belum ada | core | S | P3 | PAR-23 | Dibangun (PAR-23) |
| C7 | Laporan transfer | Ada | `/admin/stok/transfer`, riwayat gerakan merujuk TRF | core | — | — | — | Ada |
| C8 | Bulk pembayaran | Butuh keputusan | Bagian dari saldo deposit (B2) | — | — | — | — | Butuh keputusan |

### 3.10 Pengaturan

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| G1 | Profil dan ganti password | Sebagian | Ada lupa password (`/auth/password/forgot`, `/reset`). Tidak ada ganti password saat sudah masuk, dan tidak ada halaman profil akun | core | S | P2 | PAR-19 | Dibangun (PAR-19) |
| G2 | Toko fisik: logo, alamat, titik peta, telepon terverifikasi, bidang usaha, mata uang | Sebagian | Nama, zona waktu, outlet beralamat, preset jenis usaha ada. Logo (belum ada unggah, lihat B6), telepon toko dan titik koordinat belum. Mata uang tunggal rupiah (sengaja) | core | M | P2 | PAR-19 (logo di PAR-01) | Sebagian: logo, alamat, telepon terverifikasi ada (PAR-01, PAR-19); titik peta hanya di modul absensi |
| G3 | Toko online (Olshopin: tema, katalog online) dan E-Katalog | Belum | PRD 5.2: tidak direncanakan. Dibalik oleh arahan user (Q17) | modul `sales.storefront` | L | P2 | PAR-18 | Dibangun (PAR-18) |
| G4 | Linkpintar (halaman link-in-bio, analitik, IP pengunjung) | Belum | Dibangun sebagai halaman tautan sederhana di dalam `sales.storefront`; tanpa daftar IP (data pribadi) | modul `sales.storefront` | S | P3 | PAR-18 | Dibangun (PAR-18) |
| G5 | QR Order: buku menu, notifikasi ke staf | Ada | `fnb.qr_order`: halaman publik per meja, pesanan masuk ke daftar tagihan | modul | — | — | — | Ada |
| G6 | QR Order: masa aktif QR (3/6/12/24 jam), bayar nanti atau bayar sekarang (QRIS), menu per kategori | Sebagian | Spec: token tidak kedaluwarsa sendiri, tanpa pembayaran online, tanpa pembatasan menu | modul `fnb.qr_order` | M | P2 | PAR-11 | Dibangun (PAR-11) |
| G7 | Pembayaran: metode, pajak default, biaya layanan, pembulatan | Ada | CORE-13/18, `/admin/pengaturan` tab Uang dan Pembayaran | core | — | — | — | Ada |
| G8 | EDC BCA dan tabel MDR per jenis kartu | Butuh keputusan | Tarif MDR adalah nilai dari bank; aturan keras repo: tarif tidak ditulis dari ingatan. Yang bisa dibangun: tabel MDR yang diisi pemilik (PAR-23) | core | S | P3 | PAR-23 | Butuh keputusan |
| G9 | Penyimpanan (pemakaian) | Belum | lihat B6; halaman pemakaian di PAR-01 | core | S | P1 | PAR-01 | Dibangun (PAR-01) |
| G10 | Reset Data selektif dengan OTP email | Sengaja tidak | Bertentangan dengan ADR-0007 dan retensi. Pengganti: ekspor data (CORE-36), mode latihan (`docs/specs/training-mode.md`), dan reset seed khusus staging. Arsip laporan lama bukan keharusan (laporan tidak dihapus) | — | — | — | — | Sengaja tidak |
| G11 | Struk: logo, cetak otomatis, nomor struk, satuan, alamat pelanggan, total kuantitas, kolom tanda tangan hutang, tipe harga, pisah biaya admin, poin akhir, sembunyikan persen pajak, struk online dan kritik saran, foto toko | Sebagian | CORE-21: lima pengaturan (logo, alamat, kasir, catatan kaki, QR struk digital) plus cetak otomatis. Keputusan sadar: tidak belasan saklar (`competitor-research.md` bagian 3). Kurang dan layak ditambah di panel "Lanjutan" yang tertutup: total kuantitas, sembunyikan persen pajak, alamat pelanggan, tanda tangan kasbon, poin akhir | core | M | P2 | PAR-19 (logo di PAR-01, kritik saran di PAR-10) | Dibangun (PAR-19, PAR-10) |
| G12 | Staf: peran Administrator, Manajer, Otorisator, Kasir; hak akses per staf; otorisasi | Ada (lebih baik) | CORE-05/07: empat peran, izin per staf, persetujuan PIN di perangkat yang sama oleh siapa pun berizin (tanpa akun Otorisator terpisah) | core | — | — | — | Ada |
| G13 | Absensi: jadwal per staf, jadwal massal | Sebagian | `staff.attendance`: jadwal per staf. Jadwal massal belum | modul | S | P3 | PAR-14 | Dibangun (PAR-14) |
| G14 | Absensi: radius 20 sampai 300 m dari titik toko | Belum | Spec: tanpa lokasi (GPS). Butuh koordinat toko (G2) | modul `staff.attendance` | M | P2 | PAR-14 | Dibangun (PAR-14) |
| G15 | Absensi: selfie | Butuh keputusan | Foto wajah adalah data pribadi sensitif; butuh persetujuan staf, retensi, dan kebijakan (Q21). Tidak dibangun sampai diputuskan | modul `staff.attendance` | — | — | — | Butuh keputusan |
| G16 | Akses Bantuan sementara ke tim dukungan | Ada | US-152, `/admin/pengaturan/data`, 1 sampai 72 jam, baca saja, dicatat di audit | core | — | — | — | Ada |
| G17 | Tampilan backoffice: warna menu, gaya breadcrumb | Sengaja tidak | Menyimpang dari `DESIGN.md`; tidak mengubah kemampuan | — | — | — | — | Sengaja tidak |

### 3.11 E-Katalog dan pengiriman

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| E1 | Daftar pesanan online dengan status belum bayar, konfirmasi, diproses, dikirim, diterima, selesai, retur, batal | Sebagian | `sales.online_orders` (pesanan mitra ojek online, penyedia tiruan) dan `sales.marketplace` punya status sendiri. Pesanan dari katalog online milik sendiri belum ada | modul `sales.storefront` | L | P2 | PAR-18 | Dibangun (PAR-18) |
| E2 | Pembayaran transfer, e-wallet, QRIS, atau bayar langsung | Sebagian | QRIS dinamis dan metode manual ada di kasir (CORE-17/18); belum ada checkout pembeli | modul `sales.storefront` | — | P2 | PAR-18 | Dibangun (PAR-18) |
| E3 | Kurir (Anteraja, TIKI, J&T, JNE, SiCepat, POS) dan ongkir | Belum | Dibangun di balik penyedia pengiriman tiruan (tarif dan API kurir nyata tidak ditulis dari ingatan; butuh kontrak, Q24) | modul `sales.storefront` | M | P2 | PAR-18 | Dibangun (PAR-18, kurir tiruan; kurir nyata Q24) |
| E4 | Ambil sendiri, COD, kurir mandiri dengan ongkir per kota | Belum | Aturan sederhana yang dikelola pemilik (tabel ongkir per kota); tidak butuh pihak ketiga | modul `sales.storefront` | — | P2 | PAR-18 | Dibangun (PAR-18) |

### 3.12 Integrasi dan aplikasi

| ID | Kemampuan | Status | Bukti atau alasan | Jenis | Uk. | Pri. | Tugas | Status kini |
|---|---|---|---|---|---|---|---|---|
| I1 | QRIS (Winpay) | Sebagian | CORE-17 dan PKG-03: QRIS dinamis, gateway kedua, rute cadangan, rekonsiliasi, semuanya di penyedia tiruan. Penyedia nyata menunggu Q3 (butuh kontrak) | core | — | — | — (Butuh keputusan Q3) | Sebagian |
| I2 | Akuntansi ke Jurnal.id | Belum | `finance.accounting` punya bagan akun, jurnal, neraca, ekspor (`GET /v1/accounting/export`). Sambungan ke Jurnal.id dibangun di balik penyedia tiruan; kontrak API nyata tidak ditulis dari ingatan (Q27) | modul `finance.accounting` | M | P3 | PAR-21 | Dibangun (PAR-21, penyedia tiruan) |
| I3 | Notifikasi suara pembayaran QRIS | Belum | Kasir menampilkan status QRIS; belum bunyi pengumuman | core (kasir) | S | P2 | PAR-19 | Dibangun (PAR-19) |
| I4 | Pengajuan EDC BCA, DANA | Sengaja tidak | Urusan bisnis dengan pihak ketiga, bukan fitur produk | — | — | — | — | Sengaja tidak |
| I5 | Aplikasi Android | Ada | `apps/pos/android` (Capacitor), `apps/pos` PWA | core | — | — | — | Ada |
| I6 | POS iOS | Sebagian | Safari/iPad lewat PWA tanpa printer Bluetooth atau USB (Q12, `AGENTS.md` gotchas); bukan aplikasi native | core | — | — | — (Butuh keputusan) | Sebagian |
| I7 | Desktop Windows dan macOS | Butuh keputusan | Belum ada. PWA bisa dipasang di peramban desktop; aplikasi desktop terbungkus butuh keputusan distribusi (Q26) | core | — | — | — | Butuh keputusan |
| I8 | Dashboard (aplikasi pemilik) | Ada | `/owner` tampilan HP | core | — | — | — | Ada |
| I9 | Mode offline (plugin berbayar di mereka) | Ada (lebih baik) | CORE-33: offline di semua usaha, gratis, bawaan | core | — | — | — | Ada |
| I10 | Struk dapur per kategori ke printer berbeda | Ada | `fnb.kitchen` stasiun, printer per stasiun | modul | — | — | — | Ada |

## 4. Qasir (hanya dari `docs/product/competitor-research.md`)

| Temuan di dokumen riset | Status kita | Bukti |
|---|---|---|
| Meja, tiket pesanan, nomor antrean, biaya layanan, atur tampilan struk (Pro Plus) | Ada, tanpa kunci paket | `fnb.tables`, `fnb.kitchen`, layar antrean (`apps/pos/src/routes/layar-antrean`), biaya layanan CORE-13, pengaturan struk CORE-21 |
| Kasbon dengan tenggat dan notifikasi, cicilan | Ada | CORE-20, `/admin/pelanggan/kasbon`, kasbon jatuh tempo di ringkasan pemilik |
| Pecah pembayaran tanpa refund atau retur | Ada dan lebih baik | CORE-19 dan CORE-24 aturan 8: refund tetap bisa untuk pembayaran campuran |
| Refund sebagian dengan alasan, stok kembali, transaksi tidak bisa dihapus | Ada | CORE-24, ADR-0007 |
| Tutup kasir dengan opsi sembunyikan selisih dan penerimaan dari pegawai | Ada, bawaan | CORE-27 (buta secara bawaan) |
| Ganti shift dengan keluar akun lalu masuk dengan HP dan PIN | Ada dan lebih baik | CORE-06: ganti kasir dengan PIN tanpa keluar akun |
| Empat tingkat akses Owner, Supervisor, Operator, Non-Operator | Ada | Empat peran `owner`, `manager`, `supervisor`, `cashier` (CORE-05) |
| Offline: transaksi lokal, jangan keluar akun sebelum sinkron | Ada dan lebih baik | CORE-33, outbox sinkron, tidak ada larangan keluar akun yang mengancam data (perangkat menahan outbox) |
| Pajak dihitung setelah diskon | Ada | CORE-13 |
| Tipe order ojek online manual | Ada | `sales.online_orders` (tipe saluran per pesanan, komisi, laporan saluran) |
| Pro Rp699.000 atau Pro Plus Rp1.199.000 per 12 bulan, tanpa paket gratis | Beda strategi | Kasir inti gratis lengkap (`docs/product/pricing-and-packaging.md`) |

Celah Qasir yang tidak diketahui: dokumen riset tidak membaca aplikasi Qasir. Daftar fitur Qasir di luar tabel ini tidak diklaim.

## 5. Di mana kita sudah lebih baik

1. **Offline-first penuh dan gratis.** Kasir tidak pernah berhenti saat internet putus (CORE-33); di Kasir Pintar offline adalah plugin berbayar dan ada "Mode Wajib Online".
2. **Kasir inti tidak dikunci plugin.** Split bill, pembayaran campuran, pembulatan, biaya layanan, kasbon, poin dasar tersedia di paket gratis; di Kasir Pintar split bill dan pembulatan ada di plugin Business Rp55.500/bulan.
3. **Tidak ada watermark** di struk paket gratis.
4. **Jejak tak terhapus.** Transaksi tidak diedit atau dihapus; setiap koreksi baris baru dengan pelaku dan penyetuju (ADR-0007, log audit CORE-35). Kasir Pintar mengizinkan edit dan hapus transaksi.
5. **Tutup kasir buta** dan selisih per shift per laci dengan catatan wajib di atas ambang.
6. **Ganti kasir cukup PIN**, persetujuan supervisor di perangkat yang sama (CORE-06/07); Kasir Pintar butuh email dan password per staf dan akun Otorisator terpisah.
7. **Refund untuk pembayaran campuran** dan refund yang tercatat per metode (CORE-24).
8. **Katalog satu untuk semua outlet** (tanpa langkah salin pusat ke cabang) dengan harga per outlet, transfer stok berdokumen dan terima sebagian.
9. **Akuntansi bawaan** (bagan akun, jurnal otomatis, buku besar, neraca, ekspor) tanpa integrasi pihak ketiga (`finance.accounting`).
10. **Rekonsiliasi gateway** dan rute pembayaran dengan cadangan (PKG-03), pembayaran yatim yang dilacak (US-064).
11. **Peran perangkat** kios, layar pelanggan, layar antrean dari aplikasi yang sama (PKG-02).
12. **API publik, kunci API, webhook keluar** bertanda tangan (`docs/specs/public-api.md`), dan **mode latihan** terpisah dari data nyata.
13. **Persetujuan (consent) di broadcast WhatsApp** dan nomor pelanggan dengan pengingat persetujuan lisan.
14. **Akses dukungan sementara** terlihat di audit; **ekspor seluruh data** selalu ada di semua paket (tanpa captcha dan tanpa paywall).
15. **Sinkron yang bisa ditinjau** ("Perlu ditinjau", US-143) dan peringatan perangkat belum sinkron di semua laporan.

## 6. Keputusan yang dibutuhkan (daftar "butuh keputusan")

Semua tercatat di sini supaya tidak hilang diam-diam. Semua sudah dicatat di `docs/delivery/open-questions.md` (Q17 sampai Q27).

| Usulan ID | Pertanyaan | Dampak | Rekomendasi |
|---|---|---|---|
| Q17 | Membalik PRD 5.2 dan keputusan riset "tidak membangun toko online sendiri": bangun `sales.storefront` (E-Katalog, kurir mock)? | Gelombang 4 (PAR-18) | Ya, sebagai modul mati bawaan, penyedia kurir tiruan. Arahan user 10 Des 2026 menjadi dasar; konfirmasi pendiri |
| Q18 | Membalik penundaan "IMEI dan multi satuan" di PRD 5.2 | PAR-06, PAR-20 | Ya, sebagai modul (`retail.units` P1, `retail.imei` P3) |
| Q19 | Metode HPP | PAR-13 | Hanya "harga beli terakhir" (bawaan) dan "rata-rata bergerak"; FIFO dan LIFO tidak dibangun |
| Q20 | Kuota penyimpanan gambar dan harga tambahan | PAR-01 | Kuota teknis bawaan (mis. 500 MB per usaha, angka asumsi), tanpa paywall selama pilot; harga menunggu Q8 |
| Q21 | Selfie absensi (data pribadi) | PAR-14 | Tidak dibangun sampai ada kebijakan persetujuan dan retensi |
| Q22 | PPOB | — | Tidak direncanakan; buka lagi hanya bila ada mitra berizin |
| Q23 | Pinjaman modal lewat mitra | — | Tidak direncanakan; butuh pendapat hukum |
| Q24 | Kurir nyata (Anteraja, TIKI, J&T, JNE, SiCepat, POS) dan tarif | PAR-18 | Penyedia tiruan sekarang; kontrak agregator pengiriman setelah ada keputusan |
| Q25 | Referral, misi hadiah, bundel langganan 6/12/24 bulan | PAR-23 | Bundel: struktur data saja, angka menunggu Q8; referral dan misi tidak |
| Q26 | Aplikasi desktop terbungkus | — | Tunda; PWA di peramban desktop cukup untuk pilot |
| Q27 | Penyedia nyata untuk Jurnal.id, pengenal teks faktur (AI Invoicing), WhatsApp, QRIS | PAR-21, PAR-22 | Semua di balik pola penyedia tiruan; kontrak dan biaya diputuskan setelah pilot |

## 7. Ringkasan celah menurut prioritas

P1 (setara di staging, umum di UMKM):

| ID celah | Satu baris | Tugas |
|---|---|---|
| P6, B6, G9 | Foto produk, logo usaha, pemakaian penyimpanan | PAR-01 |
| X1 | Master diskon siap pakai (persen atau rupiah) | PAR-02 |
| T6, R1, R2, R10 | Pemasukan dan pengeluaran lain, Laba Rugi sederhana, nilai persediaan (modal stok) | PAR-03 |
| S5, S6 | Impor dan ekspor pelanggan, laporan pelanggan | PAR-04 |
| P3, P5, S1 | Ekspor produk ke Excel, impor edit massal, aksi massal (arsip, kategori, harga), impor stok massal | PAR-05 |
| P9 | Multi satuan, konversi, harga grosir (`retail.units`) | PAR-06 |
| P8, S9 | Tipe pelanggan dan harga per tipe (`retail.price_types`) | PAR-07 |
| (staging) | Semua penyedia tiruan dan modul bisa diuji di staging; seed demo | PAR-00, PAR-24 sampai PAR-28 |

P2 dan P3: lihat kolom "Pri." di bagian 3 dan daftar tugas di rencana.
