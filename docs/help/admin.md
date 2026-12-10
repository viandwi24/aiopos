# Panduan admin web, ringkasan pemilik, dan struk digital

Untuk pemilik dan manajer. Admin dibuka di browser (laptop atau tablet). Menu di sisi kiri menampilkan hanya yang boleh dibuka oleh peran Anda; kalau sebuah menu tidak ada, peran Anda belum diberi izinnya (minta pemilik di menu **Staf**).

Nomor layar mengikuti `docs/ux/screen-inventory.md`.

---

## A-01 · Daftar dan masuk (`/daftar`, `/masuk`, `/verifikasi`, `/lupa-password`)

**Untuk apa.** Membuat akun pemilik dan masuk.

**Langkah.**
1. **Daftar** dengan nomor HP atau email dan password.
2. Masukkan kode OTP yang dikirim (`/verifikasi`).
3. Berikutnya cukup **Masuk**.

**Yang sering salah.**
- OTP tidak masuk dalam 60 detik: ketuk kirim ulang.
- Salah password berkali-kali: akun terkunci sementara; tunggu beberapa menit.

**Lupa password.** Ketuk **Lupa password**, masukkan OTP, lalu buat password baru.

---

## A-02 · Buat usaha (`/mulai`)

**Untuk apa.** Langkah pertama setelah daftar: nama usaha dan jenis usaha. Sistem membuat outlet pertama (bernama sama dengan usaha), laci kas, dan keanggotaan pemilik.

**Langkah.** Isi nama usaha, pilih jenis usaha, ketuk **Buat usaha**. Zona waktu sudah ditebak dari peramban; ketuk **Ubah** bila usaha Anda di WITA atau WIT. Setelah itu Anda diarahkan ke **Atur cepat toko** (lihat bagian berikut), yang boleh dilewati.

**Yang sering salah.** Salah memilih jenis usaha. Jenis menentukan bawaan awal kasir: kafe dan restoran memakai pilihan makan di sini atau bawa pulang dan buka kasir dengan uang awal; toko retail, jasa, dan lainnya langsung menjual tanpa itu. Keduanya bisa diubah di **Pengaturan**, tab Kasir.

---

## Atur cepat toko (`/admin/atur-cepat`)

**Untuk apa.** Panduan beberapa pertanyaan setelah Anda membuat usaha: jenis toko, jumlah orang dan outlet, cara berjualan, metode bayar dan pajak, kasir, lalu fitur tambahan yang cocok. Hanya pemilik yang melihatnya. Panduan hanya menyarankan: tidak ada yang dimatikan, diarsipkan, atau dihapus, dan tidak ada yang tertulis sebelum Anda menekan **Terapkan**.

**Langkah.** Di setiap langkah ada **Lanjut**, **Kembali**, dan **Lewati langkah ini**; dari langkah 2 ada juga **Pakai saran dan selesai**. Di langkah Pembayaran pajak dan biaya layanan bawaannya **Tidak**; kalau **Ya**, Anda mengetik angkanya sendiri. Di langkah Staf, kasir dibuat saat Anda menekan **Tambah kasir** (PIN 4 sampai 6 angka diketik dua kali dan tidak disimpan di panduan). Di langkah Modul, fitur mati kecuali Anda memilih **Ya, nyalakan**; modul yang sudah aktif bertanda **Sudah aktif**. Di Ringkasan, hilangkan centang pada hal yang tidak mau dipasang, ubah nama kategori awal, lalu **Terapkan**. Metode bayar hanya dinyalakan, tidak pernah dimatikan. Bila ada yang gagal, ketuk **Coba lagi** (hanya yang gagal diulang); kalau alamat toko online sudah dipakai, ganti alamatnya di baris itu lalu **Coba lagi dengan alamat ini**. Kemajuan tersimpan, jadi bisa dilanjutkan dari perangkat lain; **Lewati semuanya** menutup panduan tanpa mengubah apa pun.

**Membukanya lagi.** Beranda (spanduk **Selesaikan pengaturan toko**, bisa ditutup), Pengaturan tab Usaha (**Atur ulang toko**), atau halaman Modul (**Atur dengan panduan**). Menjalankan ulang aman: kategori dan meja yang sudah ada tidak digandakan.

