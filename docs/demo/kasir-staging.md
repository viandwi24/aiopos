# Panduan mencoba demo kasir di staging

Status: draf, mengikuti hasil uji QA di issue #95 (uji terakhir 9 Des 2026). Langkah 1 sampai 4 lulus; langkah 5 sampai 7 punya temuan yang belum selesai (lihat status tiap langkah). Panduan ini untuk Anda (pemilik produk) agar bisa mencoba sendiri alur kasir dari awal sampai struk, tanpa pengetahuan teknis.

Yang dicoba: pemilik masuk, mengelola katalog, memasang tablet kasir, kasir masuk dengan PIN, menjual tunai, dan struk tercetak. Semuanya di lingkungan uji (staging), bukan toko sungguhan. Data di sini data contoh.

## Sebelum mulai

**Alamat**

| Layar | Alamat |
|---|---|
| Admin (pemilik) | https://int-localhouse-oxkeith-server-pos-admin.viandwi24.com |
| Kasir (tablet) | https://int-localhouse-oxkeith-server-pos-kasir.viandwi24.com |
| API (untuk teknisi, tidak dibuka langsung) | https://int-localhouse-oxkeith-server-pos-api.viandwi24.com/v1 |

**Akun contoh.** Nama dan kata sandi/PIN ada di **Vault**. Tidak ada kata sandi atau PIN di berkas ini, dan jangan menuliskannya di chat atau di repo.

| Nama | Peran | Dipakai untuk |
|---|---|---|
| Rani | Pemilik usaha "Kopi Senja Demo" (juga pemilik "Toko Uji Dua") | Langkah 1 sampai 3 |
| Budi | Manajer "Kopi Senja Demo" | Mencoba bahwa manajer hanya melihat satu usaha |
| Sari | Supervisor | Belum dipakai di demo ini (persetujuan diskon dan kas keluar belum ada di layar) |
| Dewi dan Eko | Kasir | Langkah 4 sampai 7 |
| Tono | Pemilik usaha lain ("Warung Tetangga") | Hanya untuk uji bahwa data antar usaha tidak bocor. Jangan dipakai untuk demo |

**Siapkan:** satu peramban Chrome untuk admin, dan satu **profil peramban bersih** (atau jendela penyamaran) untuk tablet kasir. Tablet sungguhan boleh dipakai bila ada; peramban Chrome Android paling teruji. Safari/iPad belum diuji.

## Langkah 1. Pemilik masuk

1. Buka alamat Admin. Anda diarahkan ke layar masuk.
2. Masuk sebagai **Rani** (data masuk di Vault).
3. Pilih usaha **Kopi Senja Demo**. Anda bisa pindah ke "Toko Uji Dua" dan kembali.
4. Keluar, lalu coba tombol kembali di peramban. Admin tidak boleh terbuka lagi.

Yang diharapkan: masuk berhasil, data usaha lain tidak terlihat, setelah keluar sesi berakhir. Status uji QA: **lulus**.

## Langkah 2. Mengelola katalog

1. Di admin, buka **Katalog**.
2. Buat kategori baru, lalu produk baru dengan satu atau dua varian (contoh: ukuran) dan harga.
3. Muat ulang halaman. Produk dan varian harus tetap ada, tidak ganda.
4. Ubah harga, arsipkan produk, lalu pulihkan dari filter arsip.
5. Produk contoh bawaan (sekitar 20 produk, 5 kategori) harus tetap utuh.

Catatan: produk yang semua variannya diarsipkan tidak bisa dipulihkan sampai ada varian aktif; layar menampilkan pesan khusus. Status uji QA: **lulus**.

## Langkah 3. Memasang tablet kasir

1. Di admin, buka **Perangkat**, pilih outlet (contoh: Senja Menteng), lalu buat **kode pasang**. Kode 6 digit ini tampil sekali dan berlaku **10 menit**.
2. Di tablet (profil bersih), buka alamat Kasir lalu halaman **/pasang**. Isi nama tablet dan kode 6 digit, lalu **Pasang**.
3. Tablet berpindah ke layar kasir. Perangkat muncul di daftar Perangkat di admin dengan status Aktif.

Aturan yang perlu diketahui:
- Satu kode hanya bisa dipakai **sekali**. Memakai ulang menampilkan "sudah dipakai".
- Kode salah berulang dibatasi: **5 kali salah per 10 menit** dari satu alamat jaringan, setelah itu ditolak sementara. Jangan mencoba kode acak berkali-kali.
- Angka 10 menit dan 5 kali adalah asumsi tim, belum dikonfirmasi pemilik produk, dan bisa diubah.
- Anda bisa mencabut perangkat dari daftar Perangkat. Tablet itu lalu ditolak server.

Status uji QA: pasang, kode sekali pakai, daftar perangkat, dan cabut perangkat **lulus**. Di iPad atau iPhone, tablet harus dibuka dari **Layar Utama** (tambahkan ke Layar Utama lebih dulu); halaman pasang baru terbuka setelah itu. Langkah ini belum teruji karena belum ada perangkat Apple.

## Langkah 4. Kasir masuk dengan PIN

1. Di tablet terpasang, buka layar kasir. Pilih **nama kasir** (contoh: Dewi), lalu masukkan **PIN** (di Vault).
2. Layar menampilkan nama kasir aktif. Untuk berganti kasir: ketuk nama, pilih nama lain, masukkan PIN orang itu.
3. Salah PIN 5 kali berturut-turut mengunci staf itu selama 5 menit. Tidak ada aktivitas selama 10 menit mengunci layar dan PIN diminta lagi. Kedua kunci punya pesan berbeda. Angka ini asumsi, bisa diubah.

