# Alur Git dan rilis

Keputusan: `docs/decisions/0016-branching-and-releases.md`.

## 1. Sehari-hari

1. Ambil `main` terbaru. Buat cabang `<tipe>/<ID>-<ringkas>` (`feat`, `fix`, `refactor`, `docs`, `chore`, `test`, `perf`).
2. Komit kecil. Pesan komit mengikuti Conventional Commits; hook `commit-msg` memeriksa.
3. Sebelum push: `bun run check:changed` (hook `pre-push` menjalankannya).
4. Buka PR. Judul PR = pesan komit squash, jadi harus Conventional Commits. Isi template, termasuk bukti.
5. CI hijau + persetujuan → squash merge → cabang dihapus.

## 2. Aturan

- Tidak ada push langsung ke `main`, tidak ada force push ke cabang orang lain. `--force-with-lease` boleh di cabang sendiri.
- PR di bawah 400 baris perubahan di luar berkas hasil generate. Pekerjaan besar dipecah dan dilindungi flag fitur.
- Satu PR = satu tujuan. Refactor dipisah dari perubahan perilaku.
- Perubahan di area CODEOWNERS (uang, pembayaran, sinkron, migrasi, ADR, konfigurasi agent) butuh persetujuan pemiliknya.
- PR yang dibuat dengan agent AI tetap tanggung jawab orang yang membukanya; dia sudah membaca setiap baris.

## 3. Rilis

| Komponen | Tag | Memicu |
|---|---|---|
| API | `api-vX.Y.Z` | `.github/workflows/deploy-api.yml`: image, lalu produksi dengan persetujuan |
| Kasir | `pos-vX.Y.Z` | `.github/workflows/android.yml`: bundle ke Google Play internal testing |
| Web | `web-vX.Y.Z` | Deploy web (disambungkan setelah Q11) |

release-please membuka PR rilis per komponen dari komit di `main`. Menggabungkan PR itu = membuat tag. Langkah lengkap ada di skill `.claude/skills/release/SKILL.md`.

## 4. Hook lokal

`bun run setup` mengarahkan Git ke `.githooks/`:

| Hook | Yang dilakukan |
|---|---|
| `pre-commit` | Biome dan gofmt pada berkas yang di-stage; menolak `.env` |
| `commit-msg` | commitlint |
| `pre-push` | Menjalankan `bun run check:changed` (push langsung ke `main` diizinkan sejak 10 Desember 2026) |