**Yang sering salah.** Mengira panduan mematikan fitur lama; tidak, mematikan modul tetap hanya di halaman Modul. Marketplace bertanda **Mode uji**: belum tersambung ke marketplace sungguhan.

---

## A-03 · Pindah usaha

**Untuk apa.** Kalau satu akun punya lebih dari satu usaha.

**Langkah.** Pilih usaha di menu samping. Semua data di layar berganti sesuai usaha yang dipilih.

---

## A-04 · Beranda (`/admin`)

**Untuk apa.** Ringkasan hari ini: penjualan, jumlah transaksi, dan hal yang perlu perhatian.

**Yang perlu dicek tiap pagi.** Penjualan kemarin, shift yang belum tutup, dan tulisan peringatan sinkron.

---

## A-05 · Produk, kategori, varian, opsi (`/admin/produk`, `/admin/produk/opsi`)

**Untuk apa.** Mengelola daftar jualan.

**Langkah (produk baru).**
1. **Produk**, tambah produk. Yang wajib hanya **nama** dan **harga**.
2. Kategori, varian (ukuran), dan SKU atau barcode boleh diisi nanti.
3. Opsi tambahan (topping, level pedas) dibuat di `/admin/produk/opsi`, lalu dikaitkan ke produk.

**Mengarsipkan.** Produk yang tidak dijual lagi diarsipkan, bukan dihapus, supaya laporan lama tetap benar.

**Yang sering salah.** Mengubah harga saat kasir sedang menjual: tablet memakai harga baru setelah tersinkron. Transaksi yang sudah terjadi tidak berubah.

---

## A-06 · Impor produk (`/admin/produk/impor`)

**Untuk apa.** Memasukkan banyak produk sekaligus dari Excel.

**Langkah.** Unduh contoh berkas, isi, unggah, periksa pratinjau, lalu konfirmasi. Baris yang salah ditandai dengan alasannya di pratinjau, sebelum Anda mengonfirmasi.

---

## A-07 · Stok, penyesuaian, opname (`/admin/stok`)

**Untuk apa.** Melihat sisa stok, mencatat barang masuk atau rusak, dan mencocokkan stok fisik.

**Langkah.**
- **Stok**: sisa per barang. Stok yang negatif ditandai: penjualan tidak pernah ditahan karena stok.
- **Penyesuaian**: pilih alasan (**diterima**, **rusak**, **hilang**, **koreksi**). Setiap penyesuaian tercatat di **Riwayat** (`/admin/stok/riwayat`) dengan siapa dan kapan.
- **Opname** (`/admin/stok/opname`): mulai, isi jumlah fisik (boleh bertahap, tersimpan sebagai draf), lalu selesaikan. Sistem membuat satu gerakan stok per barang untuk selisihnya.

**Yang sering salah.** Opname saat ada tablet yang belum sinkron: hasilnya bisa berubah setelah tablet itu sinkron. Aplikasi memperingatkan.

---

## A-08 · Transaksi dan rincian (`/admin/transaksi`)

**Untuk apa.** Mencari dan memeriksa penjualan, refund, dan pembatalan.

**Langkah.** Cari dengan nomor struk, tanggal, kasir, atau status. Ketuk baris untuk melihat baris barang, pembayaran, diskon, dan siapa yang menyetujui.

**Penting.** Transaksi tidak bisa dihapus. Koreksi dilakukan dengan refund atau batal, dan keduanya meninggalkan catatan.

---

## A-09 · Pelanggan dan kasbon (`/admin/pelanggan`)

**Untuk apa.** Daftar pelanggan, riwayat belanja, dan utang kasbon.

**Langkah.**
- **Pelanggan**: nama, nomor HP, batas kasbon.
- **Kasbon** (`/admin/pelanggan/kasbon`): daftar yang belum lunas dengan jatuh tempo. Ketuk satu untuk melihat pembayaran sebagian.
- **Hapus data pelanggan**: nama dan nomor disamarkan di transaksi lama; transaksinya tetap ada.

**Penting.** Simpan nomor HP pelanggan hanya dengan persetujuan mereka.

---

## A-10 · Laporan (`/admin/laporan`)

**Untuk apa.** Lima laporan standar: **Ringkasan** (tren harian), **Produk**, **Metode bayar**, **Shift dan kasir**, **Kasbon**.

