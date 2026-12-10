# Alur utama

Setiap alur ditulis sebagai langkah pengguna, lalu kasus gagal. Kasus gagal sama pentingnya dengan jalur bahagia; QA menguji keduanya.

Notasi: **[K-04]** merujuk ID layar di `docs/ux/screen-inventory.md`. **(CORE-11)** merujuk ID fitur.

---

## F1 · Daftar sampai transaksi pertama (CORE-01, 02, 04, 08)

Target: kurang dari 10 menit, tanpa bantuan.

1. Pemilik membuka aplikasi di tablet, memilih **Daftar**, memasukkan nomor HP dan password. [A-01]
2. OTP masuk lewat SMS atau WhatsApp. Pemilik memasukkannya.
3. Pemilik mengisi **nama usaha** dan memilih **jenis usaha**, dua isian saja. Zona waktu ditebak dari peramban dan hanya tampil sebagai tautan kecil "Ubah". Outlet pertama dibuat otomatis (nama = nama usaha, kode dibuat sistem); nama dan kodenya bisa dilihat di Pengaturan, tab Outlet. [A-02]
4. Sistem membuat usaha, outlet, keanggotaan pemilik, bawaan kasir sesuai jenis usaha (lihat `docs/specs/tenancy.md` CORE-02), laci kas pertama, dan **memasangkan tablet itu sebagai kasir K1** tanpa kode, karena pemilik sudah masuk di perangkat itu.
5. Di tablet, tepat sebelum memasangkan, pemilik membuat PIN 6 digit (diketik dua kali) di layar **Tablet pemilik? Masuk tanpa kode**. PIN itu disimpan di server lewat jalur atur PIN staf yang sama dengan admin, jadi layar PIN kasir langsung menampilkan nama pemilik begitu tablet tersinkron. Bila pemilik sudah punya PIN (dibuat di admin), langkah ini dilewati. Pemilik tidak perlu ke admin untuk PIN.
6. Pemilik langsung masuk ke **Atur cepat toko** (`/admin/atur-cepat?dari=daftar`, CORE-37, `docs/specs/onboarding-quick-setup.md`): jenis toko, skala, cara berjualan, pembayaran, staf, kartu modul, ringkasan, lalu **Terapkan**. Setiap langkah boleh dilewati, **Pakai saran dan selesai** menuju ringkasan dengan jawaban bawaan (tidak ada modul menyala tanpa "Ya"), dan **Lewati semuanya** tidak mengubah apa pun. Kemajuan tersimpan di server, jadi bisa dilanjutkan dari perangkat lain. Jalur cepat: jenis toko, enam ketukan **Lanjut** dan **Terapkan** (kurang dari dua menit). Panduan bisa dibuka lagi dari beranda (spanduk), Pengaturan tab Usaha (**Atur ulang toko**), dan halaman Modul (**Atur dengan panduan**).
7. Layar kasir kosong menampilkan dua pilihan: **Tambah produk** atau **Impor dari Excel**.
8. Pemilik menambah produk pertama: nama dan harga. [A-05]
9. Kembali ke kasir, membuka shift dengan kas awal [K-03], menjual produk itu, membayar tunai. [K-04, K-07, K-09]

**Kasus gagal**
- OTP tidak masuk dalam 60 detik: tampilkan tombol kirim ulang dan pilihan saluran lain.
- Nomor sudah terdaftar: tawarkan **Masuk** dan **Lupa password**.
- Pemilik menutup aplikasi di langkah 6 (Atur cepat toko): saat dibuka lagi dari perangkat mana pun, panduan lanjut di langkah terakhir dengan jawaban tersimpan; atau tidak dibuka sama sekali dan spanduk **Selesaikan pengaturan toko** menunggu di beranda.
- Pemilik menutup aplikasi di langkah 7: saat dibuka lagi, langsung kembali ke langkah 7.

---

## F2 · Penjualan tunai (CORE-11, 16)

1. Kasir mengetuk produk. Jika produk punya grup opsi wajib, muncul pilihan opsi. [K-05]
2. Kasir mengetuk **Bayar**. [K-07]
3. Metode **Tunai** terpilih secara bawaan. Kasir mengetuk **Uang pas** atau nominal cepat, atau mengetik nominal.
4. Kasir mengetuk **Selesai**. Pesanan tersimpan lokal, laci terbuka, struk tercetak. [K-09]
5. Layar berhasil menampilkan kembalian besar, tombol **Kirim ke WhatsApp**, dan **Pesanan baru**.

**Kasus gagal**
- Tidak ada shift terbuka: sebelum langkah 2 selesai, kasir diminta membuka shift. Jika pemilik mematikan kewajiban shift, langkah ini dilewati.
- Printer mati: transaksi tetap selesai; tampil "Struk belum tercetak" dengan **Ulangi**. [K-09]
- Aplikasi tertutup di langkah 3: saat dibuka, keranjang kembali utuh.

