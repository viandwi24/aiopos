# ADR-0011: Staf masuk dengan PIN di perangkat yang sudah dipasangkan

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Di Qasir, ganti shift berarti keluar akun lalu masuk dengan nomor HP dan PIN. Di Kasir Pintar, setiap staf punya email dan password. Keduanya memberatkan usaha kecil dengan kasir yang sering berganti.

## Keputusan
Perangkat dipasangkan sekali oleh pemilik atau manajer dan mendapat token perangkat. Setelah itu staf cukup memasukkan PIN untuk menjadi kasir aktif, tanpa keluar akun. PIN diverifikasi di perangkat terhadap hash yang disinkronkan, sehingga bekerja offline. Setiap mutasi membawa pelaku dan, jika ada, penyetuju.

## Alternatif yang dipertimbangkan
- **Akun per staf dengan email.** Menghambat onboarding staf.
- **Satu akun bersama untuk semua kasir.** Menghilangkan jejak siapa melakukan apa.

## Konsekuensi
- Pergantian kasir dalam hitungan detik.
- Hash PIN ada di perangkat; risikonya diterima dan dicatat di `docs/architecture/security.md`.
- Keamanan bergantung pada pencabutan perangkat yang cepat saat perangkat hilang.
