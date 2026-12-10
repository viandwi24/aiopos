# ADR-0008: Stok sebagai buku gerakan

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Dua perangkat bisa menjual barang yang sama saat offline. Menyimpan stok sebagai satu angka yang ditimpa akan kehilangan salah satu penjualan.

## Keputusan
Stok disimpan sebagai `stock_movements` yang hanya bertambah. Stok saat ini adalah jumlah gerakan, dipelihara server di `stock_balances` saat gerakan diterapkan. Penjualan tidak diblokir oleh stok kurang; stok minus ditandai.

## Alternatif yang dipertimbangkan
- **Angka stok dengan kunci optimistik.** Gagal saat offline.
- **Blokir penjualan saat stok habis.** Menghentikan kasir karena data yang mungkin belum tersinkron.

## Konsekuensi
- Riwayat "kapan dan oleh siapa stok berubah" tersedia secara alami.
- `stock_balances` harus bisa dibangun ulang dari gerakan; ada job verifikasi harian.
- Modul resep (Tahap 2) cukup menulis gerakan bahan baku dari kejadian `order.paid`.
