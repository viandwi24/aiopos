# Spec per modul

Satu berkas per domain kode di `apps/api/internal/core/`. Spec adalah kontrak perilaku: kode yang berbeda dari spec dianggap salah sampai spec diubah lewat PR.

| Spec | Domain | Fitur |
|---|---|---|
| `docs/specs/tenancy.md` | Usaha dan outlet | CORE-01, 02, 03 |
| `docs/specs/devices.md` | Perangkat | CORE-04 |
| `docs/specs/staff.md` | Staf, PIN, persetujuan | CORE-05, 06, 07 |
| `docs/specs/catalog.md` | Katalog | CORE-08, 09, 10 |
| `docs/specs/sales.md` | Pesanan, diskon, pajak, batal, refund | CORE-11–15, 23, 24, 34 |
| `docs/specs/payments.md` | Pembayaran | CORE-16–19 |
| `docs/specs/receipts.md` | Struk | CORE-21, 22 |
| `docs/specs/cash.md` | Shift dan kas | CORE-25–27 |
| `docs/specs/stock.md` | Stok | CORE-28, 29 |
| `docs/specs/customers.md` | Pelanggan dan kasbon | CORE-20, 30 |
| `docs/specs/reports.md` | Laporan | CORE-31, 32 |
| `docs/specs/finance.md` | Keuangan sederhana, Laba Rugi, nilai persediaan | PAR-03 |
| `docs/specs/sync.md` | Offline dan sinkron | CORE-33 |
| `docs/specs/platform.md` | Audit dan ekspor | CORE-35, 36 |
| `docs/specs/device-roles.md` | Peran perangkat: kios, layar pelanggan, layar antrean | PKG-02 |
| `docs/specs/training-mode.md` | Mode latihan di kasir (data terpisah, lokal) | Tahap 2 (roadmap bagian 6) |
| `docs/specs/onboarding-quick-setup.md` | Atur cepat toko: panduan awal dan setup ulang | CORE-37 |
| `docs/specs/public-api.md` | Integrasi: kunci API, API publik baca, webhook keluar | Tahap 3 (roadmap bagian 7) |

Modul Tahap 2 dan 3 (MOD-xx) masih ringkas di `docs/product/feature-catalog.md` bagian 2. Saat satu modul mulai dikerjakan, rinciannya dipindah ke `docs/specs/<modul>.md`.

Setiap spec punya bagian yang sama: **Tujuan**, **Invarian** (yang tidak boleh dilanggar), **Gotcha** (kesalahan yang pernah terjadi), dan **Fitur** (aturan bisnis, kriteria terima, izin). Bentuk ini dicek `scripts/check-docs.ts`.
