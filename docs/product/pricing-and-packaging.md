# Paket dan harga

Status: **usulan**, menunggu keputusan pendiri (Q7 dan Q8 di `docs/delivery/open-questions.md`).

## 1. Prinsip

1. **Fitur dasar tidak dijual terpisah.** Seluruh kasir inti (CORE-01 sampai CORE-36) tersedia di paket gratis.
2. **Yang naik bersama paket adalah skala**, yaitu jumlah outlet dan pengguna, bukan kemampuan menjual.
3. **Modul untuk yang memang tambahan**: meja, dapur, resep, loyalti, akuntansi, dan seterusnya.
4. **Setiap modul bisa dicoba** sebelum dibayar, dan bisa dimatikan kapan saja tanpa kehilangan data.
5. **Tidak ada watermark** di struk paket gratis. Watermark merusak kepercayaan pelanggan pemilik usaha.

## 2. Paket

| | Gratis | Tumbuh | Modul |
|---|---|---|---|
| Harga | Rp0 | [HARGA] per outlet per bulan | [HARGA] per modul per bulan |
| Outlet | 1 | Tanpa batas, dibayar per outlet | — |
| Pengguna aktif (termasuk pemilik) | 2 | Tanpa batas | — |
| Perangkat kasir per outlet | 2 | Tanpa batas | — |
| Kasir inti | Lengkap | Lengkap | — |
| Riwayat laporan | 12 bulan | Tanpa batas | — |
| Laporan lanjutan dan rekonsiliasi pembayaran | — | Ya | — |
| Multi-outlet, harga per outlet, transfer stok | — | Ya (Tahap 3) | — |
| Masa coba | — | 14 hari | 14 hari per modul |

Catatan:

- Batas paket gratis menjaga biaya server tetap rendah tanpa memotong fitur. Data yang lebih tua dari 12 bulan tetap tersimpan dan bisa diekspor (CORE-36); hanya tampilan laporannya yang dibatasi.
- Selama pilot MVP, semua usaha memakai paket gratis dan modul belum dijual. Penagihan langganan dibangun di Tahap 2.

## 3. Patokan pasar (6 Desember 2026)

| Produk | Harga |
|---|---|
| Qasir Pro | Rp699.000 per 12 bulan, belum termasuk pajak |
| Qasir Pro Plus | Rp1.199.000 per 12 bulan, belum termasuk pajak |
| Kasir Pintar Free | Rp0, dengan batas |
| Kasir Pintar Pro | Rp55.500 per bulan, termasuk PPN |
| Plugin Kasir Pintar | Rp22.200 sampai Rp55.500 per bulan per plugin |
| Staf tambahan Kasir Pintar | Rp11.100 per staf per bulan di atas 5 staf |

## 4. Cara menetapkan angka

1. Hitung biaya server dan dukungan per usaha aktif dari data pilot (minggu ke-4).
2. Wawancara kesediaan bayar dengan pemilik usaha pilot, memakai rentang harga, bukan satu angka.
3. Uji dua harga untuk paket Tumbuh pada kelompok usaha yang berbeda sebelum peluncuran umum.

## 5. Yang sengaja tidak dilakukan

- Biaya per transaksi atas penjualan tunai.
- Mengunci data di belakang paket berbayar. Ekspor selalu tersedia.
- Menaikkan harga pengguna lama tanpa pemberitahuan minimal 30 hari.
