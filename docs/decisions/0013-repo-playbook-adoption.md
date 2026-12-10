# ADR-0013: Mengadopsi Repo Playbook, disesuaikan untuk Go + SvelteKit + Bun

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-07 |
| Pengambil keputusan | CTO |

## Konteks
Repo ini akan dikerjakan oleh tim 7+ orang dan agent AI. Saat repo membesar, agent kehilangan konteks: membaca berkas yang salah, mengulang kesalahan yang sama, mengedit berkas hasil generate, atau "selesai" tanpa bukti. Repo Playbook (@viandwi24, Oktober 2026) berisi praktik untuk masalah ini, tetapi contohnya memakai Expo, Next.js, Hono, Drizzle, dan oRPC. Stack kita Go, SvelteKit, PostgreSQL 18, dan Bun.

## Keputusan
Prinsip playbook diambil; alatnya diganti yang cocok dengan stack kita. Prinsip yang dipegang: **aturan yang penting dijaga mesin, bukan diingat**; **konteks agent kecil dan berlapis**; **setiap klaim selesai disertai bukti**.

### Diambil
| Praktik | Bentuk di repo ini |
|---|---|
| AGENTS.md pendek sebagai peta | `AGENTS.md` root (< 200 baris) + satu per app/package (< 150); dijaga `scripts/check-docs.ts` |
| CLAUDE.md hanya menunjuk | `CLAUDE.md` berisi `@AGENTS.md` saja; dicek |
| Skill untuk pekerjaan berulang | `.claude/skills/`: add-feature, add-endpoint, db-migration, add-mutation, money-change, release, review |
| Hook agent | `.claude/settings.json`: blokir perintah berbahaya dan npm, blokir edit berkas generate/lockfile/migrasi lama/vektor uang, format otomatis, `Stop` menjalankan `check:changed` |
| Spec per modul | `docs/specs/<domain>.md`, satu per paket domain Go; `feature-catalog.md` jadi indeks |
| ADR | `docs/decisions/` (sudah ada) |
| Rencana kerja tertulis | `docs/plans/active` → `docs/plans/done` |
| Batas ukuran berkas | `scripts/check-size.ts`: peringatan > 400 baris, gagal > 800 |
| Aturan impor dicek | `scripts/check-boundaries.ts` untuk Go dan TS, termasuk "kasir tidak memanggil fetch" |
| Daftar gotcha dengan siklus hidup | Bagian Gotcha di `AGENTS.md` dan tiap spec; yang berulang dijadikan tes/hook lalu dihapus |
| Conventional Commits | commitlint di hook `commit-msg` dan judul PR di CI |
| PR dengan bukti | `.github/pull_request_template.md` |
| Template issue | `bug.yml`, `feature.yml` dengan "siapa yang memakai" |
| CODEOWNERS, Renovate, pemindaian rahasia | `.github/` |
| `/health` dengan versi dan SHA | `apps/api/internal/platform/buildinfo` |
| Migrasi expand → contract | `docs/engineering/coding-standards.md` bagian 4 |
| Tinjauan oleh agent terpisah | Skill `review`; wajib untuk uang, sinkron, RLS, pembayaran |
| Nilai sensitif tidak dari ingatan | Aturan keras 8 di `AGENTS.md` |
| Satu perintah pemeriksaan | `bun run check` = yang dijalankan CI |
| Monorepo dengan task runner | Bun workspaces + Turborepo |
| Biome | Untuk TS/JS/JSON/Svelte; gofmt + go vet untuk Go |

### Disesuaikan
| Playbook | Di sini | Alasan |
|---|---|---|
| Kontrak dengan zod/oRPC | OpenAPI tetap sumber kebenaran, codegen ke Go dan TS | Server Go tidak bisa memakai zod (ADR-0017) |
| Changesets | release-please | Go tidak punya package.json; release-please membaca Conventional Commits (ADR-0016) |
| Satu app frontend | `apps/pos` dan `apps/web` dipisah | Kasir statis-offline dan admin SSR punya kebutuhan build berbeda (ADR-0015) |
| Node/pnpm | Bun | ADR-0014 |
| Docker turbo-prune | Dockerfile Go multi-stage ke distroless | Server bukan Node |
| Model cabang bertahap | Trunk + PR sejak Sprint 0 | Tim sudah 7+ orang (ADR-0016) |

### Ditolak
| Praktik | Alasan |
|---|---|
| Expo, React Native, NativeWind | Kita memakai SvelteKit + Capacitor (ADR-0009) |
| Next.js, Hono, Drizzle, paket db TypeScript | Server dan akses DB di Go (sqlc) |
| Pembaruan OTA (EAS Update) | Aplikasi kasir offline yang mengurus uang tidak boleh berubah diam-diam di tengah shift; rilis lewat Google Play bertahap |
| Cabang `dev` permanen | Menunda integrasi dan menggandakan konflik; trunk + flag fitur sudah cukup |
| Status bersama global ad hoc | Diganti modul `.svelte.ts` (Svelte 5 runes) |

## Konsekuensi
- Pelanggaran batas impor, ukuran berkas, rujukan dokumen, dan ID fitur gagal di CI, bukan di tinjauan.
- Agent cukup membaca `AGENTS.md`, AGENTS.md paket, dan satu spec untuk kebanyakan tugas.
- Aturan baru yang penting harus berupa cek atau hook. Tulisan saja dianggap sementara.
- Alat yang dipakai skrip dan hook adalah Bun; mesin pengembang wajib punya Bun dan Go.
