# Product Requirements Document — [NAMA PRODUK]

| | |
|---|---|
| Versi | 0.1 (draf pra-sprint) |
| Tanggal | 6 Desember 2026 |
| Pemilik dokumen | CTO |
| Persetujuan | Pendiri — **belum** |
| Dokumen terkait | `docs/product/feature-catalog.md`, `docs/ux/flows.md`, `docs/delivery/backlog-mvp.md` |

## 1. Ringkasan

Kami membangun aplikasi kasir (POS) untuk usaha kecil dan menengah di Indonesia. Kasirnya lengkap sejak hari pertama, termasuk fitur yang di kompetitor dikunci di paket atas atau plugin: split bill, pembayaran campuran, kasbon, refund sebagian, dan shift per laci kas. Kemampuan yang memang tambahan, seperti meja, layar dapur, loyalti, dan akuntansi, datang sebagai modul yang bisa dinyalakan tanpa mengubah layar kasir.

Satu akun bisa memiliki beberapa usaha. Setiap usaha adalah ruang terpisah (tenant) dengan outlet, perangkat, staf, produk, dan modulnya sendiri.

## 2. Masalah

1. **Pemilik usaha dipaksa memilih** antara POS sederhana yang cepat mentok, atau POS lengkap yang perlu pelatihan. Saat usaha tumbuh, mereka pindah sistem dan memasukkan ulang data.
2. **Fitur yang sehari-hari dibutuhkan dijual terpisah.** Di Kasir Pintar, split bill, pembayaran campuran, dan pembulatan ada di plugin Rp55.500 per bulan. Di Qasir, meja dan antrean ada di paket Rp1.199.000 per tahun. Bukti: `docs/product/competitor-research.md`.
3. **Pergantian kasir merepotkan.** Qasir mengharuskan keluar akun untuk ganti shift. Kasir Pintar meminta email dan password untuk setiap staf.
4. **Uang di laci sulit dicocokkan.** Pemilik tidak tahu kas yang hilang terjadi di shift siapa, kecuali alur buka dan tutup kasir dijalankan dengan disiplin.

## 3. Pengguna

| Persona | Siapa | Yang paling penting baginya |
|---|---|---|
| **Pemilik** | Pemilik kedai, toko, atau salon dengan 1–3 outlet. Sering tidak di tempat. | Tahu penjualan dan kas hari ini dari HP. Tidak dicurangi. Tidak repot. |
| **Kasir** | Karyawan, sering baru, sering berganti. Bisa lulusan SMA tanpa pengalaman POS. | Bisa melayani tanpa dilatih lama. Tidak salah hitung. Tidak disalahkan untuk selisih yang bukan miliknya. |
| **Supervisor** | Kepala shift atau orang kepercayaan pemilik. | Menyetujui diskon, batal, dan refund di tempat tanpa menelepon pemilik. |
| **Pelanggan** | Pembeli di outlet. | Bayar cepat dengan cara apa pun, dapat struk. |

Persona sekunder untuk Tahap 2 dan 3: koki dan barista (layar dapur), manajer multi-outlet, akuntan.

## 4. Tujuan dan bukan tujuan

**Tujuan MVP**

- G1. Usaha baru bisa menjual transaksi pertama dalam **kurang dari 10 menit** sejak mendaftar, tanpa bantuan.
- G2. Kasir baru bisa melayani pembeli di **hari pertamanya** tanpa pelatihan formal.
- G3. Kasir **tidak pernah berhenti** karena internet putus.
- G4. Pemilik bisa menelusuri setiap rupiah di laci ke shift, kasir, dan transaksinya.

**Bukan tujuan MVP**

- Multi-outlet penuh dengan transfer stok (Tahap 3; model data sudah mendukung).
- Modul F&B: meja, layar dapur, resep, pesan QR (Tahap 2).
- Toko online sendiri, PPOB, pinjaman (tidak direncanakan).
- Aplikasi native iOS (Tahap 3; lihat Q12 di `docs/delivery/open-questions.md`).
- Penagihan langganan otomatis. Selama pilot, semua usaha memakai paket gratis.

## 5. Lingkup MVP

### 5.1 Masuk

Rincian, aturan bisnis, dan kriteria terima setiap fitur ada di `docs/product/feature-catalog.md`.

| Area | Fitur (ID katalog) |
|---|---|
| Akun dan usaha | Daftar dan buat usaha (CORE-01), preset jenis usaha (CORE-02), satu outlet (CORE-03) |
| Perangkat | Pasang perangkat dengan kode (CORE-04) |
| Staf | Staf, peran, PIN (CORE-05), ganti kasir dengan PIN (CORE-06), persetujuan supervisor (CORE-07) |
| Katalog | Kategori, produk, varian (CORE-08), opsi tambahan (CORE-09), impor dari Excel (CORE-10) |
| Transaksi | Keranjang (CORE-11), diskon (CORE-12), pajak, biaya layanan, pembulatan (CORE-13), tagihan terbuka (CORE-14), split bill (CORE-15) |
| Pembayaran | Tunai (CORE-16), QRIS dinamis (CORE-17), metode manual (CORE-18), campuran (CORE-19), kasbon (CORE-20) |
| Struk | Cetak (CORE-21), digital lewat WhatsApp (CORE-22) |
| Koreksi | Batal (CORE-23), refund sebagian atau penuh (CORE-24) |
| Kas | Shift per laci (CORE-25), kas masuk dan keluar (CORE-26), tutup kasir buta (CORE-27) |
| Stok | Stok dasar dengan riwayat (CORE-28), penyesuaian dan opname (CORE-29) |
| Pelanggan | Data pelanggan dasar (CORE-30) |
| Laporan | Lima laporan standar (CORE-31), ringkasan di HP (CORE-32) |
| Platform | Offline (CORE-33), riwayat dan cetak ulang (CORE-34), log audit (CORE-35), ekspor data (CORE-36) |

