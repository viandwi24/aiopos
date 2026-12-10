# ADR-0004: ID UUIDv7 dibuat di klien

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Pesanan, pembayaran, dan data kasir lain dibuat saat offline dan dikirim belakangan, mungkin lebih dari sekali.

## Keputusan
Semua entitas yang bisa dibuat di perangkat memakai UUID versi 7 yang dibuat di perangkat saat data lahir. ID yang sama dipakai sebagai kunci idempotensi saat sinkron. Server juga memakai UUIDv7 untuk entitas yang ia buat; di PostgreSQL 18 ini bisa memakai fungsi bawaan `uuidv7()`, tetapi kolom tetap tanpa nilai bawaan agar ID dari perangkat selalu dipakai apa adanya.

## Alternatif yang dipertimbangkan
- **ID bertambah dari server.** Tidak bisa dipakai offline.
- **UUIDv4.** Acak penuh; merusak lokalitas indeks pada tabel besar.

## Konsekuensi
- Mengirim ulang mutasi tidak menghasilkan data ganda.
- Server tidak boleh mempercayai bahwa ID dari klien belum dipakai; tabrakan dengan data usaha lain ditolak oleh kunci utama.
- Jam perangkat yang salah hanya memengaruhi urutan ID, bukan kebenarannya.
