# ADR-0018: Tailwind v4 + edmi-ui, nilai DESIGN.md di variabel semantik edmi

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-08 |
| Pengambil keputusan | Arka (Project Lead), atas GO user lewat Keith 2026-12-08 |

## Konteks
- tech-stack.md menulis "CSS variables untuk token + komponen sendiri", dan `packages/ui/AGENTS.md` melarang framework CSS. Dua aturan itu ditulis sebelum riset edmi-ui (`docs/research/edmi-ui-fit.md`).
- User menerima Tailwind v4 dan edmi-ui (salin ke repo, versi dikunci). Ikon memakai Phosphor karena edmi-ui memakainya. Daftar asumsi ada di `docs/PROJECT.md`.
- edmi-ui memakai nama variabel shadcn (`--primary`, `--accent`, `--border`, ...). DESIGN.md §2.8 memakai `--color-<nama>`. Enam nama bentrok dengan arti berbeda (riset 3.3, lampiran B1). Contoh: edmi `--accent` = permukaan hover netral, DESIGN `accent` = oranye.
- PR #55 (#10) sudah menulis `packages/ui/src/tokens.css` dengan strategi (a) dan tes kontras. ADR ini mengesahkan pemetaan itu dan menjadikan satu sumber kebenaran.

## Keputusan
1. **Tailwind v4 + komponen edmi-ui** yang disalin ke `packages/ui/src/lib/components/ui/` dan dikunci versinya (`packages/ui/EDMI.md`). Setelah disalin, komponen itu milik kita.
2. **Strategi (a): nilai DESIGN.md masuk ke variabel semantik edmi.** Nama hex dan pemakaiannya tetap ditulis di DESIGN.md §2.1–2.5. Nama variabel CSS-nya ditulis di tabel DESIGN.md §2.8. Nama `--color-<nama>` versi lama DESIGN tidak dipakai.
3. **Satu sumber kebenaran:** nilai di `packages/ui/src/tokens.css` harus sama dengan tabel DESIGN.md §2.8. `packages/ui/src/tokens.test.ts` membaca kedua berkas dan gagal kalau ada yang beda.
4. **Pemetaan yang bentrok:**
   - DESIGN `accent` #CE4508 menjadi `--primary` (dan `--brand`, `--sidebar-primary`).
   - edmi `--accent` tetap permukaan hover netral (#E4E2DA = DESIGN `track-strong`), jadi `hover:bg-accent` di button, toggle, menu, select dan command tidak berubah jadi oranye.
   - DESIGN `brand` #F2701E menjadi `--logo`, hanya untuk dekorasi.
   - Status: `--success` / `--info` / `--destructive` adalah isi, dan teks putih di atasnya lulus 4,5:1. `-text` adalah warna teks, dan `-soft` adalah latar badge.
   - `--warning` #E39A3D adalah isi dekoratif. Teks di atasnya wajib `--foreground`, karena teks putih hanya 2,3:1.
5. **Fokus keyboard (DESIGN §6):** `--ring` = `accent-strong` #A93A07.
   - Tombol, toggle dan badge memakai outline 2 px `--ring`.
   - Kolom input memakai garis `--ring` ditambah `--shadow-ring`, yaitu cincin 1 px `--ring` (total 2 px) dan halo lembut di luarnya.
   - `--ring` harus minimal 3:1 terhadap `--background` dan `--card` (WCAG 1.4.11). Ini dicek di tes.
6. **Sudut:** skala `rounded-*` Tailwind digeser supaya kelas edmi bawaan menghasilkan nilai DESIGN. Peta kelasnya ada di DESIGN.md §2.7.
7. **Bayangan:** fitur elevation edmi (`elevation="raised"`, bevel, sunken) tidak dipakai di layar produk. Bawaannya datar, sesuai DESIGN §2.7.
8. **Pemeriksaan kontras otomatis:** `tokens.test.ts` (jalan di `bun run check`) menghitung kontras WCAG semua pasangan teks/latar di DESIGN §2. Teks harus ≥4,5:1, dan cincin fokus ≥3:1.

## Alternatif yang dipertimbangkan
- **(b) Token DESIGN diberi awalan sendiri (`--pos-*`) dan edmi dibiarkan.** Ditolak: ada dua set token yang harus disinkronkan tangan, dan komponen edmi tetap memakai nilai edmi.
- **Ubah kelas di semua komponen edmi supaya memakai nama DESIGN.** Ditolak: sekitar 140 kelas yang perlu diubah, dan pembaruan edmi berikutnya harus mengubah semuanya lagi.
- **Tanpa framework CSS (aturan lama).** Ditolak: semua komponen harus ditulis sendiri, padahal edmi sudah menyediakan komponen yang aksesibel.

## Konsekuensi
- Kode aplikasi hanya memakai kelas semantik (`bg-primary`, `text-muted-foreground`, `bg-brand-soft`, ...), tidak pernah hex.
- Mengubah warna berarti mengubah DESIGN.md §2.8 **dan** `tokens.css` dalam PR yang sama. Kalau hanya salah satu yang diubah, tes gagal.
- Pembaruan edmi mengikuti langkah di `packages/ui/EDMI.md`. Variabel baru dari edmi harus diberi nilai DESIGN, atau dicatat sebagai tambahan di §2.8.
- Yang harus diawasi: komponen edmi yang memakai `bg-accent` untuk status "terpilih" (toggle `data-[state=on]`). DESIGN memakai `surface` + `shadow-selected` untuk segmen terpilih. Ini disesuaikan per komponen saat layar dibuat, bukan di token.
- Baris "Gaya" di tech-stack.md merujuk ADR ini. ADR-0015 tidak berubah.
