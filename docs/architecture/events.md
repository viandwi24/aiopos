# Katalog kejadian domain

Kejadian adalah catatan bahwa sesuatu **telah** terjadi. Nama memakai bentuk lampau dalam bahasa Inggris: `order.paid`, bukan `pay_order`.

## 1. Amplop

```json
{
  "id": "uuid",
  "type": "order.paid",
  "version": 1,
  "business_id": "uuid",
  "outlet_id": "uuid",
  "device_id": "uuid",
  "actor_id": "membership uuid",
  "occurred_at": "2026-12-06T03:31:07Z",
  "recorded_at": "2026-12-06T03:31:09Z",
  "payload": { }
}
```

- Ditulis ke `outbox_events` dalam transaksi DB yang sama dengan perubahan yang menyebabkannya.
- `version` naik jika bentuk payload berubah dengan cara yang tidak kompatibel. Pelanggan harus menangani semua versi yang masih aktif.
- Payload berisi ID dan nilai yang relevan, bukan seluruh entitas. Pelanggan yang butuh data lengkap membacanya lewat antarmuka inti.
- Kejadian tidak boleh memuat PIN, token, atau nomor HP lengkap.

## 2. Pengiriman

- Job `outbox.dispatch` (setiap 2 detik, `internal/platform/events`) membaca outbox yang belum terbit, mengirim ke pelanggan dalam proses, lalu menandai `published_at`.
- Jaminan: **paling sedikit sekali**. Hasil kerja pelanggan dan baris `event_deliveries` berstatus `done` ditulis dalam satu transaksi, jadi kejadian yang sama tidak diproses dua kali oleh pelanggan yang sama. Pelanggan yang menyentuh sistem luar tetap wajib idempoten.
- Setiap pelanggan berjalan dalam transaksinya sendiri, dengan `app.business_id` milik kejadian itu. Kegagalan (termasuk panic) hanya membatalkan transaksi pelanggan itu, dicatat `failed` dengan jeda coba ulang 5 detik yang berlipat dua sampai 15 menit, dan menjadi `dead` setelah 8 percobaan. Transaksi inti tidak pernah terkena.
- Urutan dijaga **per pelanggan dan per usaha**, menurut urutan commit: kejadian yang gagal atau sedang menunggu coba ulang menahan kejadian berikutnya untuk pelanggan itu saja. Pelanggan `dead` tidak menahan lagi.
- Kejadian hanya ditawarkan ke modul yang aktif untuk usaha itu. Kejadian untuk modul yang mati dianggap selesai dan tidak dikirim ulang saat modul menyala lagi.
- Kejadian baru diambil setelah transaksi penulisnya pasti selesai: `tx_id < pg_snapshot_xmin(pg_current_snapshot())`. Akibatnya transaksi yang masih terbuka menahan kejadian yang lebih baru, tidak pernah membalik urutan. **Batas ini berlaku untuk seluruh server Postgres**: transaksi panjang di mana pun menunda pengiriman. Produksi perlu `idle_in_transaction_session_timeout` (belum dipasang; dicatat sebagai pekerjaan operasional).
- Pemindaian lintas usaha memakai policy `outbox_scan` (hanya SELECT, hanya baris belum terbit, hanya lewat `tenant.ScanTx`).
- Isi kejadian divalidasi saat ditulis (`events.Publish`): objek JSON, paling besar 16 KB, tanpa kunci `pin`, `password`, `token`, `secret`, `otp`, `phone`, `phone_number`, `token_hash`, `pin_hash` di kedalaman mana pun.
- Kejadian disimpan 90 hari lalu diarsipkan ke object storage (belum dibangun).

## 3. Daftar kejadian MVP

