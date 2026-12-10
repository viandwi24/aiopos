# ADR-0014: Bun sebagai package manager dan runtime JS/TS

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-07 |
| Pengambil keputusan | CTO |

## Konteks
Repo punya banyak kode TypeScript (aplikasi kasir, admin, paket bersama, skrip repo, hook agent). Kita butuh satu alat untuk instal dependensi, menjalankan skrip, menjalankan tes, dan menjalankan server SvelteKit.

## Keputusan
Bun adalah satu-satunya package manager dan runtime untuk JS/TS:

- Instal: `bun install`, `bun add`. Lockfile `bun.lock` dikomit. Workspaces Bun untuk `apps/*` dan `packages/*`.
- Skrip repo dan hook agent ditulis dalam TypeScript dan dijalankan langsung dengan `bun` (tanpa langkah build).
- Tes unit TS memakai `bun test`. Tes komponen Svelte dan E2E Playwright diverifikasi berjalan di bawah Bun pada Sprint 0; jika ada yang tidak jalan, alat itu boleh memakai Node khusus untuk langkah itu dan dicatat di sini.
- `apps/web` di produksi dilayani Bun.
- Versi Bun dikunci di `package.json` (`packageManager`); CI memakai versi yang sama.
- npm, npx, pnpm, yarn ditolak hook agent dan tidak dipakai di dokumen.

## Alternatif yang dipertimbangkan
- **Node + pnpm.** Matang dan paling banyak dipakai, tetapi butuh tiga alat (Node, pnpm, Vitest/tsx) untuk yang Bun lakukan sendirian, dan instal lebih lambat di CI.

## Konsekuensi
- Instal dan tes TS cepat; skrip repo tidak perlu dikompilasi.
- Risiko: pustaka yang memakai API Node yang belum didukung Bun. Mitigasi: verifikasi di Sprint 0 (SvelteKit adapter, Playwright, Capacitor CLI), dan pengecualian per alat dicatat di ADR ini.
- Aplikasi kasir di perangkat tidak terpengaruh: di sana yang berjalan adalah hasil build statis di WebView.
