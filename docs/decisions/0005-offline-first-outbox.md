# ADR-0005: Kasir offline-first dengan kotak keluar mutasi

| | |
|---|---|
| Status | Diterima; detail penyimpanan di ADR-0020 (hasil spike C13) |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Internet di outlet sering tidak stabil. Kasir yang berhenti saat internet putus adalah alasan utama pemilik usaha kehilangan kepercayaan pada POS.

## Keputusan
Setiap aksi kasir ditulis ke penyimpanan lokal dan ke kotak keluar dalam satu transaksi lokal. Mesin sinkron mengirim mutasi bermakna (bukan baris tabel) ke server, dan menarik perubahan lewat kursor `change_log`. Data penjualan bersifat hanya bertambah. Penyimpanan: SQLite di Android, IndexedDB di browser, di balik satu antarmuka. Aturan lengkap di `docs/architecture/offline-sync.md`.

## Alternatif yang dipertimbangkan
- **Online-dulu dengan cache.** Gagal saat internet putus di tengah transaksi.
- **Sinkron replikasi database generik.** Kuat, tetapi aturan bisnis (izin, total, stok) tetap harus dijalankan server; menambah komponen yang sulit dikendalikan tim kecil.

## Konsekuensi
- Kasir tidak pernah menunggu jaringan, kecuali QRIS.
- Perhitungan uang dan pemeriksaan izin harus ada di perangkat dan di server, dengan vektor uji bersama.
- Uji simulasi sinkron menjadi wajib di CI.
