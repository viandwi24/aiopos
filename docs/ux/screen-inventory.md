# Daftar layar

Rancangan visual ada di kanvas "Rancangan UI POS": https://claude.ai/artifact/HECkSEH6w4LmumB5cXxFLE

Status:

- **Ada**: sudah ada di kanvas dan sesuai keputusan terbaru.
- **Revisi**: ada di kanvas tetapi harus diubah mengikuti keputusan di dokumen ini.
- **Belum**: belum dirancang.

Kolom "Di kode" menyebut tempat layar itu sudah dibangun (rute SvelteKit di `apps/pos/src/routes` atau `apps/web/src/routes`, komponen di `apps/pos/src/lib/cashier/components`), dicocokkan dengan rute pada 9 Des 2026. "—" berarti belum ada di kode. Status kanvas dan kode bisa berbeda: kode mengikuti spec, kanvas menyusul.

## 1. Aplikasi kasir (tablet)

| ID | Layar | Fitur | Status | Catatan revisi | Di kode |
|---|---|---|---|---|---|
| K-01 | Pasang perangkat (masukkan kode) | CORE-04 | Belum | | `/pasang` |
| K-02 | Layar PIN dan pilih kasir | CORE-05, 06 | Belum | Menampilkan nama perangkat dan outlet | `pin-screen.svelte` di `/kasir` |
| K-03 | Buka shift (kas awal) | CORE-25 | Belum | | `shift-dialog.svelte` |
| K-04 | Kasir: grid produk dan keranjang | CORE-11 | Revisi | Tambah nama kasir aktif yang bisa diketuk, indikator sinkron, tombol tagihan terbuka; buang rail "Meja" dan "Dapur" (modul) | `/kasir` (`product-grid`, `cart-panel`, `cashier-header`, `sync-indicator`) |
| K-05 | Pilih varian dan opsi tambahan | CORE-09 | Ada | | `variant-dialog.svelte`, `options-dialog.svelte` |
| K-06 | Diskon | CORE-12 | Ada | Tambah alur PIN supervisor di atas batas | `discount-dialog.svelte`, `approval-dialog.svelte` |
| K-07 | Pembayaran: tunai, QRIS, manual, campuran, kasbon | CORE-16 sampai 20 | Revisi | Kasbon dibangun (`kasbon-panel.svelte`): pelanggan, sisa kasbon dan batas, jatuh tempo bawaan 7 hari, nominal paling banyak sisa tagihan, di atas batas minta PIN supervisor. Masih kurang: keadaan QRIS offline | `payment-dialog.svelte`, `part-pay.svelte`, `kasbon-panel.svelte` |
| K-08 | QRIS menunggu, berhasil, kedaluwarsa | CORE-17 | Belum | Tiga keadaan dalam satu layar | — |
| K-09 | Pembayaran berhasil dan struk | CORE-21, 22 | Ada | Struk digital: "Kirim struk" (wa.me), "Salin tautan", lalu "Simpan sebagai pelanggan" untuk nomor yang diketik (`receipt-share.svelte`); pratinjau mengikuti pengaturan struk dan menampilkan QR | `receipt-share.svelte`, cetak di `lib/cashier/print` |
| K-10 | Daftar tagihan terbuka | CORE-14 | Revisi | Sekarang di layar "Pesanan"; buang kolom sumber ojol (modul) | `open-bills-dialog.svelte`, `bill-bar.svelte` |
| K-11 | Split bill | CORE-15 | Ada | | `split-dialog.svelte` |
| K-12 | Riwayat transaksi dan detail | CORE-34 | Belum | | `history-dialog.svelte` (Menu "Riwayat") |
| K-13 | Refund: pilih baris, alasan, metode | CORE-24 | Belum | | `refund-dialog.svelte` |
| K-14 | Batal item dan batal pesanan | CORE-23 | Belum | | `void-dialog.svelte` |
| K-15 | PIN supervisor (lapisan di atas layar mana pun) | CORE-07 | Belum | | `approval-dialog.svelte` |
| K-16 | Kas masuk dan keluar | CORE-26 | Belum | | `shift-dialog.svelte` (kas masuk/keluar), `shift-note-dialog.svelte` |
| K-17 | Tutup shift (buta) | CORE-27 | Revisi | Versi di kanvas menampilkan kas seharusnya dan selisih; kasir tanpa izin tidak boleh melihatnya | `shift-dialog.svelte` (tutup buta) |
| K-18 | Pilih atau tambah pelanggan | CORE-30 | Belum | Belum di kanvas; sudah dibangun di kode: `customer-dialog.svelte`: cari nama atau nomor HP (lokal), tambah offline, pakai di pesanan; dibuka dari keranjang, layar bayar (kasbon), dan Menu "Pelanggan" | `customer-dialog.svelte`, `customer-layer.svelte`, `customer-bar.svelte` |
| K-19 | Pelunasan kasbon | CORE-20 | Belum | Belum di kanvas; sudah dibangun di kode: `repay-dialog.svelte`: dari rincian pelanggan, sebagian atau penuh, tunai (kembalian, laci terbuka) atau metode lain; struk pelunasan dengan sisa kasbon | `repay-dialog.svelte` |
| K-20 | Status sinkron dan data tertunda | CORE-33 | Belum | | `sync-indicator.svelte`, `/perangkat` (jumlah tertunda) |
| K-21 | Pengaturan perangkat: printer, laci, kunci otomatis | CORE-21, 25 | Belum | | Sebagian: `/perangkat` (info perangkat, penyimpanan), kunci di Menu; pengaturan printer belum |

## 2. Admin web

