# Pilihan teknologi

Versi persis setiap pustaka dipilih dan dikunci saat Sprint 0. Dokumen ini disusun dengan pengetahuan sampai pertengahan 2026; periksa status rilis dan pemeliharaan setiap pustaka sebelum dikunci.

## 1. Ringkasan

| Lapisan | Pilihan | Status | ADR |
|---|---|---|---|
| Bahasa server | Go, versi stabil terbaru saat Sprint 0 | Diputuskan | 0001 |
| HTTP | `net/http` standar dengan pola rute bawaan; middleware sendiri | Diputuskan | 0001 |
| Akses DB | `pgx` + `sqlc` (SQL ditulis tangan, kode Go dihasilkan) | Diputuskan | 0003 |
| Migrasi | Alat migrasi SQL berbasis berkas, satu arah (kandidat: goose) | Kandidat | — |
| Job latar | Antrean berbasis Postgres (kandidat: River) atau tabel job sendiri | Kandidat, Sprint 0 | 0001 |
| Database | PostgreSQL 18, layanan terkelola | Diputuskan | 0003 |
| Object storage | Kompatibel S3 | Diputuskan | — |
| Frontend | Svelte 5 + SvelteKit, TypeScript ketat; `apps/pos` statis, `apps/web` render server | Diputuskan | 0015 |
| Gaya | Tailwind v4 + komponen edmi-ui (disalin, versi dikunci) di `packages/ui`; token di `packages/ui/src/tokens.css`; ikon Phosphor | Diputuskan | 0018 |
| Penyimpanan lokal | IndexedDB di PWA untuk MVP (dengan mitigasi); SQLite di Android (Capacitor) sebagai jalur pengerasan; di balik satu antarmuka | Diputuskan untuk MVP, spike C13 | 0020 |
| Pembungkus Android | Capacitor | Kandidat, spike C12 | 0009 |
| Realtime ke perangkat | Server-Sent Events, dengan polling sebagai cadangan | Diputuskan | — |
| Kontrak API | OpenAPI 3.1; oapi-codegen (Go) dan openapi-typescript (TS) | Diputuskan | 0017 |
| Runtime dan package manager JS/TS | Bun (workspaces, `bun test`, menjalankan `apps/web` dan skrip repo) | Diputuskan | 0014 |
| Monorepo | Bun workspaces + Turborepo | Diputuskan | 0013 |
| Format dan lint | Biome (TS/JS/JSON/Svelte), gofmt + go vet (Go), svelte-check | Diputuskan | 0013 |
| Rilis | Conventional Commits + release-please per komponen | Diputuskan | 0016 |
| Tes E2E | Playwright, dijalankan dengan Bun | Diputuskan | 0014 |
| Observability | OpenTelemetry, log JSON terstruktur | Diputuskan | — |

## 2. Alasan utama

### Go untuk server
- Satu binary, ringan di memori, murah dijalankan. Penting karena paket gratis berarti banyak usaha dengan pendapatan nol.
- Konkurensi bawaan cocok untuk banyak perangkat yang sinkron bersamaan dan koneksi SSE yang lama.
- Tipe statis dan pustaka standar yang kuat mengurangi ketergantungan pihak ketiga.

### Svelte untuk semua antarmuka
- Bundel kecil dan cepat di tablet kelas bawah (NFR-03, NFR-09).
- Satu basis kode untuk kasir, admin, ringkasan HP, struk publik, dan nanti kiosk serta layar dapur. Permukaan dipisah per rute, bukan per aplikasi.

### PostgreSQL saja
- Versi 18: fungsi bawaan `uuidv7()` untuk ID yang dibuat server (ADR-0004), dan I/O asinkron yang membantu query laporan berat.
- Row Level Security untuk isolasi tenant di level database.
- JSONB untuk metadata modul.
- Outbox, job, dan LISTEN/NOTIFY mengurangi kebutuhan infrastruktur lain di MVP.

### `sqlc` alih-alih ORM
- SQL eksplisit membuat query laporan dan kebijakan RLS mudah ditinjau.
- Kesalahan skema tertangkap saat build.

## 3. Yang ditolak

| Pilihan | Alasan ditolak |
|---|---|
| Microservice sejak awal | Tim kecil; biaya operasional dan debugging terlalu tinggi untuk MVP |
| Aplikasi native terpisah (Kotlin, Swift) | Tiga basis kode untuk tim kecil; Capacitor cukup jika spike C12 lulus |
| React Native / Flutter | Tidak memakai keputusan Svelte; menambah basis kode kedua untuk admin |
| Firebase atau backend-as-a-service | Isolasi tenant, laporan SQL, dan kepemilikan data lebih sulit dikendalikan |
| Database per tenant | Ribuan usaha gratis membuat biaya dan migrasi tidak terkendali; lihat ADR-0003 |
| Redis di MVP | Belum ada kebutuhan yang tidak bisa dipenuhi Postgres |

## 4. Rencana jika spike gagal

| Spike | Jika gagal | Rencana pengganti |
|---|---|---|
| C12 perangkat keras | Plugin Capacitor tidak stabil untuk Bluetooth ESC/POS | Plugin Kotlin sendiri di dalam Capacitor; jika tetap gagal, pembungkus Kotlin tipis dengan WebView |
| C13 offline | IndexedDB lambat atau tidak andal untuk 500 transaksi | SQLite di semua platform yang mendukungnya; batasi kasir browser ke mode online-dulu |

## 5. Keterampilan tim yang dibutuhkan

- Go dan PostgreSQL, termasuk RLS dan desain indeks.
- Svelte 5 dan TypeScript, dengan Bun sebagai alat sehari-hari.
- Bekerja dengan agent AI di dalam aturan repo (`AGENTS.md`, skill, hook).
- Satu orang dengan pengalaman Android native untuk plugin perangkat keras.
- Pengalaman sistem offline-first menjadi nilai tambah besar.
