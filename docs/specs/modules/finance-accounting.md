# Spec modul: Akuntansi (`finance.accounting`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/accounting` (API publik di `accounting/api`); admin `apps/web/src/lib/accounting` |
| Fitur | MOD-09 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `finance.accounting` |
| Migrasi | `db/migrations/0037_accounting.sql`, `db/migrations/0058_accounting_sync.sql` (sambungan eksternal, jurnal retur) |
| Rujukan | `docs/architecture/module-system.md`, `docs/architecture/events.md`, `docs/specs/reports.md`, `docs/specs/modules/inventory-purchasing.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Jurnal berpasangan (debit dan kredit) otomatis dari penjualan, refund, kas, kasbon, dan pembelian; laba rugi, buku besar, dan neraca sederhana; ekspor Excel atau CSV. Pemilik tidak perlu tahu akuntansi: bagan akun sederhana sudah terpasang, jurnal terbentuk sendiri.

## Prinsip

1. **Setiap entri seimbang.** Jumlah debit sama dengan jumlah kredit, rupiah bulat. Dijaga di kode (`post`) dan di basis data (pemicu tertunda `accounting_check_balanced` pada `accounting_entries` dan `accounting_lines`; entri tanpa baris juga ditolak).
2. **Hanya bertambah.** Entri dan barisnya tidak pernah diubah atau dihapus (aturan keras 3, pemicu `forbid_change`). Koreksi adalah entri pembalik (`kind = reversal`, `reverses_entry_id`), sekali per entri; entri pembalik tidak bisa dibalik.
3. **Idempoten.** Satu sumber punya paling banyak satu entri per jenis: `unique(business_id, source_type, source_id, kind)`. Id entri deterministik dari sumbernya. Kejadian yang dikirim ulang atau "Susulkan" tidak menggandakan.
4. **Dibaca dari baris tersimpan.** Jurnal dihitung dari tabel inti (pesanan, refund, pembayaran, kas, kasbon), bukan dari isi kejadian; kejadian hanya memberi tahu apa yang baru.
5. **HPP hanya di server.** Memakai `order_lines.cost_snapshot`; tidak ada entitas akuntansi di sinkron kasir.
6. **Mulai dari tanggal modul dinyalakan.** Tidak ada jurnal untuk kejadian sebelum `start_at`. Riwayat lama dimasukkan pemilik lewat jurnal manual.
7. **Tanpa teks atau tarif hukum dari ingatan.** Akun pajak generik; lihat asumsi di `docs/PROJECT.md`.
8. **Mati secara bawaan.** Selama modul mati semua API menjawab 409 `module_not_active`; data tetap.

## Tabel

Semua berawalan `accounting_`, punya `business_id`, RLS dipaksa (`tenant_isolation`).

| Tabel | Isi |
|---|---|
| `accounting_accounts` | Bagan akun: `code` unik per usaha, `name`, `type` (asset, liability, equity, revenue, cogs, expense), `system_key` (akun bawaan yang dikenali kode; tidak bisa diarsipkan, dihapus, atau diganti jenisnya), `archived_at` |
| `accounting_settings` | `start_at`, `backfilled_at`; satu baris per usaha |
| `accounting_entries` | Kepala entri: `entry_date` (hari menurut zona waktu usaha), `occurred_at`, `outlet_id`, `source_type`, `source_id`, `kind` (post, reversal), `reverses_entry_id`, `memo`, `created_by` |
| `accounting_lines` | Baris: `account_id`, `debit`, `credit` (tepat satu yang positif: CHECK di basis data; baris hanya boleh ditambah pada transaksi yang menulis entrinya, pemicu `accounting_lines_same_tx`) |
| `accounting_payment_marks` | Pembayaran yang sudah masuk entri penjualan, supaya pembayaran terlambat tidak dihitung dua kali |

## Bagan akun bawaan

| Kode | Akun | Jenis |
|---|---|---|
| 1-1000 | Kas | asset |
| 1-1100 | Bank / QRIS / EDC | asset |
| 1-1200 | Piutang (kasbon pelanggan) | asset |
| 1-1300 | Persediaan | asset |
| 2-1000 | Hutang supplier | liability |
| 2-1100 | Pajak keluaran / pajak terutang | liability |
| 2-1200 | Biaya layanan terutang | liability |
| 3-1000 | Modal pemilik | equity |
| 4-1000 | Pendapatan penjualan | revenue |
| 4-1100 | Diskon penjualan | revenue (kontra) |
| 4-1200 | Retur penjualan | revenue (kontra) |
| 5-1000 | HPP | cogs |
| 6-1000 | Beban operasional | expense |
| 6-1100 | Beban barang retur tidak kembali ke stok | expense |
| 6-1200 | Beban piutang tak tertagih | expense |
| 6-1300 | Selisih kas shift | expense |
| 6-1400 | Pembulatan dan selisih pembayaran | expense |

Pemilik boleh mengganti kode dan nama, menambah akun, dan mengarsipkan akun miliknya sendiri. Bagan dibuat saat modul pertama kali dipakai.

## Pemetaan kejadian ke jurnal

Entri terbentuk oleh satu langganan (`journal`) atas semua jenis kejadian di bawah, agar urutannya terjaga. Sisa pembulatan (selisih kecil antara total tersimpan dan hitungan baris) masuk akun 6-1400. Batasnya Rp1.000 per entri (`MaxPlug`): lebih dari itu entri tetap ditulis seimbang tetapi keterangannya diawali "[Selisih pembulatan besar RpN]" dan server mencatat peringatan `accounting_plug_large`, karena selisih sebesar itu berarti ada pemetaan yang salah.

| Kejadian | Sumber | Debit | Kredit |
|---|---|---|---|
| `order.paid` | `order` | Kas, Bank, atau Piutang menurut metode tiap pembayaran; Diskon penjualan = `discount_total`; HPP = jumlah baris (`cost_snapshot` x qty, dibulatkan) | Pendapatan penjualan = jumlah `gross` baris (dikurangi `tax_total` bila harga sudah termasuk pajak); Biaya layanan terutang; Pajak terutang; Persediaan sebesar HPP |
| `payment.captured` | `payment` | Hanya pembayaran terlambat pada pesanan yang sudah dijurnal: akun metode lawan 6-1400 | |
| `order.voided` | `order` (`reversal`) | Kebalikan persis entri penjualan, hanya bila entri itu ada | |
| `refund.created` | `refund` | Retur penjualan = `lines_amount` (dikurangi `tax` bila harga sudah termasuk pajak); Pajak terutang = `tax`; Biaya layanan terutang; Persediaan (barang kembali ke stok) atau Beban barang retur (tidak kembali) | Kas, Bank, atau Piutang menurut metode refund; HPP sebesar biaya baris yang dikembalikan |
| `cash.movement_recorded` | `cash_movement` | `pay_in`: Kas. `pay_out`: Bank (kategori setoran atau receh) atau Beban operasional | `pay_in`: Bank (kategori receh) atau Modal pemilik. `pay_out`: Kas |
| `shift.closed` | `shift_close` | Selisih kas kurang: Selisih kas shift lawan Kas; lebih: sebaliknya. Tanpa selisih: tidak ada entri | |
| `receivable.payment_received` | `receivable_payment` | Kas atau Bank | Piutang |
| `receivable.written_off` | `receivable_writeoff` | Beban piutang tak tertagih | Piutang |
| `purchase.received` | `purchase_receipt` | Persediaan | Hutang supplier (`total`) |
| `supplier_payment.created` | `supplier_payment` | Hutang supplier | Kas (`cash`) atau Bank (`transfer`) |
| `purchase_return.sent` | `purchase_return` | Hutang supplier = `total` retur | Persediaan = `total` retur |

Jurnal pembelian hanya terbentuk bila tabel pembelian ada (modul pembelian terpasang). Retur ke supplier (PAR-13, dijurnal sejak PAR-21) mengurangi hutang dan persediaan sebesar `total` retur, apa pun cara penyelesaiannya (potong tagihan atau nota kredit); sisa nota kredit tampak sebagai saldo debit di Hutang supplier. Pemakaian nota kredit pada tagihan (pembayaran `credit`) tidak dijurnal lagi karena sudah tercakup jurnal retur. Susulkan ikut menjurnal retur terkirim. Entri manual memakai `source_type = manual`; entri pembalik mengikuti jenis sumber entri asli.

## Laporan

- **Jurnal**: daftar entri terbaru dulu, disaring tanggal, outlet, akun, dan jenis sumber; halaman 200.
- **Buku besar**: satu akun, saldo awal, mutasi, saldo berjalan pada sisi alaminya, halaman 500.
- **Laba rugi**: pendapatan, HPP, laba kotor, beban, laba bersih. `NetSales` = penjualan - diskon - retur; **sama dengan `net_sales` laporan penjualan inti** pada periode yang sama (diuji), dan laba kotor sama bila semua baris punya harga pokok.
- **Neraca sederhana**: aset, kewajiban, modal, dan laba berjalan sebagai penyeimbang; bendera `balanced`.
- **Ekspor**: `GET /v1/accounting/export?report=accounts|journal|ledger|profit-loss|balance-sheet&format=xlsx|csv`. Sel teks yang diawali `= + - @` diberi awalan `'`.
- Rentang paling lama 732 hari.

