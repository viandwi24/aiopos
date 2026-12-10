# Gambar ilustrasi panduan

Folder ini diisi dengan gambar buatan AI (prompt: `docs/design/illustrations.md`). Memasukkan gambar tidak butuh perubahan kode: simpan berkas dengan nama kunci di folder yang benar, lalu jalankan `bun run dev` atau `bun run build`. Kunci yang belum punya gambar tetap tampil sebagai kotak oranye muda dengan ikon.

## Nama berkas

Setiap kunci punya dua berkas WebP:

| Berkas | Isi |
|---|---|
| `<folder>/<kunci>.webp` | ukuran besar |
| `<folder>/<kunci>-sm.webp` | ukuran kecil, isi sama |

Contoh: `modules/module-fnb-tables.webp` dan `modules/module-fnb-tables-sm.webp`.

| Folder | Kunci (daftar lengkap: `docs/design/illustrations.md`) | Bentuk | Besar | Kecil | Anggaran per berkas |
|---|---|---|---|---|---|
| `modules/` | `module-*` (19) | 16:9 (`H`) | lebar 1280 | lebar 640 | paling besar 70 KB |
| `steps/` | `step-*` (9) | 16:9 (`H`) | lebar 1280 | lebar 640 | paling besar 70 KB |
| `types/` | `type-*` (16) | 1:1 (`S`) | 512 x 512 | 256 x 256 | paling besar 35 KB |
| `empty/` | `empty-*`, `device-pair`, `setup-resume` (5) | 1:1 (`S`) | 512 x 512 | 256 x 256 | paling besar 35 KB |

Gambar modul 16:9 dipotong tengah 1:1 oleh komponen untuk tampilan kecil (56 sampai 160 px), jadi subjek harus di kotak tengah (aturan komposisi di `docs/design/illustrations.md` bagian 1). Jangan membuat berkas 1:1 terpisah.

## Langkah

1. Buat gambar dari prompt, master PNG (16:9: 1920 x 1080, 1:1: 1024 x 1024).
2. Ekspor ke WebP dengan dua lebar di atas; turunkan kualitas sampai di bawah anggaran.
3. Simpan di folder yang benar dengan nama kunci persis seperti di tabel `docs/design/illustrations.md`.
4. Jalankan `bun test src/lib/onboarding/setup` di `apps/web`: tes anggaran ukuran gagal bila ada berkas terlalu besar atau nama berkas tidak dikenal.

Hanya `.webp` yang dihitung; `.png` dipakai sebagai cadangan bila `.webp` belum ada (tanpa `srcset`), tetapi tetap taruh WebP di repo. Master PNG jangan dimasukkan ke repo.
