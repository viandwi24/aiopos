# Prinsip UX

Prinsip ini dipakai untuk memutuskan, bukan untuk hiasan. Jika sebuah rancangan atau permintaan fitur melanggar salah satunya, rancangan itu ditolak atau diubah.

## 1. Penjualan umum selesai dalam tiga ketukan

Produk, Bayar, Uang pas. Setiap tambahan langkah di jalur ini harus dibenarkan dengan data. Fitur baru boleh menambah pilihan, tetapi tidak boleh menambah langkah wajib.

## 2. Yang mati tidak terlihat

Modul yang tidak aktif tidak meninggalkan tombol, menu kosong, atau ikon gembok di layar kasir. Kasir warung kopi tidak boleh melihat kata "Meja" jika modul Meja mati. Promosi modul hanya muncul di admin, bukan di layar kasir.

## 3. Uang tidak pernah berubah diam-diam

Setiap aksi yang mengubah uang atau stok (batal, refund, diskon, kas keluar) menampilkan konfirmasi berisi nominalnya. Tidak ada aksi uang yang bisa dibatalkan dengan satu ketukan tidak sengaja. Sebaliknya, aksi yang tidak mengubah uang (membuka detail, mencari) tidak pernah meminta konfirmasi.

## 4. Jangan menolak, tawarkan jalan

Jika kasir tidak punya izin, layar tidak berkata "Akses ditolak". Layar meminta PIN supervisor (CORE-07). Jika QRIS tidak tersedia karena offline, tombolnya menjelaskan alasannya dan metode lain tetap aktif.

## 5. Internet adalah bonus

Setiap layar kasir dirancang untuk kondisi offline terlebih dahulu. Status sinkron selalu terlihat di pojok yang sama. Tidak ada pemutar loading yang menahan kasir menunggu jaringan.

## 6. Bawaan yang masuk akal, pengaturan belakangan

Usaha bisa berjualan tanpa membuka halaman pengaturan. Setiap pengaturan baru wajib punya nilai bawaan yang benar untuk sebagian besar pengguna. Pengaturan struk dimulai dari lima pilihan, bukan belasan.

## 7. Kata sehari-hari

| Pakai | Hindari |
|---|---|
| Kasbon | Piutang (kecuali di laporan keuangan) |
| Batalkan | Void |
| Uang pas | Exact amount |
| Kas seharusnya | Expected cash |
| Tagihan | Open bill |
| Laci kas | Cash drawer |

Pesan kesalahan menyebut apa yang terjadi dan apa yang harus dilakukan: "Printer tidak tersambung. Nyalakan printer, lalu ketuk Ulangi." Bukan "Error 503".

## 8. Format angka

- Rupiah: `Rp12.500` (tanpa spasi, sesuai ejaan baku dan `DESIGN.md` bagian 4), titik sebagai pemisah ribuan, tanpa desimal, huruf monospace.
- Ringkas di kartu kecil dan grafik: `Rp1,2 jt`, `Rp38 rb`.
- Jumlah desimal (produk timbang): koma, maksimal tiga angka, misalnya `1,250 kg`.
- Tanggal: `6 Des 2026`; jam: `10.31`, mengikuti zona waktu usaha.

## 9. Ukuran sentuh dan keterbacaan

- Target sentuh minimal 48 × 48 dp di aplikasi kasir; tombol utama 56 dp.
- Teks badan minimal 14 px di kasir; angka total minimal 20 px.
- Kontras teks minimal 4,5:1. Status tidak dibedakan hanya dengan warna; selalu ada teks atau ikon berlabel.
- Kasir dipakai di bawah lampu terang dan sinar matahari; jangan andalkan abu-abu muda untuk informasi penting.

## 10. Satu aplikasi, banyak ukuran

Aplikasi kasir dirancang untuk tablet 8–11 inci landscape terlebih dahulu, lalu disesuaikan ke HP portrait. Admin dirancang untuk laptop, tetapi semua halamannya harus bisa dipakai di HP. Ringkasan pemilik dirancang untuk HP terlebih dahulu.

## 11. Kasir tidak disalahkan untuk yang bukan kesalahannya

Setiap selisih, batal, dan refund bisa ditelusuri ke orang yang melakukannya. Itu melindungi kasir yang jujur sama banyaknya dengan melindungi pemilik. Pergantian kasir yang cepat (CORE-06) adalah bagian dari prinsip ini: semakin mudah berganti, semakin kecil godaan memakai akun orang lain.