| ID | Layar | Fitur | Status | Catatan revisi | Di kode |
|---|---|---|---|---|---|
| A-01 | Daftar dan masuk | CORE-01 | Sebagian | Di kanvas baru masuk. Daftar, OTP, dan lupa password sudah di kode | `/masuk`, `/daftar`, `/verifikasi`, `/lupa-password` |
| A-02 | Buat usaha dan pilih jenis | CORE-01, 02 | Ada (versi HP) | Dua isian: nama dan jenis. Outlet pertama otomatis; zona waktu tebakan dengan tautan "Ubah". Jenis usaha mengubah bawaan kasir | `/mulai` |
| A-03 | Pindah usaha | CORE-01 | Ada (admin web) | Pilih usaha di menu samping `/admin`; tampil jika akun punya lebih dari satu usaha | menu samping `/admin` |
| A-04 | Beranda | CORE-32 | Ada | Hapus kartu "Sumber pesanan" ojol di MVP | `/admin` |
| A-05 | Produk, kategori, varian, opsi | CORE-08, 09 | Ada | Formulir produk: hanya nama dan harga yang wajib. Kategori, varian, arsip: `/admin/produk` (#22); opsi tambahan menyusul | `/admin/produk`, `/admin/produk/opsi` |
| A-06 | Impor produk | CORE-10 | Belum | Belum di kanvas | `/admin/produk/impor` |
| A-07 | Stok, penyesuaian, opname | CORE-28, 29 | Ada | Hapus tab "Pembelian" dan "Transfer" di MVP | `/admin/stok`, `/admin/stok/riwayat`, `/admin/stok/opname`, `/admin/stok/opname/[id]` |
| A-08 | Transaksi dan detail | CORE-34 | Ada | | `/admin/transaksi`, `/admin/transaksi/[id]` |
| A-09 | Pelanggan dan kasbon | CORE-20, 30 | Ada | | `/admin/pelanggan`, `/admin/pelanggan/[id]`, `/admin/pelanggan/kasbon`, `/admin/pelanggan/kasbon/[id]` |
| A-10 | Laporan (lima tab) | CORE-31 | Revisi | Sesuaikan tab ke lima laporan standar | `/admin/laporan` (Ringkasan dengan tren harian), `/produk`, `/metode-bayar`, `/shift-kasir`, `/kasbon` |
| A-11 | Staf, peran, izin, PIN | CORE-05 | Ada | Tambah kolom PIN; buang absensi (modul) | `/admin/staf` |
| A-12 | Outlet, perangkat, kode pasang | CORE-03, 04 | Sebagian | Perangkat, kode pasang 6 digit, dan cabut ada di `/admin/perangkat` (#20). Pengaturan outlet menyusul | `/admin/perangkat`, tab Outlet di `/admin/pengaturan` |
| A-13 | Pajak, biaya layanan, pembulatan | CORE-13 | Ada | | tab Uang di `/admin/pengaturan` |
| A-14 | Metode pembayaran dan QRIS | CORE-17, 18 | Belum | | tab Pembayaran di `/admin/pengaturan`, QRIS di `/admin/pembayaran` |
| A-15 | Struk (lima pilihan dengan pratinjau) | CORE-21 | Belum | | tab Struk di `/admin/pengaturan` (pratinjau) |
| A-16 | Log audit | CORE-35 | Ada | `/admin/audit` | `/admin/audit` |
| A-17 | Ekspor data | CORE-36 | Ada | `/admin/pengaturan/data`, bersama akses dukungan (US-152) | `/admin/pengaturan/data` |
| A-18 | Pembayaran tanpa penjualan (dulu "yatim") | CORE-17 | Belum | Ada di bawah menu Lainnya, bersama Cocokkan pembayaran (`/admin/rekonsiliasi`) | `/admin/pembayaran` (tautkan ke pesanan, dikembalikan di luar aplikasi) |
| A-19 | Kelola modul | — | Ada | Satu-satunya tempat menyalakan modul: dikelompokkan per kategori, tiap modul satu kalimat, kalimat masa coba 14 hari sebelum menyalakan, modul contoh bertanda "Contoh". Langganan hanya menaut ke sini | `/admin/modul` |
| A-20 | Shift dan kas (daftar dan rincian) | CORE-25 sampai 27 | Belum | Belum di kanvas | `/admin/shift`, `/admin/shift/[id]` (komponen kas seharusnya, pembayaran per metode, "Pembayaran kasbon") |
| A-21 | Tinjauan sinkron | CORE-33 | Belum | Belum di kanvas | `/admin/sinkron` |
| A-22 | Lainnya | — | Ada | Satu butir menu untuk yang jarang dipakai: Langganan, Perlu ditinjau, Pembayaran QRIS, Cocokkan pembayaran, Log audit, Data dan akses, Integrasi. Daftar mengikuti izin pengguna | `/admin/lainnya` |

## 3. Ringkasan pemilik (HP)

| ID | Layar | Fitur | Status | Di kode |
|---|---|---|---|---|
| H-01 | Ringkasan hari ini | CORE-32 | Ada | `/owner` |
| H-02 | Shift dan selisih | CORE-27 | Belum | — |
| H-03 | Kasbon jatuh tempo | CORE-20 | Belum | — |

## 4. Publik

| ID | Layar | Fitur | Status | Di kode |
|---|---|---|---|---|
| P-01 | Struk digital (`/struk/[token]`) | CORE-22 | Ada | `/struk/[token]` |

## 5. Tahap 2 dan 3 (sudah ada di kanvas sebagai eksplorasi)

Denah meja, layar dapur, pesan lewat QR, dan halaman admin modul (resep, pesanan online, marketplace, loyalti, broadcast, pembelian, multi-outlet, absensi, akuntansi) sudah ada di kanvas. Layar-layar ini **tidak** dikerjakan di MVP dan perlu ditinjau ulang sebelum Tahap 2 dimulai.