**Langkah.** Pilih rentang tanggal dan outlet. Ekspor ke CSV atau Excel dari tiap laporan.

**Yang sering salah.**
- Angka hari ini tampak kurang: tablet yang belum sinkron belum mengirim penjualannya. Laporan menyebut perangkat mana yang belum sinkron.
- Laba hanya tampil kalau Anda punya izin lihat laba dan harga pokok produk sudah diisi.

---

## A-11 · Staf, peran, izin, PIN (`/admin/staf`)

**Untuk apa.** Menambah orang, menentukan peran (pemilik, manajer, supervisor, kasir), izin tambahan, batas diskon, dan PIN.

**Langkah.**
1. Tambah staf, pilih peran dan outlet.
2. Buat PIN (4 sampai 6 angka). PIN tidak boleh sama dengan PIN staf lain di usaha itu.
3. Nonaktifkan staf yang berhenti. Penjualan lamanya tetap tercatat atas namanya.

**Yang sering salah.** Berbagi satu PIN untuk semua kasir. Beri setiap orang PIN sendiri supaya laporan per kasir berarti.

---

## A-12 · Outlet, perangkat, kode pasang (`/admin/perangkat`)

**Untuk apa.** Memasang tablet baru dan mencabut tablet yang hilang.

**Langkah.**
- **Pasang perangkat**: kode 6 angka tampil dengan hitung mundur 10 menit. Ketik kode itu di tablet (K-01).
- **Daftar perangkat**: nama, versi aplikasi, jumlah data tertunda, terakhir terlihat.
- **Cabut**: untuk tablet hilang atau dicuri. Penjualan yang belum terkirim dari tablet itu ditahan di **Sinkron** untuk Anda tinjau; tidak ada yang hilang.

**Yang sering salah.** Perangkat bertanda tidak aktif lama: tablet mati atau offline. Hubungi outlet.

---

## A-13 · Pajak, biaya layanan, pembulatan (tab Uang di `/admin/pengaturan`)

**Untuk apa.** Aturan hitung total pesanan.

**Langkah.** Isi persen pajak, apakah harga sudah termasuk pajak, biaya layanan (dan jenis pesanan yang dikenai), serta pembulatan.

**Penting.** Tarif pajak dan biaya adalah keputusan usaha Anda dan mengikuti aturan yang berlaku; aplikasi tidak menentukannya. Perubahan berlaku untuk penjualan berikutnya, dan tablet mengambilnya saat tersinkron.

---

## A-14 · Metode pembayaran dan QRIS (tab Pembayaran dan `/admin/pembayaran`)

**Untuk apa.** Menyalakan metode bayar dan melihat QRIS.

**Langkah.** Nyalakan atau matikan metode (tunai, kartu, transfer, QRIS). Di QRIS tampil tagihan dan statusnya.

---

## A-15 · Struk (tab Struk di `/admin/pengaturan`)

**Untuk apa.** Mengatur isi struk: nama usaha, alamat, catatan kaki, dan tampilan kode QR.

**Langkah.** Ubah pilihan; pratinjau struk berubah langsung. Simpan.

---

## A-16 · Log audit (`/admin/audit`)

**Untuk apa.** Catatan siapa melakukan apa dan kapan: masuk, ubah izin, diskon, refund, penyesuaian stok. Tidak bisa diubah atau dihapus.

---

## A-17 · Ekspor data (`/admin/pengaturan/data`)

**Untuk apa.** Mengunduh seluruh data usaha, dan memberi tim dukungan akses sementara.

**Langkah.** Minta ekspor; berkas disiapkan di latar dan bisa diunduh setelah siap. **Akses dukungan** hanya berlaku untuk jangka waktu yang Anda pilih dan tercatat di log audit.

---

## A-18 · Pembayaran tanpa penjualan (`/admin/pembayaran`)

**Untuk apa.** Pelanggan sudah membayar QRIS, tetapi pesanan tidak jadi lunas (misalnya kode sudah dibatalkan atau kedaluwarsa).

**Langkah.** Buka Lainnya, lalu Pembayaran QRIS, tab Pembayaran tanpa penjualan. Pilih **tautkan ke pesanan** yang tepat, atau tandai **dikembalikan di luar aplikasi** kalau Anda sudah mengembalikan uangnya sendiri. Keduanya tercatat.

