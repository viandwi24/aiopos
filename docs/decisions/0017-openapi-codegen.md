# ADR-0017: OpenAPI sebagai kontrak, kode dihasilkan untuk Go dan TypeScript

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-07 |
| Pengambil keputusan | CTO |

## Konteks
Klien TypeScript dan server Go harus sepakat soal bentuk permintaan dan jawaban. Playbook memakai skema zod sebagai sumber kebenaran, yang hanya cocok jika server juga TypeScript.

## Keputusan
- `docs/architecture/openapi.yaml` adalah satu-satunya sumber bentuk API.
- Go: `oapi-codegen` menghasilkan antarmuka server dan tipe ke `apps/api/internal/http/gen`.
- TypeScript: `openapi-typescript` menghasilkan tipe ke `packages/contracts/gen`; klien memakai `openapi-fetch`.
- `bun run gen` menjalankan keduanya plus `sqlc`. CI menjalankan `bun run gen` lalu `git diff --exit-code`, sehingga hasil generate yang basi gagal.
- Berkas hasil generate tidak pernah diedit tangan (hook agent dan pemeriksaan ukuran mengabaikannya).
- Perhitungan uang **tidak** dihasilkan: ditulis tangan di Go dan TS, dijaga vektor uji bersama.

## Alternatif yang dipertimbangkan
- **Tulis tipe dengan tangan di kedua sisi.** Pasti melenceng.
- **Hasilkan OpenAPI dari kode Go.** Kontrak berubah tanpa disadari saat kode berubah; kita ingin kontrak ditinjau lebih dulu.
- **gRPC/Connect.** Bagus untuk layanan ke layanan, tetapi menambah lapisan untuk browser dan webhook penyedia pembayaran.

## Konsekuensi
- Endpoint baru selalu dimulai dari `openapi.yaml` (skill `add-endpoint`).
- Versi generator dikunci; pembaruannya lewat PR sendiri.
