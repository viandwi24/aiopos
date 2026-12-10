# [NAMA PRODUK] — Platform POS

Kasir yang sederhana di hari pertama, sistem yang ikut tumbuh di tahun ketiga.

Repositori ini adalah satu codebase (monorepo) untuk seluruh produk: server Go, aplikasi kasir dan admin SvelteKit, pembungkus Android, paket bersama, dan dokumentasi. Isinya sekarang: **dokumen pra-sprint lengkap, tooling repo yang sudah berjalan, dan satu irisan kode rujukan** (perhitungan uang di Go dan TypeScript yang lulus vektor uji yang sama).

> Status: pra-sprint, 7 Desember 2026. Nama produk, harga, tanggal, dan ukuran tim masih berupa placeholder dalam kurung siku.

## Mulai

Butuh Bun (versi di `package.json`) dan Go (versi di `apps/api/go.mod`). Docker opsional: tanpa Docker, database lokal dijalankan dari biner Postgres 18 (`deploy/README.md`).

```
bun run setup     # dependensi + hook git
bun run check     # semua pemeriksaan yang dijalankan CI
bun run dev       # Postgres 18 lokal + api, web, pos
bun run ci        # langkah yang sama dengan CI (jalankan sebelum PR)
```

JS/TS hanya memakai Bun. Jangan memakai npm, npx, pnpm, atau yarn.

| Anda adalah | Baca dulu |
|---|---|
| Agent AI | `AGENTS.md` (otomatis lewat `CLAUDE.md`) |
| Pendiri / pemilik produk | `docs/pre-sprint-checklist.md`, lalu `docs/product/PRD.md` |
| Engineer baru | `docs/ARCHITECTURE.md`, `AGENTS.md`, lalu `docs/engineering/repo-structure.md` |
| Desainer | `DESIGN.md`, `docs/ux/ux-principles.md`, lalu `docs/ux/screen-inventory.md` |
| QA | `docs/engineering/testing-strategy.md`, lalu `docs/specs/README.md` |

Indeks lengkap: `docs/README.md`.

## Struktur

```
.
├── AGENTS.md         Peta untuk agent dan engineer; CLAUDE.md menunjuk ke sini
├── .claude/          Hook dan skill agent
├── apps/
│   ├── api/          Server Go (modular monolith)
│   ├── pos/          Kasir: SvelteKit statis, offline; android/ = Capacitor
│   └── web/          Admin, ringkasan HP pemilik, struk publik: SvelteKit di Bun
├── packages/
│   ├── contracts/    Uang TS, vektor uji bersama, tipe dari OpenAPI
│   ├── sync/         Mesin offline dan sinkron
│   ├── ui/           Komponen, token desain, ESC/POS
│   └── config/       tsconfig bersama
├── db/               Migrasi (hanya maju) dan seed
├── scripts/          Pemeriksaan repo dan hook, TypeScript di Bun
├── deploy/           Konfigurasi lingkungan
└── docs/             Produk, spec, arsitektur, ADR, engineering, rencana
```

## Tiga aturan yang tidak boleh dilanggar

1. **Kasir inti tidak pernah menunggu jaringan.** Setiap aksi kasir selesai di perangkat dulu, baru disinkronkan.
2. **Modul tidak mengubah inti.** Modul menulis di ruangnya sendiri dan bereaksi terhadap kejadian. Lihat `docs/architecture/module-system.md`.
3. **Data satu usaha tidak pernah terlihat oleh usaha lain.** Isolasi dijaga di database, bukan hanya di kode. Lihat `docs/architecture/multitenancy.md`.
