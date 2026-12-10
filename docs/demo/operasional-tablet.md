# Panduan harian tablet kasir (iPad, iPhone dan browser)

Untuk pemilik dan kasir. Berlaku untuk tablet yang memakai pos-kasir lewat browser. Tablet Android dengan aplikasi
terpasang tidak terkena aturan Safari di bawah. Latar belakang: issue #128.

## Mengapa ada aturan ini

Safari di iPad dan iPhone boleh menghapus **semua** data sebuah situs kalau situs itu tidak dibuka selama 7 hari.
Itu termasuk penjualan yang belum terkirim ke server. Dari ikon di Layar Utama hitungannya terpisah dan jauh lebih
aman, dan aplikasi bisa meminta browser menyimpan datanya secara tetap.

## Pasang sekali

1. Di Safari, buka alamat pos-kasir yang diberikan Keith.
2. Ketuk tombol Bagikan (kotak dengan panah ke atas), pilih **Tambahkan ke Layar Utama**, lalu **Tambah**.
3. Tutup tab Safari. Buka kasir dari ikon baru di Layar Utama.
4. Pasang perangkat di sana dengan kode dari admin (menu Perangkat).

Kalau layar pasang malah menampilkan panduan "Buka dari Layar Utama dulu", berarti aplikasi masih dibuka dari tab
Safari. Ulangi langkah 2 dan 3.

## Tiap hari

- **Sinkron minimal sekali sehari.** Sambungkan tablet ke internet, buka kasir, dan lihat penanda sinkron menunjukkan
  "Tersinkron". Perubahan data (termasuk penjualan) yang belum terkirim lebih dari 24 jam memunculkan peringatan kuning di layar PIN dan layar
  kasir: "Ada perubahan data yang belum terkirim lebih dari 24 jam", lengkap dengan jumlah dan umur yang tertua
  (angkanya diperbarui sendiri tiap menit). Sambungkan tablet ke internet sampai peringatan hilang dan penanda
  sinkron kembali "Tersinkron".
- Jangan membiarkan tablet tidak dibuka lebih dari 7 hari. Kalau tablet cadangan jarang dipakai, buka dan sinkronkan
  seminggu sekali.
- Buka dari ikon Layar Utama, bukan dari tab Safari.

## Memeriksa penyimpanan

Buka `/perangkat` di pos-kasir (tautannya ada di layar "Perangkat ini sudah terpasang"). Baris **Penyimpanan data**:

| Tertulis | Artinya |
|---|---|
| Tetap | Browser berjanji tidak menghapus data. Tetap sinkron tiap hari. |
| Bisa dihapus browser | Browser menolak janji itu. Sinkron tiap hari dan jangan biarkan antrean menumpuk. |
| Tidak bisa menjamin | Browser tidak punya fitur ini. Sama: sinkron tiap hari. |

## Yang belum ada

- Ekspor antrean darurat ditunda (dicatat sebagai known gap di #128).
- Perilaku nyata penyimpanan tetap di iPad lama belum diuji di perangkat sungguhan (tidak ada perangkatnya; #69).
- Batas 24 jam dan 3 hari adalah asumsi di `docs/PROJECT.md`, belum dikonfirmasi user.
