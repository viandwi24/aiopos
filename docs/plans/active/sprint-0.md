# Rencana Sprint 0

Durasi: 2 minggu. Tujuan: **semua fondasi berdiri dan dua risiko teknis terbesar terjawab**, sehingga Sprint 1 bisa langsung membangun fitur.

Sprint 0 tidak menghasilkan fitur untuk pengguna. Hasilnya adalah sistem kosong yang bisa dideploy, dua laporan spike, dan rancangan layar Sprint 1.

## 1. Sasaran

1. Repositori, CI, dan staging berjalan: perubahan kecil bisa sampai staging tanpa langkah manual.
2. Spike C12 (perangkat keras) dan C13 (offline) selesai dengan laporan dan keputusan.
3. Kerangka `tenant.Tx`, migrasi awal dari `docs/architecture/schema.sql`, dan tes isolasi berjalan di CI.
4. Perhitungan uang di Go dan TS tetap lulus vektor uji V1–V5, dan `bun run check` hijau di CI.
5. Desain layar Sprint 1 dan 2 selesai dan disetujui.
6. Keputusan Q1, Q3 (setidaknya daftar pendek), Q5, Q7, Q11 diambil.

## 2. Pekerjaan per peran

### CTO
- Memimpin kedua spike; menulis ADR hasilnya.
- Menyiapkan `tenant.Tx` dan tes RLS otomatis. Pemeriksaan batas impor sudah ada (`scripts/check-boundaries.ts`).
- Mengaktifkan perlindungan `main` dan environment `production` di GitHub (Q14).
- Mengawal keputusan terbuka bersama pendiri.

### Backend (2)
- Kerangka `apps/api`: struktur paket, konfigurasi, log terstruktur, problem+json, middleware idempotensi.
- Migrasi awal dari `docs/architecture/schema.sql` di PostgreSQL 18, `sqlc` berjalan; ulangi uji RLS dan aturan DB yang sudah dilakukan di versi 16 (`docs/architecture/multitenancy.md` bagian 9).
- Kerangka `sync`: endpoint push dan pull kosong yang menerima dan mencatat mutasi ke `sync_receipts`.
- Perhitungan uang Go (`sales/money`) sudah ada dan lulus V1–V5; tambahkan tipe `money.IDR` di lapisan domain.
- `sqlc` dan `oapi-codegen` dipasang di `bun run gen` (ADR-0017).
- Harness simulasi sinkron versi awal (untuk spike C13).

### Frontend (2)
- Kerangka `apps/pos` (SvelteKit statis, adapter-static) dan `apps/web` (SvelteKit di Bun, grup rute `(admin)`, `(owner)`, `(public)`), sesuai ADR-0015.
- Verifikasi di bawah Bun: svelte-check, Biome untuk `.svelte`, Testing Library dengan `bun test`, Playwright, Capacitor CLI. Catat pengecualian di ADR-0014.
- `packages/ui`: token desain, tombol, kolom, numpad, `formatIDR`.
- `packages/contracts`: tipe dari OpenAPI (`openapi-typescript`) dan klien `openapi-fetch`. Perhitungan uang TS sudah ada dan lulus V1–V5.
- `packages/sync`: antarmuka penyimpanan dengan implementasi IndexedDB (untuk spike C13).

### Android (1)
- Proyek Capacitor yang memuat aplikasi kasir.
- Plugin printer dan laci untuk spike C12.
- Implementasi penyimpanan SQLite untuk spike C13.
- Build Android di CI ke jalur internal testing.

### Desain (1)
- Merevisi layar MVP di kanvas sesuai `docs/ux/screen-inventory.md` (kolom "Revisi").
- Menyelesaikan layar Sprint 1 dan 2: K-01, K-02, K-03, K-04, K-07 (tunai), K-09, A-01, A-02, A-05.
- Menyiapkan token desain bersama frontend.
- Merencanakan uji pakai dengan pemilik usaha (B6).

### QA (1)
- Menyusun daftar uji manual dari kriteria terima CORE-01 sampai CORE-36.
- Membeli dan menyiapkan perangkat uji (`docs/engineering/testing-strategy.md` bagian 3).
- Menyiapkan data seed demo bersama backend.

## 3. Spike

### C12 · Perangkat keras
Rincian di `docs/architecture/devices-and-printing.md` bagian 6.
- **Pemilik:** engineer Android, didampingi CTO
- **Waktu:** 6 hari kerja
- **Hasil:** laporan, video uji, ADR yang menguatkan atau mengganti ADR-0009

### C13 · Offline dan sinkron
- **Pertanyaan:** apakah penyimpanan lokal dan protokol push/pull memenuhi NFR-05 dan NFR-06?
- **Uji:**
  1. Tulis 500 pesanan lengkap (dengan baris dan pembayaran) di tablet acuan, ukur waktu tulis per pesanan di SQLite dan IndexedDB.
  2. Matikan aplikasi paksa 50 kali di titik acak saat menulis; periksa tidak ada data setengah jadi.
  3. Sinkronkan 500 mutasi di jaringan 3G yang disimulasikan; ukur waktu.
  4. Jalankan harness dua perangkat virtual dengan jaringan putus-sambung acak dan mutasi ganda; bandingkan hasil server dengan yang diharapkan.
- **Lulus jika:** tulis per pesanan < 50 ms, tidak ada kerusakan data, sinkron < 60 detik, harness deterministik.
- **Pemilik:** CTO, dibantu backend dan Android
- **Waktu:** 6 hari kerja
- **Hasil:** laporan, ADR yang menetapkan penyimpanan per platform

## 4. Ritme kerja

| Kegiatan | Kapan | Durasi |
|---|---|---|
| Perencanaan sprint | Hari pertama sprint | 2 jam |
| Rapat harian | Setiap hari | 15 menit |
| Penyempurnaan backlog | Pertengahan sprint | 1 jam |
| Demo sprint | Hari terakhir | 1 jam, di perangkat acuan |
| Retrospektif | Hari terakhir | 45 menit |
| Tinjauan arsitektur | Setiap dua sprint, atau saat ada ADR baru | 1 jam |

## 5. Kriteria keluar Sprint 0

Sama dengan gerbang di `docs/pre-sprint-checklist.md`:

- [ ] `bun run setup`, `bun run dev`, `bun run check` berjalan di mesin baru dalam kurang dari 15 menit persiapan.
- [ ] Satu perubahan kecil lewat dari komit sampai staging tanpa langkah manual.
- [ ] Tes isolasi tenant berjalan di CI untuk semua tabel di skema.
- [ ] Vektor uji V1–V5 lulus di Go dan TS (sudah lulus sebelum Sprint 0; harus tetap hijau).
- [ ] Spike C12 dan C13 lulus, atau rencana pengganti disepakati dan dijadwalkan.
- [ ] Desain layar Sprint 1 disetujui.
- [ ] Keputusan Q1, Q5, Q7, Q11 diambil; Q3 punya daftar pendek dan jadwal kontrak.
