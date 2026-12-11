# Sistem modul

Tujuan: menambah kemampuan (meja, dapur, resep, loyalti, akuntansi) tanpa mengubah kasir inti, tanpa memasang aplikasi lain, dan tanpa menguji ulang seluruh kasir setiap kali modul baru dirilis.

Sistem modul baru **dipakai** di Tahap 2, tetapi **fondasinya dibangun di MVP**: kolom `ext`, tabel `business_modules`, outbox kejadian, registri slot di frontend, dan pemeriksaan modul aktif. Membangunnya belakangan akan memaksa perombakan inti.

## 1. Apa itu modul

Modul adalah paket kode yang **dikompilasi bersama** server dan aplikasi web, lalu **dinyalakan per usaha**. Bukan plugin yang diunduh saat berjalan. Ini menjaga keamanan dan membuat semua modul diuji bersama di CI.

Pihak ketiga tidak menulis modul. Mereka akan memakai API publik dan webhook di Tahap 3.

## 2. Manifest

Setiap modul punya manifest:

```yaml
key: fnb.tables
name: Meja
version: 1
depends_on: []
plans: [grow, module]          # paket yang boleh menyalakan
trial_days: 14
permissions:
  - tables.manage
  - tables.move_order
settings_schema: settings.schema.json
ext:
  order: ext/order.schema.json         # bentuk data di orders.ext["fnb.tables"]
  order_line: null
events:
  subscribes: [order.saved_open, order.paid, order.voided]
  publishes: [table.status_changed]
ui_slots:
  cashier.order_header: TableBadge
  cashier.order_actions: MoveTableButton
  cashier.nav: TablesNavItem
  admin.nav: TablesAdminNavItem
migrations: migrations/
```

## 3. Empat cara modul memperluas inti

### 3.1 Data: ruang metadata sendiri

- `orders.ext` dan `order_lines.ext` adalah objek JSON dengan satu kunci per modul: `{"fnb.tables": {"table_id": "…", "area": "Teras"}}`.
- Modul hanya boleh menulis di kuncinya sendiri. Server memvalidasi isi terhadap `ext/*.schema.json` modul itu.
- Batas ukuran 4 KB per kunci modul per baris.
- Aturan yang diperiksa `internal/platform/ext`: `ext` harus objek; kuncinya harus modul yang terdaftar **dan** aktif; modul hanya boleh mengubah kuncinya sendiri (`OnlyKey`); isinya cocok dengan skema modul (subset JSON Schema; kata kunci yang tidak didukung menggagalkan pendaftaran modul). Pelanggaran menghasilkan 422 `ext_invalid` dengan kode bidang `not_object`, `unknown_module`, `module_not_active`, `not_declared`, `too_large`, `not_json`, `schema`, `foreign_key`.
- Inti **tidak pernah** membaca `ext` untuk mengambil keputusan.
- Data modul yang besar atau punya siklus hidup sendiri (denah meja, resep, poin loyalti) disimpan di tabel modul dengan awalan nama modul, misalnya `fnb_tables`, `loyalty_points_ledger`. Tabel modul wajib punya `business_id` dan RLS.

### 3.2 Kejadian: inti mengumumkan, modul bereaksi

- Inti menulis kejadian ke `outbox_events` dalam transaksi yang sama dengan perubahannya (lihat `docs/architecture/events.md`).
- Job runner mengirim kejadian ke pelanggan dalam proses. Setiap pelanggan modul berjalan dalam transaksinya sendiri; kegagalan modul **tidak** membatalkan transaksi inti.
- Pelanggan harus idempoten: kejadian yang sama bisa datang dua kali.
- Kejadian dikirim hanya ke modul yang aktif untuk usaha itu.

### 3.3 Kait sinkron yang dibatasi

Beberapa modul perlu ikut menentukan sebelum aksi selesai, misalnya loyalti menghitung diskon member. Untuk itu inti menyediakan sedikit kait dengan kontrak ketat:

| Kait | Kapan | Boleh mengembalikan |
|---|---|---|
| `pricing.adjust` | Saat total pesanan dihitung | Diskon tambahan dengan alasan; tidak boleh menaikkan harga |
| `order.validate` | Sebelum pesanan disimpan atau dibayar | Peringatan atau penolakan dengan pesan |
| `receipt.extra_lines` | Saat struk dibuat | Baris teks tambahan, maksimal 3 |

