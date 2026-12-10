# ADR-0012: Metode dan penyedia pembayaran dipisah; satu pembayaran per catatan

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Usaha ingin memakai lebih dari satu gateway, dan tiap gateway mendukung metode berbeda. Di Qasir, transaksi dengan pecah pembayaran tidak bisa direfund.

## Keputusan
Kasir melihat **metode** (Tunai, QRIS, Kartu, Kasbon). **Penyedia** dipilih server lewat tabel rute dan diakses lewat adaptor dengan satu antarmuka. Setiap pembayaran adalah catatan sendiri dengan metode, nominal, shift, dan rujukan penyedia. Refund mencatat uang keluar per metode. Rincian di `docs/architecture/payments.md`.

## Alternatif yang dipertimbangkan
- **Metode sama dengan penyedia.** Kasir melihat nama gateway; mengganti gateway mengubah layar dan laporan.
- **Satu pembayaran per pesanan dengan rincian JSON.** Membuat refund dan rekonsiliasi per metode sulit.

## Konsekuensi
- Pembayaran campuran dan refund-nya menjadi kasus biasa, bukan pengecualian.
- Gateway kedua di Tahap 3 hanya butuh adaptor baru dan baris rute.
- Laporan per metode dan per penyedia bisa dibuat dari satu tabel.
