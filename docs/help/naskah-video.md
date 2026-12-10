# Naskah video bantuan

Naskah teks untuk video pendek (60 sampai 90 detik) tentang alur utama. Belum ada video yang direkam; berkas ini yang dibaca pengisi suara dan yang dipakai perekam layar. Alur lengkap dan kasus gagalnya ada di `docs/ux/flows.md`; panduan per layar ada di `kasir.md` dan `admin.md`.

## Aturan produksi

- Rekam di data demo (`apps/api/cmd/seed` lewat `bun run --cwd apps/api seed`), bukan data usaha asli. Jangan tampilkan nomor HP, PIN, atau kode pasang yang masih berlaku.
- Tablet 8 inci, orientasi lanskap. Teks di layar harus terbaca tanpa memperbesar.
- Satu video, satu tugas. Mulai dari layar yang dilihat penonton, akhiri dengan hasil yang bisa dicek.
- Narasi santai, kalimat pendek, sebut tombol persis seperti tulisannya. Tanpa musik yang menutupi suara.
- Teks di bagian bawah layar (subtitle) untuk semua video, karena banyak outlet menontonnya tanpa suara.
- Setiap video diakhiri kartu "Butuh bantuan? Hubungi tim lewat nomor siaga yang diberikan".

Format tiap naskah: **layar** (apa yang direkam), **narasi** (yang diucapkan).

---

## V1 · Daftar sampai penjualan pertama (sekitar 90 detik)

Rujukan: alur F1, layar A-01, A-02, A-05, K-03, K-04, K-07, K-09.

| # | Layar | Narasi |
|---|---|---|
| 1 | Beranda `/daftar` | "Buka aplikasi, ketuk Daftar, isi nomor HP dan password." |
| 2 | Layar OTP | "Masukkan kode yang dikirim ke HP Anda." |
| 3 | `/mulai` | "Isi nama usaha dan pilih jenis usaha. Outlet pertama dibuat otomatis, dan tablet ini langsung menjadi kasir pertama." |
| 4 | Buat PIN | "Buat PIN 6 angka. Ingat, PIN ini hanya milik Anda." |
| 5 | Kasir kosong, ketuk **Tambah produk** | "Tambah produk pertama. Cukup nama dan harga." |
| 6 | Buka shift: isi uang awal | "Hitung uang di laci, ketik di Uang awal, lalu buka shift." |
| 7 | Ketuk produk, **Bayar**, **Uang pas** | "Ketuk produk, Bayar, lalu Uang pas. Selesai." |
| 8 | Layar pembayaran selesai | "Struk tercetak dan penjualan pertama Anda sudah tersimpan." |

---

## V2 · Penjualan tunai dan struk (sekitar 60 detik)

Rujukan: alur F2, layar K-04, K-07, K-09.

| # | Layar | Narasi |
|---|---|---|
| 1 | Layar kasir | "Ketuk produk untuk menambah. Ketuk lagi untuk menambah jumlah." |
| 2 | Pilih varian, opsi | "Produk dengan ukuran atau tambahan akan menanyakan pilihannya. Opsi wajib harus dipilih dulu." |
| 3 | Ketuk **Bayar** | "Ketuk Bayar." |
| 4 | Uang pas, lalu uang lebih dengan kembalian | "Uang pas satu ketukan. Kalau pelanggan memberi lebih, ketik jumlahnya dan lihat kembaliannya." |
| 5 | Layar berhasil | "Kembalian tampil besar. Struk tercetak, laci terbuka." |
| 6 | **Kirim struk** | "Mau kirim struk ke WhatsApp pelanggan? Ketuk Kirim struk." |
| 7 | Printer dimatikan, tulisan Struk belum tercetak, **Ulangi** | "Kalau printer mati, penjualan tetap aman. Nyalakan printer lalu ketuk Ulangi." |

---

## V3 · Buka dan tutup shift (sekitar 75 detik)

Rujukan: alur F8, layar K-03, K-16, K-17.

| # | Layar | Narasi |
|---|---|---|
| 1 | Buka kasir dulu | "Setiap hari mulai dengan membuka shift. Hitung uang di laci dan ketik di Uang awal." |
| 2 | **Menu**, **Shift dan kas**, kas keluar | "Beli es batu dari laci? Catat di Shift dan kas sebagai kas keluar, dengan catatan." |
| 3 | **Tutup shift** | "Saat tutup, ketuk Tutup shift." |
| 4 | Isi hasil hitung | "Hitung semua uang di laci dan ketik jumlahnya. Anda tidak melihat berapa seharusnya; itu disengaja supaya hitungan jujur." |
| 5 | Catatan tutup shift | "Kalau selisihnya besar, tulis catatan penyebabnya." |
| 6 | Admin, `/admin/shift` | "Pemilik melihat selisih dan catatannya di admin." |

---

## V4 · Pesan meja, tagihan terbuka, dan pisah tagihan (sekitar 90 detik)

Rujukan: alur F5, layar K-10, K-11.

| # | Layar | Narasi |
|---|---|---|
| 1 | Pesanan terisi, ketuk **Simpan**, nama "Meja 7" | "Pelanggan makan dulu, bayar belakangan? Simpan pesanan dan beri nama." |
| 2 | Tablet kedua menampilkan daftar tagihan | "Tagihan tampil di semua tablet di outlet." |
| 3 | Tablet kedua menambah dua item | "Kasir lain bisa menambah pesanan dari tablet-nya." |
| 4 | Tulisan "Sedang dibuka di K1" | "Kalau tablet lain sedang membuka tagihan, Bayar belum aktif sampai ia selesai." |
| 5 | **Bayar**, **Pisah tagihan**, **Per item** | "Tamu mau bayar sendiri-sendiri? Ketuk Bayar, Pisah tagihan, lalu Per item." |
| 6 | Dua tagihan dibayar | "Setiap tagihan dibayar sendiri dan mendapat nomor struk sendiri." |