## Susulkan (backfill)

`POST /v1/accounting/backfill` menjurnal sumber sejak `start_at` yang belum punya entri, 300 sumber per panggilan; `more = true` berarti panggil lagi. Setelah selesai `backfilled_at` terisi. Memakai fungsi jurnal yang sama dengan langganan, jadi aman dijalankan berulang. Sumber yang tidak menghasilkan entri dilewati dalam panggilan itu dan tidak menghalangi sumber di belakangnya. Refund atas penjualan yang tidak ada di buku (dijual sebelum `start_at`) tidak dijurnal, supaya tidak ada retur dan HPP negatif tanpa penjualannya. Pembalikan dikunci per entri asal (kunci penasihat), jadi pembalikan manual dan `order.voided` yang berpacu menghasilkan satu pembalikan.

## Izin

| Izin | Pemilik | Manajer | Lainnya |
|---|---|---|---|
| `accounting.view` | ya | ya | tidak |
| `accounting.manage` | ya | tidak | tidak |

Hanya pemanggil bercakupan semua outlet yang boleh memakai modul ini.

## API

Semua di bawah `/v1/accounting`, kontrak di `docs/architecture/openapi.yaml`.

| Metode dan jalur | Izin | Fungsi |
|---|---|---|
| `GET /settings` | view | Tanggal mulai, status susulkan, zona waktu, jumlah akun |
| `GET /accounts` | view | Bagan akun (`include_archived`) |
| `POST /accounts` | manage | Tambah akun (id UUIDv7 dari klien) |
| `PATCH /accounts/{account_id}` | manage | Ubah kode, nama, arsip |
| `GET /journal` | view | Jurnal |
| `POST /journal` | manage | Jurnal manual (2 sampai 40 baris, seimbang, tanggal tidak di masa depan; id sama dikirim ulang mengembalikan entri yang sama) |
| `POST /journal/{entry_id}/reverse` | manage | Entri pembalik |
| `GET /ledger` | view | Buku besar |
| `GET /profit-loss` | view | Laba rugi |
| `GET /balance-sheet` | view | Neraca sederhana |
| `POST /backfill` | manage | Susulkan |
| `GET /export` | view | Berkas Excel atau CSV |

