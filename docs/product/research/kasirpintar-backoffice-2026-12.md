# Kasir Pintar: isi backoffice (pengamatan 2026-12-10)

Sumber: backoffice web Kasir Pintar versi 0.3.9 (2026-11-12), akun pemilik milik tim, dibaca langsung
di browser. Hanya label menu, fitur, dan aturan yang terlihat; bukan salinan teks. Aplikasi kasir
(Android/iOS/desktop) dan Backoffice V2 belum dibaca. Harga di sini adalah harga mereka saat itu,
bukan harga kita.

## 1. Model bisnis

- Langganan "Kasir Pintar Pro" + plugin berbayar per bulan, dibayar lewat deposit "Coin Premium"
  (QRIS, VA, e-wallet, minimarket, kartu kredit, transfer manual dengan bukti, voucher/token).
- Plugin satuan (harga/bulan, banyak yang "gratis sampai" tanggal tertentu, sebagian "coba 7 hari"):
  Business Account, Bahan Baku, Desktop, POS Offline, Food Menu (QR order), StaffPlus (absensi).
- Bundling 6 bulan / 1 tahun / 2 tahun dengan diskon 10–26%, tidak bisa pindah paket, tidak bisa refund.
- Staf: gratis 5, lebih dari itu bayar per staf.
- Penyimpanan gambar: gratis 10 MB, paket 50 / 100 / 500 / 1000 MB.
- Program referral (komisi 20% tagihan teman; "Nambah Cuan" komisi per top up), misi hadiah
  (gamifikasi), PPOB (pulsa, data, PLN, game, pascabayar PGN/PLN/Telkom/PDAM/BPJS/PBB/multifinance
  dengan saldo deposit dan biaya layanan toko), pinjaman modal lewat mitra (berbagi data transaksi).
- Bulk deposit dari pusat ke cabang.

## 2. Menu backoffice

**Dashboard**: ringkasan, opsi "tampilkan pendapatan/untung sebelum piutang dibayar".

**Database**
- Barang atau Jasa: tambah, import, export/import edit, export barcode (C128, EAN-13, EAN-8, QR),
  "Label Maker", manajemen bulk, hapus terpilih. Tipe barang: Default, Tipe Harga (harga per tipe
  pelanggan), Multi Satuan (satuan dan grosir), Varian (1 atau 2 variasi), Multi IMEI, Paket,
  Bahan Baku, Add On. Konversi satuan (kg, ons, gr, L, ml, cl, kodi, lusin, pcs, m, cm, dm).
- Manajemen Stok (import/export stok), Kategori, Stok Opname (per role Owner/Admin/Manajer/Kasir).
- Pelanggan: tambah, import/export, set/import poin, laporan pelanggan, QR code pelanggan, atur
  kolom, detail (jumlah transaksi, total, rata-rata belanja, terakhir datang). Tipe Pelanggan.
  Integrasi Blazwa (WhatsApp) untuk ekspor data pelanggan.
- Supplier: tambah, import/export.
- Diskon (persen/rupiah), Pajak (banyak pajak), Modul Biaya (biaya tambahan), Cash Drawer (beberapa laci).
- Marketing: Promosi (import template, export), Poin (dapat poin per transaksi atau per
  barang/kategori; tukar poin jadi diskon % / Rp atau jadi barang; reset; aktif massal), Komisi
  (grup komisi staf, jadwal).

**Transaksi**: Penjualan, Pembelian (termasuk "AI Invoicing": foto/PDF faktur jadi draft pembelian),
Keuangan (pemasukan/pengeluaran lain).

**Laporan**: Laba Rugi (penjualan, HPP, pemasukan/pengeluaran lain, MDR, komisi), Keuangan,
Penjualan (transaksi, data transaksi dengan multipayment dan tipe tunai/kredit, per barang, per
kategori, bahan baku terpakai/sisa), Pembelian, Poin (per pelanggan, penukaran, barang berpoin),
Hutang & Piutang (bayar bertahap, riwayat), Modal (sisa modal stok), Retur (penjualan, pembelian),
Shift (per cash drawer), Biaya (penjualan, pembelian, MDR), Pajak, PPOB, Pengunjung (per jam/hari/
bulan), Promosi (transaksi berpromo, barang), Penilaian Toko (ulasan bintang 1–5 dari struk
online), Absensi Staf (jadwal, terlambat, lembur, jarak lokasi), Komisi Staf. Unduh laporan butuh
captcha.

**Cabang**: dashboard pusat (harian/bulanan), tambah cabang, salin barang dari pusat ke cabang
(Business Account), manajemen barang cabang, transfer barang (tanpa konfirmasi atau dengan
konfirmasi: terima semua / tolak dengan alasan / cek manual jumlah kurang), laporan transfer,
bulk pembayaran.

**Pengaturan**
- Profil, ganti password.
- Toko Fisik (logo, alamat, titik lokasi peta, telepon terverifikasi, negara, bidang usaha, metode
  HPP Default/FIFO/LIFO/Average, mata uang).
- Toko Online (Olshopin: tema toko, katalog online), Linkpintar (halaman link-in-bio: toko online,
  marketplace, sosial media, menu kustom, analitik, daftar IP pengunjung).
- QR Order: buku menu, simulasi, notifikasi ke akun staf, masa aktif QR (3/6/12/24 jam), alur
  "bayar nanti" atau "bayar sekarang" (QRIS), add-on, menu per kategori atau semua.
- Pembayaran: metode pembayaran (termasuk EDC BCA, tabel MDR per jenis kartu), pajak default,
  biaya layanan (%), pembulatan (pembagi, ke atas).
- Penyimpanan, Reset Data (pilih jenis data atau laporan per tahun/bulan, dengan OTP email;
  laporan lebih dari 5 tahun ke Archive).
- Struk: logo, cetak otomatis, nomor/kode struk, nomor urut, satuan, alamat pelanggan, total
  kuantitas, kolom tanda tangan hutang, tipe harga, pisah biaya admin, poin akhir, sembunyikan
  persentase pajak, struk online + kritik saran (link atau QR), foto toko.
- Manajemen Staf: role Administrator, Manajer, Otorisator, Kasir; hak akses per staf; fitur
  otorisasi. Absensi: jadwal per staf, jadwal massal, radius absensi 20–300 m dari titik toko,
  selfie.
- Akses Bantuan: beri akses sementara ke tim dukungan tanpa berbagi password.
- Tampilan Backoffice: warna menu, gaya breadcrumb.

**E-Katalog**: daftar pesanan online (status belum dibayar → konfirmasi → diproses → dikirim →
diterima → selesai/retur/batal), pembayaran transfer/e-wallet/QRIS atau bayar langsung,
pengiriman kurir (Anteraja, TIKI, J&T, JNE, SiCepat, POS, dll.), ambil sendiri, COD, kurir mandiri
dengan ongkir per kota.

**Integrasi**: QRIS lewat Winpay, akuntansi ke Jurnal.id, notifikasi suara QRIS, pengajuan EDC
BCA, DANA.

**Aplikasi**: Kasir Pintar Pro (Android), POS iOS, Desktop (Windows, macOS), Dashboard (aplikasi
pemilik), mode offline sebagai plugin.
