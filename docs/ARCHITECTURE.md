# Arsitektur dalam satu halaman

Ringkasan untuk orang dan agent yang baru masuk. Rincian ada di `docs/architecture/`; alasan ada di `docs/decisions/`.

## Bentuk sistem

```
 Tablet kasir (Android/Capacitor, iPad, laptop)        HP pemilik, laptop admin, pelanggan
 ┌──────────────────────────────┐                     ┌──────────────────────────────┐
 │ apps/pos  (SvelteKit statis) │                     │ apps/web (SvelteKit di Bun)  │
 │  packages/sync: SQLite/IDB   │                     │  (admin) (owner) (public)    │
 │  kotak keluar mutasi         │                     └──────────────┬───────────────┘
 └──────────────┬───────────────┘                                    │ REST (OpenAPI)
                │ push / pull / SSE                                  │
                ▼                                                    ▼
 ┌────────────────────────────────────────────────────────────────────────────────────┐
 │ apps/api  Go modular monolith                                                        │
 │  http (tipis) → core/<domain>/api → core/<domain> → store (sqlc) → tenant.Tx        │
 │  outbox → events → modules (Tahap 2) · webhook pembayaran → inbox                   │
 └───────────────────────────────────────┬────────────────────────────────────────────┘
                                         ▼
                  PostgreSQL 18: satu skema, business_id di setiap tabel, RLS dipaksa
```

## Tujuh keputusan yang membentuk semuanya

| Keputusan | Akibat untuk kode | ADR |
|---|---|---|
| Server Go satu proses, dibagi per domain | Batas antar domain lewat paket `api`, dicek mesin | 0001 |
| Satu skema Postgres + RLS | Semua query lewat `tenant.Tx`; tes isolasi per tabel | 0003 |
| Kasir offline-first dengan kotak keluar | Kasir tidak memanggil `fetch`; mutasi idempoten | 0005 |
| ID UUIDv7 dari klien | Server menerima ID, tidak membuat ulang | 0004 |
| Uang bilangan bulat rupiah | Dihitung di dua tempat, dijaga vektor uji bersama | 0006 |
| Transaksi dan stok hanya bertambah | Koreksi = baris baru, bukan update atau delete | 0007, 0008 |
| Modul memperluas lewat ext, kejadian, slot | Modul tidak mengubah tabel atau alur inti | 0010 |

## Alur satu penjualan

1. Kasir memasukkan pesanan di `apps/pos`. Total dihitung `computeOrder` dari `@pos/contracts`.
2. Pesanan, baris, dan pembayaran ditulis ke penyimpanan lokal dan kotak keluar dalam satu transaksi lokal. Struk dicetak dari perangkat.
3. `packages/sync` mendorong mutasi ke `POST /v1/sync/push` saat ada jaringan.
4. Server memeriksa izin dan menghitung ulang uang dengan `sales/money` (Go). Hasil berbeda ditandai, tidak dibuang.
5. Perubahan dicatat di `change_log`; perangkat lain menariknya lewat pull atau SSE. Kejadian domain masuk outbox untuk laporan dan modul.

## Di mana mencari

| Pertanyaan | Dokumen |
|---|---|
| Fitur X harus berperilaku bagaimana? | `docs/specs/<modul>.md` |
| Kenapa begini, bukan begitu? | `docs/decisions/` |
| Bentuk endpoint? | `docs/architecture/openapi.yaml`, `docs/architecture/api-conventions.md` |
| Tabel dan kolom? | `docs/architecture/data-model.md`, `docs/architecture/schema.sql` |
| Boleh mengimpor apa? | `docs/engineering/repo-structure.md` bagian 2 |
| Layar dan alur? | `docs/ux/screen-inventory.md`, `docs/ux/flows.md` |