Kait berjalan di perangkat (untuk offline) **dan** di server, sehingga modul yang memakai kait wajib menyediakan logika di TypeScript dan Go dengan vektor uji bersama, sama seperti perhitungan uang. Karena mahal, kait ditambah hanya jika kejadian tidak cukup.

### 3.4 Tampilan: slot yang sudah disediakan

Modul hanya boleh muncul di slot yang ditentukan inti. Slot MVP yang disiapkan (kosong di MVP):

| Slot | Lokasi |
|---|---|
| `cashier.nav` | Rail navigasi kasir |
| `cashier.order_header` | Kepala keranjang (misalnya nomor meja) |
| `cashier.line_actions` | Aksi per baris (misalnya kirim ke dapur) |
| `cashier.order_actions` | Aksi pesanan (misalnya pindah meja) |
| `cashier.payment_panel` | Panel di layar bayar (misalnya tukar poin) |
| `cashier.after_payment` | Layar berhasil |
| `cashier.bill_list` | Daftar tagihan terbuka (misalnya pesanan QR yang menunggu konfirmasi) |
| `admin.nav` | Menu admin |
| `admin.settings` | Halaman pengaturan |
| `owner.home_cards` | Kartu di ringkasan HP |

Frontend memuat komponen modul secara malas (lazy) hanya jika modul aktif, sehingga modul mati tidak menambah ukuran unduhan atau waktu muat kasir.

