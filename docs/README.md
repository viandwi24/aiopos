# Indeks dokumentasi

Dokumen ditulis dalam bahasa Indonesia; istilah teknis yang lazim dibiarkan dalam bahasa Inggris. Definisi istilah: `docs/product/glossary.md`.

**Aturan menulis dokumen:** semua jalur ditulis dari akar repo (`docs/specs/sales.md`, bukan `../specs/sales.md`), supaya bisa disalin langsung ke perintah atau ke agent. Rujukan yang putus, ID fitur yang tidak ada, dan ADR yang tidak terdaftar gagal di `bun run check` (`scripts/check-docs.ts`).

## Mulai dari sini

| Dokumen | Isi |
|---|---|
| `AGENTS.md` | Peta repo, perintah, aturan keras, gotcha. Dibaca agent di setiap sesi |
| `docs/ARCHITECTURE.md` | Arsitektur dalam satu halaman |
| `DESIGN.md` | Bahasa visual: token warna dan huruf, komponen, tata letak per permukaan |
| `docs/pre-sprint-checklist.md` | Daftar kerja CTO sebelum sprint pertama, dengan status |

## Produk — apa dan untuk siapa

| Dokumen | Isi |
|---|---|
| `docs/product/PRD.md` | Tujuan, pengguna, lingkup MVP, kebutuhan nonfungsional (NFR), ukuran keberhasilan |
| `docs/product/feature-catalog.md` | Indeks ID fitur ke spec; modul Tahap 2–3 dalam bentuk ringkas |
| `docs/product/competitor-research.md` | Bukti dari Qasir dan Kasir Pintar, dan keputusan yang diambil |
| `docs/product/pricing-and-packaging.md` | Paket, batas, dan prinsip harga |
| `docs/product/glossary.md` | Istilah produk dan padanannya di kode |

## Spec — bagaimana setiap modul berperilaku

`docs/specs/README.md` berisi daftar lengkap. Satu berkas per domain kode; berisi tujuan, invarian, gotcha, aturan bisnis, kriteria terima, dan izin.

## UX

| Dokumen | Isi |
|---|---|
| `docs/ux/ux-principles.md` | Prinsip desain dan aturan layar kasir |
| `docs/ux/screen-inventory.md` | Semua layar (K kasir, A admin, H HP pemilik, P publik) |
| `docs/ux/flows.md` | Alur utama F1–F12, termasuk kasus gagal |

## Arsitektur

| Dokumen | Isi |
|---|---|
| `docs/architecture/overview.md` | Komponen sistem dan batasnya |
| `docs/architecture/tech-stack.md` | Pilihan teknologi dan alasannya |
| `docs/architecture/multitenancy.md` | Model tenant, RLS, dan hasil uji skema |
| `docs/architecture/data-model.md` | Entitas, relasi, aturan uang (bagian 4) |
| `docs/architecture/schema.sql` | Draf skema PostgreSQL 18 untuk MVP |
| `docs/architecture/offline-sync.md` | Penyimpanan lokal, kotak keluar, jenis mutasi, aturan bentrok |
| `docs/architecture/module-system.md` | Kontrak modul: ext, kejadian, kait, slot |
| `docs/architecture/events.md` | Katalog kejadian domain |
| `docs/architecture/payments.md` | Metode, penyedia, webhook, rekonsiliasi |
| `docs/architecture/devices-and-printing.md` | Pemasangan perangkat, printer, laci |
| `docs/architecture/auth-and-roles.md` | Login, PIN, peran, kode izin |
| `docs/architecture/api-conventions.md` | REST, error, idempotensi, versi |
| `docs/architecture/openapi.yaml` | Kontrak API; sumber codegen Go dan TS |
| `docs/architecture/security.md` | Ancaman, kontrol, data pribadi |

## Keputusan (ADR)

`docs/decisions/README.md` berisi daftar ADR 0001–0017. ADR tidak diubah; keputusan baru menggantikannya.

## Engineering — cara bekerja di repo ini

| Dokumen | Isi |
|---|---|
| `docs/engineering/repo-structure.md` | Tata letak, aturan impor, penamaan, berkas yang tidak diedit tangan |
| `docs/engineering/git-workflow.md` | Cabang, komit, PR, hook, rilis |
| `docs/engineering/coding-standards.md` | Aturan Go, TypeScript/Svelte, SQL, ulasan |
| `docs/engineering/testing-strategy.md` | Lapisan tes dan gerbang kualitas |
| `docs/engineering/ci-cd-and-environments.md` | Pipeline, lingkungan, rilis Android, migrasi |
| `docs/engineering/observability.md` | Log, metrik, jejak, peringatan |
| `docs/engineering/definition-of-done.md` | Syarat selesai untuk cerita, sprint, dan rilis |

## Delivery dan rencana

| Dokumen | Isi |
|---|---|
| `docs/delivery/roadmap.md` | Tiga tahap produk dan tonggaknya |
| `docs/delivery/backlog-mvp.md` | Cerita pengguna MVP, berurutan |
| `docs/delivery/risk-register.md` | Risiko, pemilik, mitigasi |
| `docs/delivery/open-questions.md` | Keputusan yang menunggu pendiri (Q1–Q15) |
| `docs/plans/README.md` | Templat rencana kerja |
| `docs/plans/active/sprint-0.md` | Rencana Sprint 0 dan dua spike |