---

## F3 · Pembayaran QRIS (CORE-17)

1. Di layar bayar, kasir memilih **QRIS**. Perangkat meminta tagihan ke server.
2. Kode QR tampil dengan nominal dan sisa waktu. [K-08]
3. Pelanggan memindai dan membayar.
4. Server menerima notifikasi penyedia, memverifikasi tanda tangannya, menandai pembayaran berhasil, dan mendorong status ke perangkat.
5. Layar berubah menjadi berhasil tanpa kasir menekan apa pun. [K-09]

**Kasus gagal**
- Perangkat offline: tombol QRIS nonaktif dengan teks "Butuh internet". Metode lain tetap aktif.
- Notifikasi tidak datang: perangkat menanyakan status tiap 3 detik. Kasir juga bisa mengetuk **Cek status**.
- Tagihan kedaluwarsa: layar menampilkan **Buat ulang**. Tagihan lama dibatalkan di penyedia jika didukung.
- Pelanggan membayar setelah kasir membatalkan: pembayaran menjadi pembayaran yatim dan muncul di admin [A-18]. Kasir tidak perlu menanganinya di tempat.
- Internet putus setelah QR tampil: perangkat terus mencoba menanyakan status; jika sudah lewat batas waktu, pesanan tetap belum lunas dan kasir bisa memakai metode lain. Jika ternyata pelanggan sudah membayar, server mencatatnya sebagai pembayaran yatim.

---

## F4 · Pembayaran campuran (CORE-19)

1. Total Rp79.920. Kasir memilih **Tunai**, mengetik Rp20.000, mengetuk **Tambah pembayaran**.
2. Layar menampilkan daftar pembayaran yang sudah masuk dan **sisa Rp59.920**.
3. Kasir memilih **QRIS**; QR tampil dengan nominal sisa.
4. Setelah QRIS berhasil, pesanan lunas.

**Kasus gagal**
- QRIS gagal atau dibatalkan: pembayaran tunai Rp20.000 tetap tercatat. Kasir bisa memilih metode lain untuk sisa.
- Kasir ingin membatalkan pembayaran tunai yang sudah dicatat sebelum pesanan lunas: hapus pembayaran itu dari daftar (izin `payment.remove_pending`); uang dikembalikan ke pelanggan.

---

## F5 · Tagihan terbuka dan split bill (CORE-14, 15)

1. Kasir memasukkan pesanan meja 7, mengetuk **Simpan**, mengisi label "Meja 7".
2. Tagihan muncul di daftar tagihan terbuka di semua perangkat outlet. [K-10]
3. Kemudian kasir lain di K2 membuka tagihan itu dan menambah dua item.
4. Tamu meminta tagihan. Kasir membuka tagihan, mengetuk **Bayar**, lalu **Pisah tagihan**. [K-11]
5. Kasir memilih **Per item**, memindahkan item ke tagihan 1 dan tagihan 2.
6. Setiap tagihan dibayar sendiri dan mendapat nomor struk sendiri.

**Kasus gagal**
- Tagihan sedang dibuka di K1 saat K2 mencoba membayar: K2 menampilkan "Sedang dibuka di K1" dan bisa menambah item, tetapi tombol Bayar nonaktif.
- K1 dan K2 menambah item saat offline: setelah sinkron semua item ada. Jika keduanya mengubah jumlah baris yang sama, nilai terakhir menang dan kasir mendapat pemberitahuan.

---

## F6 · Refund sebagian (CORE-24, 07)

1. Kasir membuka **Riwayat**, mencari nomor struk, membuka detail. [K-12]
2. Kasir mengetuk **Refund**. Muncul permintaan PIN supervisor karena kasir tidak punya izin. [K-15]
3. Supervisor memasukkan PIN.
4. Kasir mencentang baris yang dikembalikan dan jumlahnya, memilih alasan, dan memilih apakah barang kembali ke stok. [K-13]
5. Layar menampilkan uang yang dikembalikan per metode. Untuk pembayaran QRIS, layar menyatakan bahwa pengembalian dilakukan tunai atau transfer manual.
6. Kasir mengetuk **Refund Rp …**. Jika ada tunai, laci terbuka.

**Kasus gagal**
- Jumlah melebihi sisa yang bisa direfund: tombol nonaktif dengan penjelasan.
- Tidak ada shift terbuka untuk refund tunai: kasir diminta membuka shift.

---

## F7 · Kasbon dan pelunasan (CORE-20, 30)

