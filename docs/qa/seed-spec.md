# Spek data seed dan akun uji

Penulis: Laras (QA). Dipakai Dimas untuk membuat seeder, dan QA untuk menguji staging. Daftar uji yang memakai data ini ada di `docs/qa/test-plan.md`.

## 1. Prinsip

- Semua data fiktif. Tidak ada nama, nomor HP, atau email asli. Nomor HP memakai blok `0899 0000 00xx`, email memakai domain `.invalid`.
- Seed hanya berjalan di lokal dan staging, tidak pernah di produksi (seeder menolak jalan jika lingkungan = produksi).
- Seed **idempoten dan bisa direset**: satu perintah (nama ditetapkan Dimas) menghapus tiga usaha uji di bawah lalu membuatnya ulang dari nol. QA butuh perintah atau endpoint khusus staging untuk itu, supaya setiap putaran uji mulai dari keadaan yang sama.
- Tanggal transaksi seed relatif terhadap hari seed dijalankan (H-1 = kemarin), dalam zona waktu `Asia/Jakarta`. Angka rupiah di bawah tetap.
- Uang memakai aturan `docs/architecture/data-model.md` bagian 4. Semua angka total di dokumen ini sudah dihitung dengan aturan itu dan harus cocok dengan hasil kode; selisih = bug (atau dokumen ini salah, dan diperbaiki lewat PR).

## 2. Rahasia: hanya di Vault dan env, tidak di repo

Dokumen ini hanya memuat **nama akun dan peran**. Nilai berikut tidak pernah ditulis di repo, issue, PR, atau channel:

| Rahasia | Cara masuk ke staging | Disimpan QA di |
|---|---|---|
| Password akun admin (semua akun uji) | Env seeder, diisi Keith di Dokploy (usulan nama: `SEED_ACCOUNT_PASSWORD`) | Vault, satu item per akun |
| PIN staf | Env seeder (usulan nama: `SEED_PIN_<PERAN>`), atau PIN acak yang dicetak seeder ke log staging yang hanya dibaca Keith/Bima | Vault, di item akun yang sama |
| Kode OTP mock staging | Env aplikasi (usulan nama: `OTP_MOCK_CODE`), hanya aktif di staging dan lokal | Vault |

Nama env final ditetapkan Dimas dan dicatat di tempat env lain (`deploy/staging`). Nilainya diminta ke Keith lewat pesan langsung, bukan di channel.

## 3. Usaha

| Kode | Nama | Jenis | Paket | Tujuan |
|---|---|---|---|---|
| A | Kopi Senja Demo | Kafe dan restoran | Uji penuh (tanpa batas paket) | Usaha utama untuk hampir semua uji |
| B | Toko Uji Dua | Toko retail | Gratis | Uji preset retail, batas paket gratis, dan pindah usaha. Dimiliki pemilik yang sama dengan A |
| C | Warung Tetangga | Lainnya | Gratis | Penjaga isolasi tenant. Dimiliki pemilik lain. Tidak boleh pernah tampil untuk akun A atau B |

Usaha A dan B dimiliki **Rani**. Usaha C dimiliki **Tono**.

### 3.1 Pengaturan usaha A (nilai awal)

