# Panduan aplikasi kasir

Untuk kasir dan supervisor. Aplikasi kasir bekerja **tanpa internet**: penjualan tersimpan di tablet dan terkirim sendiri saat tersambung. Hanya QRIS yang butuh internet.

Nomor layar mengikuti `docs/ux/screen-inventory.md`.

---

## K-01 · Pasang perangkat (`/pasang`)

**Untuk apa.** Mengaitkan tablet dengan usaha dan outlet. Dilakukan sekali per tablet, butuh internet.

**Langkah.**
1. Minta pemilik atau manajer membuat kode di admin, menu **Perangkat**.
2. Ketik 6 angka kode di layar **Pasang perangkat**. Kode berlaku 10 menit dan hanya sekali pakai.
3. Isi **Nama perangkat** (misalnya "Kasir depan"), lalu ketuk **Pasang**.
4. Tablet pemilik yang dipakai untuk mendaftar tidak perlu kode: pilih **Tablet pemilik? Masuk tanpa kode**, masuk dengan akun pemilik, pilih outlet, ketuk **Pasang tablet ini**.

**Yang sering salah.**
- "Kode sudah lewat 10 menit": minta kode baru. Kode lama tidak bisa dihidupkan lagi.
- Salah ketik berkali-kali membuat pemasangan terkunci sebentar. Tunggu beberapa menit.
- "Outlet ini sudah punya perangkat kasir": tablet kedua dan seterusnya wajib memakai kode dari admin.

**Kalau macet.** Pastikan tablet tersambung internet. Kalau tetap gagal, minta pemilik membuat kode baru, atau hubungi tim.

---

## K-02 · PIN dan pilih kasir

**Untuk apa.** Setiap kasir punya PIN sendiri, jadi setiap penjualan tercatat atas nama yang menjualnya.

**Langkah.** Ketuk nama Anda, lalu ketik PIN. Layar kasir terbuka.

**Ganti kasir.** Ketuk nama kasir di bagian atas layar (ada tulisan "Ketuk untuk ganti kasir"), atau **Menu**, lalu **Ganti kasir**. Keranjang yang sedang dibuat tetap ada.

**Kunci layar.** Ketuk **Kunci layar** saat meninggalkan meja. Aplikasi juga mengunci sendiri bila pengaturan kunci otomatis menyala.

**Yang sering salah.** PIN salah lima kali membuat kasir itu terkunci sementara di tablet tersebut; kasir lain tetap bisa masuk. Jangan juga meminjam PIN teman. Jangan: laporan per kasir akan menampilkan nama yang salah, dan pemilik bisa melihat pola janggal.

**Kalau macet.** Lupa PIN: minta pemilik atau manajer mengganti PIN di admin, menu **Staf**.

---

## K-03 · Buka shift (kas awal)

**Untuk apa.** Shift adalah satu periode kerja satu laci kas. Dengan shift, uang di laci bisa dicocokkan di akhir hari.

**Langkah.**
1. Kalau usaha mewajibkan shift, tulisan **Buka kasir dulu** muncul.
2. Hitung uang di laci, ketik di **Uang awal di laci**, lalu buka shift.

**Yang sering salah.** Mengosongkan kolom uang awal padahal laci berisi uang. Hasilnya, selisih di akhir shift tampak besar.

**Kalau macet.** Pemilik bisa mematikan kewajiban shift di admin, tab Pengaturan.

---

## K-04 · Layar kasir: produk dan pesanan (`/kasir`)

**Untuk apa.** Layar utama untuk menjual.

**Bagian layar.**
- Kiri: kategori dan **kotak produk**. Ketuk produk untuk menambah satu. Mengetuk lagi menambah jumlah di baris yang sama, bukan baris baru.
- Kanan: daftar **Pesanan** dengan jumlah, diskon, dan total.
- Atas: nama outlet dan perangkat, nama kasir, indikator sinkron, kolom **Cari produk** (nama, SKU, atau barcode), tombol **Pindai** untuk kamera, jenis pesanan (**Makan di sini**, **Bawa pulang**, **Antar**), dan **Menu lain**.

**Mengubah pesanan.** Ketuk baris untuk mengubah jumlah, menambah catatan, memberi diskon, atau menghapus.

**Yang sering salah.**
- Produk tidak muncul: produk baru muncul setelah tablet tersinkron. Lihat indikator sinkron.
- Jenis pesanan salah: biaya layanan hanya dikenakan pada jenis tertentu, jadi total bisa berbeda.

