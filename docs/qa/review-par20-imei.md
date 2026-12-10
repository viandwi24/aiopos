# Review independen PAR-20 (retail.imei)

Pengulas tidak menulis kode ini. Uji terarah `go test -tags=integration -run TestImei ./cmd/api/` lulus. Tidak ada blocker.

| Tingkat | File:baris | Masalah | Perbaikan konkret | Status |
|---|---|---|---|---|
| Major | `apps/api/internal/modules/imei/sale.go:76,209-268` | Mutasi `retail.imei.lines` yang tiba setelah `refund.created` untuk pesanan yang sama (pesanan sudah terkirim, mutasi nomor tertinggal offline) menandai unit `sold` pada pesanan berstatus `refunded` atau `partially_refunded` (`paid()` menerimanya). Pelanggan refund sudah jalan dan tidak pernah diulang (`RefundAlreadyFreed` hanya melihat peristiwa), jadi unit macet `sold` untuk barang yang sudah dikembalikan, dan tidak masuk sinkron kasir. | Di `sellOne`, setelah `MarkUnitSold`, hitung jumlah refund baris itu (`refund_lines` per `order_line_id`); bila ada, langsung bebaskan sebanyak qty refund (`sold` ke `returned`, peristiwa `returned` dengan `refund_id`). Tambah tes: refund dulu, `lines` kemudian. | Selesai: pembebasan langsung bila refund lebih dulu (`freeIfRefunded`), tes `TestImeiRefundFirstSerialsLaterAndCaps` |
| Minor | `sale.go:95-106` | Tidak ada batas jumlah nomor per baris terhadap qty. Kasir yang mengirim 2 nomor untuk qty 1 menandai 2 unit `sold` (hanya ditandai `imei_missing` sesudahnya, unit tetap terjual). | Hanya proses sebanyak qty baris; sisanya simpan `ok=false` problem baru (mis. `extra`) tanpa mengunci unit. | Selesai: dibatasi qty, sisanya tidak dicatat, ditandai `imei_extra` |
| Minor | `sale.go:108-119` | `imei_unavailable` mengembalikan lebih awal sehingga `imei_missing` pada baris lain tidak pernah dinilai. | Hitung keduanya, laporkan kode yang lebih berat atau gabung di catatan. | Selesai: semua masalah dilaporkan, kode digabung koma |
| Minor | `queries/imei/imei.sql` (`InsertUnit`, `on conflict do nothing`) + `service.go:274-281` | Bentrok primary key `id` dengan unit usaha lain (RLS menyembunyikannya) diam-diam menjadi `duplicate`. Bukan kebocoran nyata (UUIDv7 tak tertebak, pesan tetap generik), tetapi menyesatkan. | `on conflict (business_id, serial) do nothing` plus jawab ulang idempoten lewat `(business_id, id)`; bentrok id lintas usaha menjadi 422 `invalid`. | Selesai: bentrok id menjadi 422 `imei_invalid` umum (tanpa migrasi) |
| Minor | `service.go:141` (`UpsertImeiVariant`) | Mengganti `kind` varian yang sudah punya unit (imei ke serial) membiarkan unit lama tak tervalidasi. | Tolak ganti jenis bila unit ada (409), atau catat di spec. | Selesai: 409 `imei_kind_locked` bila unit ada |
| Minor | spec "Batas v1" | Stok inti tidak mengikuti unit bernomor: `order.complete` mengurangi stok inti, penerimaan unit tidak menambahnya; angka dua tempat dapat berbeda. Sudah didokumentasikan, tidak ada pengecekan selisih. | Tambah laporan/peringatan selisih stok inti dan unit `in_stock`+`returned` per varian. | Ditunda: laporan selisih stok bukan lingkup perbaikan ini |
| Minor | `apps/pos/src/lib/modules/imei/hook.ts` | `picks` tidak dibersihkan setelah hook menulis mutasi (kunci per id baris, jadi tidak salah pakai, hanya bocor memori). | Panggil `setPicks(id, [])` untuk baris yang sudah dikirim. | Selesai: `setPicks(id, [])` setelah hook |

## Dicek dan aman

- Serial terjual sekali: `LockUnitBySerial ... for update` dan `MarkUnitSold` dengan syarat status; pengirim kedua mendapat `ok=false` (`unavailable`) dan `NeedsReview`. Pengiriman ulang idempoten lewat `unique (business_id, order_line_id, serial)` dan `OrderSerialRecorded`.
- Luhn dan format divalidasi di server pada penerimaan (`serial.go` `Check`), kembar TS sama; penjualan tidak memvalidasi, tetapi nomor yang tak dikenal menjadi `unknown_serial`.
- Unik per usaha (`unique (business_id, serial)`, RLS dipaksa); pesan duplikat tidak membocorkan usaha lain.
- Append-only: `imei_events` dan `imei_order_lines` memakai `forbid_change`; RLS `force` di keempat tabel; semua lewat `tenant.Tx`; `business_id` dari sesi atau perangkat.
- Refund membebaskan unit terakhir terjual dulu, parsial dan satu kali per refund.
- Sinkron minimal: hanya `id, variant_id, serial`, hanya unit dapat dijual di outlet perangkat; perubahan `change_log` memakai outlet unit.
- Izin: ketujuh rute `imei.manage` (pemilik, manajer); mutasi sinkron mengikuti modul aktif.
- Ketukan di kasir tidak bertambah (slot `cashier.line_actions`, hook sinkron tanpa langkah baru).