1. Di layar bayar, kasir memilih **Kasbon**.
2. Kasir memilih pelanggan atau menambah pelanggan baru, lalu memilih tanggal jatuh tempo (bawaan: 7 hari).
3. Pesanan selesai. Struk mencantumkan "Kasbon" dan jatuh tempo.
4. Beberapa hari kemudian pelanggan datang. Kasir membuka **Pelanggan**, memilih pelanggan, mengetuk **Bayar kasbon**. [K-19]
5. Kasir mengisi nominal (boleh sebagian) dan metode. Struk pelunasan mencetak sisa kasbon.

**Kasus gagal**
- Melebihi batas kasbon pelanggan: minta PIN supervisor.
- Pelanggan tanpa nomor HP: tetap boleh, tetapi pengingat WhatsApp tidak tersedia.

---

## F8 · Buka dan tutup shift (CORE-25, 26, 27)

1. Kasir pertama hari itu masuk dengan PIN. Jika laci perangkat belum punya shift terbuka, muncul layar buka shift. [K-03]
2. Kasir mengisi kas awal. Bawaan: kas akhir shift sebelumnya yang ditinggal di laci, jika ada.
3. Sepanjang hari, beberapa kasir bergantian dengan PIN. Kas keluar untuk es batu dicatat dengan persetujuan. [K-16]
4. Saat tutup, kasir mengetuk **Tutup shift**. [K-17]
5. Kasir menghitung uang dan mengisi jumlahnya. Kasir **tidak** melihat kas seharusnya.
6. Jika selisih melebihi batas, kasir wajib mengisi catatan. Kasir tidak diberi tahu besarnya selisih, hanya bahwa catatan diperlukan.
7. Rekap tercetak. Pemilik melihat selisih di HP. [H-02]

**Kasus gagal**
- Perangkat offline saat tutup: shift tertutup lokal dan tersinkron nanti. Pemilik melihatnya setelah sinkron.
- Kasir lupa menutup shift kemarin: saat membuka hari ini, kasir diminta menutup shift kemarin terlebih dahulu.

Catatan: langkah 6 memberi petunjuk tidak langsung bahwa ada selisih. Ini kompromi yang disengaja agar selisih besar tetap punya penjelasan tertulis. Tinjau ulang setelah pilot.

---

## F9 · Ganti kasir (CORE-06)

1. Rina sedang bertransaksi. Dimas datang untuk menggantikan.
2. Dimas mengetuk nama "Rina" di pojok layar kasir. Layar PIN muncul. [K-02]
3. Dimas memasukkan PIN. Nama berubah menjadi "Dimas". Keranjang yang sedang dibuat Rina tetap ada.

**Kasus gagal**
- PIN salah lima kali: Dimas terkunci 5 menit di perangkat itu. Staf lain tetap bisa masuk.

---

## F10 · Pasang perangkat kedua (CORE-04)

1. Pemilik membuka **Outlet & perangkat** di admin, mengetuk **Pasang perangkat**. Kode 6 digit tampil dengan hitung mundur 10 menit. [A-12]
2. Di tablet baru, staf membuka aplikasi, memilih **Saya punya kode**, memasukkan kode. [K-01]
3. Tablet mengunduh katalog, staf, dan pengaturan outlet, lalu menampilkan layar PIN. Tablet diberi kode K2.

**Kasus gagal**
- Kode salah atau kedaluwarsa: pesan menyebut alasan.
- Unduhan awal terputus: dilanjutkan dari posisi terakhir saat jaringan kembali.

---

## F11 · Offline lalu online (CORE-33)

1. Internet putus. Indikator berubah menjadi **Offline**. Kasir tetap menjual; QRIS nonaktif.
2. Setiap transaksi masuk ke kotak keluar. Indikator menampilkan jumlah yang menunggu.
3. Internet kembali. Perangkat mengirim mutasi berurutan, lalu menarik perubahan dari server.
4. Indikator kembali ke **Tersinkron**.

**Kasus gagal**
- Server menolak satu mutasi (misalnya staf sudah dinonaktifkan): mutasi lain tetap diproses. Mutasi yang ditolak masuk ke daftar "Perlu ditinjau" di admin, tidak dibuang. [K-20]
- Kasir mencoba keluar akun atau pemilik mencabut perangkat saat masih ada data tertunda: aplikasi menolak dan menjelaskan.

---

## F12 · Stock opname (CORE-29)

1. Admin membuka **Stok › Opname**, memilih kategori atau semua barang, mengetuk **Mulai**. Waktu mulai dicatat.
2. Admin mengisi jumlah fisik per varian, boleh bertahap dan disimpan sebagai draf.
3. Admin mengetuk **Selesaikan**. Sistem menghitung selisih terhadap stok pada waktu mulai, ditambah penjualan sejak waktu mulai.
4. Satu gerakan stok per varian dibuat dengan alasan `opname`.

**Kasus gagal**
- Ada perangkat yang belum sinkron: peringatan bahwa hasil opname bisa berubah setelah perangkat itu sinkron.
