# Daftar kerja CTO sebelum sprint pertama

Tujuan dokumen ini: memastikan tim tidak mulai menulis kode di atas keputusan yang belum diambil. Setiap butir punya hasil yang bisa diperiksa dan dokumen tempat hasil itu disimpan.

Keterangan status: **Selesai** berarti sudah tertulis di repositori ini. **Usulan** berarti sudah ditulis tetapi menunggu persetujuan pendiri. **Belum** berarti harus dikerjakan di Sprint 0 atau sebelum itu.

## A. Produk

| # | Yang harus ada | Hasil | Status |
|---|---|---|---|
| A1 | Masalah dan pengguna sasaran tertulis | `docs/product/PRD.md` bagian 1–3 | Selesai |
| A2 | Lingkup MVP dengan batas tegas (masuk dan tidak masuk) | `docs/product/PRD.md` bagian 5 | Usulan |
| A3 | Setiap fitur MVP punya aturan bisnis dan kriteria terima, dikelompokkan per modul kode | `docs/specs/` (indeks: `docs/product/feature-catalog.md`) | Selesai |
| A4 | Bukti kompetitor dan keputusan yang diambil darinya | `docs/product/competitor-research.md` | Selesai |
| A5 | Paket dan batas paket gratis | `docs/product/pricing-and-packaging.md` | Usulan |
| A6 | Ukuran keberhasilan MVP dan cara mengukurnya | `docs/product/PRD.md` bagian 8 | Usulan |
| A7 | Segmen pertama dipilih (F&B, retail, atau jasa) | `docs/delivery/open-questions.md` Q1 | Belum |
| A8 | Nama produk dan domain | `docs/delivery/open-questions.md` Q2 | Belum |

## B. UX

| # | Yang harus ada | Hasil | Status |
|---|---|---|---|
| B1 | Prinsip desain yang bisa dipakai menolak fitur | `docs/ux/ux-principles.md` | Selesai |
| B2 | Daftar layar lengkap | `docs/ux/screen-inventory.md` | Selesai |
| B3 | Alur utama termasuk kasus gagal | `docs/ux/flows.md` | Selesai |
| B4 | Rancangan layar MVP diselaraskan dengan keputusan baru (kasbon, tutup kasir buta, PIN) | Kanvas "Rancangan UI POS" | Belum |
| B5 | Design token dan komponen dasar | Spesifikasi di `DESIGN.md` (selesai); kode di `packages/ui`, Sprint 0 | Usulan |
| B6 | Uji pakai dengan 5 pemilik usaha memakai prototipe | Catatan uji di `docs/ux/` | Belum |

## C. Arsitektur

| # | Yang harus ada | Hasil | Status |
|---|---|---|---|
| C1 | Gambaran sistem dan batas komponen | `docs/architecture/overview.md` | Selesai |
| C2 | Pilihan teknologi dengan alasan | `docs/architecture/tech-stack.md`, `docs/decisions/` | Selesai |
| C3 | Model tenant dan isolasi | `docs/architecture/multitenancy.md` | Selesai |
| C4 | Model data dan skema awal | `docs/architecture/data-model.md`, `docs/architecture/schema.sql` | Selesai |
| C5 | Rancangan offline dan aturan bentrok | `docs/architecture/offline-sync.md` | Selesai |
| C6 | Kontrak modul | `docs/architecture/module-system.md` | Selesai |
| C7 | Rancangan pembayaran dan rute gateway | `docs/architecture/payments.md` | Selesai |
| C8 | Peran perangkat dan pencetakan | `docs/architecture/devices-and-printing.md` | Selesai |
| C9 | Login, PIN, peran, dan izin | `docs/architecture/auth-and-roles.md` | Selesai |
| C10 | Aturan API dan kerangka kontrak | `docs/architecture/api-conventions.md`, `docs/architecture/openapi.yaml` | Selesai |
| C11 | Model ancaman dan perlakuan data pribadi | `docs/architecture/security.md` | Selesai |
| C12 | **Spike perangkat keras:** cetak ke printer Bluetooth 58 mm dan buka laci dari aplikasi | Laporan spike, Sprint 0 | Belum |
| C13 | **Spike offline:** 500 transaksi offline di dua perangkat, lalu sinkron tanpa kehilangan | Laporan spike, Sprint 0 | Belum |

C12 dan C13 adalah dua risiko teknis terbesar. Jika salah satunya gagal, rencana MVP harus diubah sebelum sprint fitur dimulai.

## D. Engineering

