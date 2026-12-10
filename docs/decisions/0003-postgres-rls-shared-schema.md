# ADR-0003: Satu skema PostgreSQL dengan Row Level Security

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Produk multitenant: setiap usaha harus terisolasi. Diharapkan ribuan usaha kecil, sebagian besar di paket gratis.

## Keputusan
Semua usaha berbagi satu skema. Setiap tabel usaha punya `business_id`, kebijakan RLS dengan `FORCE ROW LEVEL SECURITY`, dan kunci asing komposit `(business_id, id)`. Konteks diset per transaksi dengan `set_config('app.business_id', …, true)`. Akses DB memakai `pgx` dan `sqlc`.

Versi target: PostgreSQL 18, layanan terkelola. Penyedia awan dipilih dengan syarat mendukung versi ini (Q11).

Draf skema sudah diuji pada PostgreSQL 16, karena hanya versi itu yang tersedia saat penulisan; skema tidak memakai fitur khusus versi 16, dan uji ulang di versi 18 dijadwalkan di Sprint 0. Hasil uji di versi 16: tanpa konteks tidak ada baris yang terlihat, pembaruan lintas usaha tidak berpengaruh, dan sisipan dengan `business_id` usaha lain ditolak.

## Alternatif yang dipertimbangkan
- **Database atau skema per usaha.** Isolasi kuat, tetapi ribuan skema membuat migrasi, koneksi, dan biaya tidak terkendali.
- **Isolasi di kode saja.** Satu query yang lupa filter bisa membocorkan data semua usaha.

## Konsekuensi
- Kesalahan kode yang lupa konteks gagal dengan aman (tidak ada data).
- Semua indeks diawali `business_id`.
- Beberapa alur sebelum konteks diketahui (login, pasang perangkat, webhook) butuh fungsi `SECURITY DEFINER` yang ditinjau ketat.
- Usaha yang sangat besar kelak bisa dipindah ke database tersendiri tanpa mengubah kode aplikasi.
