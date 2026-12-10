# ADR-0016: Trunk + PR, Conventional Commits, dan release-please

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-07 |
| Pengambil keputusan | CTO |

## Konteks
Tiga komponen dirilis dengan irama berbeda: API (sering), aplikasi kasir (lewat Google Play, bertahap), dan web. Kita butuh riwayat yang bisa dibaca manusia dan agent, catatan rilis tanpa kerja tangan, dan perlindungan `main`.

## Keputusan
1. **Trunk + PR.** Semua kerja di cabang `<tipe>/<ID>-<ringkas>` dari `main`, digabung lewat PR dengan squash. Tidak ada cabang `dev` atau `release` permanen. Pekerjaan yang belum siap disembunyikan dengan flag fitur.
2. **Conventional Commits** untuk judul PR (yang menjadi komit squash). Scope = area kode (`commitlint.config.ts`). Dicek di hook `commit-msg` dan di CI.
3. **release-please** dengan manifest untuk komponen `api`, `pos`, `web`. Tag: `api-vX.Y.Z`, `pos-vX.Y.Z`, `web-vX.Y.Z`. Tag memicu workflow deploy.
4. **Perlindungan `main`**: wajib PR, CI hijau, satu persetujuan (dua untuk area di CODEOWNERS), tanpa force push. Butuh GitHub Team untuk repo privat (Q14); sejak 10 Desember 2026 pemilik memutuskan push langsung ke `main` diizinkan tanpa PR; hook `pre-push` hanya menjalankan pemeriksaan.

## Alternatif yang dipertimbangkan
- **Changesets.** Bagus untuk paket npm, tetapi API Go tidak punya package.json yang dipublikasi, dan butuh langkah manual per PR.
- **Git flow dengan `dev`.** Integrasi tertunda, konflik berlipat, dan agent bingung cabang mana yang benar.

## Konsekuensi
- Versi dan catatan rilis otomatis dari riwayat; judul PR jadi penting dan dicek.
- Rollback = deploy ulang tag sebelumnya (migrasi selalu expand-only).