Kode galat: `module_not_active` (409), `not_found`, `account_code_taken`, `account_id_taken`, `invalid_account`, `system_account`, `account_archived`, `invalid_entry`, `entry_unbalanced`, `entry_id_taken`, `already_reversed`, `is_reversal`, `bad_range`.

## Admin

Menu "Akuntansi" (modul aktif, `accounting.view`): Jurnal (saring, entri manual, balik), Buku besar, Laba rugi, Neraca, Daftar akun (tambah, ubah, arsip), tombol Susulkan, dan tombol ekspor di tiap laporan.

## Sambungan eksternal (PAR-21)

Pemilik memasangkan akun penyedia akuntansi, memetakan akun, dan mendorong jurnal ke sana. **Hanya ada antarmuka generik dan penyedia tiruan**: detail API Jurnal.id atau penyedia lain tidak ditulis dari ingatan (aturan keras 8); penyedia nyata menunggu rujukan API yang dipastikan dan cukup satu implementasi `Provider` baru.

- Antarmuka `accountingsync.Provider` (`apps/api/internal/modules/accounting/accountingsync`): `TestConnection` dan `PushEntries` (satu hasil per jurnal: referensi atau alasan ditolak). Kunci idempoten = id jurnal; penyedia yang menerima dua kali harus menjawab referensi yang sama.
- Variabel: `ACCOUNTING_SYNC_PROVIDER` (`mock` atau `none`; bawaan `mock` di dev, di staging `mock` hanya bila `ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET` diisi, production menolak `mock`), `ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET` (minimal 16 byte; membuat referensi tiruan yang tidak bisa ditebak), `ACCOUNTING_SYNC_SECRET` dan `ACCOUNTING_SYNC_SECRET_KEY_ID` (kunci tersendiri, minimal 32 byte, berbeda dari `SESSION_SECRET`, untuk mengenkripsi kunci akses; default hanya di dev). Tanpa `ACCOUNTING_SYNC_SECRET` kunci tidak bisa disimpan: 409 `accounting_sync_not_configured`. Tanpa penyedia (`none`): 409 `accounting_sync_unavailable`, layar menampilkan bahwa sambungan belum tersedia.
- **Mode uji (tiruan)**: bila penyedia tiruan, layar menampilkan label "Mode uji (tiruan)" dan tombol "Simulasi gagal" / "Simulasi sukses" yang mengubah perilaku tiruan (`mock_mode` `fail` menolak setiap dorongan; kunci uji kurang dari 8 karakter gagal diuji). Tiruan tidak melakukan I/O; yang didorong disimpan di `accounting_sync_pushes.payload`.
- Tabel (migrasi 0058, RLS paksa): `accounting_sync_connections` (satu per usaha: penyedia, nama, kunci tersegel `sealed_key` AES-GCM yang mengikat id usaha, `key_hint` 4 karakter terakhir, `mock_mode`, `push_from`, hasil uji terakhir), `accounting_sync_account_map` (akun kita ke kode akun penyedia), `accounting_sync_pushes` (satu baris per jurnal, `unique(business_id, entry_id)`, status `pending|sending|sent|failed` (migrasi 0067 menambah `sending`, `sending_at`, `next_attempt_at`), jumlah percobaan, alasan gagal, referensi; tidak dihapus oleh pemicu `forbid_change`). Jurnal sendiri tetap hanya bertambah; baris dorong hanya mencatat keadaan pengiriman.
- Alur: jurnal pada atau setelah hari pemasangan (`push_from`, hari menurut zona waktu usaha) diantre; pekerja `accounting.sync` (tiap 30 detik) dan tombol "Dorong sekarang" mendorong yang menunggu, 100 per kelompok. Tiap jurnal didorong **sekali berhasil**: baris `sent` tidak pernah diambil lagi.
  - **Mengirim**: sebelum memanggil penyedia, satu transaksi pendek mengambil baris yang jatuh tempo (`FOR UPDATE SKIP LOCKED`), mengubahnya ke `sending` (`sending_at` diisi), dan langsung commit. Pemanggilan penyedia berjalan tanpa transaksi dan tanpa kunci; hasilnya ditandai di transaksi lain. Dua proses tidak mengirim jurnal yang sama.
  - **Ulang otomatis**: penyedia menolak atau jaringan gagal -> baris kembali `pending` dengan alasan, `attempts` + 1, dan `next_attempt_at` (jeda 1, 2, 4, 8 menit, paling lama 30 menit). Pekerja dan "Dorong sekarang" melewati baris yang belum jatuh tempo. Setelah 5 percobaan baris menjadi `failed` dan tidak diulang sendiri.
  - **Gagal yang tidak bisa diulang** (akun belum dipetakan) langsung `failed` dengan alasannya. Pemilik mengulang satu atau semua lewat tombol "Ulangi" setelah memperbaiki sebabnya; mengulang memulai percobaan dari 0.
  - **Pulih dari macet**: baris `sending` lebih lama dari 5 menit (proses mati atau commit gagal) dikembalikan ke `pending` pada awal giliran berikutnya (percobaan hilang dihitung; 5 kali habis -> `failed`). Penyedia menjawab referensi yang sama untuk kunci idempoten yang sama, jadi dorongan yang sebenarnya sampai tidak menggandakan jurnal. Alasan tidak pernah memuat kunci (diganti `***`).