**Kalau macet.** Layar "Pengaturan usaha belum termuat" berarti pajak dan biaya layanan belum sampai. Sambungkan tablet ke internet sebentar; kasir terbuka sendiri.

---

## K-05 · Varian dan opsi tambahan

**Untuk apa.** Produk dengan ukuran atau tambahan (ukuran gelas, level pedas, topping).

**Langkah.** Ketuk produk. Pilih **Varian**, lalu opsi. Opsi bertanda wajib harus dipilih dulu. Harga tambahan ikut dihitung. Ketuk **Tambah ke pesanan**.

**Yang sering salah.** Opsi wajib belum dipilih: tulisan "Pilih dulu, opsi ini wajib" muncul dan tombol tambah belum aktif.

---

## K-06 · Diskon

**Untuk apa.** Memberi potongan untuk satu baris atau seluruh pesanan.

**Langkah.**
1. Ketuk **Diskon** pada baris, atau **Diskon pesanan**.
2. Pilih **Persen** atau **Rupiah**, isi angkanya.
3. Ketuk **Pasang diskon**.

**Batas.** Setiap kasir punya batas diskon sendiri. Di atas batas, tombol berubah menjadi **Minta persetujuan** dan Anda harus menulis **Alasan**. Supervisor memasukkan PIN-nya (lihat K-15).

**Yang sering salah.** Diskon rupiah lebih besar dari harga barang ditolak.

---

## K-07 · Pembayaran (`Bayar`)

**Untuk apa.** Menerima uang: tunai, QRIS, metode manual (kartu, transfer), campuran, atau kasbon.

**Tunai (tiga ketukan).** Produk, **Bayar**, **Uang pas**. Untuk uang lebih, ketik jumlah yang diberikan pelanggan; kembalian tampil besar dan laci terbuka.

**Campuran.** Masukkan pembayaran pertama (misalnya tunai Rp20.000), ketuk tambah pembayaran, lalu pilih metode untuk sisanya. Layar menampilkan daftar pembayaran dan **sisa** yang harus dibayar.

**Metode manual.** Pilih metodenya, isi nomor referensi kalau perlu, lalu **Selesai**.

**Kasbon.** Pilih pelanggan, lihat sisa kasbon dan batasnya, tentukan jatuh tempo (bawaan 7 hari). Nominal kasbon paling banyak sebesar sisa tagihan. Di atas batas kasbon pelanggan, supervisor harus memasukkan PIN.

**Yang sering salah.**
- Uang yang diterima kurang dari total: tombol **Selesai** belum aktif.
- Memilih QRIS saat offline: QRIS butuh internet. Pakai metode lain.

**Kalau macet.** Selesaikan atau batalkan pembayaran yang sedang berjalan sebelum membuka menu lain; aplikasi akan mengingatkan.

---

## K-08 · QRIS: menunggu, berhasil, kedaluwarsa

**Untuk apa.** Pelanggan membayar dengan memindai kode QR di layar.

**Langkah.**
1. Pilih **QRIS**. Kode QR muncul dengan nominal dan sisa waktu.
2. Pelanggan memindai dan membayar.
3. Layar berubah sendiri menjadi berhasil. Anda tidak perlu menekan apa pun.

**Kalau waktu habis.** Ketuk untuk membuat ulang kode. Kalau QR sudah tampil lalu internet putus, tunggu sebentar; kalau pelanggan sudah membayar tetapi layar belum berubah, jangan menagih dua kali. Pemilik akan melihat pembayarannya di admin, menu **Pembayaran** (lihat A-18), dan mencocokkannya.

---

## K-09 · Pembayaran berhasil dan struk

**Untuk apa.** Penjualan selesai: kembalian, struk, dan pesanan baru.

**Langkah.**
- Struk tercetak otomatis kalau printer terhubung.
- **Kirim struk** membuka WhatsApp dengan tautan struk digital. **Salin tautan** menyalinnya. Setelah mengetik nomor, Anda bisa **Simpan sebagai pelanggan**.
- **Pesanan baru** menyiapkan keranjang kosong.

**Yang sering salah.** Printer mati: penjualan tetap tersimpan. Tulisan "Struk belum tercetak" muncul dengan tombol **Ulangi**. Nyalakan printer lalu ulangi.

---