PIN dicek di tablet sendiri, jadi bisa dipakai saat internet mati. Status uji QA: daftar nama (staf nonaktif tidak tampil), PIN salah, dan masuk dengan PIN **lulus**. Kunci setelah 5 kali salah, ganti ke kasir lain (Eko), masuk PIN saat offline, dan kunci otomatis 10 menit juga **lulus** (jam idle disimulasi, bukan 10 menit nyata). Belum terbukti: kunci satu staf terbawa ke tablet lain.

## Langkah 5. Menjual tunai

1. Pilih produk dari grid, atau cari lewat kolom cari. Tombol kamera untuk barcode hanya muncul bila peramban mendukung.
2. Cek keranjang (jumlah, hapus item). Tekan **Bayar**.
3. Pilih **tunai**. Ada tombol **Uang pas** dan hingga tiga nominal cepat (dibulatkan ke atas ke kelipatan 5.000, 10.000, 50.000, atau 100.000; contoh total Rp47.500 menjadi 50.000 dan 100.000). Aturan nominal cepat adalah asumsi tim.
4. Isi uang diterima. Kembalian dihitung otomatis (contoh: total 47.500, bayar 100.000, kembalian 52.500).
5. Jika belum ada shift terbuka, kasir diminta **membuka shift** dengan kas awal dulu.

Status uji QA: keranjang, tolak kurang bayar, kembalian, dan buka shift **lulus**. **Belum lulus:** total belum menambahkan pajak 11% (contoh dua item tampil Rp38.000, seharusnya Rp42.180), temuan issue #142, sedang diperbaiki. Sampai itu selesai, abaikan angka total saat mencoba.

## Langkah 6. Struk dan laci

1. Setelah bayar, layar selesai menampilkan struk. Dengan printer simulasi, struk tampil sebagai pratinjau di layar dan laci kas "terbuka" di simulasi.
2. Laci hanya terbuka untuk penjualan tunai terbaru dalam 60 detik. Jika tidak, tampil "Laci tidak terbuka otomatis, buka manual".

Catatan: staging tidak memakai printer fisik. Printer simulasi sudah ada di staging sejak PR #122 (pastikan tab kasir di-refresh keras agar versi terbaru terpakai). Status uji QA: laci terbuka setelah penjualan tunai **lulus**. Pratinjau isi struk lewat tombol "Lihat struk" **belum terbukti** (belum tampil dalam 8 detik pada uji otomatis), sedang diperiksa tim.

## Langkah 7. Penjualan tersinkron ke server

1. Setelah penjualan, indikator status menunjukkan **Menunggu sinkron** dengan jumlahnya, lalu **Tersinkron** saat online.
2. Matikan internet tablet, jual tunai lagi. Indikator **Offline** dan jumlah menunggu bertambah. Nyalakan lagi: jumlah turun ke nol dan penjualan masuk ke server **tepat sekali**, tanpa ganda meski terkirim ulang.
3. Untuk berganti kasir, pakai pilih nama lalu PIN (Langkah 4).

Status uji QA: penjualan masuk antrean saat offline lalu menjadi "Tersinkron" setelah online **lulus**, dan setelah buka shift status tidak lagi menampilkan "perlu ditinjau". **Belum terbukti:** bahwa server menyimpan tepat satu penjualan dan satu pembayaran, tanpa ganda saat dikirim ulang (pemeriksaan sisi server belum berhasil).

## Memasang ulang tablet

Belum ada layar "pasang ulang". Untuk memasang ulang tablet yang sudah terpasang:
1. Pastikan **tidak ada penjualan menunggu sinkron** (indikator Tersinkron). Jika ada, data itu bisa hilang.
2. Di admin, cabut perangkat lama dari daftar Perangkat (opsional).
3. Di tablet, hapus **data situs** untuk alamat Kasir (pengaturan situs peramban, "hapus data" atau "clear site data"), atau pakai profil peramban bersih.
4. Buat kode pasang baru di admin dan ulangi Langkah 3.

## Yang belum bisa (known gaps)

Ini bukan kesalahan Anda; fitur atau bukti berikut belum ada pada demo ini.

- **Daftar akun, OTP, dan membuat usaha baru** belum ada di layar. Akun pada demo berasal dari data contoh.
- **Tutup shift (hitung uang buta), kas masuk dan kas keluar** belum ada. Hanya buka shift. Batas selisih Rp5.000 (per bisnis, berlaku untuk semua outlet) dan kategori kas masih asumsi.
- **Printer fisik** belum diuji; hanya simulasi dan pratinjau. Dukungan printer Bluetooth Classic butuh aplikasi Android terpisah.
- **QRIS dan pembayaran selain tunai** tidak masuk demo ini.
- **Safari/iPad** belum diuji. Penyimpanan data offline di peramban bisa dibuang sistem jika tablet jarang dipakai; jangan simpan penjualan penting tanpa sinkron.
- **Pasang ulang tablet** harus lewat hapus data situs (lihat di atas).
- **Batas percobaan kode pasang per klien** belum terbukti pada dua jaringan berbeda. Tim memakai pengaturan yang aman sementara.
- **Server belum tertutup penuh** (hanya lewat tunnel), **backup dan uji restore di server staging**, serta **CI runner** belum ada. Ini syarat sebelum produksi (lihat deploy/production-checklist.md).
- **Penyedia OTP/SMS dan QRIS nyata** belum dipakai; sengaja memakai mock tanpa biaya.

## Bila ada yang tidak jalan

Catat langkah, waktu, dan layarnya (tanpa menulis kata sandi atau PIN), lalu laporkan ke Arka atau Laras (QA) di issue #95.