### 5.2 Tidak masuk, dan alasannya

| Fitur | Alasan | Kapan |
|---|---|---|
| Meja, layar dapur, printer dapur per kategori | Modul F&B; butuh layar dan perangkat tambahan | Tahap 2 |
| Resep dan bahan baku | Modul; menambah kerumitan stok | Tahap 2 |
| Loyalti, promo berjadwal | Modul; diskon manual cukup untuk MVP | Tahap 2 |
| Multi-outlet, transfer stok | Paket Tumbuh | Tahap 3 |
| Kiosk, layar pelanggan, layar antrean | Peran perangkat tambahan | Tahap 3 |
| Gateway pembayaran kedua | Satu penyedia QRIS cukup untuk pilot | Tahap 3 |
| Harga berbeda per outlet | Hanya relevan untuk multi-outlet | Tahap 3 |
| Pilihan metode stok FIFO/LIFO | Terlalu teknis bagi pengguna sasaran | Tidak direncanakan |
| IMEI, multi satuan | Segmen sempit | Ditinjau setelah pilot |

## 6. Kebutuhan fungsional lintas fitur

1. **Cap transaksi.** Setiap pesanan, pembayaran, refund, dan gerakan kas mencatat: usaha, outlet, perangkat, shift, pelaku, dan kanal. Kasir tidak mengisinya.
2. **Tidak ada penghapusan.** Transaksi, pembayaran, dan gerakan stok tidak pernah dihapus. Koreksi selalu berupa catatan baru yang merujuk catatan lama.
3. **Uang dalam rupiah bulat.** Semua nominal disimpan sebagai bilangan bulat rupiah. Aturan pembulatan perhitungan ada di `docs/architecture/data-model.md` bagian 4.
4. **Zona waktu usaha.** Laporan harian mengikuti zona waktu usaha (WIB, WITA, atau WIT), bukan zona waktu server.
5. **Bahasa.** Antarmuka berbahasa Indonesia. Struktur teks disiapkan untuk terjemahan, tetapi bahasa lain bukan bagian MVP.

## 7. Kebutuhan nonfungsional

| Kode | Kebutuhan | Target MVP | Cara diukur |
|---|---|---|---|
| NFR-01 | Menambah item ke keranjang | < 100 ms di perangkat acuan | Tes kinerja otomatis di perangkat |
| NFR-02 | Menyelesaikan pembayaran tunai, termasuk simpan lokal | < 300 ms | Tes kinerja |
| NFR-03 | Membuka aplikasi kasir dari tertutup | < 3 detik | Tes kinerja |
| NFR-04 | Kasir berjalan tanpa internet | Seluruh fitur kecuali QRIS dan laporan lintas perangkat | Tes skenario offline |
| NFR-05 | Sinkron setelah offline | 500 transaksi < 60 detik di jaringan 3G | Spike C13, lalu tes rutin |
| NFR-06 | Kehilangan data transaksi | Nol | Tes simulasi sinkron dan tes ketahanan |
| NFR-07 | Ketersediaan API | 99,5% per bulan | Pemantauan |
| NFR-08 | Isolasi tenant | Tidak ada data lintas usaha | Tes RLS wajib per tabel |
| NFR-09 | Perangkat acuan | Tablet Android 8 inci, RAM 3 GB, Android 10 ke atas | Daftar perangkat uji |
| NFR-10 | Ukuran unduhan aplikasi Android | < 30 MB | CI |

Perangkat acuan sengaja dipilih di kelas bawah, karena itulah yang dipakai sebagian besar pengguna sasaran. Qasir mensyaratkan Android 8 dengan RAM 3 GB.

## 8. Ukuran keberhasilan

Diukur selama pilot dengan [JUMLAH] usaha, minimal 4 minggu.

| Ukuran | Target | Sumber data |
|---|---|---|
| Waktu dari daftar sampai transaksi pertama (median) | < 10 menit | Kejadian `business.created` dan `order.paid` pertama |
| Usaha yang bertransaksi di minggu ke-4 | ≥ 70% dari yang aktif di minggu ke-1 | Laporan internal |
| Kasir baru yang bertransaksi tanpa bantuan di hari pertama | ≥ 80% | Wawancara dan pengamatan pilot |
| Transaksi hilang atau ganda setelah sinkron | 0 | Rekonsiliasi harian otomatis |
| Selisih kas per shift yang bisa dijelaskan dari data | ≥ 95% | Wawancara pemilik |

## 9. Asumsi

- A1. Pengguna sasaran memakai tablet atau HP Android. iPad dan laptop dilayani lewat browser dengan batasan perangkat keras (lihat `docs/architecture/devices-and-printing.md`).
- A2. Printer termal 58 mm Bluetooth adalah printer paling umum.
- A3. QRIS dinamis adalah metode nontunai utama.
- A4. Segmen pertama adalah F&B skala kecil. Belum diputuskan; lihat Q1.

## 10. Ketergantungan

- Penyedia QRIS dengan API pembuatan tagihan dan notifikasi (F1 di `docs/pre-sprint-checklist.md`).
- Penyedia OTP untuk verifikasi nomor HP pemilik.
- Akun Google Play developer.

## 11. Riwayat perubahan

| Versi | Tanggal | Perubahan |
|---|---|---|
| 0.1 | 6 Des 2026 | Draf pertama dari riset kompetitor dan rancangan UI |
