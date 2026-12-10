# ADR-0001: Server Go sebagai modular monolith

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Tim awal kecil. Produk harus murah dijalankan karena paket gratis berarti banyak usaha tanpa pendapatan. Modul (meja, dapur, loyalti) harus bisa ditambah tanpa merusak inti.

## Keputusan
Satu binary Go yang dibagi menjadi paket domain dengan batas tegas: `internal/core/<domain>` untuk kasir inti dan `internal/modules/<nama>` untuk modul. Komunikasi antar domain lewat antarmuka Go dan kejadian dari outbox Postgres. Pekerjaan latar berjalan di proses yang sama, dengan antrean berbasis Postgres.

## Alternatif yang dipertimbangkan
- **Microservice.** Menambah biaya operasional, jaringan, dan debugging tanpa manfaat di skala MVP.
- **Monolith tanpa batas modul.** Cepat di awal, tetapi membuat modul menyentuh inti dan menghilangkan jaminan "modul tidak mengubah inti".

## Konsekuensi
- Satu pipeline, satu deploy, satu database.
- Batas modul harus dijaga dengan linter impor, bukan hanya disiplin.
- Jika satu domain kelak butuh skala sendiri, batas yang sudah tegas membuatnya bisa dipisah.