---

## V5 · Refund dan batal (sekitar 75 detik)

Rujukan: alur F6, layar K-12, K-13, K-14, K-15.

| # | Layar | Narasi |
|---|---|---|
| 1 | **Menu**, **Riwayat transaksi** | "Buka Riwayat transaksi dan cari nomor struk." |
| 2 | Rincian transaksi, **Refund** | "Ketuk Refund. Kasir biasanya perlu PIN supervisor." |
| 3 | Supervisor mengetik PIN | "Serahkan tablet ke supervisor untuk memasukkan PIN-nya." |
| 4 | Centang baris, alasan, kembali ke stok | "Pilih barang yang dikembalikan, alasan, dan apakah barang kembali ke stok." |
| 5 | **Refund Rp …** | "Ketuk Refund. Kalau tunai, laci terbuka." |
| 6 | Penutup | "Transaksi tidak pernah dihapus. Refund tercatat sebagai catatan baru, jadi laporan tetap benar. Untuk pesanan yang belum dibayar, pakai Batal, bukan Refund." |

---

## V6 · Kasbon (sekitar 75 detik)

Rujukan: alur F7, layar K-07, K-18, K-19, A-09.

| # | Layar | Narasi |
|---|---|---|
| 1 | **Bayar**, **Kasbon** | "Pelanggan tetap mau bayar nanti? Pilih Kasbon di layar bayar." |
| 2 | Pilih atau tambah pelanggan | "Pilih pelanggan, atau tambah baru. Simpan nomor HP hanya kalau pelanggan setuju." |
| 3 | Jatuh tempo, batas kasbon | "Atur jatuh tempo. Di atas batas kasbon pelanggan, perlu PIN supervisor." |
| 4 | Rincian pelanggan, **Bayar kasbon** | "Beberapa hari kemudian, buka pelanggan lalu ketuk Bayar kasbon." |
| 5 | Nominal sebagian, metode | "Boleh dicicil. Isi jumlah dan pilih metodenya." |
| 6 | Admin `/admin/pelanggan/kasbon` | "Pemilik melihat semua kasbon yang belum lunas dan jatuh temponya di admin." |

---

## V7 · Tablet tanpa internet (sekitar 60 detik)

Rujukan: alur F11, layar K-20.

| # | Layar | Narasi |
|---|---|---|
| 1 | Indikator **Tersinkron** | "Di pojok layar ada status sinkron. Hijau berarti semua sudah sampai di server." |
| 2 | Wi-Fi dimatikan, indikator **Offline** | "Internet putus? Tidak masalah. Jualan jalan terus." |
| 3 | Beberapa penjualan, **Offline, 3 belum terkirim** | "Setiap penjualan tersimpan di tablet. Angkanya menunjukkan berapa yang menunggu." |
| 4 | QRIS tidak aktif | "Hanya QRIS yang butuh internet. Pakai tunai atau metode lain." |
| 5 | Wi-Fi menyala, angka turun ke nol | "Begitu internet kembali, semuanya terkirim sendiri." |
| 6 | **n perlu ditinjau** | "Kalau ada tulisan Perlu ditinjau, data tetap aman. Minta pemilik memeriksanya di admin." |
| 7 | Penutup | "Jangan hapus data aplikasi atau pasang ulang saat masih ada yang belum terkirim." |

---

## V8 · Pasang tablet baru dan cabut tablet hilang (sekitar 75 detik)

Rujukan: alur F10, layar A-12, K-01.

| # | Layar | Narasi |
|---|---|---|
| 1 | Admin `/admin/perangkat`, **Pasang perangkat** | "Di admin, buka Perangkat lalu ketuk Pasang perangkat." |
| 2 | Kode 6 angka dengan hitung mundur | "Kode berlaku 10 menit dan hanya sekali pakai." |
| 3 | Tablet baru `/pasang` | "Di tablet baru, ketik kode itu, beri nama perangkat, lalu Pasang." |
| 4 | Tablet mengunduh data lalu layar PIN | "Tablet mengunduh menu, staf, dan pengaturan. Setelah itu siap dipakai." |
| 5 | Admin, daftar perangkat, **Cabut** | "Tablet hilang? Buka Perangkat dan ketuk Cabut. Tablet itu langsung berhenti bisa menjual." |
| 6 | Tablet dicabut: Perangkat ini dicabut | "Penjualan yang belum terkirim ditahan untuk Anda tinjau di menu Sinkron. Tidak ada yang hilang." |

---

## V9 · Stok opname di admin (sekitar 75 detik)

Rujukan: alur F12, layar A-07.

| # | Layar | Narasi |
|---|---|---|
| 1 | `/admin/stok` | "Di Stok Anda melihat sisa barang. Yang merah berarti negatif." |
| 2 | Penyesuaian, alasan | "Barang masuk atau rusak? Catat sebagai penyesuaian dengan alasannya." |
| 3 | `/admin/stok/opname`, **Mulai** | "Mau mencocokkan dengan hitungan di rak? Mulai opname." |
| 4 | Isi jumlah fisik, simpan draf | "Isi jumlah yang Anda hitung. Boleh bertahap; draf tersimpan." |
| 5 | **Selesaikan** | "Ketuk Selesaikan. Sistem mencatat selisihnya sebagai gerakan stok." |
| 6 | Peringatan tablet belum sinkron | "Kalau masih ada tablet yang belum sinkron, hasilnya bisa berubah setelah tablet itu sinkron." |
