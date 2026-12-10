# Struktur repositori

Satu monorepo untuk server, aplikasi, paket bersama, database, infrastruktur, dokumentasi, dan konteks agent AI. Alasan bentuknya: `docs/decisions/0013-repo-playbook-adoption.md`.

## 1. Tata letak

```
.
├── AGENTS.md                         Peta untuk agent dan engineer (< 200 baris)
├── CLAUDE.md                         Hanya "@AGENTS.md"
├── package.json                      Bun workspaces + skrip: setup, dev, gen, check, build
├── turbo.json                        Urutan tugas antar paket dan cache
├── biome.json                        Format + lint TS/JS/JSON/Svelte
├── commitlint.config.ts              Conventional Commits, scope = area kode
├── compose.yaml                      PostgreSQL 18 lokal
├── .env.example                      Semua variabel lingkungan, tanpa nilai rahasia
├── release-please-config.json        Komponen rilis: api, pos, web
├── .claude/
│   ├── settings.json                 Izin dan hook agent
│   └── skills/<nama>/SKILL.md        Langkah untuk pekerjaan berulang
├── .githooks/                        pre-commit, commit-msg, pre-push (dipasang `bun run setup`)
├── .github/                          CI, rilis, deploy, template PR dan issue, CODEOWNERS, Renovate
├── scripts/                          Pemeriksaan repo dan hook, TypeScript dijalankan Bun
│   ├── check.ts                      Menjalankan semua pemeriksaan repo
│   ├── check-size.ts                 Batas ukuran berkas
│   ├── check-boundaries.ts           Aturan impor Go dan TS
│   ├── check-docs.ts                 Rujukan dokumen, ID, berkas agent
│   └── hooks/                        Hook Claude Code
├── apps/
│   ├── api/                          Server Go (module `pos/api`)
│   │   ├── AGENTS.md
│   │   ├── package.json              Pembungkus tipis agar `bun run check` menjalankan go vet/test
│   │   ├── Dockerfile                Multi-stage ke distroless
│   │   ├── cmd/api/                  main: HTTP + SSE
│   │   ├── internal/
│   │   │   ├── platform/             Tanpa logika bisnis: db (tenant.Tx), httpx, auth, jobs, events, buildinfo
│   │   │   ├── core/<domain>/        Satu paket per domain; antarmuka publik di <domain>/api
│   │   │   │   └── store/            Hasil sqlc, jangan diedit
│   │   │   ├── modules/<nama>/       Tahap 2
│   │   │   └── http/                 Handler tipis; gen/ hasil oapi-codegen
│   │   └── queries/<domain>/*.sql    Masukan sqlc
│   ├── pos/                          Kasir: SvelteKit statis, offline
│   │   ├── AGENTS.md
│   │   ├── src/                      Layar K-xx
│   │   ├── e2e/                      Playwright
│   │   └── android/                  Proyek Capacitor + plugin Kotlin
│   └── web/                          Admin, ringkasan HP, struk publik: SvelteKit di Bun
│       ├── AGENTS.md
│       └── src/routes/(admin) (owner) (public)
├── packages/
│   ├── config/                       tsconfig dasar bersama
│   ├── contracts/                    Uang TS, vektor uji bersama, gen/ tipe dari OpenAPI
│   ├── sync/                         Penyimpanan lokal, kotak keluar, push, pull
│   └── ui/                           Token desain, komponen, formatIDR, ESC/POS
├── db/
│   ├── AGENTS.md
│   ├── migrations/                   SQL bernomor, hanya maju
│   └── seed/                         demo dan load
├── deploy/                           Konfigurasi lingkungan (setelah Q11)
└── docs/                             Lihat docs/README.md
```

Domain inti dan spec-nya: tenancy, devices, staff, catalog, sales, payments, receipts, cash, stock, customers, reports, sync, platform. Satu domain = satu paket Go = satu berkas di `docs/specs/`.

## 2. Aturan impor

Dijaga otomatis oleh `scripts/check-boundaries.ts` (bagian dari `bun run check`). Contoh kasus ada di `scripts/checks.test.ts`.

| Dari | Boleh mengimpor | Tidak boleh mengimpor |
|---|---|---|
| `internal/platform/*` | Pustaka standar dan pihak ketiga | `core`, `modules`, `http` |
| `internal/core/<domain>` | `platform/*`, subpaketnya sendiri, `core/<lain>/api` | Internal domain lain (termasuk `store`), `modules`, `http` |
| `internal/modules/<nama>` | `platform/*`, `core/*/api` | Internal inti, modul lain, `http` |
| `internal/http` | `core/*/api`, `modules/*/api`, `platform/*` | `store` atau internal domain |
| `apps/pos/src` | `packages/*` | `apps/web`; `fetch` di luar `src/lib/api` |
| `apps/web/src` | `packages/*` | `apps/pos` |
| `packages/*` | Paket lain sesuai kebutuhan | `apps/*` |
| `packages/contracts` | `@pos/config` saja | Paket internal lain |

## 3. Penamaan

| Hal | Aturan | Contoh |
|---|---|---|
| Cabang Git | `<tipe>/<ID>-<ringkas>` | `feat/CORE-24-partial-refund` |
| Komit dan judul PR | Conventional Commits, bahasa Inggris, scope dari `commitlint.config.ts` | `feat(sales): allow partial refund on mixed payments` |
| Berkas TS | kebab-case | `cart-store.svelte.ts` |
| Paket Go | satu kata, huruf kecil | `payments` |
| Migrasi | `NNNN_<ringkas>.sql` | `0007_add_receivables.sql` |
| Tes | Menyebut ID fitur jika menguji kriteria terima | `TestCORE24_RefundMixedPayment` |
| Rencana kerja | `docs/plans/active/<ID>-<ringkas>.md` | `CORE-24-partial-refund.md` |

## 4. Perintah

```
bun run setup          # sekali: dependensi + hook git
bun run dev            # Postgres di Docker + semua aplikasi dengan reload
bun run gen            # sqlc + oapi-codegen + openapi-typescript
bun run check          # semua yang dijalankan CI
bun run check:changed  # hanya paket yang terdampak perubahan
bun run build
```

Persiapan mesin baru: Bun (versi di `package.json`), Go (versi di `apps/api/go.mod`), Docker.

## 5. Berkas yang tidak pernah diedit tangan

| Berkas | Cara mengubah |
|---|---|
| `**/gen/**`, `internal/core/*/store/*.go` | Ubah SQL atau `openapi.yaml`, jalankan `bun run gen` |
| `bun.lock`, `go.sum` | `bun add`, `go get` |
| Migrasi yang sudah digabung | Migrasi baru |
| Vektor uji uang yang sudah ada | Vektor baru; mengubah aturan butuh ADR |
| `CHANGELOG.md`, `.release-please-manifest.json` | release-please |

Hook agent di `scripts/hooks/guard-edit.ts` menolak edit ke berkas-berkas ini.