## K-10 · Tagihan terbuka

**Untuk apa.** Pesanan yang belum dibayar, misalnya pelanggan makan dulu baru membayar, dan bisa dibuka dari tablet lain di outlet yang sama.

**Langkah.**
1. Isi pesanan, ketuk **Simpan**, lalu beri nama (misalnya "Meja 7").
2. Tagihan muncul di daftar tagihan terbuka semua tablet di outlet. Buka daftar lewat bilah tagihan di layar kasir. Ketuk tagihan untuk menambah item atau membayar.

**Yang sering salah.** Tagihan sedang dibuka di tablet lain: tulisan "Sedang dibuka di K1" muncul. Anda masih bisa menambah item, tetapi tombol **Bayar** belum aktif sampai tablet itu selesai. Kalau dua tablet menambah item saat offline, semua item ikut setelah sinkron.

---

## K-11 · Split bill

**Untuk apa.** Memecah satu tagihan menjadi beberapa pembayaran.

**Langkah.** Buka tagihan, ketuk **Bayar**, lalu **Pisah tagihan**. Pilih **Per item**, pindahkan item ke tagihan 1 dan tagihan 2, lalu bayar satu per satu. Setiap tagihan mendapat nomor struk sendiri.

**Yang sering salah.** Memecah setelah ada pembayaran sebagian: pembayaran yang sudah masuk tetap dihitung.

---

## K-12 · Riwayat transaksi

**Untuk apa.** Mencari penjualan yang sudah selesai (untuk refund atau cetak ulang).

**Langkah.** **Menu**, **Riwayat transaksi**. Cari nomor struk, lalu ketuk transaksinya untuk melihat rincian.

---

## K-13 · Refund

**Untuk apa.** Mengembalikan uang sebagian atau seluruhnya untuk barang yang dikembalikan.

**Langkah.**
1. Buka transaksi di riwayat, ketuk **Refund**. Kalau Anda tidak punya izin, supervisor memasukkan PIN (K-15).
2. Centang baris yang dikembalikan dan jumlahnya, pilih alasan, dan pilih apakah barang kembali ke stok.
3. Layar menampilkan uang yang dikembalikan per metode. Untuk pembayaran QRIS, pengembalian dilakukan tunai atau transfer manual.
4. Ketuk **Refund Rp …**. Kalau ada tunai, laci terbuka.

**Penting.** Transaksi tidak pernah dihapus. Refund dicatat sebagai catatan baru, jadi laporan dan stok tetap benar.

---

## K-14 · Batal item dan batal pesanan

**Untuk apa.** Membatalkan baris atau seluruh pesanan. Alasan wajib diisi.

**Langkah.** Ketuk baris, pilih batal, tulis alasan. Pembatalan bisa memerlukan PIN supervisor.

**Yang sering salah.** Membatalkan pesanan yang sudah dibayar: pakai **Refund** (K-13), bukan batal.

---

## K-15 · PIN supervisor

**Untuk apa.** Lapisan persetujuan untuk tindakan yang tidak boleh dilakukan kasir sendiri: diskon di atas batas, refund, batal, kas keluar, kasbon di atas batas.

**Langkah.** Serahkan tablet ke supervisor atau manajer, minta ia mengetik PIN-nya. Persetujuan hanya berlaku sebentar (60 detik) dan untuk satu tindakan.

**Yang sering salah.** Persetujuan kedaluwarsa: minta PIN lagi.

---

## K-16 · Kas masuk dan kas keluar

**Untuk apa.** Mencatat uang yang keluar atau masuk laci di luar penjualan (beli es batu, tambah uang kecil).

**Langkah.** **Menu**, **Shift dan kas**, pilih kas masuk atau kas keluar, isi jumlah, kategori, dan catatan. Kas keluar bisa memerlukan PIN supervisor.

---

## K-17 · Tutup shift (hitung buta)

**Untuk apa.** Mencocokkan uang di laci dengan catatan.

**Langkah.**
1. **Menu**, **Shift dan kas**, **Tutup shift**.
2. Hitung uang di laci dan ketik di **Uang di laci (hasil hitung)**. Anda tidak melihat berapa seharusnya (hitung buta), kecuali Anda punya izin khusus.
3. Kalau selisihnya besar, **Catatan tutup shift diperlukan**: tulis penyebabnya.

**Yang sering salah.** Menghitung bersama uang awal. Hitung semua uang di laci, termasuk uang awal.

