# Ringkasan riset kompetitor

Riset dilakukan 6 Desember 2026. Bukti lengkap dengan tangkapan layar ada di dua deck terpisah:

- Riset Fitur Dasar Qasir: https://claude.ai/artifact/FJR2XPE3SLac9mDHAwQPwJ
- Riset Fitur Dasar Kasir Pintar: https://claude.ai/artifact/QsE9vv6irH68BZyUT4cTaE

Harga dan fitur kompetitor bisa berubah. Periksa ulang sebelum dipakai di materi eksternal.

## 1. Metode

| Sumber | Qasir | Kasir Pintar |
|---|---|---|
| Situs resmi dan halaman harga | Ya | Ya |
| Google Play | Ya | Ya |
| Pusat bantuan | bantuan.qasir.id, ±17 artikel dibaca | help.kasirpintar.co.id, ±15 artikel dibaca |
| Akun percobaan | Tidak | Ya, back office web; empat plugin dicoba |
| Aplikasi kasir dijalankan | Tidak | Tidak |

Keterbatasan: tidak ada aplikasi kasir yang dijalankan langsung. Temuan tentang alur kasir berasal dari dokumentasi resmi, bukan pengamatan.

## 2. Temuan utama

### Qasir

| Temuan | Sumber |
|---|---|
| Tidak ada paket gratis permanen. Coba 7 hari, lalu Pro Rp699.000 atau Pro Plus Rp1.199.000 per 12 bulan, belum termasuk pajak. | qasir.id/qasir-pro |
| Meja, tiket pesanan, nomor antrean, biaya layanan, atur tampilan struk hanya di Pro Plus. | Tabel perbandingan fitur, qasir.id/qasir-pro |
| Kasbon dengan tenggat dan notifikasi; cicilan di Pro. | bantuan.qasir.id, Penggunaan Fitur Kasbon |
| Pecah pembayaran tersedia, tetapi transaksinya tidak bisa dibatalkan atau diretur. | bantuan.qasir.id, Menggunakan Fitur Pecah Pembayaran |
| Refund sebagian dengan alasan; stok kembali otomatis. Transaksi tidak bisa dihapus. | bantuan.qasir.id, Partial Refund |
| Tutup kasir dengan opsi menyembunyikan selisih dan penerimaan dari pegawai (Pro). | bantuan.qasir.id, Rekap Kas |
| Ganti shift: keluar akun, lalu masuk dengan nomor HP dan PIN pegawai. | bantuan.qasir.id, Ganti Shift Pegawai |
| Empat tingkat akses: Owner, Supervisor, Operator, Non-Operator. | bantuan.qasir.id, Hak Akses Supervisor |
| Offline: transaksi tersimpan lokal; jangan keluar akun sebelum sinkron. | bantuan.qasir.id, Transaksi Saat Offline |
| Pajak dihitung setelah diskon (pernah berubah dari sebelumnya). | bantuan.qasir.id, Perhitungan Pajak |
| Google Play: 4,0 dari 32 rb ulasan, 1 jt+ unduhan. | Google Play |

### Kasir Pintar

| Temuan | Sumber |
|---|---|
| Free selamanya dengan batas: 1.000 barang, 3 laporan, 1 pengguna, struk berwatermark. Pro Rp55.500 per bulan, termasuk PPN. | kasirpintar.co.id/harga |
| Split bill, pisah bayar, pembulatan, biaya layanan, varian, paket, multi printer, poin, promosi, tipe pelanggan, iOS: semua di plugin Business Rp55.500 per bulan. | Akun percobaan, jendela plugin Business |
| Pisah bayar hanya dua metode dan tidak untuk piutang. | help.kasirpintar.co.id, Pisah Bayar |
| Staf masuk dengan email dan password. Role: Administrator, Manajer, Kasir, Otorisator, Staff HRD, Staff Lainnya. | Akun percobaan, formulir Tambah Staff |
| Otorisasi dengan PIN dari akun Otorisator terpisah, berlaku satu kali. | help.kasirpintar.co.id, Otorisasi Staf |
| Shift per akun; transaksi tunai masuk rekap; hitung saldo akhir saat menutup. | help.kasirpintar.co.id, Shift |
| Transaksi bisa diedit, diretur, dibatalkan, dan dihapus. | help.kasirpintar.co.id, Edit/Retur/Batal/Hapus |
| Transaksi hanya di aplikasi; back office web untuk data dan laporan. iOS dan desktop butuh plugin. | Akun percobaan, menu Transaksi |
| Struk dapur per kategori barang ke printer berbeda. | help.kasirpintar.co.id, Struk Dapur/Checker |
| Mode Wajib Online (Plugin Bisnis), menunjukkan aplikasi biasa bisa mencatat offline. | help.kasirpintar.co.id, Mode Wajib Online |
| Google Play: 4,8 dari 53,8 rb ulasan; Pro 4,5 dari 12,4 rb ulasan. | Google Play |

## 3. Keputusan yang diambil dari riset

| Keputusan | Diambil dari | Dokumen |
|---|---|---|
| Split bill, pembayaran campuran, pembulatan, biaya layanan masuk kasir inti, bukan modul | Kasir Pintar menguncinya di plugin | CORE-13, 15, 19 |
| Kasbon masuk kasir inti, dengan tenggat dan cicilan | Ada di kedua kompetitor | CORE-20 |
| Refund tetap mungkin untuk pembayaran campuran | Kelemahan pecah pembayaran Qasir | CORE-24, ADR-0012 |
| Transaksi tidak bisa dihapus | Qasir benar; Kasir Pintar mengizinkan hapus | CORE-23, ADR-0007 |
| Tutup kasir buta sebagai bawaan | Qasir Pro | CORE-27 |
| Staf cukup PIN, ganti kasir tanpa keluar | Kelemahan kedua kompetitor | CORE-05, 06, ADR-0011 |
| Persetujuan supervisor dengan PIN di perangkat yang sama, oleh siapa pun yang berizin | Otorisasi Kasir Pintar, disederhanakan | CORE-07 |
| Empat peran bawaan | Qasir (empat), Kasir Pintar (enam) | `docs/architecture/auth-and-roles.md` |
| Pajak dihitung setelah diskon | Qasir | CORE-13 |
| Printer dapur per kategori di modul F&B | Kasir Pintar | MOD-02 |
| Produk baru cukup nama dan harga | Kasir Pintar mewajibkan lima kolom; Auto SKU-nya gagal saat dicoba | CORE-08 |
| Pengaturan struk dimulai dari lima pilihan dengan pratinjau | Kasir Pintar punya belasan saklar | CORE-21 |
| Tidak membangun PPOB, pinjaman, toko online sendiri | Fokus | PRD bagian 5.2 |
