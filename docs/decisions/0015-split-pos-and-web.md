# ADR-0015: Kasir (`apps/pos`) dipisah dari admin dan halaman publik (`apps/web`)

| | |
|---|---|
| Status | Diterima; menggantikan ADR-0002 |
| Tanggal | 2026-12-07 |
| Pengambil keputusan | CTO |

## Konteks
ADR-0002 memilih satu aplikasi SvelteKit dengan grup rute per permukaan. Saat merancang tooling, dua masalah terlihat: kasir harus dibangun statis untuk WebView Capacitor dan berjalan penuh offline, sedangkan admin dan struk publik ingin render server. Satu aplikasi berarti satu konfigurasi build dengan dua kebutuhan yang bertentangan, anggaran bundel kasir mudah bocor oleh kode admin, dan agent sering menyentuh kode admin saat mengerjakan kasir.

## Keputusan
- `apps/pos`: SvelteKit statis (adapter-static), hanya permukaan kasir dan nanti kiosk, layar dapur, layar pelanggan. Proyek Capacitor ada di `apps/pos/android`.
- `apps/web`: SvelteKit dengan render server di Bun, untuk `(admin)`, `(owner)`, `(public)`.
- Yang dipakai keduanya ada di `packages/`: `ui`, `contracts`, `sync` (sync hanya dipakai `pos`).
- `apps/pos` dan `apps/web` tidak saling mengimpor; dicek `scripts/check-boundaries.ts`.

## Alternatif yang dipertimbangkan
- **Tetap satu aplikasi (ADR-0002).** Lebih sedikit konfigurasi, tetapi alasan di atas.
- **Tiga aplikasi (kasir, admin, publik).** Halaman publik terlalu kecil untuk berdiri sendiri.

## Konsekuensi
- Logika uang dan sinkron tetap ditulis sekali, karena tinggal di `packages/`.
- Dua build dan dua jalur deploy: `pos` ke Google Play dan hosting statis, `web` ke kontainer.
- Rilis terpisah per komponen (ADR-0016).