---

## K-18 · Pilih atau tambah pelanggan

**Untuk apa.** Mengaitkan penjualan dengan pelanggan (wajib untuk kasbon).

**Langkah.** Dari keranjang, layar bayar, atau **Menu** lalu **Pelanggan**: cari nama atau nomor HP, atau tambah pelanggan baru. Bisa dilakukan offline.

**Penting.** Nomor HP pelanggan adalah data pribadi. Tambahkan hanya kalau pelanggan setuju datanya disimpan.

---

## K-19 · Pelunasan kasbon

**Untuk apa.** Pelanggan membayar utang kasbonnya, sebagian atau penuh.

**Langkah.** Buka rincian pelanggan, ketuk bayar kasbon, pilih jumlah dan metode. Kalau tunai, kembalian dihitung dan laci terbuka. Struk pelunasan menampilkan sisa kasbon.

---

## K-20 · Status sinkron

**Untuk apa.** Menunjukkan apakah penjualan sudah sampai di server.

**Arti tulisan.**

| Tulisan | Artinya |
|---|---|
| **Tersinkron** | Semua penjualan sudah di server |
| **Menunggu sinkron (n)** | n penjualan tersimpan di tablet dan sedang dikirim |
| **Offline** / **Offline, n belum terkirim** | Tidak ada internet. Jualan tetap jalan; data terkirim sendiri nanti |
| **n perlu ditinjau** | Server menolak sebagian data. Data tetap di tablet; minta pemilik memeriksa di admin, menu **Sinkron** |

Ketuk indikator untuk **Status sinkron** (jumlah belum terkirim dan waktu terakhir tersinkron).

**Penting.** Jangan menghapus data aplikasi atau memasang ulang aplikasi saat masih ada penjualan yang belum terkirim.

---

## K-21 · Info perangkat dan pengaturan (`/perangkat`)

**Untuk apa.** Melihat nama perangkat, outlet, jumlah data tertunda, dan sisa penyimpanan. Dibuka dari **Menu**, **Info perangkat**.

**Yang sering salah.** Penyimpanan tablet hampir penuh: kosongkan foto dan aplikasi lain, bukan data kasir.

---

## K-22 · Fitur tambahan di kasir (hanya muncul kalau pemilik menyalakannya)

Tidak ada tombol baru di layar kalau modulnya mati, dan penjualan tunai tetap tiga ketukan (produk, **Bayar**, **Uang pas**). Yang di bawah ini hanya tampil bila datanya ada.

- **Diskon siap pakai.** Di dialog **Diskon**, daftar diskon yang disiapkan pemilik (misalnya "Member 10%") muncul di atas isian manual. Ketuk satu, lalu **Pasang diskon**. Di atas batas Anda, tetap **Minta persetujuan** (K-15).
- **Satuan.** Produk yang punya beberapa satuan (pcs, dus) menanyakan satuannya saat diketuk; produk biasa tetap satu ketukan. Harga grosir ikut jumlahnya.
- **Tipe harga.** Pilih pelanggan (K-18); harganya mengikuti tipe pelanggan itu (Umum, Reseller, Grosir).
- **Paket.** Paket dijual seperti produk biasa. Isi paket tampil di bawah barisnya, dan stok isinya berkurang sendiri.
- **IMEI dan nomor seri.** Barang bernomor menampilkan **Nomor n/jumlah** di bawah barisnya. Ketuk lalu pilih atau pindai nomor yang tersedia. Satu nomor hanya bisa terjual sekali.
- **Kartu member.** Di pilih pelanggan (K-18), pindai QR kartu member untuk memilih pelanggannya langsung.
- **Pajak dan biaya tambahan.** Tampil di rincian dan struk sesuai yang diatur pemilik; kasir tidak mengubahnya.
- **Mode uji.** Pembayaran marketplace atau QRIS yang bertanda **Mode uji** belum memindahkan uang sungguhan.

**Yang sering salah.** Mencari tombol fitur yang belum dinyalakan pemilik: minta pemilik menyalakannya di **Modul** (admin A-19).

---

## Kalau perangkat dicabut

Pemilik bisa mencabut perangkat dari admin (misalnya tablet hilang). Layar kasir menampilkan **Perangkat ini dicabut**. Penjualan yang belum terkirim tetap aman di tablet. Pasang lagi dengan kode baru (K-01) untuk melanjutkan.