| Kejadian | Diterbitkan saat | Payload utama | Pelanggan MVP |
|---|---|---|---|
| `business.created` | Usaha dibuat | jenis usaha, preset, id outlet pertama | Analitik onboarding |
| `device.paired` | Perangkat terpasang | outlet, peran, kode | Audit |
| `device.reinstall_suspected` | Perangkat dipasang di outlet yang sudah punya perangkat aktif dengan nama, peran, dan platform yang sama (#128) | perangkat lama: id, kode, `pending_mutations` terakhir | Audit |
| `device.revoked` | Perangkat dicabut | — | Audit, stream |
| `membership.changed` | Staf ditambah, diubah, dinonaktifkan | peran, status | Stream (perangkat menarik ulang staf) |
| `catalog.changed` | Produk, varian, opsi, kategori berubah | ID entitas | Stream |
| `settings.changed` | Pengaturan usaha berubah | kunci yang berubah | Stream, audit |
| `business.setup_applied` | Pemilik menyelesaikan panduan atur cepat (CORE-37) | jumlah saja: `items_ok`, `items_failed`, `modules_enabled`; tidak pernah jawaban | Audit saja (tanpa stream) |
| `order.saved_open` | Tagihan terbuka disimpan | label, total | Audit. Perangkat lain di outlet diberi tahu lewat `change_log` + SSE `change`, bukan kejadian ini |
| `order.lines_changed` | Baris tagihan terbuka berubah | ID baris, tagihan lanjutan bila ada | Audit (perangkat lain: `change_log` + SSE) |
| `order.paid` | Pesanan lunas | total, metode, kanal, shift | Laporan, stok, ringkasan HP |
| `order.split` | Pesanan dipecah | ID induk dan anak | Laporan |
| `order.voided` | Pesanan dibatalkan | alasan, penyetuju | Stok, audit |
| `order.line_voided` | Baris dibatalkan | alasan, penyetuju | Stok, audit |
| `payment.captured` | Pembayaran diterima | metode, nominal, penyedia | Laporan |
| `payment.orphaned` | Pembayaran QRIS tanpa pesanan aktif | intent, nominal | Notifikasi admin |
| `payment_intent.captured` | Penyedia QRIS menangkap uang tagihan (webhook) | intent_id, bill_id, nominal tagihan, `captured_amount`, metode, penyedia | `fnb.qr_order` dan `sales.storefront` (pesanan lunas sampai ke kasir tanpa polling) |
| `payment_intent.closed` | Tagihan QRIS berakhir tanpa uang (kedaluwarsa, gagal, dibatalkan) | intent_id, bill_id, status, nominal | `fnb.qr_order` dan `sales.storefront` (mengakhiri permintaan/pesanan yang menunggu) |
| `payment_intent.status_changed` | Status tagihan QRIS berubah | status | Stream ke perangkat pembuat |
| `refund.created` | Refund dicatat | total, metode, alasan, penyetuju | Laporan, stok, audit, pembayaran (refund ke penyedia, CORE-38) |
| `receivable.created` | Kasbon dibuat | pelanggan, nominal, jatuh tempo | Ringkasan HP |
| `receivable.payment_received` | Pelunasan kasbon (kasir atau admin) | id pembayaran, metode, nominal, terbayar, status | Laporan |
| `receivable.written_off` | Kasbon dihapusbukukan pemilik | sisa yang dihapusbukukan | Audit |
| `receivable.overdue` | Kasbon lewat jatuh tempo (job harian) | hari terlambat | Ringkasan HP |
| `shift.opened` | Shift dibuka | laci, kas awal | Ringkasan HP |
| `shift.closed` | Shift ditutup | kas dihitung, kas seharusnya, selisih | Ringkasan HP, audit |
| `cash.movement_recorded` | Kas masuk, keluar, buka laci | jenis, nominal, penyetuju | Audit |
| `finance.entry_recorded` | Catatan keuangan (pemasukan atau pengeluaran lain) ditulis, juga entri pembaliknya | jenis, kategori, nominal, tanggal, id yang dibalik | Dapat dilanggani modul (mis. akuntansi) |
| `stock.movement_recorded` | Gerakan stok baru (penjualan, batal, refund, penyesuaian, opname) | id gerakan, varian, delta, alasan, saldo | Belum ada (saldo ditulis dalam transaksi gerakan, `docs/specs/stock.md`) |
| `stock.low` | Gerakan membuat stok turun melewati minimum atau di bawah nol (sekali per penyeberangan) | varian, jumlah, minimum, minus | Ringkasan HP |
| `purchase.received` | Barang diterima dari supplier (modul `inventory.purchasing`) | id dan nomor penerimaan, id dan nomor pembelian, supplier, total, id tagihan, jatuh tempo | Akuntansi (`finance.accounting`), audit |
| `supplier_payment.created` | Hutang supplier dibayar (modul `inventory.purchasing`) | id pembayaran, tagihan, supplier, nominal, metode, sisa hutang tagihan | Akuntansi (`finance.accounting`) |
| `purchase_return.sent` | Retur ke supplier dikirim (modul `inventory.purchasing`, PAR-13) | id dan nomor retur, supplier, total, cara penyelesaian, id nota kredit, bagian yang memotong tagihan | Akuntansi (`finance.accounting`, PAR-21) |
| `module.enabled` / `module.disabled` | Modul dinyalakan atau dimatikan | kunci modul | Stream, penagihan (Tahap 2) |
| `sync.mutation_rejected` | Mutasi ditolak atau perlu ditinjau | tipe, kode kesalahan | Admin |

## 4. Kejadian yang disiapkan untuk modul (Tahap 2)

| Kejadian | Untuk |
|---|---|
| `order.sent_to_kitchen` | Layar dapur, printer dapur |
| `order.line_ready` | Layar antrean, notifikasi pesanan siap |
| `order.ready` | Pemanggil antrean |
| `table.status_changed` | Denah meja |

`order.ready` dirancang agar perangkat pemanggil antrean (seperti di restoran cepat saji) bisa disambungkan nanti lewat modul, tanpa mengubah inti. Integrasi ke perangkat pager fisik bergantung pada merek perangkat itu.

## 5. Webhook untuk pihak ketiga (Tahap 3)

Sebagian kejadian akan diteruskan sebagai webhook ke URL milik usaha, ditandatangani HMAC, dengan percobaan ulang bertahap. Daftar kejadian publik ditetapkan terpisah dan tidak harus sama dengan kejadian internal. Dibangun di `docs/specs/public-api.md`: pelanggan inti `integrations.webhooks` mengantre pengiriman per endpoint dari outbox, dan job `webhooks.deliver` mengirimnya.

## 6. Kejadian modul Pembelian dan supplier (MOD-07, `inventory.purchasing`)

Diterbitkan oleh modul dalam transaksi yang sama dengan perubahannya (`events.Publish`), hanya ketika modul aktif. Semua nominal rupiah bulat (`int64`). `outlet_id` di amplop = outlet tujuan barang; `actor_id` = membership pelaku. Tidak ada nomor HP supplier di payload.

### `purchase.received` (versi 1)

Satu penerimaan barang (satu pembelian bisa banyak penerimaan). Stok barang jadi sudah ditulis lewat `stock.movement_recorded` (alasan `purchase`); bahan baku lewat modul resep.

```json
{
  "receipt_id": "uuid", "receipt_number": "GR-00001",
  "order_id": "uuid", "order_number": "PO-00001",
  "supplier_id": "uuid",
  "total": 150000,
  "line_count": 3,
  "cost_updated": true,
  "bill_id": "uuid | null",
  "due_date": "2026-12-23 | null"
}
```

- `total` = jumlah `qty × harga satuan` semua baris penerimaan, tiap baris dibulatkan ke rupiah (setengah naik). Jurnal: Persediaan (debit) lawan Hutang supplier (kredit) sebesar `total`.
- `bill_id` dan `due_date` kosong bila `total` 0 (tidak ada hutang). Tanggal `due_date` menurut zona waktu usaha.
- Id kejadian stabil; pelanggan idempoten per `receipt_id`.

### `supplier_payment.created` (versi 1)

Satu pembayaran hutang supplier (hanya bertambah; tidak ada pembatalan di v1).

```json
{
  "payment_id": "uuid", "bill_id": "uuid", "bill_number": "GR-00001",
  "supplier_id": "uuid", "receipt_id": "uuid",
  "amount": 50000, "method": "cash | transfer",
  "paid_at": "2026-12-09T03:00:00Z",
  "bill_balance": 100000,
  "bill_status": "open | overdue | paid"
}
```

- Jurnal: Hutang supplier (debit) lawan Kas (`cash`) atau Bank (`transfer`) sebesar `amount`. Pembayaran tunai ini **tidak** masuk hitungan kas shift kasir (modul ini tidak menulis `cash.movement_recorded`).
- `bill_balance` = sisa hutang tagihan sesudah pembayaran ini.
- Pembayaran berjenis `credit` (potongan nota kredit dari retur, PAR-13) **tidak** menerbitkan kejadian ini karena bukan kas; nilainya ada di `purchase_return.sent` (`settled_on_bills`) dan di pemakaian nota kredit yang tercatat di audit.

### `purchase_return.sent` (versi 1)

Satu retur ke supplier dikirim (PAR-13). Stok barang jadi sudah ditulis lewat `stock.movement_recorded` (alasan `purchase_return`, negatif). `outlet_id` di amplop = outlet retur.

```json
{
  "return_id": "uuid", "return_number": "PR-00001",
  "supplier_id": "uuid",
  "total": 25000,
  "line_count": 1,
  "settlement": "bill | credit",
  "credit_id": "uuid | null",
  "settled_on_bills": 25000,
  "credit_left": 0
}
```

- `total` = jumlah `qty × harga satuan` semua baris, tiap baris dibulatkan ke rupiah (setengah naik). `credit_id` kosong bila `total` 0.
- `settled_on_bills` = bagian yang langsung memotong tagihan terbuka supplier (0 untuk `credit`); `credit_left` = `total` − `settled_on_bills` = sisa nota kredit terbuka.
- Dilanggani modul akuntansi (PAR-21): jurnal Hutang supplier (debit) lawan Persediaan (kredit) sebesar `total`, sumber `purchase_return`, sekali per retur. Pemakaian nota kredit (pembayaran `credit`) tidak dijurnal lagi.

## 7. Kejadian modul Marketplace (MOD-11, `sales.marketplace`)

Modul ini **berlangganan** `stock.movement_recorded` (semua gerakan stok inti, termasuk gerakannya sendiri) hanya untuk mengantre dorongan stok per listing yang terhubung; jumlahnya dibaca saat dorongan, bukan dari kejadian (`docs/specs/modules/sales-marketplace.md` aturan 5). Ia **menerbitkan**, dalam transaksi yang sama dengan perubahannya dan hanya ketika modul aktif, dua kejadian. `outlet_id` di amplop = outlet toko. Nominal rupiah bulat (`int64`). Tidak ada data pembeli di payload.

| Kejadian | Diterbitkan saat | Payload utama | Pelanggan MVP |
|---|---|---|---|
| `marketplace.order_received` | Pesanan marketplace baru dicatat (versi 1) | id pesanan, id toko, nomor pesanan marketplace, total, jumlah baris, jumlah baris belum dipetakan | Belum ada |
| `marketplace.order_cancelled` | Pesanan marketplace dibatalkan dan stok dikembalikan (versi 1) | id pesanan, id toko, nomor pesanan marketplace, jumlah baris yang dikembalikan | Belum ada |