- Rahasia: kunci akses masuk lewat `PUT /accounting/sync/connection`, langsung disegel, dan tidak pernah dikembalikan oleh API (hanya `key_hint`), dicatat di log, atau disimpan di `payload` atau alasan gagal. Kunci tersegel yang disalin ke usaha lain tidak terbuka.
- Izin: tanpa kode baru. Membaca status, pemetaan, dan riwayat: `accounting.view`; memasang, memutus, menguji, memetakan, simulasi, dorong, dan ulangi: `accounting.manage` (pemilik).
- API (semua di bawah `/v1/accounting/sync`): `GET /` (status, hitungan, `mock`, akun belum dipetakan), `PUT /connection`, `DELETE /connection`, `POST /connection/test`, `GET|PUT /mappings`, `POST /simulate`, `POST /push`, `GET /pushes`, `POST /pushes/retry`, `POST /pushes/{push_id}/retry`. Kode galat tambahan: `accounting_sync_unavailable`, `accounting_sync_not_configured`, `accounting_sync_no_connection`, `accounting_sync_not_mock` (409), `accounting_sync_invalid` (422).
- Admin: tab "Integrasi" di `/admin/akuntansi/integrasi` (status sambungan, formulir kunci, simulasi, pemetaan akun, riwayat dorongan dengan ulangi).

