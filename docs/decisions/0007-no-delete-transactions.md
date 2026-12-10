# ADR-0007: Transaksi tidak bisa dihapus

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Kasir Pintar mengizinkan hapus transaksi. Qasir tidak. Penghapusan membuka celah kecurangan dan membuat selisih kas tidak bisa dijelaskan.

## Keputusan
Pesanan, baris, pembayaran, refund, gerakan kas, gerakan stok, dan log audit tidak pernah dihapus. Koreksi selalu berupa catatan baru: batal untuk yang belum dibayar, refund untuk yang sudah dibayar, gerakan stok baru untuk koreksi stok. Pemicu DB menolak `DELETE` pada tabel-tabel itu dan menolak `UPDATE` pada tabel yang hanya bertambah. API tidak punya `DELETE` untuk entitas tersebut.

## Alternatif yang dipertimbangkan
- **Hapus lunak dengan izin pemilik.** Tetap menghilangkan transaksi dari pandangan sehari-hari dan mengundang penyalahgunaan.

## Konsekuensi
- Data tumbuh terus; arsip dan partisi tabel besar direncanakan setelah pilot.
- Transaksi uji di akun nyata tidak bisa dibersihkan; disediakan mode latihan di Tahap 2 yang datanya terpisah.
- Penghapusan data atas permintaan pemilik dilakukan per usaha, bukan per transaksi (`docs/architecture/multitenancy.md` bagian 8).
