# Gambaran arsitektur

## 1. Bentuk sistem

```
                         ┌──────────────────────────────────────────────┐
                         │                  Server (Go)                 │
  Admin web ──HTTPS──▶   │  ┌────────────┐   ┌───────────────────────┐  │
  (SvelteKit)            │  │ HTTP API   │──▶│ Modul domain           │  │
                         │  │ /v1/...    │   │  core: tenancy, auth,  │  │
  Kasir (Android, ──────▶│  │ /v1/sync   │   │  catalog, sales,       │  │
  iPad, laptop)  HTTPS   │  │ SSE stream │   │  payments, cash, stock,│  │
     ▲                   │  └────────────┘   │  customers, reports    │  │
     │                   │        ▲          │  modules: fnb, ... (T2)│  │
     │  SSE              │        │          └──────────┬────────────┘  │
     └───────────────────┤        │                     │               │
                         │  ┌─────┴──────┐   ┌──────────▼────────────┐  │
  Penyedia QRIS ──webhook▶│  │ Webhook in │   │ Outbox + job runner   │  │
                         │  └────────────┘   │ (dalam Postgres)      │  │
                         └───────────────────┴──────────┬────────────┘  │
                                                        │
                         ┌──────────────────────────────▼──────────────┐
                         │ PostgreSQL (RLS per usaha)  · Object storage │
                         └─────────────────────────────────────────────┘
```

Satu proses server Go (modular monolith), satu database PostgreSQL, satu object storage. Tidak ada Redis, antrean pesan, atau microservice di MVP. Alasannya di ADR-0001.

## 2. Komponen

| Komponen | Tanggung jawab | Lokasi kode |
|---|---|---|
| **API** | REST JSON untuk admin dan perangkat; validasi; otorisasi | `apps/api/internal/http` |
| **Sync** | Menerima mutasi dari perangkat dan mengirim perubahan ke perangkat | `apps/api/internal/sync` |
| **Modul domain inti** | Aturan bisnis kasir inti; satu paket Go per domain | `apps/api/internal/core/*` |
| **Modul tambahan** | Meja, dapur, resep, dan seterusnya. Tahap 2 | `apps/api/internal/modules/*` |
| **Outbox dan job** | Menerbitkan kejadian domain setelah transaksi DB berhasil; menjalankan pekerjaan latar (impor, ekspor, laporan) | `apps/api/internal/platform/jobs` |
| **Stream** | Server-Sent Events ke perangkat online: tagihan berubah, QRIS lunas, katalog berubah | `apps/api/internal/http/stream` |
| **Aplikasi kasir** | SvelteKit statis yang berjalan offline; nanti juga kiosk, layar dapur, layar pelanggan | `apps/pos` |
| **Aplikasi web** | SvelteKit dengan render server di Bun: admin, ringkasan HP, struk publik | `apps/web` |
| **Mesin sinkron klien** | Penyimpanan lokal, kotak keluar, penarikan perubahan | `packages/sync` |
| **Pembungkus Android** | Capacitor; plugin printer, laci, pemindai, dan penyimpanan SQLite | `apps/pos/android` |

## 3. Aliran data penting

### 3.1 Penjualan di kasir

1. Aplikasi kasir menghitung total dengan `packages/contracts` (fungsi uang yang sama dengan server, diuji dengan vektor bersama).
2. Pesanan, baris, dan pembayaran ditulis ke penyimpanan lokal dalam satu transaksi lokal, bersama satu mutasi di kotak keluar.
3. Struk dicetak dari data lokal.
4. Mesin sinkron mengirim mutasi ke `POST /v1/sync/push`. Server memvalidasi, menghitung ulang total, menyimpan, menulis gerakan stok, dan menulis kejadian ke outbox dalam satu transaksi DB.
5. Job runner menerbitkan kejadian ke pelanggan di dalam proses (laporan, modul) dan mendorong perubahan ke perangkat lain lewat SSE.

### 3.2 QRIS

1. Perangkat memanggil `POST /v1/payment-intents` (harus online).
2. Server memilih penyedia lewat tabel rute, membuat tagihan di penyedia, menyimpan intent `pending`.
3. Penyedia memanggil webhook. Server memverifikasi tanda tangan, mengubah intent menjadi `captured`, membuat pembayaran, dan mendorong ke perangkat lewat SSE.
4. Perangkat juga menanyakan status secara berkala sebagai cadangan.

Rincian: `docs/architecture/payments.md`.

## 4. Batas yang dijaga

1. **Server adalah sumber kebenaran untuk total.** Total yang dikirim perangkat dihitung ulang di server. Jika berbeda, mutasi tetap diterima (uang sudah berpindah di dunia nyata) tetapi ditandai `total_mismatch` dan muncul di admin. Ini mencegah kasir kehilangan transaksi karena bug perhitungan, sekaligus membuat bug itu terlihat.
2. **Modul tidak memanggil tabel inti secara langsung.** Modul berbicara dengan inti lewat antarmuka Go yang diekspos paket inti dan lewat kejadian. Aturan impor dijaga oleh linter (lihat `docs/engineering/repo-structure.md`).
3. **Setiap query berjalan dengan konteks usaha.** Koneksi DB memakai peran tanpa `BYPASSRLS` dan `app.business_id` diset per transaksi. Lihat `docs/architecture/multitenancy.md`.
4. **Tidak ada logika bisnis di handler HTTP.** Handler mengurai, memeriksa izin, memanggil layanan domain, dan memformat jawaban.

## 5. Yang sengaja ditunda

| Hal | Kapan dipertimbangkan |
|---|---|
| Memisahkan modul menjadi layanan terpisah | Jika satu modul butuh skala berbeda dan terbukti membebani |
| Replika baca untuk laporan | Jika query laporan memengaruhi latensi kasir |
| Antrean pesan eksternal | Jika outbox Postgres tidak cukup (diukur, bukan ditebak) |
| API publik untuk pihak ketiga | Tahap 3 |