Semua chunk modul tetap di-precache (offline-first: modul yang diaktifkan saat perangkat offline harus sudah ada di cache). Tinjau ulang bila total chunk modul di precache > 100 KB gzip atau modul nyata kedua masuk (Tahap 2); opsinya precache hanya modul aktif dan ambil chunk saat `module.enabled` diterima lewat sinkron (keputusan Arka, PR #70).

## 4. Menyalakan dan mematikan

1. Pemilik menyalakan modul di admin. Server mencatat `business_modules` dengan status `trial` (penyalaan pertama, jika modul punya hari coba) atau `active`, menjalankan migrasi data modul jika perlu, dan menulis kejadian `module.enabled`, baris `change_log` dan `audit_log` dalam satu transaksi. Prasyarat (`depends_on`) harus sudah aktif (409 `module_dependency_missing`); modul yang tidak ada di server menghasilkan 404 `module_unknown`. Menyalakan modul yang sudah aktif tidak mengubah apa pun.
2. Perangkat menerima perubahan lewat sinkron (entitas `business_module` di `change_log`, id turunan: `uuid.NewSHA1(business_id, "business_module:<kunci>")`) dan memuat komponen modul.
3. Mematikan modul menyembunyikan slotnya dan menghentikan pengiriman kejadian. **Data modul tidak dihapus**, sehingga menyalakan lagi mengembalikan semuanya. Modul yang masih dibutuhkan modul aktif lain tidak bisa dimatikan (409 `module_has_dependents`).
4. Masa coba berakhir: modul kembali ke `disabled` kecuali sudah dibayar. Pemilik diberi tahu 3 hari sebelumnya. Masa coba yang lewat dihitung `disabled` oleh `ActiveKeys` tanpa menunggu job. Penagihan (`docs/specs/billing.md`): lama coba modul 14 hari (`billing_module_prices.trial_days`); setelah coba terpakai, menyalakan lagi butuh modul yang sudah dibayar (`business_modules.paid_until` di depan), kalau tidak 409 `module_payment_required` atau `module_price_not_set`. `paid_until` yang lewat dihitung `disabled` seperti coba yang lewat. Modul yang menyala sebelum penagihan ada (tanpa coba dan tanpa `paid_until`) tidak terpengaruh.

### 4.1 Contoh nyata: `insights.daily_tally`

Modul pertama di server (`apps/api/internal/modules/dailytally`, issue #42). Tabel sendiri `insights_daily_tally` (kunci usaha, outlet, awal jam UTC; berisi jumlah pesanan dan omzet kotor, dengan RLS). Pelanggan `tally` pada `order.paid` menambah satu baris jam dalam transaksi yang sama dengan catatan `event_deliveries`, sehingga pengiriman ulang tidak menghitung dua kali. Kartu dibaca lewat `GET /v1/insights/daily-tally` (izin `report.view`; 409 `module_not_active` saat modul mati), saklar lewat `GET /v1/modules` dan `POST /v1/modules/{module_key}/enable|disable` (izin `module.manage`).

Batas yang diketahui di v1:

- Hanya `order.paid`; omzet kotor, belum dikurangi void atau refund (`gross_only: true`).
- Kejadian yang tiba saat modul mati dianggap selesai dan tidak dihitung ulang saat modul menyala lagi; `counting_since` menunjukkan sejak kapan modul menghitung.
- Pelanggan yang gagal menahan kejadian berikutnya milik modul itu sampai kejadian tadi mati (8 percobaan); penjualan inti tidak terpengaruh.
- Manajer dengan akses outlet terbatas belum dibatasi di kartu (parameter `outlet_id` hanya menyaring).
- Zona waktu dengan selisih bukan jam penuh hanya perkiraan; jam tablet yang salah menggeser jam.
- Pesanan yang ditahan untuk ditinjau tetap mengirim `order.paid`.

## 5. Aturan kode

1. Paket modul Go berada di `apps/api/internal/modules/<nama>` dan hanya boleh mengimpor `internal/core/<domain>/api` (antarmuka publik inti), bukan paket internal inti.
2. Paket inti **tidak boleh** mengimpor paket modul. Dijaga linter.
3. Setiap modul punya tes yang menjalankan seluruh tes kasir inti dengan modul itu aktif. Jika tes inti gagal saat modul aktif, modul itu yang salah. Di `cmd/api`, dunia tes penjualan (`newSalesWorld`) menyalakan semua modul terdaftar untuk kedua toko, lalu saat tes selesai menjalankan dispatcher dan menuntut tidak ada pengiriman yang gagal.
4. Modul baru ditinjau CTO sebelum mendapat kait sinkron baru.

## 6. Contoh: modul Meja (Tahap 2)

| Kebutuhan | Cara |
|---|---|
| Menyimpan meja di pesanan | `orders.ext["fnb.tables"] = {table_id, area}` |
| Denah meja | Tabel `fnb_tables`, `fnb_areas` |
| Status meja | Pelanggan kejadian `order.saved_open` (meja terisi), `order.paid` dan `order.voided` (meja kosong) |
| Badge meja di keranjang | Slot `cashier.order_header` |
| Layar denah | Slot `cashier.nav` membuka rute modul |
| Pindah meja | Slot `cashier.order_actions`; mutasi `fnb.tables.move` |

Tidak ada satu baris pun kode kasir inti yang berubah.

## 7. Modul terdaftar

Kunci yang terdaftar di `apps/api/cmd/api/modules*.go` per 10 Des 2026 (semua mati secara bawaan, kecuali insights.daily_tally). Spec per modul ada di `docs/specs/modules/`.

| Kunci | Paket Go | Spec |
|---|---|---|
| `fnb.tables` | `modules/fnbtables` | `fnb-tables.md` |
| `fnb.kitchen` | `modules/kitchen` | `fnb-kitchen.md` |
| `fnb.recipes` | `modules/recipes` | `fnb-recipes.md` |
| `fnb.qr_order` | `modules/fnbqrorder` | `fnb-qr-order.md` |
| `loyalty.promo` | `modules/loyalty` | `loyalty-promo.md` |
| `sales.online_orders` | `modules/onlineorders` | `sales-online-orders.md` |
| `sales.marketplace` | `modules/marketplace` | `sales-marketplace.md` |
| `sales.storefront` | `modules/storefront` | `sales-storefront.md` |
| `crm.broadcast` | `modules/broadcast` | `crm-broadcast.md` |
| `inventory.purchasing` | `modules/purchasing` | `inventory-purchasing.md` |
| `staff.attendance` | `modules/attendance` | `staff-attendance.md` |
| `staff.commission` | `modules/commission` | `staff-commission.md` |
| `finance.accounting` | `modules/accounting` | `finance-accounting.md` |
| `retail.units` | `modules/units` | `retail-units.md` |
| `retail.price_types` | `modules/pricetypes` | `retail-price-types.md` |
| `retail.bundles` | `modules/bundles` | `retail-bundles.md` |
| `retail.imei` | `modules/imei` | `retail-imei.md` |
| `payments.piti_own` | `modules/pitiown` | `payments-piti-own.md` |
| `insights.daily_tally` | `modules/dailytally` | di bagian 4.1 |