| Pengaturan | Nilai |
|---|---|
| Zona waktu | `Asia/Jakarta` |
| Pajak | 11% (1.100 basis poin), **belum termasuk** harga |
| Pajak mencakup biaya layanan | Tidak |
| Biaya layanan | Mati (dinyalakan 5% oleh uji CORE-13 saja) |
| Pembulatan | Mati (diuji Rp100 terdekat oleh CORE-13) |
| Tipe pesanan | Aktif: di tempat, bawa pulang, antar |
| Cetak otomatis setelah bayar | Mati (printer = mock) |
| Wajib shift | Ya |
| Kunci otomatis | 10 menit |
| Metode bayar aktif | Tunai, QRIS (mock), Kartu (EDC), Transfer, Kasbon |
| Batas diskon tanpa persetujuan | Kasir 0%, supervisor 20%, manajer 50%, pemilik 100% (keputusan #62) |
| Batas selisih kas tanpa catatan | Rp5.000 |
| Batas kasbon bawaan pelanggan | Rp200.000 |

Usaha B memakai nilai yang sama kecuali preset retail dan paket gratis. Usaha C memakai nilai bawaan aplikasi.

### 3.2 Outlet

| Usaha | Outlet | Kode | Catatan |
|---|---|---|---|
| A | Senja Menteng | `KSM` | Satu-satunya outlet aktif |
| A | Senja Lama | `KSL` | Sudah **diarsipkan**, punya 0 transaksi. Dipakai uji "arsip melepas perangkat" bersama outlet baru buatan QA |
| B | Toko Dua Pusat | `TDP` | Satu outlet |
| D | Grosir Pusat | `TGP` | Outlet utama usaha grosir |
| D | Grosir Cabang | `TGC` | Outlet kedua (demo multi-outlet, tujuan transfer stok) |
| C | Warung Pusat | `WRP` | Satu outlet |

Perangkat kasir (K1, K2) **tidak** disediakan seed. QA memasangnya sendiri lewat alur CORE-04 (di dua profil browser terpisah) sebagai langkah awal setiap putaran uji. Ini sekaligus menguji pemasangan.

## 4. Akun uji

Semua akun admin memakai nomor HP fiktif dan email `.invalid`. Password dan PIN: lihat bagian 2.

| Nama | Usaha | Peran | Akun admin | PIN | Catatan |
|---|---|---|---|---|---|
| Rani Pemilik | A, B | `owner` | ya, HP `0899 0000 0001`, `rani.qa@pos-test.invalid` | 6 digit | Pemilik dua usaha |
| Budi Manajer | A | `manager` | ya, `budi.qa@pos-test.invalid` | 6 digit | Punya akses admin web |
| Sari Supervisor | A | `supervisor` | tidak | 6 digit | Hanya PIN di perangkat |
| Dewi Kasir | A | `cashier` | tidak | 4 digit | Kasir utama uji |
| Eko Kasir | A | `cashier` | tidak | 6 digit | Kasir kedua (uji ganti kasir, K2) |
| Fitri Kasir | A | `cashier`, **nonaktif** | tidak | 4 digit | Harus ditolak di semua perangkat |
| Rani Pemilik (B) | B | `owner` | akun sama dengan Rani | sama | Dipakai uji batas paket gratis |
| Gita Kasir | B | `cashier` | tidak | 4 digit | Pengguna aktif kedua usaha B (penuh) |
| Tono Pemilik | C | `owner` | ya, HP `0899 0000 0002` | 6 digit | Pemilik lain, penjaga isolasi |

Nomor HP yang **tidak** ada di seed, dipakai uji pendaftaran baru: `0899 0000 0099`. Nomor yang sudah ada di seed: `0899 0000 0001`.

Dua PIN kasir A tidak boleh sama dan tidak boleh sama dengan PIN staf lain di usaha A (aturan CORE-05).

## 5. Katalog usaha A

Kategori: **Kopi**, **Non-Kopi**, **Makanan**, **Kemasan**, **Jasa**.

| # | Produk | Kategori | Harga | Modal | Stok | Catatan |
|---|---|---|---|---|---|---|
| P1 | Es Kopi Susu | Kopi | 22.000 | 9.000 | tidak dilacak | Punya grup opsi: Ukuran, Level gula, Topping |
| P2 | Americano | Kopi | 18.000 | 6.000 | tidak dilacak | Tanpa opsi |
| P3 | Matcha Latte | Non-Kopi | 26.000 | 11.000 | tidak dilacak | Grup opsi: Level gula |
| P4 | Nasi Goreng | Makanan | 28.000 | 12.000 | tidak dilacak | Catatan baris diuji di sini |
| P5 | Roti Bakar | Makanan | 20.000 | 8.000 | tidak dilacak | |
| P6 | Mie Goreng Spesial | Makanan | 30.000 | 13.000 | tidak dilacak | |
| P7 | Air Mineral 600 ml | Kemasan | 5.000 | 2.500 | 48 (min 12) | **Bebas pajak**, barcode `8990000000017` |
| P8 | Kopi Bubuk 250 g | Kemasan | 55.000 | 38.000 | 4 (min 5) | Sudah di bawah batas stok minimum, barcode `8990000000024` |
| P9 | Biji Kopi Curah (per kg) | Kemasan | 160.000 | 110.000 | 12,000 kg (min 2) | Jumlah desimal (timbang) |
| P10 | Kelas Latte Art | Jasa | 150.000 | 0 | tidak dilacak | Jenis jasa |
| P11 | Menu Musiman Lama | Makanan | 25.000 | 10.000 | tidak dilacak | **Sudah pernah terjual** (O7), dipakai uji arsip |

SKU otomatis untuk semua produk kecuali P7 (`SKU-AIR600`) dan P8 (`SKU-KBP250`), yang diisi supaya uji SKU ganda dan impor bisa berjalan.

### 5.1 Grup opsi (modifier)

| Grup | Pilih | Opsi (tambahan harga) | Dipasang di |
|---|---|---|---|
| Ukuran | wajib, tepat 1 | Reguler (0), Large (+4.000) | P1 |
| Level gula | wajib, tepat 1 | Normal (0), Kurang (0), Tanpa gula (0) | P1, P3 |
| Topping | opsional, maksimal 2 | Boba (+5.000), Extra shot (+6.000) | P1 |

Contoh hitung: Es Kopi Susu Large, Normal, Boba, 2 gelas = (22.000 + 4.000 + 5.000) × 2 = 62.000 sebelum pajak.

## 6. Pelanggan usaha A

| Nama | HP | Batas kasbon | Catatan |
|---|---|---|---|
| Bu Rina | `0899 0000 0011` | 200.000 | Punya kasbon O4 |
| Pak Anton | `0899 0000 0012` | 100.000 | Punya kasbon O6, sudah lewat jatuh tempo |
| Mbak Lia | `0899 0000 0013` | 200.000 | Tanpa kasbon, tanpa riwayat |

Usaha C punya pelanggan `ZZ-Bocor Pelanggan` dan produk `ZZ-Bocor Produk`. Kedua nama itu tidak boleh muncul di pencarian, laporan, ekspor, atau log audit akun A dan B.

## 7. Riwayat transaksi tetap (usaha A)

Semua lunas, kasir Dewi, outlet KSM, tarif pajak 11% belum termasuk, tanpa biaya layanan, tanpa pembulatan. Pesanan dibuat langsung oleh seeder (bukan lewat UI) dengan nomor struk sesuai format.

| Pesanan | Hari | Isi | Subtotal | Pajak | Total | Pembayaran |
|---|---|---|---|---|---|---|
| O1 | H-2 | 2× P1 + 1× P4 | 72.000 | 7.920 | **79.920** | Tunai 79.920 |
| O2 | H-2 | 1× P2 + 1× P5 | 38.000 | 4.180 | **42.180** | Transfer 42.180 |
| O3 | H-1 | 1× P3 + 1× P7 | 31.000 | 2.860 | **33.860** | QRIS 33.860 (mock) |
| O4 | H-1 | 2× P6 | 60.000 | 6.600 | **66.600** | Kasbon, Bu Rina, jatuh tempo H+3 |
| O5 | H-1 | 1× P1 + 1× P8 | 77.000 | 8.470 | **85.470** | Tunai 30.000 + Kartu 55.470 |
| O6 | H-6 | 1× P4 | 28.000 | 3.080 | **31.080** | Kasbon, Pak Anton, jatuh tempo H-3 |
| O7 | H-8 | 1× P11 | 25.000 | 2.750 | **27.750** | Tunai 27.750 |
| O8a | 12 bulan kurang 1 hari lalu | 1× P2 | 18.000 | 1.980 | **19.980** | Tunai 19.980 (batas retensi struk: tautan harus masih terbuka, T22.6; di luar semua laporan jendela 7 hari) |
| O8b | 12 bulan lebih 1 hari lalu | 1× P2 | 18.000 | 1.980 | **19.980** | Tunai 19.980 (batas retensi struk: tautan harus menampilkan "Struk sudah kedaluwarsa", T22.6; di luar semua laporan) |

Catatan hitung: pajak O3 hanya dari P3 (26.000 × 11% = 2.860); P7 bebas pajak. O7, O8a, dan O8b sengaja di luar jendela 7 hari.

### 7.1 Angka yang harus muncul di laporan (jendela H-6 sampai H-1, tanpa O7)

Untuk uji CORE-31 dan CORE-32. Basis laba kotor = subtotal setelah diskon, sebelum pajak dan biaya layanan, dikurangi modal (keputusan #62).

| Ukuran | Nilai |
|---|---|
| Jumlah transaksi | 6 |
| Subtotal (penjualan sebelum pajak) | 306.000 |
| Pajak | 33.110 |
| Total diterima/ditagih | 339.110 |
| Diskon, refund, biaya layanan | 0 |
| Modal terjual | 142.500 |
| Laba kotor | 163.500 |
| Rata-rata per transaksi (total) | 56.518 (339.110 / 6, dibulatkan) |

Per metode bayar: Tunai 109.920 (79.920 + 30.000), Transfer 42.180, QRIS 33.860, Kartu 55.470, Kasbon 97.680 (66.600 + 31.080). Jumlah = 339.110.

Per produk (jumlah): P1 3, P2 1, P3 1, P4 2, P5 1, P6 2, P7 1, P8 1. Nilai P1 = 66.000, P4 = 56.000, P6 = 60.000.

Kasbon: Bu Rina total 66.600, dibayar 0, sisa 66.600, jatuh tempo H+3. Pak Anton total 31.080, dibayar 0, sisa 31.080, jatuh tempo H-3 (terlambat 3 hari pada hari seed).

Stok setelah riwayat: P7 47 (48 dikurangi O3), P8 3 (4 dikurangi O5), P9 12,000 kg.

## 8. Skenario hitung referensi (untuk uji CORE-11 sampai CORE-24)

Dipakai berulang di test plan. Semua pada usaha A dengan pengaturan bagian 3.1 kecuali disebut lain.

| Kode | Kasus | Hasil yang harus keluar |
|---|---|---|
| H1 | 2× P1 + 1× P4 (vektor V1) | Subtotal 72.000, pajak 7.920, **total 79.920** |
| H2 | H1 + diskon pesanan 10% + biaya layanan 5% + pajak mencakup layanan + pembulatan terdekat Rp100 (vektor V2) | Diskon 7.200 (alokasi baris 4.400 dan 2.800), biaya layanan 3.240, pajak 7.484, pembulatan −24, **total 75.500** |
| H3 | 1× P1 dengan mode pajak **sudah termasuk** | Total 22.000, pajak di dalamnya 2.180 |
| H4 | 1× P1 + 1× P7 (P7 bebas pajak), belum termasuk | Subtotal 27.000, pajak 2.420, **total 29.420** |
| H5 | 1× P5 (20.000) + 1× P6 (30.000), diskon pesanan 10% | Diskon baris 2.000 dan 3.000 |
| H6 | 0,350 kg P9 | Baris 56.000, pajak 6.160, total 62.160 |
| H7 | H1 dibayar tunai 100.000 | Kembalian 20.080 |
| H8 | H1, refund 1× P1 | Nilai refund 22.000 + pajak 2.420 = **24.420**; sisa 55.500 (P1 24.420 + P4 31.080); status `partially_refunded` |
| H9 | H4 dibagi rata 3 orang | 9.806, 9.806, 9.808 (selisih Rp2 ke bagian terakhir; dibulatkan ke bawah, sisa ke bagian terakhir (keputusan #62)) |

Skenario shift terpadu untuk CORE-25 sampai CORE-27: kas awal 200.000; penjualan tunai H1 (uang diterima 100.000, kembalian 20.080, kas bersih 79.920); pelunasan kasbon tunai 40.000; kas masuk 50.000; kas keluar 30.000 (beli es batu); refund tunai 24.420. **Kas seharusnya = 315.500** (200.000 + 79.920 + 40.000 + 50.000 − 30.000 − 24.420).

## 9. Hal yang diminta dari seeder

1. Membuat semua yang ada di bagian 3 sampai 7 lewat jalur domain yang sama dengan aplikasi (bukan SQL langsung yang melompati aturan), kecuali riwayat bagian 7 yang boleh ditulis langsung asal angka tepat.
2. Satu perintah reset penuh, aman dijalankan ulang, menolak jalan di produksi.
3. Tidak mencetak password, PIN, atau kode OTP ke log yang bisa dibaca banyak orang.
4. OTP mock: kode tetap dari env, hanya aktif di lokal dan staging.
5. Printer mock dan penyedia QRIS mock tersedia di staging, dengan cara memicu "printer mati", "notifikasi QRIS terlambat", "notifikasi ganda", dan "tanda tangan salah" yang bisa dipakai QA tanpa mengubah kode (sakelar di halaman uji khusus staging, atau env).

## 10. Data demo paritas (PAR-25)

Seeder (`apps/api/cmd/seed`) membuat data demo untuk setiap fitur paritas. Semuanya fiktif: tarif pajak, biaya, ongkir, dan MDR yang tampil berlabel "contoh" dan bukan tarif berlaku; QRIS dan kurir memakai penyedia tiruan. Semua id diturunkan dari nama (jalan ulang tidak menggandakan), `reset` menghapus semuanya (`wipe` memakai urutan kunci asing dari database, jadi tabel baru ikut terhapus), dan tidak ada rahasia baru: nilai rahasia tetap dari `SEED_*`.

Usaha demo dan modul:

| Usaha | Peran | Modul menyala (aktif, bukan coba) |
|---|---|---|
| A, Kopi Senja Demo | Usaha kaya jenis F&B | fnb.tables, fnb.kitchen, fnb.recipes, fnb.qr_order, loyalty.promo, inventory.purchasing, staff.attendance, staff.commission, retail.bundles, sales.storefront, finance.accounting, insights.daily_tally |
| B, Toko Uji Dua | Usaha sederhana ("warung"): alur dasar tanpa modul | tidak ada |
| C, Warung Tetangga | Penjaga isolasi tenant (tetap) | tidak ada |
| D, Toko Grosir Demo (baru, retail, milik Rani) | Usaha kaya jenis retail | retail.units, retail.price_types, retail.imei, inventory.purchasing, finance.accounting, insights.daily_tally |

Riwayat 60 hari (A dan D, dari kemarin ke belakang; hari ini kosong): tunai, QRIS tiruan, kartu, transfer, campuran, kasbon, batal, dan refund sebagian atau penuh, satu shift tertutup per hari, jam sibuk bervariasi (pagi, siang, sore). Perhitungan memakai `sales/money` sendiri. Riwayat tidak memotong stok (barang berstok di katalog tetap sesuai bagian 5; riwayat hanya memakai barang tanpa lacak stok di A). Pesanan riwayat ada di perangkat riwayat `K9` yang sudah dicabut; tablet demo `K1` tetap seperti bagian 4. Catatan: angka tetap riwayat bagian 7 belum dibuat; riwayat ini umum, bukan H1 sampai H6.

Foto dan logo dibuat di kode (PNG warna polos dengan huruf awal) dan diunggah lewat layanan berkas, sehingga perlu `STORAGE_DRIVER=local` dan `STORAGE_LOCAL_DIR` di lingkungan seeder (bukan rahasia); tanpa itu foto dan logo dilewati dan seeder mencetak pemberitahuan.

| Fitur (PAR) | Usaha | Yang dilihat |
|---|---|---|
| Foto produk dan logo (01) | A, D | 6 produk berfoto dan logo di tile kasir, struk, dan struk digital; sebagian produk tanpa foto |
| Diskon siap pakai (02) | A | 4 preset: Diskon Member 10%, Potongan Rp5.000, Promo Akhir Pekan 15%, Diskon Karyawan 20% (contoh); pesanan riwayat memakai Diskon Member |
| Keuangan (03) | A | Bulan berjalan: 13 baris (12 catatan dan 1 pembalik "salah catat jumlah" pada belanja Rp275.000), Laba Rugi; nilai persediaan dengan satu varian "Tanpa modal" (Teh Celup Box) |
| Pelanggan dan kasbon (04, 05) | A | 60 pelanggan (1 diarsipkan, beberapa tanpa nomor HP, 6 dengan batas kasbon), 10 pelanggan berkasbon terbuka (2 terlambat, sebagian sudah dicicil), belanja tersebar 30 hari; berkas `docs/demo/pelanggan-impor.csv` diimpor ke A (nama "Pak Anton" dan "Bu Rina" sudah ada, jadi "dilewati") |
| Multi satuan dan grosir (06) | D | 5 barang bersatuan (Mie Instan: dus 40 pcs, grosir mulai 12 pcs Rp3.300; Beras: karung 25 kg, grosir mulai 5 kg Rp13.500; Minyak, Air Mineral, Gula) |
| Tipe harga (07) | D | Tipe Umum, Reseller (sekitar 90%), Grosir (sekitar 85%) untuk 10 produk; pelanggan Toko Makmur dan Warung Bu Sari (Reseller), Kios Pak Joko dan Warung Sembako Mawar (Grosir), Ibu Hartini (Umum), Pak Dedi (tanpa tipe) |
| Komisi staf (08) | A | Grup Kasir 2% (Non-Kopi 5%) dan Barista 3% (Kopi Hitam 0%); Dewi, Eko (Kasir), Sari (Barista); komisi didapat, ditarik (refund), dan bersih per staf dari riwayat |
| Ulasan struk (09) | A | 25 ulasan (bintang 5:10, 4:7, 3:4, 2:2, 1:2, rata-rata 4,00), 15 bertulisan, 10 bernama panggilan, 2 ulasan 1 bintang disembunyikan "Ulasan palsu" |
| Pembelian lanjutan (10, 11, 22) | A (metode `average`), D (metode `last`) | 5 pemasok; PO-0001 Susu UHT diterima tiga kali dengan harga 16.000, 17.000, 18.000 (rata-rata bergerak); tagihan terlambat 6 hari dan jatuh tempo 3 hari lagi; retur `bill` PR-0001, retur `credit` PR-0002 (nota kredit terbuka), draf PR-0003. Dua faktur AI contoh (PAR-22, status `ready`, belum jadi pembelian) dibaca pembaca tiruan dari gambar buatan kode lewat `purchasing.Service.UploadInvoice`; butuh `STORAGE_DRIVER=local` (tanpa itu dilewati dengan pemberitahuan). Retur terkirim dibuat sebagai draf lalu dikirim karena pemicu pembekuan (0067) |
| QR order lanjutan (11) | A | 6 meja dengan QR (Meja 6 sudah kedaluwarsa: masa 3 jam dan diputar 30 jam lalu, Meja 1 sampai 5 baru), bayar sekarang, "Sandwich Ayam" ditandai habis. QR Meja 1 sampai 5 ikut kedaluwarsa 3 jam setelah seed |
| Poin lanjutan (12) | A | Aturan kategori Kopi 2 poin per satuan, aturan produk Nasi Goreng 1 poin per Rp5.000, hadiah Kopi gratis 50 poin dan Teh gratis 30 poin; Bu Rina 120 poin (termasuk koreksi "saldo awal dari buku lama"), Pak Anton 45 poin, Mbak Lia nonaktif dengan 30 poin |
| Absensi dengan lokasi (13) | A | Radius 100 m, outlet Senja Menteng berkoordinat (titik contoh), outlet arsip tanpa koordinat; jadwal Senin sampai Jumat 08.00-16.00 (Rani, Budi, Sari, Dewi) dan shift malam 22.00-06.00 (Eko); kemarin: Dewi dalam radius 40 m dan lembur 90 menit, Budi di luar radius 180 m, Sari tanpa lokasi, Eko shift malam pulang 07.15 (lembur 75 menit). Lima orang ber-jadwal (bukan enam) |
| Label dan barcode (14) | A, D | Barang dengan barcode: Air Mineral, Kopi Bubuk, Susu UHT, Gula Pasir, Teh Celup, Mie Instan |
| Bundel (15) | A | Paket Hemat Rp25.000, Paket Sarapan Rp18.000, Paket Keluarga Rp60.000; isinya (Es Kopi Susu, Roti Bakar, Es Teh Manis) kini berstok supaya "sisa" tampil |
| IMEI dan nomor seri (16) | D | 12 unit untuk 3 barang: Ponsel 128GB 5 IMEI (1 terjual pada pesanan riwayat), Ponsel 64GB 4 IMEI (1 `returned`), Laptop 3 nomor seri `LTP-0001` sampai `LTP-0003`; catatan penerimaan "DEMO-IMEI" |
| Pajak ganda dan biaya (17) | D | Pajak (contoh) 10%, Pajak daerah (contoh) 5%, Biaya kemasan (contoh) Rp1.000; pesanan riwayat dan refund membawa rincian per pajak dan biaya |
| Toko online (18) | A | Slug `kopi-kenangan-demo`, 12 produk tayang (satu habis), tarif ongkir contoh Bandung Rp12.000, Cimahi Rp15.000, Lembang Rp20.000, 3 tautan (toko, Instagram, WhatsApp), 9 pesanan di semua status (menunggu bayar sampai dikembalikan), kurir tiruan |
| Akun dan opsi struk lanjutan (19) | A | Awalan nomor `KMG-`, total kuantitas, nomor urut, poin, alamat pelanggan, tanda tangan kasbon menyala; usaha B dan D tetap bawaan |
| Akuntansi dan sinkronisasi (21) | A, D | Modul menyala; sambungan "Akuntansi tiruan (demo)" (penyedia `mock`, semua akun terpetakan ke `EXT-<kode>`) disegel lewat layanan akuntansi dengan `ACCOUNTING_SYNC_SECRET` (dan `ACCOUNTING_SYNC_SECRET_KEY_ID`, bawaan `k1`) dari lingkungan; tanpa rahasia itu dilewati dengan pemberitahuan. Jurnal terkirim atau gagal belum diisi: dorong lewat tombol di halaman Integrasi |
| Transfer stok antar outlet (PAR-20/23) | D | Usaha D kini punya dua outlet aktif, Grosir Pusat (`TGP`) dan Grosir Cabang (`TGC`); satu transfer selesai (kirim dan terima) 48 Mie Instan, 24 Air Mineral, 12 Sabun Cuci Piring dari TGP ke TGC (6 gerakan stok `transfer_out` dan `transfer_in`) |
| Laporan pajak (17) | D | Pesanan riwayat menyimpan dasar pajak per pajak (`charges.taxes[].base`), jadi kolom "Dasar" laporan pajak tidak Rp0. Pesanan lama di database yang sudah berisi seed lama baru ikut setelah `reset`; usaha A berpajak tunggal tidak menyimpan dasar (sama seperti server) |
| Modul mati | B | Kasir dan menu admin dasar tanpa modul (12 butir menu admin) |
| Isolasi | C | Data `ZZ-Bocor` tidak tampil di A, B, atau D |

Belum diisi seeder: jurnal terdorong ke penyedia tiruan, laporan pengunjung, dan riwayat hari ini.