---

## A-19 · Kelola modul (`/admin/modul`)

**Untuk apa.** Satu-satunya tempat menyalakan atau mematikan fitur tambahan per usaha (meja, dapur, resep dan bahan baku, loyalti dan promo, dan lainnya). Modul yang dimatikan tidak muncul di kasir maupun admin.

**Langkah.** Modul dikelompokkan per kategori, tiap modul punya satu kalimat penjelasan. Ketuk **Nyalakan** (atau **Coba gratis N hari** bila penagihan berlaku). Selama masa uji coba aplikasi, semua modul gratis. Modul yang menyala muncul di menu samping pada grup **Tambahan**. Modul bertanda **Contoh** hanya untuk mencoba. Halaman **Langganan** hanya meringkas paket dan tagihan, dengan tautan ke sini.

**Lainnya.** Halaman jarang pakai (Langganan, Perlu ditinjau, Pembayaran QRIS, Cocokkan pembayaran, Log audit, Data dan akses, Integrasi) ada di satu butir menu, **Lainnya** (`/admin/lainnya`).

---

## A-20 · Shift dan kas (`/admin/shift`)

**Untuk apa.** Memeriksa uang di laci per shift.

**Langkah.** Buka satu shift: kas awal, kas masuk dan keluar, pembayaran per metode (termasuk pembayaran kasbon), kas seharusnya, hasil hitung kasir, dan selisih.

**Yang sering salah.** Selisih kecil berulang pada satu kasir: lihat catatan tutup shift dan log audit sebelum menyimpulkan.

---

## A-21 · Tinjauan sinkron (`/admin/sinkron`)

**Untuk apa.** Menangani data dari tablet yang ditolak atau ditahan server. Data tidak dibuang; Anda yang memutuskan.

**Penyebab umum.**
- Staf sudah dinonaktifkan saat penjualannya masih di tablet.
- Total yang dihitung tablet berbeda dengan server (server memakai angkanya sendiri dan menandai).
- Nomor struk bentrok (dua tablet memakai nomor yang sama).
- Perangkat sudah dicabut tetapi masih menyimpan data.

**Langkah.** Buka satu butir, baca alasannya, lalu **terima** atau **tolak**. Setiap keputusan tercatat.

---

## H-01 · Ringkasan hari ini di HP (`/owner`)

**Untuk apa.** Melihat penjualan hari ini dari HP tanpa membuka admin lengkap: total, jumlah transaksi, metode bayar, dan peringatan.

**Langkah.** Buka `/owner` di browser HP, masuk dengan akun pemilik. Tambahkan ke layar utama supaya cepat dibuka.

---

## P-01 · Struk digital (`/struk/<kode>`)

**Untuk apa.** Pelanggan menerima tautan struk lewat WhatsApp dan membukanya tanpa masuk akun.

**Cara kerja.** Kasir mengetuk **Kirim struk** setelah pembayaran. Tautan berisi kode acak yang panjang, tidak memuat nomor HP, dan berlaku untuk jangka waktu terbatas. Siapa pun yang memegang tautan bisa membaca struknya, jadi sarankan pelanggan tidak membagikannya.

**Yang sering salah.** Tautan kedaluwarsa: kasir bisa membuat tautan baru dari riwayat transaksi.

---

## A-22 · Fitur setara Kasir Pintar (lengkap dengan lokasi menunya)

Bagian ini merangkum fitur yang ditambahkan pada gelombang paritas. Semua fitur bertanda **modul** **mati sampai Anda menyalakannya** di **Modul** (A-19). Tidak ada yang menyala sendiri, dan menyalakan modul tidak mengubah cara kasir menjual tunai (produk, **Bayar**, **Uang pas** tetap tiga ketukan). Penyedia nyata (kurir, QRIS, Jurnal.id, pembaca faktur) belum tersambung: yang ada hanya mode uji yang ditandai **Mode uji**.

