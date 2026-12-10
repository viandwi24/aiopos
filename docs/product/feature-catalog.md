# Katalog fitur

Setiap fitur punya ID tetap. ID dipakai di backlog, nama cabang Git, dan nama tes. Fitur yang dihapus tidak dipakai ulang ID-nya.

Format setiap fitur:

- **Tujuan**: masalah yang diselesaikan.
- **Aturan bisnis**: perilaku yang harus benar, termasuk kasus tepi.
- **Kriteria terima**: kondisi yang diuji QA. Semua harus lulus agar fitur selesai.
- **Izin**: kode izin dari `docs/architecture/auth-and-roles.md`.

Rincian setiap fitur kasir inti (tujuan, aturan bisnis, kriteria terima, izin) ada di **spec modulnya** di `docs/specs/`, satu berkas per domain kode, supaya agent dan engineer cukup membaca spec modul yang disentuh. Berkas ini hanya indeks.

Kriteria terima CORE-34, CORE-35, dan CORE-36 ada di spec modulnya (`sales.md`, `platform.md`); uji acuannya T34, T35, T36 di docs/qa/test-plan.md (PR #61, belum ada di main). Nilai bawaan yang diputuskan 8 Des 2026 (semua bisa diatur, dikonfirmasi nanti): batas diskon kasir 0%, supervisor 20%, manajer 50%, pemilik 100% (CORE-12); split rata dibulatkan ke bawah, sisa ke bagian terakhir (CORE-15); kunci otomatis 10 menit (CORE-06); masa berlaku QRIS mock 15 menit (CORE-17); tautan struk digital 12 bulan (CORE-22); laba kotor = subtotal setelah diskon, sebelum pajak dan biaya layanan, dikurangi modal (CORE-31).

---

## 1. Kasir inti (MVP)

| ID | Fitur | Spec |
|---|---|---|
| CORE-01 | Daftar dan buat usaha | `docs/specs/tenancy.md` |
| CORE-02 | Preset jenis usaha | `docs/specs/tenancy.md` |
| CORE-03 | Outlet | `docs/specs/tenancy.md` |
| CORE-04 | Pasang perangkat | `docs/specs/devices.md` |
| CORE-05 | Staf, peran, dan PIN | `docs/specs/staff.md` |
| CORE-06 | Ganti kasir dengan PIN | `docs/specs/staff.md` |
| CORE-07 | Persetujuan supervisor | `docs/specs/staff.md` |
| CORE-08 | Katalog: kategori, produk, varian | `docs/specs/catalog.md` |
| CORE-09 | Opsi tambahan (modifier) | `docs/specs/catalog.md` |
| CORE-10 | Impor produk dari Excel | `docs/specs/catalog.md` |
| CORE-11 | Keranjang dan transaksi | `docs/specs/sales.md` |
| CORE-12 | Diskon | `docs/specs/sales.md` |
| CORE-13 | Pajak, biaya layanan, dan pembulatan | `docs/specs/sales.md` |
| CORE-14 | Tagihan terbuka | `docs/specs/sales.md` |
| CORE-15 | Split bill | `docs/specs/sales.md` |
| CORE-16 | Pembayaran tunai | `docs/specs/payments.md` |
| CORE-17 | QRIS dinamis | `docs/specs/payments.md` |
| CORE-18 | Metode manual | `docs/specs/payments.md` |
| CORE-19 | Pembayaran campuran | `docs/specs/payments.md` |
| CORE-20 | Kasbon | `docs/specs/customers.md` |
| CORE-21 | Struk cetak | `docs/specs/receipts.md` |
| CORE-22 | Struk digital lewat WhatsApp | `docs/specs/receipts.md` |
| CORE-23 | Batal (void) | `docs/specs/sales.md` |
| CORE-24 | Refund | `docs/specs/sales.md` |
| CORE-25 | Shift dan laci kas | `docs/specs/cash.md` |
| CORE-26 | Kas masuk dan keluar | `docs/specs/cash.md` |
| CORE-27 | Tutup kasir buta | `docs/specs/cash.md` |
| CORE-28 | Stok dasar | `docs/specs/stock.md` |
| CORE-29 | Penyesuaian dan stock opname | `docs/specs/stock.md` |
| CORE-30 | Pelanggan | `docs/specs/customers.md` |
| CORE-31 | Lima laporan standar | `docs/specs/reports.md` |
| CORE-32 | Ringkasan di HP pemilik | `docs/specs/reports.md` |
| CORE-33 | Offline | `docs/specs/sync.md` |
| CORE-34 | Riwayat transaksi dan cetak ulang | `docs/specs/sales.md` |
| CORE-35 | Log audit | `docs/specs/platform.md` |
| CORE-36 | Ekspor data | `docs/specs/platform.md` |
| CORE-37 | Atur cepat toko | `docs/specs/onboarding-quick-setup.md` |

## 2. Modul dan kemampuan paket

Modul menyala per usaha, punya masa coba, dan tidak mengubah alur kasir inti. Kontrak teknisnya ada di `docs/architecture/module-system.md`.

| ID | Modul | Tahap | Ringkasan cakupan | Rujukan kompetitor |
|---|---|---|---|---|
| MOD-01 | Meja | 2 | Denah per area, status meja, pindah dan gabung meja, tagihan per meja | Qasir Pro Plus, Kasir Pintar Food Menu |
| MOD-02 | Layar dapur dan printer dapur | 2 | Tiket per stasiun, printer per kategori, waktu tunggu, tanda siap | Kasir Pintar: struk dapur per kategori, Kitchen Management |
| MOD-03 | Resep dan bahan baku | 2 | Resep per varian, stok bahan berkurang otomatis, HPP per menu | Kasir Pintar plugin Bahan Baku |
| MOD-04 | Pesan lewat QR | 2 | Pelanggan memesan dari meja tanpa aplikasi; pesanan masuk ke daftar yang sama | Kasir Pintar QR Order |
| MOD-05 | Loyalti dan promo | 2 | Poin, tingkat member, promo berjadwal dengan syarat dan hadiah | Kasir Pintar Promosi dan Poin |
| MOD-06 | Pesanan online | 2 | Pesanan ojek online masuk ke satu daftar; bergantung pada ketersediaan integrasi mitra | Qasir: tipe order ojol (manual) |
| MOD-07 | Pembelian dan supplier | 3 | Purchase order, terima barang, hutang supplier | Kasir Pintar Pembelian |
| MOD-08 | Absensi dan jadwal | 3 | Jadwal shift karyawan, absensi dari perangkat kasir, rekap untuk penggajian | Kasir Pintar StaffPlus |
| MOD-09 | Akuntansi | 3 | Jurnal otomatis dari penjualan, kas, dan pembelian; laba rugi; ekspor | Kasir Pintar integrasi Jurnal.id |
| MOD-10 | Broadcast WhatsApp | 3 | Kirim promo ke segmen pelanggan dengan persetujuan | Iklan Blazwa di Kasir Pintar |
| MOD-11 | Marketplace | 3 | Sinkron stok dengan marketplace | Kasir Pintar Olshopin (berbeda pendekatan) |
| MOD-12 | Satuan dan grosir (`retail.units`) | 3 | Multi satuan, konversi ke satuan dasar, harga bertingkat per jumlah | Kasir Pintar tipe Multi Satuan |
| MOD-13 | Tipe pelanggan dan harga (`retail.price_types`) | 3 | Harga per tipe pelanggan (Umum, Reseller, Grosir) | Kasir Pintar tipe harga |
| MOD-14 | Paket (`retail.bundles`) | 3 | Satu produk paket mengurangi stok isinya | Kasir Pintar tipe Paket |
| MOD-15 | IMEI dan nomor seri (`retail.imei`) | 3 | Satu nomor hanya terjual sekali, riwayat per nomor | Kasir Pintar tipe Multi IMEI |
| MOD-16 | Komisi staf (`staff.commission`) | 3 | Grup, aturan persen, laporan komisi per periode | Kasir Pintar komisi staf |
| MOD-17 | Toko online (`sales.storefront`) | 3 | Halaman toko publik, halaman tautan, ongkir, kurir tiruan | Kasir Pintar E-Katalog, Linkpintar |
| PKG-01 | Multi-outlet | 3 | Banyak outlet, harga per outlet, transfer stok, laporan gabungan | Paket Tumbuh, bukan modul |
| PKG-02 | Kiosk, layar pelanggan, layar antrean | 3 | Peran perangkat tambahan dari aplikasi yang sama | Kasir Pintar Kaspin Kiosk |
| PKG-03 | Gateway pembayaran kedua dan rekonsiliasi | 3 | Rute metode ke penyedia, cadangan, laporan pencairan | — |

## 3. Paritas Kasir Pintar (PAR-01 sampai PAR-23)

Rencana dan bukti per tugas: `docs/plans/active/parity-kasirpintar.md`. Dasar kemampuan pesaing: `docs/product/research/gap-analysis-2026-12.md`. Status: **selesai** = dibangun dan lulus tes otomatis; **sebagian** = ada, dengan celah yang tertulis; **belum** = belum dibangun. Belum satu pun diuji di peramban atau di staging oleh penguji; tinjauan agent terpisah dan QA masih berjalan (PAR-26 sampai PAR-27). Penyedia nyata (kurir, QRIS, Jurnal.id, pengenal teks) hanya tiruan.

| ID | Fitur | Jenis | Status | Spec | Celah yang tercatat |
|---|---|---|---|---|---|
| PAR-01 | Foto produk, logo usaha, penyimpanan dan kuota | core | selesai | `docs/specs/catalog.md`, `docs/specs/receipts.md`, `docs/specs/platform.md` | WebP ditolak (butuh dependensi baru); `.env.example` belum memuat `STORAGE_*` |
| PAR-02 | Diskon siap pakai | core | selesai | `docs/specs/sales.md` | — |
| PAR-03 | Keuangan sederhana, Laba Rugi, nilai persediaan | core | selesai | `docs/specs/finance.md`, `docs/specs/reports.md` | MDR belum masuk laba rugi |
| PAR-04 | Pelanggan: impor, ekspor, laporan | core | selesai | `docs/specs/customers.md` | — |
| PAR-05 | Produk: ekspor, impor edit, aksi massal, impor stok | core | selesai | `docs/specs/catalog.md`, `docs/specs/stock.md` | — |
| PAR-06 | `retail.units` multi satuan dan harga grosir | modul | sebagian | `docs/specs/modules/retail-units.md` | Kolom satuan di impor produk dan bagian Satuan di sheet produk belum; satuan tidak ikut harga outlet; pembelian dan resep tetap satuan stok |
| PAR-07 | `retail.price_types` tipe pelanggan dan harga | modul | selesai | `docs/specs/modules/retail-price-types.md` | Satuan dasar saja; tidak berlaku di toko online; impor pelanggan inti tanpa kolom tipe |
| PAR-08 | Laporan: kategori, refund dan batal, pengunjung, poin, promosi | core | selesai | `docs/specs/reports.md` | — |
| PAR-09 | `staff.commission` komisi staf | modul | selesai | `docs/specs/modules/staff-commission.md` | Hanya kasir penutup; tanpa target bertingkat; bukan pembayaran komisi |
| PAR-10 | Penilaian toko dari struk digital | core | selesai | `docs/specs/receipts.md` | — |
| PAR-11 | QR Order lanjutan (masa aktif, bayar sekarang) | modul | selesai | `docs/specs/modules/fnb-qr-order.md` | Pesanan lunas sampai ke kasir saat status dibaca |
| PAR-12 | Loyalti lanjutan: poin per barang, hadiah barang, impor dan reset | modul | selesai | `docs/specs/modules/loyalty-promo.md` | — |
| PAR-13 | Pembelian lanjutan: retur supplier, HPP rata-rata, impor supplier, laporan | modul | selesai | `docs/specs/modules/inventory-purchasing.md` | Pembekuan retur setelah barang dikirim belum ada pemicunya; FIFO dan LIFO sengaja tidak |
| PAR-14 | Absensi lanjutan: radius, lembur, jadwal massal | modul | selesai | `docs/specs/modules/staff-attendance.md` | Selfie sengaja tidak (Q21) |
| PAR-15 | Label, barcode, pembuat varian | core | selesai | `docs/specs/catalog.md` | Code 128 belum diuji dengan pemindai nyata |
| PAR-16 | Pajak ganda, biaya tambahan, laporan pajak dan biaya | core (uang) | selesai | `docs/specs/sales.md`, `docs/specs/reports.md` | `applies_to product_flag` tidak dibuat; split per item ditolak bila ada biaya tetap |
| PAR-17 | `retail.bundles` paket | modul | selesai | `docs/specs/modules/retail-bundles.md` | Isi paket tidak tampil di struk atau keranjang; penjualan offline yang tiba terlambat setelah paket diubah memakai isi saat itu |
| PAR-18 | `sales.storefront` toko online, halaman tautan, kurir tiruan | modul | sebagian | `docs/specs/modules/sales-storefront.md` | Selisih pembulatan tagihan kasir dan total pesanan; tanpa reservasi stok; tanpa foto produk di halaman publik; kurir nyata Q24 |
| PAR-19 | Akun, profil toko, struk lanjutan, bunyi QRIS | core | selesai | `docs/specs/tenancy.md`, `docs/specs/receipts.md`, `docs/specs/payments.md` | Titik peta toko hanya di modul absensi |
| PAR-20 | `retail.imei` nomor seri | modul | selesai | `docs/specs/modules/retail-imei.md` | Tombol Bayar tidak diblokir bila nomor kurang (server menandai); laporan selisih stok vs unit belum ada; impor berkas belum ada |
| PAR-21 | Sambungan akuntansi (Jurnal.id) tiruan | modul | selesai | `docs/specs/modules/finance-accounting.md` | Status "mengirim" belum ada; tanpa pengulangan otomatis; tidak diisi di seed |
| PAR-22 | AI Invoicing tiruan | modul | selesai | `docs/specs/modules/inventory-purchasing.md` | Faktur contoh belum diisi di seed; penyedia nyata Q27 |
| PAR-23 | Kumpulan kecil: basis kas, kartu member QR, impor promosi, transfer langsung, bundel langganan | core | sebagian | `docs/specs/customers.md`, `docs/specs/reports.md`, `docs/specs/modules/loyalty-promo.md`, `docs/specs/stock.md`, `docs/specs/billing.md` | Tabel MDR dan laporan MDR belum dibangun; bundel langganan hanya struktur (Q8) |
