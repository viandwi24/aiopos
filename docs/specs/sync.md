# Spec: Offline dan sinkron

| | |
|---|---|
| Kode | apps/api/internal/core/sync, packages/sync |
| Fitur | CORE-33 |
| Rujukan | `docs/architecture/offline-sync.md` · `docs/decisions/0005-offline-first-outbox.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Kasir tidak pernah berhenti karena internet, dan tidak ada transaksi yang hilang.

## Invarian

1. Tulis lokal dan kotak keluar dalam satu transaksi lokal.
2. Server sebisa mungkin menerima mutasi; yang janggal ditandai, tidak dibuang.
3. Data yang belum tersinkron tidak pernah dihapus dari perangkat.

## Gotcha

- Kunci idempoten ada di `sync_receipts`: `mutation_id` unik, dan `(device_id, device_seq)` unik. Keduanya ditangani satu `insert ... on conflict do nothing`; jangan menambah pengecekan "sudah ada?" sebelum insert (balapan antar permintaan).
- Handler domain berjalan dalam savepoint. Kalau handler gagal, hanya efek mutasi itu yang dibatalkan, tanda terima tetap tertulis.
- Belum ada handler domain yang terdaftar selain `device.heartbeat`; tipe lain dijawab `rejected` dengan kode `unsupported_type` sampai domainnya memanggil `Service.Register`.
- Payload mutasi diteruskan sebagai byte JSON aslinya, jangan di-decode ke `float64` (angka uang bisa kehilangan ketelitian).

## Penjualan lewat sinkron

- `order.complete` membawa diskon (`discounts`), tipe pesanan, dan beberapa pembayaran dalam satu mutasi (CORE-12, CORE-19); bentuk, kode tolak, dan kode tinjau ada di `docs/specs/sales.md`. Persetujuan supervisor untuk diskon di atas batas ikut di amplop mutasi (`approvals`), bukan di payload.
- `order.void` (batal pesanan terbuka atau barisnya, CORE-23) dan `refund.create` (refund sebagian atau penuh, juga pembayaran campuran, CORE-24) terdaftar di `core/sales`; bentuk dan kode di `docs/specs/sales.md`. Keduanya tepat sekali per id pesanan/refund, bukan hanya per id mutasi.
- Pelanggan dan kasbon (CORE-30, CORE-20): mutasi `customer.upsert` dan `receivable.payment`, entitas `customer` dan `receivable` (cakupan seluruh usaha), kasbon di `order.complete`; bentuk dan kode di `docs/specs/customers.md`, tipe TS di `packages/sync/src/customers.ts`.
- Tablet mengunduh metode bayar aktif sebagai entitas `payment_method` (CORE-18). Metode yang dimatikan tiba sebagai `archive`; penjualan offline yang tetap memakainya diterima dan ditandai `method_disabled`.
- Tipe TS payload ada di `packages/sync/src/sales.ts` (dari `OrderCompletePayload` di OpenAPI); hitungannya memakai `computeOrder` dan `settlePayments` dari `@pos/contracts`.

## Fitur

### CORE-33 · Offline

**Aturan bisnis**
1. Semua fitur kasir berjalan tanpa internet, kecuali QRIS, struk digital yang belum tersinkron, dan perubahan katalog.
2. Indikator status selalu terlihat: Tersinkron, Menunggu sinkron (dengan jumlah), atau Offline.
3. Aplikasi menolak keluar akun atau dicabut sebelum data tertunda terkirim, dengan penjelasan.
4. Aturan teknis ada di `docs/architecture/offline-sync.md`.

**Kriteria terima**
- [ ] Satu hari penuh penjualan offline (500 transaksi) tersinkron tanpa kehilangan atau duplikasi. _Sisi server dan harness sudah ada (`internal/syncsim`); sisi perangkat menunggu aplikasi kasir._
- [ ] Mematikan perangkat di tengah transaksi tidak merusak data lokal.
- [ ] Cakupan MVP CORE-33 = kedua kriteria di atas, indikator status (Tersinkron / Menunggu sinkron dengan jumlah / Offline), dan penolakan keluar akun saat data tertunda (aturan 2 dan 3). `/sync/stream` dan pengecualian lain di M2 tidak masuk.
- [ ] Indikator menampilkan jumlah mutasi belum terkirim dan peringatan jika jumlahnya lebih dari 0 selama lebih dari 5 menit saat online.
- [ ] Uji 500 transaksi baru bisa lulus setelah pesanan dan pembayaran tunai dikirim lewat sinkron (#24, #25). Sebelum itu server hanya menerima `heartbeat` dan menolak `order.*` dengan `unsupported_type`; ini bukan kegagalan #23.

### US-143 · Perlu ditinjau (pemilik melihat dan menangani mutasi yang ditolak)

**Aturan bisnis**
1. Daftar berisi setiap mutasi yang dijawab `rejected` atau `needs_review` dari semua perangkat usaha (`GET /v1/sync/reviews`, terbaru dulu), dengan saringan status (`open`/`resolved`), jenis (`result`), kode, outlet, perangkat, dan hari lokal usaha (`from`/`to`). `open_count` = jumlah yang belum ditangani dalam cakupan, untuk lencana.
2. Mutasi `rejected` tidak menulis apa pun, jadi server menyimpan ringkasan isinya di `sync_receipts.summary` (migrasi 0023): id pesanan/shift/refund/pelanggan/varian, nomor struk, total dan jumlah dibayar (rupiah bulat), jumlah baris dan pembayaran, metode, kode alasan, pelaku, dan waktu di tablet. Nama, catatan, nomor HP, label tagihan, dan token struk tidak pernah disalin. Ini menggantikan "kirim ke admin lewat endpoint terpisah" dari tablet (`docs/architecture/offline-sync.md` bagian 3); tablet tetap menyimpan salinannya sendiri. Mutasi yang diterima sebelum 0023 tampil tanpa ringkasan.
3. "Tandai sudah ditangani" (`POST /v1/sync/reviews/{mutation_id}/resolve`, catatan opsional maks. 500 huruf) hanya mencatat bahwa pemilik sudah menanganinya: satu baris di `sync_review_resolutions` (tidak bisa diubah atau dihapus) dan satu entri `audit_log` `sync.review.resolve` dalam transaksi yang sama. Memanggil lagi menjawab penyelesaian pertama tanpa entri baru. Koreksinya sendiri lewat layar masing-masing (refund, kas, stok, pelanggan).
4. Mutasi dari perangkat yang dicabut dan masih ditahan (`held: true`, kode `device_revoked`) tidak bisa sekadar ditandai (409 `held_needs_decision`): diputuskan lewat `POST /v1/devices/{id}/held-mutations/resolve`. Yang ditolak pemilik di sana (`rejected_by_owner`) otomatis `resolved`; yang diterima lalu ditandai domain menjadi item biasa.
5. Izin `device.manage` (pemilik dan manajer). Akun yang dibatasi hanya melihat perangkat di outletnya; `outlet_id` lain 403 `outlet_out_of_scope`, item di outlet lain 404.
6. Admin web: halaman "Perlu ditinjau" (`/admin/sinkron`) dengan satu kalimat per kode (`apps/web/src/lib/messages/sync-review.ts`), tautan ke transaksi (hanya bila pesanan tersimpan) dan shift.

**Kriteria terima**
- [x] Ditolak dan ditandai dari semua perangkat tampil dengan ringkasan; yang `applied` tidak.
- [x] Isolasi usaha (RLS) dan cakupan outlet diuji (`core/sync/review_integration_test.go`, `cmd/api/sync_reviews_http_integration_test.go`).
- [x] Menandai sudah ditangani satu kali, diaudit, baris tidak bisa diubah.
- [ ] Lencana jumlah di beranda admin (beranda belum punya kait lencana; jumlah tampil di halaman).