**Yang langsung ada (bukan modul).**
- **Foto produk dan logo usaha.** Di **Produk**, buka satu produk lalu unggah foto. Logo diunggah di **Pengaturan**, tab Struk. Ada batas ruang simpan per usaha; kalau penuh, hapus foto lama.
- **Diskon siap pakai.** **Pengaturan**, tab **Diskon**: buat daftar diskon bernama (misalnya "Member 10%" atau "Potongan Rp5.000"), urutkan, matikan, atau arsipkan. Kasir tinggal memilihnya di dialog diskon. Pemilik dan manajer bisa membuka tab ini; **tab lain di Pengaturan tetap hanya untuk pemilik**. Diskon di atas batas kasir tetap meminta PIN supervisor.
- **Keuangan sederhana** (**Keuangan**, **Laporan**, **Laba rugi**, **Nilai stok**): catat pengeluaran dan lihat untung rugi tanpa belajar akuntansi.
- **Pelanggan.** **Pelanggan**, **Impor**: unggah daftar pelanggan dari berkas, dan unduh daftarnya. Kartu member berkode QR bisa dicetak dari halaman pelanggan (mencetak ulang berarti membuat kartu baru).
- **Produk massal.** **Produk**: unduh seluruh produk, ubah di Excel, unggah lagi, atau ubah banyak produk sekaligus. **Label** mencetak label dan barcode; ada pembuat varian.
- **Pajak ganda dan biaya tambahan.** **Pengaturan**, tab Uang: Anda bisa memasang lebih dari satu pajak dan biaya tambahan. Angka diketik sendiri oleh pemilik; aplikasi tidak mengisi tarif apa pun. Laporan **Pajak** dan **Biaya** meringkasnya.
- **Laporan baru.** Per kategori, refund dan batal, pengunjung, poin, dan promosi, di **Laporan**.
- **Ulasan pembeli.** Pembeli memberi bintang dari struk digital; Anda membacanya di **Ulasan pembeli**.
- **Profil akun, struk lanjutan, dan bunyi QRIS.** Di **Profil** dan **Pengaturan**.

**Modul baru (nyalakan dulu di Modul).**

| Modul | Untuk apa | Buka di |
|---|---|---|
| Satuan dan grosir | Satu barang dijual dalam beberapa satuan (pcs, dus) dengan harga bertingkat per jumlah | **Satuan dan grosir** |
| Tipe harga | Harga berbeda per tipe pelanggan (Umum, Reseller, Grosir) | **Tipe harga**, lalu pilih tipe di data pelanggan |
| Paket | Satu produk paket mengurangi stok isinya | **Paket** |
| IMEI dan nomor seri | Barang bernomor hanya bisa terjual sekali; riwayat per nomor | **IMEI dan nomor seri** |
| Komisi staf | Grup dan aturan persen, laporan komisi per periode (bukan pembayaran komisi) | **Komisi staf** |
| Toko online | Halaman toko publik, halaman tautan, ongkir, dan pesanan yang masuk ke kasir | **Toko online** |
| Siaran WhatsApp, Marketplace, Pesanan online | Pesan promo, stok marketplace (**Mode uji**), pesanan dari aplikasi ojek online | menu masing-masing |

Catatan agar tidak kaget: satuan tambahan belum ikut harga per outlet; tipe harga belum berlaku di toko online; komisi dihitung untuk kasir yang menutup pesanan.

**Atur cepat.** Semua modul di atas, plus pengaturan dasar, bisa dipasang lewat panduan **Atur cepat toko** (lihat bagian di atas). Alamat toko online diisi di langkah modul dan bisa diganti kalau sudah dipakai usaha lain.

**Yang sering salah.** Mengira modul menyala setelah ikut panduan padahal tidak dipilih **Ya, nyalakan**. Mengira manajer bisa membuka seluruh Pengaturan: manajer hanya melihat tab **Diskon**.

---

## Kalau ada yang ganjil

| Gejala | Cek di |
|---|---|
| Penjualan hari ini kurang | **Perangkat** (tablet mana yang belum sinkron), **Sinkron** (data tertahan) |
| Selisih kas | **Shift**, lalu **Log audit** |
| Pelanggan sudah bayar QRIS tapi pesanan belum lunas | **Lainnya**, **Pembayaran QRIS** (pembayaran tanpa penjualan) |
| Tablet hilang | **Perangkat**, cabut |
| Staf berhenti | **Staf**, nonaktifkan |