| # | Yang harus ada | Hasil | Status |
|---|---|---|---|
| D1 | Struktur repositori dan batas impor | `docs/engineering/repo-structure.md` | Selesai |
| D2 | Standar kode | `docs/engineering/coding-standards.md` | Selesai |
| D3 | Strategi tes dan cakupan wajib | `docs/engineering/testing-strategy.md` | Selesai |
| D4 | Pipeline CI, lingkungan, dan cara rilis | `docs/engineering/ci-cd-and-environments.md` | Selesai (rancangan) |
| D5 | Log, metrik, dan peringatan | `docs/engineering/observability.md` | Selesai (rancangan) |
| D6 | Definisi selesai | `docs/engineering/definition-of-done.md` | Selesai |
| D7 | Repositori, CI, dan lingkungan staging benar-benar berjalan | Sprint 0 | Belum |
| D8 | Data contoh untuk pengembangan dan demo | `db/seed`, Sprint 0 | Belum |
| D9 | Konteks agent AI: peta, aturan keras, gotcha, skill | `AGENTS.md`, AGENTS.md per paket, `.claude/skills/` | Selesai |
| D10 | Hook agent dan git: blokir perintah berbahaya, berkas generate, push ke `main`; format otomatis; cek saat selesai | `.claude/settings.json`, `.githooks/`, `scripts/hooks/` | Selesai (diuji) |
| D11 | Aturan repo dijaga mesin: ukuran berkas, batas impor, rujukan dokumen dan ID | `scripts/check-*.ts`, `bun run check` | Selesai (diuji) |
| D12 | Workspace Bun, Turborepo, Biome, commitlint | `package.json`, `turbo.json`, `biome.json`, `commitlint.config.ts` | Selesai |
| D13 | Perhitungan uang Go dan TS lulus vektor uji V1–V5 | `apps/api/internal/core/sales/money`, `packages/contracts/src/money` | Selesai |
| D14 | Workflow GitHub, template PR dan issue, CODEOWNERS, Renovate, release-please | `.github/`, `docs/engineering/git-workflow.md` | Selesai (rancangan; aktif setelah repo dibuat) |
| D15 | Paket GitHub dan perlindungan `main` | `docs/delivery/open-questions.md` Q14 | Belum |

## E. Delivery dan organisasi

| # | Yang harus ada | Hasil | Status |
|---|---|---|---|
| E1 | Roadmap tiga tahap | `docs/delivery/roadmap.md` | Usulan |
| E2 | Rencana Sprint 0 | `docs/plans/active/sprint-0.md` | Usulan |
| E3 | Backlog MVP berurutan dengan estimasi kasar | `docs/delivery/backlog-mvp.md` | Usulan |
| E4 | Daftar risiko dengan pemilik | `docs/delivery/risk-register.md` | Selesai |
| E5 | Susunan tim dan siapa memutuskan apa | `docs/delivery/open-questions.md` Q5 | Belum |
| E6 | Ritme kerja: panjang sprint, demo, retro | `docs/plans/active/sprint-0.md` | Usulan |
| E7 | 5–10 usaha percontohan yang bersedia mencoba | `docs/delivery/open-questions.md` Q6 | Belum |

## F. Legal, kepatuhan, dan pihak ketiga

| # | Yang harus ada | Hasil | Status |
|---|---|---|---|
| F1 | Penyedia QRIS dipilih dan syarat integrasinya diketahui | `docs/delivery/open-questions.md` Q3 | Belum |
| F2 | Kebijakan privasi dan syarat layanan, ditinjau konsultan hukum | Dokumen legal | Belum |
| F3 | Pemetaan data pribadi yang disimpan dan dasar pemrosesannya | `docs/architecture/security.md` bagian 5 | Selesai (perlu tinjauan hukum) |
| F4 | Akun Google Play developer dan kebijakan distribusi | Akun | Belum |
| F5 | Akun WhatsApp Business API atau keputusan memakai tautan berbagi biasa | `docs/delivery/open-questions.md` Q4 | Belum |

Catatan: butir F menyangkut aturan yang bisa berubah. Dokumen di repositori ini bukan nasihat hukum; semuanya perlu diperiksa oleh konsultan hukum sebelum peluncuran.

## Gerbang sebelum Sprint 1

Sprint fitur pertama baru boleh dimulai jika semua ini terpenuhi:

1. A2, A5, A7 disetujui pendiri.
2. C12 dan C13 lulus, atau rencana penggantinya disepakati.
3. D7 berjalan: satu perubahan kecil bisa lewat dari komit sampai staging tanpa langkah manual.
4. B4 selesai untuk layar yang dikerjakan di Sprint 1.
5. F1 punya jawaban, karena QRIS masuk MVP.