## Data demo

Seeder (`apps/api/cmd/seed/parity_extra.go`) membuat di usaha demo dengan modul Akuntansi aktif satu sambungan tiruan berlabel "Akuntansi tiruan (demo)"; kuncinya disegel lewat `accounting.Service` dengan `ACCOUNTING_SYNC_SECRET` dari lingkungan (tanpa itu langkah dilewati dengan pemberitahuan), dan semua akun terpetakan ke `EXT-<kode akun>`. Rencana awal PAR-25 (belum dibuat seeder: jurnal terkirim dan gagal): satu sambungan tiruan dengan kunci uji `DEMO-TEST-KEY` (bukan rahasia; kunci uji dari berkas seed), semua akun terpetakan ke kode `DEMO-<kode akun>`, 15 jurnal harian terkirim, dan 2 jurnal gagal dengan alasan "simulasi gagal" (kirim dengan `mock_mode` `fail`, lalu kembalikan ke `ok`) supaya tombol Ulangi bisa dicoba. Satu retur terkirim ke supplier demo (lihat spec pembelian) supaya jurnal "Retur ke supplier" ada.

## Batas yang diketahui

- Tidak ada penutupan periode atau kunci tanggal; koreksi lewat entri pembalik.
- Sambungan eksternal: hanya penyedia tiruan; satu sambungan per usaha; tidak ada dorongan dua arah (tidak membaca balik dari penyedia; sengaja belum dibangun, butuh rujukan API penyedia nyata).
- Pajak: akun generik, perlakuan hukum belum dikonfirmasi (lihat `docs/PROJECT.md`).
- Pembayaran tunai ke supplier tidak masuk hitungan kas shift kasir, tetapi tercatat di Kas buku.
- Outlet pada entri mengikuti sumbernya; entri manual tanpa outlet.
- Pembayaran supplier: `paid_at` dibatasi antara hari tagihan dibuat dan sekarang + 5 menit (422 `invalid_payment`), jadi tidak ada pembayaran sebelum `start_at` untuk tagihan sesudahnya dan tidak ada jurnal bertanggal masa depan.
