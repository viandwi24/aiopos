# Offline dan sinkron

Kasir harus tetap berjualan tanpa internet (NFR-04) dan tidak boleh kehilangan satu transaksi pun (NFR-06). Dokumen ini adalah aturan yang harus dipatuhi semua fitur yang menyentuh data kasir.

## 1. Prinsip

1. **Tulis lokal dulu.** Setiap aksi kasir disimpan di perangkat dalam satu transaksi lokal sebelum layar menyatakan berhasil. Jaringan tidak pernah berada di jalur kritis, kecuali untuk QRIS.
2. **Kirim mutasi, bukan salinan tabel.** Perangkat mengirim perintah bermakna ("pesanan dibayar", "kas keluar dicatat"), bukan baris tabel mentah. Server menjalankan aturan bisnis yang sama.
3. **Sebagian besar data hanya bertambah.** Pesanan lunas, pembayaran, refund, gerakan kas, dan gerakan stok tidak pernah diubah. Data yang hanya bertambah tidak bisa bentrok.
4. **ID dibuat di perangkat.** UUIDv7 dibuat saat data lahir, sehingga mengirim ulang mutasi yang sama tidak membuat data ganda.
5. **Server menang untuk data induk.** Katalog, staf, dan pengaturan hanya diubah saat online dan mengalir dari server ke perangkat.

## 2. Penyimpanan lokal

| Platform | Penyimpanan | Catatan |
|---|---|---|
| Android (Capacitor) | SQLite | Utama untuk MVP |
| Browser (iPad, laptop) | IndexedDB | Diuji di spike C13; jika tidak andal, kasir browser menjadi online-dulu |

`packages/sync` menyediakan satu antarmuka penyimpanan untuk keduanya. Kode fitur tidak tahu penyimpanan mana yang dipakai.

Isi penyimpanan lokal:

| Data | Arah | Cakupan |
|---|---|---|
| Katalog aktif, opsi, kategori | Server → perangkat | Seluruh usaha |
| Staf (nama, peran, izin, hash PIN) | Server → perangkat | Staf yang boleh di outlet ini |
| Pengaturan usaha dan outlet | Server → perangkat | — |
| Pelanggan | Dua arah | Seluruh usaha (batas 20.000: pelanggan dengan kasbon terbuka selalu, lalu yang paling baru aktif; sisanya dicari online) |
| Tagihan terbuka outlet | Dua arah | Outlet ini |
| Pesanan lunas, pembayaran, refund | Perangkat → server; disimpan lokal 30 hari | Dibuat di perangkat ini, ditambah riwayat outlet 7 hari terakhir |
| Shift, gerakan kas | Perangkat → server | Laci perangkat ini |
| Stok saat ini | Server → perangkat, ditambah gerakan lokal | Outlet ini |
| Kotak keluar | Perangkat → server | — |
| Nomor urut struk | Lokal saja | Perangkat ini |

Entity `staff` (satu per anggota, id = `memberships.id`) dikirim ke perangkat dengan bentuk:

```json
{
  "id": "uuid",
  "display_name": "Sari",
  "role": "cashier",
  "pin_hash": "$argon2id$v=19$m=8192,t=2,p=1$<salt>$<hash>",
  "pin_length": 4,
  "pin_updated_at": "2026-12-09T03:10:00Z",
  "permissions": ["cash.pay_in", "order.create", "..."],
  "discount_limit_bp": 0
}
```

- `pin_hash` adalah string PHC argon2id; parameter ada di dalam string, jadi perangkat memverifikasi dengan parameter yang dibacanya. PIN asli tidak pernah dikirim.
- `permissions` sudah izin efektif (peran ditambah `permissions_add`, dikurangi `permissions_remove`); perangkat tidak perlu salinan matriks peran.
- Email dan nomor HP tidak dikirim ke perangkat.
- Perangkat hanya menerima staf yang aktif, punya PIN, dan boleh di outletnya. Op `archive` berarti hapus staf itu dari penyimpanan lokal dan tolak PIN-nya; ini terjadi bila staf dinonaktifkan atau tidak lagi boleh di outlet itu.

## 3. Kotak keluar dan push

Setiap mutasi berbentuk:

```json
{
  "mutation_id": "0193a6f2-…",
  "device_seq": 1842,
  "type": "order.complete",
  "created_at": "2026-12-06T03:31:07.412Z",
  "actor_id": "membership uuid",
  "approved_by": null,
  "approvals": [],
  "payload": { }
}
```

- `approvals` (opsional): persetujuan supervisor untuk aksi mutasi ini yang tidak boleh dilakukan pelaku sendiri, satu per aksi, `{id, permission, approver_id, approved_at, target_id}`; paling banyak 20 (lebih dari itu `rejected` `invalid_approvals`). Bentuk dan kode: `docs/specs/staff.md` CORE-07. `approved_by` adalah bentuk lama satu penyetuju dan diabaikan bila `approvals` ada.

- `device_seq` naik satu per mutasi di perangkat itu. Server memakainya untuk mendeteksi celah.
- Mutasi ditulis ke kotak keluar **dalam transaksi lokal yang sama** dengan data yang diubahnya.
- Mesin sinkron mengirim maksimal 200 mutasi per permintaan ke `POST /v1/sync/push`, berurutan menurut `device_seq`.
- Server memproses setiap mutasi dalam transaksi DB sendiri dan menjawab per mutasi:

| Hasil | Arti | Tindakan perangkat |
|---|---|---|
| `applied` | Diterima dan diterapkan | Hapus dari kotak keluar |
| `duplicate` | Sudah pernah diterima (`mutation_id` ada di `sync_receipts`) | Hapus dari kotak keluar |
| `needs_review` | Diterima, tetapi ada yang janggal (misalnya `total_mismatch`, stok minus) | Hapus; muncul di admin |
| `rejected` | Tidak bisa diterapkan (misalnya data tidak valid) | Pindahkan ke daftar "Perlu ditinjau" lokal; **jangan dibuang**. Server sudah menyimpan ringkasannya untuk admin ("Perlu ditinjau", US-143, `docs/specs/sync.md`); tidak ada endpoint kirim terpisah |
| `retry` | Kesalahan sementara di server | Coba lagi dengan jeda bertambah |

Hasil per mutasi boleh membawa kolom jawaban tambahan (`Result.answer`, di HTTP digabung ke objek hasil; kolom tetap `mutation_id`, `result`, `code`, `message` menang). Jawaban disimpan di `sync_receipts.answer` dan dikembalikan sama pada `duplicate`, jadi perangkat yang kehilangan balasan tidak kehilangan jawabannya. Dipakai `shift.close` (`note_required`, dan angka kas seharusnya untuk peran berizin).

Catatan: untuk perangkat yang dicabut (CORE-04, #72), `needs_review` berarti diterima untuk ditinjau pemilik tetapi **belum diterapkan**; hanya untuk kasus itu arti tabel di atas ("diterapkan") tidak berlaku. Mutasi disimpan di `sync_held_mutations` sampai pemilik memutuskan: `accept` menjalankannya lewat handler biasa satu kali (hasilnya masuk ke `sync_receipts`), `reject` menandainya `rejected` dengan kode `rejected_by_owner`. Perangkat yang mengirim ulang mutasi itu mendapat `duplicate` selagi ditahan, dan jawaban akhirnya setelah diputuskan.

Prinsip penting: **server sebisa mungkin menerima.** Uang sudah berpindah di dunia nyata. Mutasi pembayaran dari staf yang baru saja dinonaktifkan tetap diterima dengan tanda `needs_review`, bukan ditolak.

Jika server menerima `device_seq` yang melompat (misalnya 1840 lalu 1843), server tetap menerapkan dan mencatat celah itu. Perangkat yang kehilangan mutasi akibat penyimpanan rusak akan terlihat di admin.

### Jenis mutasi MVP

| Tipe | Payload utama |
|---|---|
| `order.save_open` | Tagihan terbuka: kepala pesanan (kolom `order.complete`, `label` wajib) dan baris; kirim ulang hanya menambah baris yang belum ada (skema `OrderSaveOpenPayload`, `docs/specs/sales.md` CORE-14) |
| `order.lines_changed` | Operasi per baris pada tagihan terbuka: `add`, `qty`, `note`, `label`, masing-masing dengan waktu perangkat `at` (skema `OrderLinesChangedPayload`). Batal baris tidak lewat sini, tetapi `order.void` dengan `line_ids` |
| `order.complete` | Pesanan, baris, diskon (`discounts`), satu atau lebih pembayaran, dan kasbon jika ada; pajak dan biaya ganda di kolom `taxes` dan `fees` pesanan bila ada (PAR-16, salinan yang dipakai kasir); persetujuan diskon di amplop `approvals` (bentuk dan kode tinjauan: `docs/specs/sales.md`, skema `OrderCompletePayload`) |
| `order.split` | Split per item: tagihan induk dan tagihan anak (id, nomor struk, baris dari baris induk); anak dibayar sendiri dengan `order.complete` (skema `OrderSplitPayload`, CORE-15) |
| `order.add_payment` | Pembayaran sebagian untuk tagihan terbuka (bagi rata atau nominal bebas yang dibayar bergantian), masuk ke shift perangkat pembayar (skema `OrderAddPaymentPayload`) |
| `order.void` | ID pesanan terbuka, `line_ids` opsional (batal baris), kode alasan; penyetuju di amplop `approvals` (bentuk dan kode: `docs/specs/sales.md`, skema `OrderVoidPayload`) |
| `refund.create` | Refund, baris (jumlah), dan pembayaran keluar per metode; server menghitung nilainya, tunai keluar dari shift yang terbuka di perangkat (`docs/specs/sales.md`, skema `RefundCreatePayload`) |
| `receivable.payment` | Pelunasan kasbon, sebagian atau penuh: satu pembayaran per kasbon (`receivable_id`), tunai masuk shift perangkat (skema `ReceivablePaymentPayload`, `docs/specs/customers.md`) |
| `shift.open`, `shift.close` | Data shift dan hitungan fisik tutup shift (bentuk dan kode: `docs/specs/cash.md`) |
| `shift.note` | Catatan selisih susulan dari penutup shift |
| `cash.movement` | Kas masuk, kas keluar, buka laci (bentuk dan kode: `docs/specs/cash.md`) |
| `customer.upsert` | Pelanggan baru atau kolom yang berubah (`name`, `phone`, `note`); bentrok per kolom, terbaru menang (skema `CustomerUpsertPayload`, `docs/specs/customers.md`) |
| `stock.adjust` | Penyesuaian stok di outlet perangkat: `id` (UUIDv7, id gerakan), `variant_id`, `qty_delta` (teks desimal bertanda), `reason` (`received`, `damaged`, `lost`, `correction`), `note`, `created_at`; butuh izin `stock.adjust` atau persetujuan (skema `StockAdjustPayload`, `docs/specs/stock.md`) |
| `receipt.link` | Token struk digital (22 karakter base64url, 16 byte acak) untuk pesanan lunas, dibuat di perangkat saat bayar supaya tautan `wa.me` jalan offline; dikirim setelah mutasi yang melunasi pesanan. Server menyimpan hash-nya saja (skema `ReceiptLinkPayload`, `docs/specs/receipts.md` CORE-22) |
| `fnb.kitchen.ticket_status` | Modul Layar dapur: `ticket_id`, `status` (`ready`, `done`, atau `new` untuk "Batal siap"); status yang lebih jauh menang, id sama berulang tidak berubah (skema `KitchenTicketStatusPayload`, `docs/specs/modules/fnb-kitchen.md`) |
| `fnb.kitchen.resend` | Modul Layar dapur: tiket baru berisi satu baris (`ticket_id` baru, `order_line_id`, `station_id?`) (skema `KitchenResendPayload`) |
| `staff.attendance.clock` | Modul Absensi dan jadwal: `event_id` (UUIDv7 dari perangkat), `kind` (`clock_in`, `clock_out`, `break_start`, `break_end`), `distance_m` opsional (PAR-14: jarak bulat dalam meter ke outlet yang diukur perangkat sendiri bila staf mengizinkan lokasi; koordinat staf tidak pernah dikirim; server menyimpan jarak dan penanda `outside_radius`, tidak menolak). Yang absen adalah `actor_id` (PIN diperiksa di perangkat, ADR-0011), jamnya `created_at` mutasi (server menyimpan juga jam terima dan `device_id`; jam yang lebih tua dari `max_offline_hours` diterima dengan hasil `needs_review` kode `device_clock_old`); `event_id` yang sama tidak menambah baris; ditolak `invalid_payload`, `unknown_actor`, `breaks_disabled`, `module_not_active` (skema `AttendanceClockPayload`, `docs/specs/modules/staff-attendance.md`) |
| `fnb.tables.set` | Modul Meja: `order_id`, `table_ids` = keadaan akhir meja satu tagihan terbuka (yang pertama utama, sisanya digabung; kosong = lepas). Pindah, gabung, dan pisah adalah daftar baru; ditolak `unknown_order`, `order_not_open`, `unknown_table`, `wrong_scope`, `forbidden`, `too_many_tables`, `module_not_active` (skema `FnbTablesSetPayload`, `docs/specs/modules/fnb-tables.md`) |
| `fnb.qr_order.resolve` | Modul Pesan lewat QR: `qr_order_id`, `decision` (`accept` atau `reject`), `order_id` (wajib saat accept, tagihan yang dibuat perangkat dari pesanan itu), `reason` (opsional saat reject). Dikirim sesudah `order.save_open` dan `fnb.tables.set` tagihan itu; keputusan pertama menang, ulang atau kalah cepat tidak mengubah apa pun, dua tagihan dari satu pesanan ditandai perlu ditinjau `qr_order_double_accept`; ditolak `invalid_payload`, `module_not_active`, `unknown_actor`, `forbidden`, `unknown_qr_order`, `wrong_scope`, `unknown_order`, `bill_mismatch`, `not_paid` (skema `FnbQrResolvePayload`, `docs/specs/modules/fnb-qr-order.md`). Pesanan bayar sekarang (PAR-11): `order_id` harus `pay.bill_id` yang ditetapkan server dan pesanannya harus sudah lunas; tidak ada tipe mutasi baru |
| `loyalty.redeem` | Modul Loyalti dan promo: `order_id`, `customer_id`, `points` (1 sampai 1.000.000.000); dikirim tepat setelah `order.complete` yang memuat diskon `modul:poin:<n>`, dalam transaksi lokal yang sama. Satu per pesanan (id sumber `redeem:<order_id>`); saldo server di bawah `points` ditolak `insufficient_points`, member yang dinonaktifkan ditolak `inactive_member` (`docs/specs/modules/loyalty-promo.md`). PAR-12 tidak menambah jenis mutasi: hadiah barang (baris gratis, diskon baris 100% dengan alasan `modul:hadiah:<id>`) diverifikasi dan diambil poinnya di dalam `order.complete` (kunci buku `reward:<id baris>`), dan entitas `loyalty_program` kini membawa `rewards`, `loyalty_balance` membawa `active` |
| `retail.units.lines` | Modul Satuan dan grosir: `order_id` dan `lines` (`line_id`, `unit_id` atau kosong untuk satuan dasar, `unit_name`, `unit_factor_milli`); dikirim tepat setelah `order.complete` dalam transaksi lokal yang sama. Satu catatan per baris pesanan (append-only); server mengurangi stok satuan dasar sebesar selisih `qty x faktor` dan menandai `price_unverified` bila harga baris tidak sesuai satuan atau tingkat. Pesanan harus sudah ada (`unknown_order`) (`docs/specs/modules/retail-units.md`) |
| `retail.imei.lines` | Modul IMEI dan nomor seri: `order_id` dan `lines` (`line_id`, `serials[]`); dikirim tepat setelah `order.complete` dalam transaksi lokal yang sama. Tiap nomor dikunci dan ditandai `sold` (satu penjualan per nomor); nomor tidak dikenal, milik varian lain, atau sudah terjual disimpan sebagai fakta gagal dan mutasi ditandai `imei_unavailable`; baris bernomor yang kurang nomornya ditandai `imei_missing`. Penjualan tidak pernah ditolak. Pesanan harus sudah ada dan dibayar (`unknown_order`) (`docs/specs/modules/retail-imei.md`) |
| `staff.commission.lines` | Modul Komisi staf: `order_id` dan `lines` (`line_id`, `staff_id`); dikirim tepat setelah `order.complete` untuk baris jasa yang diberi staf pengerjanya di kasir. Satu catatan per baris (append-only, jawaban pertama menang); komisi baris itu menjadi milik staf tersebut, bukan kasir penutup. Bila penjualan sudah dihitung, baris dipindah dengan dua baris koreksi di buku komisi (tarik dari yang lama, kredit ke yang baru); ditolak `invalid_payload`, `module_inactive`, `unknown_order`, `unknown_line`, `unknown_staff`, `wrong_scope` (`docs/specs/modules/staff-commission.md`) |
| `retail.price_types.tag` | Modul Tipe pelanggan dan harga: `order_id`, `type_id`; dikirim tepat setelah `order.complete` yang dihargai dengan tipe pelanggan, dalam transaksi lokal yang sama. Satu per pesanan; server membandingkan harga baris dengan harga tipe dan menandai `price_unverified` bila berbeda, atau bila pesanan tanpa pelanggan; ditolak `unknown_order`, `unknown_type`, `module_inactive` (`docs/specs/modules/retail-price-types.md`) |
| `online.orders.tag` | Modul Pesanan online: `order_id`, `channel_id`, `external_ref?`; menautkan pesanan ke kanal ojek online, dikirim tepat setelah `order.save_open` atau `order.complete`. Kirim ulang tidak mengubah; tautan pesanan terbuka boleh diganti, pesanan tertutup tidak (skema `OnlineOrdersTagPayload`, `docs/specs/modules/sales-online-orders.md`) |
| `online.orders.decide` | Modul Pesanan online: `inbound_id`, `decision` (`accepted` dengan `order_id`, atau `rejected`); memutuskan pesanan masuk dari penyedia; keputusan kedua dijawab `needs_review` `already_decided` (skema `OnlineOrdersDecidePayload`) |
| `storefront.order.link` | Modul Toko online (PAR-18): `storefront_order_id`, `order_id` (tagihan terbuka yang dibuat perangkat dari pesanan online). Dikirim sesudah `order.save_open` tagihan itu; `order_id` harus `bill_id` yang ditetapkan server (`bill_mismatch`), pesanan harus di outlet perangkat dan sudah dikonfirmasi pemilik (`not_confirmed`); mengulang tidak mengubah apa pun (idempoten) dan menulis `archive` ke `change_log`. Ditolak `invalid_payload`, `module_not_active`, `unknown_actor`, `forbidden`, `unknown_storefront_order`, `wrong_scope`, `unknown_order`, `bill_mismatch`, `not_confirmed`. Izin `storefront.link`. Tidak ada data pembeli di payload (`docs/specs/modules/sales-storefront.md`) |
| `kiosk.order.submit` | Perangkat berperan kios (PKG-02): `id` (UUIDv7), `label?`, `customer_name?`, `note?`, `lines[]` (`variant_id`, `qty`, `modifier_ids?`, `note?`); harga dibaca server. Mendarat di kotak masuk pesanan QR (`fnb_qr_order`, tanpa meja) menunggu kasir; ditolak `invalid_payload`, `module_not_active`, `unknown_item`, `invalid_selection`, `qr_closed`, `kiosk_pending_limit`. Hanya kios yang boleh mengirimnya (skema `KioskOrderSubmitPayload`, `docs/specs/device-roles.md`) |
| `queue.update` | Kasir memanggil atau menandai diambil pesanan untuk layar antrean (PKG-02): `event_id` (UUIDv7), `order_id`, `status` (`preparing`, `ready`, `done`); peristiwa baru, tidak mengubah baris lama; izin `queue.call`; ditolak `invalid_payload`, `unknown_actor`, `forbidden`, `unknown_order`, `wrong_scope` (skema `QueueUpdatePayload`) |
| `device.heartbeat` | Versi aplikasi, jumlah kotak keluar, status printer |

## 4. Pull

- Perangkat menyimpan `cursor` (nilai `change_log.seq` terakhir yang sudah diterima).
- Urutan `seq` per usaha sama dengan urutan commit (trigger di `change_log` mengunci per usaha sebelum membagikan `seq`), jadi kursor tidak pernah melompati perubahan yang commit terlambat. Handler domain menulis `change_log` sedekat mungkin ke akhir transaksi, karena kunci ditahan sampai commit.
- `GET /v1/sync/pull?cursor=…&limit=500` mengembalikan perubahan entitas dalam cakupan perangkat setelah kursor itu, beserta data terbarunya.
- Saat online, perangkat juga mendengarkan SSE `GET /v1/stream` (US-144). Kejadian di stream hanya berupa sinyal "ada perubahan"; data selalu diambil lewat pull. Ini menjaga satu jalur kebenaran. Setiap baris `change_log` mengirim `change` `{"entity"}` lewat `pg_notify` (pemicu migrasi 0015), jadi sinyal terkirim hanya setelah commit dan ke semua instans API; perangkat yang kehilangan stream tetap sampai ke keadaan yang sama pada pull berikutnya. Jenis kejadian dan bentuknya di `docs/architecture/openapi.yaml` (`/stream`): `ready`, `change`, `open_order.claim`, `payment_intent.status` (QRIS, CORE-17: hanya ke perangkat pembuat tagihan; perangkat lalu membaca `GET /v1/payment-intents/{id}`), `bye`. Stream ditutup server paling lama sekitar 5 menit (perangkat yang dicabut kehilangan stream-nya), lalu perangkat menyambung lagi. Paling banyak 3 stream per perangkat (yang terlama ditutup, `bye replaced`) dan 5.000 per instans API (di atasnya 503 `stream_busy`); saat server berhenti semua stream ditutup dengan `bye shutdown` lebih dulu.
- Entitas `open_order` (CORE-14): tagihan terbuka outlet perangkat (cakupan outlet), data `OpenOrder` di OpenAPI. Pemicu `orders_open_change_log` menulis `change_log` untuk setiap perubahan pesanan berstatus `open` (dan `archive` saat meninggalkan `open`), siapa pun penulisnya.
- Modul Pesan lewat QR (`fnb.qr_order`) menambah entitas `fnb_qr_order` (`FnbQrOrderEntity`: pesanan pelanggan yang menunggu kasir di outlet perangkat, dengan baris dan harga yang dibekukan server; yang diterima atau ditolak tiba sebagai `archive`). Server menulis `change_log` (dan sinyal SSE, pemicu migrasi 0015) saat pelanggan mengirim dan saat keputusan masuk, jadi tablet lain melihat pesanan baru dan menghapus yang sudah diputuskan. Perangkat membuat tagihan dari pesanan itu sendiri (`order.save_open`), server tidak membuat `orders` untuk pelanggan. Pesanan bayar sekarang (PAR-11) baru dikirim ke perangkat sesudah lunas (server menulis `change_log` saat penyedia menangkap uangnya) dan membawa blok `pay` (`bill_id`, `intent_id`, `method_code`, `total`): perangkat membuat tagihan dengan id `bill_id`, lalu membayarnya lewat alur QRIS biasa dengan `intent_id` itu (`order.complete` dengan `intent_id`; tidak ada jalur uang baru).
- Modul Toko online (`sales.storefront`) menambah entitas `storefront_order` (PAR-18: pesanan online yang sudah dikonfirmasi pemilik dan belum punya tagihan di kasir, di outlet perangkat, dengan baris dan harga yang dibekukan server, `bill_id` dan, untuk QRIS, `intent_id`). Nama, telepon, dan alamat pembeli tidak pernah dikirim ke perangkat. Pesanan yang sudah ditautkan, dibatalkan, atau selesai tiba sebagai `archive`. Tabel lokal `storefront_orders`, `MODULE_DATA_VERSION` 8.
- Modul Layar dapur (`fnb.kitchen`) menambah dua entitas: `fnb_kitchen_ticket` (tiket baru atau siap di outlet perangkat; selesai atau batal tiba sebagai `archive`, pemicu migrasi 0028 menulis `change_log` dan sinyal SSE) dan `fnb_kitchen_station` (stasiun aktif dengan `category_ids`, seluruh usaha).
- Modul Absensi dan jadwal (`staff.attendance`) menambah dua entitas: `staff_attendance_status` (satu per staf, id = id anggota: `in`, `break`, atau `out` beserta `since` dan jadwal hari ini; seluruh usaha; pemicu migrasi 0036 menulis `change_log` pada setiap catatan absen dan perubahan jadwal) dan `staff_attendance_settings` (id = id usaha: toleransi, istirahat, `radius_m`, dan koordinat outlet perangkat itu `outlet_latitude`/`outlet_longitude`; pemicu migrasi 0052 menulis `change_log` bila koordinat outlet berubah).
- Peran perangkat (PKG-02, `docs/specs/device-roles.md`) mempersempit sinkron di `core/sync`: perangkat `customer_display` dan `queue_display` tidak boleh menarik atau mendorong apa pun; perangkat `kiosk` hanya menarik entitas `category`, `product`, `modifier_group`, `settings`, `business_module` (tidak pernah `staff`: kios punya PIN keluar sendiri) dan hanya mendorong `device.heartbeat` dan `kiosk.order.submit`. Mutasi di luar itu dijawab `rejected` kode `role_not_allowed` (dengan tanda terima, tidak ditahan dan tidak diterapkan). Layar pelanggan tidak memakai sinkron sama sekali: isinya sinyal SSE sementara `display.state` (kasir menerbitkan lewat `PUT /v1/display/state`, hanya ke layar pelanggan di outlet itu, tidak disimpan) dan `display.hello` (layar baru meminta kasir menerbitkan lagi); layar antrean membaca `GET /v1/queue` saat sinyal `change` atau tiap 15 detik. Entitas `queue_event` hanya sinyal (tanpa `Reader`).
- Modul Paket (`retail.bundles`, PAR-17) menambah entitas `bundle` (id = id produk paket; `components[]` berisi `variant_id` dan `qty`, tanpa modal dan stok; paket yang dilepas tiba sebagai `archive`). Modul ini **tidak punya mutasi**: kasir menjual paket sebagai satu baris produk biasa lewat `order.complete`, dan server mengurangi stok isinya dari `order.paid` (`docs/specs/modules/retail-bundles.md`).
- Penyalaan atau pemadaman modul muncul di pull sebagai entitas `business_module` (op `upsert`; id turunan dari usaha dan kunci modul). Perangkat membaca status modul lalu memuat atau melepas komponennya.
- `change_log` hanya mencatat "entitas X berubah" (`entity`, `entity_id`, `op` = `upsert` atau `archive`). Data pada hasil pull dibaca server saat itu juga lewat `Reader` yang didaftarkan tiap domain per nama entitas (`Service.RegisterEntity`), sehingga `core/sync` tidak mengenal tabel domain. Akibatnya: beberapa perubahan atas entitas yang sama dalam satu halaman membawa keadaan terbarunya; entitas yang sudah tidak ada atau di luar cakupan perangkat dikirim sebagai `archive` tanpa data; `archive` memang tanpa data. Entitas tanpa `Reader` dikirim tanpa `data`.
- Pemasangan pertama memakai snapshot: `GET /v1/sync/bootstrap?page_token=…` mengembalikan halaman berisi entitas (semuanya `upsert`, `seq` kosong, `data` penuh), `next_page_token` (null di halaman terakhir) dan `cursor`. Urutan unduhan mengikuti urutan pendaftaran `Reader` (kategori sebelum produk), tiap entitas urut id; entitas yang diarsipkan tidak ikut. `cursor` dibaca sebelum entitas pertama dan sama di semua halaman, jadi apa pun yang berubah selama unduhan ada di pull berikutnya. Token buram dan membawa posisi berupa nama entitas (bukan nomor urut), jadi entitas baru yang didaftarkan deploy di tengah unduhan tidak menggeser posisi; token rusak atau menyebut entitas yang tidak lagi dilayani dijawab 400, dan perangkat memulai ulang dari halaman pertama. Unduhan bisa dilanjutkan dari token terakhir jika terputus.
- Entitas yang dilayani tablet, dalam urutan unduhan: `category`, `product` (varian ikut, harga pokok tidak; `variants[].price` adalah harga efektif outlet perangkat: penimpaan `variant_outlet_prices` bila ada, kalau tidak harga varian, PKG-01. Penimpaan ditulis ke `change_log` dengan `outlet_id` outletnya, sehingga hanya perangkat outlet itu yang menarik ulang produknya; tidak ada mutasi baru dan perangkat tidak pernah menerima harga outlet lain), `staff` (PIN hash, izin efektif, cakupan outlet), `settings` (id = id bisnis: pajak, biaya layanan, pembulatan, shift wajib, tutup buta, kunci otomatis, `preset` jenis usaha (`fnb`, `retail`, `service`, `other`; kunci, bukan label) dan kepala struk: nama bisnis, nama/kode/alamat/telepon outlet, teks kaki; outlet diambil dari perangkat) `payment_method` (id = `payment_methods.id`; hanya metode aktif, datanya `{id, code, name, kind, sort}`; metode dimatikan tiba sebagai `archive`; pemilik mengubahnya di `/v1/payment-methods`, yang menulis `change_log` sendiri), `discount_preset` (PAR-02; id = `discount_presets.id`; hanya yang aktif dan belum diarsipkan, datanya `{id, name, kind, value, scope, sort}`; yang dimatikan atau diarsipkan tiba sebagai `archive`; diubah lewat `/v1/discount-presets`, yang menulis `change_log` sendiri; kasir hanya memakainya untuk mengisi dialog diskon, tidak ada mutasi baru) dan `business_module` (id turunan dari bisnis + kunci modul; hanya modul aktif atau uji coba yang belum habis; datanya `{id, key, trial_ends_at}`, `trial_ends_at` terisi hanya selama uji coba dan null untuk modul aktif; modul dimatikan tiba sebagai `archive`). Habisnya uji coba tidak menulis `change_log` (waktu lewat begitu saja), jadi tablet mematikan sendiri modul uji coba begitu jam perangkat melewati `trial_ends_at`, tanpa menunggu sinkron; saat tablet membaca ulang modul itu, server mengirim `archive`. Siapa pun yang menulis `business_settings`, nama/alamat outlet, nama bisnis, atau `business_modules` wajib menulis `change_log` (entitas `settings` dengan id bisnis, outlet null; entitas `business_module`), kalau tidak tablet tidak tahu. Untuk `settings` pakai `RecordSettingsChange` (`core/platform`) di transaksi yang sama dengan penulisannya; `PATCH /v1/settings` sudah memakainya.
- Entitas `customer` (`DeviceCustomer`; semua pelanggan usaha yang tidak diarsipkan, paling banyak 20.000: di atasnya pelanggan dengan kasbon terbuka selalu, lalu yang paling baru aktif; yang di luar batas tidak dikirim di bootstrap maupun pull) dan `receivable` (`DeviceReceivable`; kasbon terbuka seluruh usaha, yang lunas atau dihapusbukukan tiba sebagai `archive`) diunduh setelah `payment_method`. Siapa pun yang mengubah pelanggan atau kasbon menulis `change_log` lewat `customers/api.Changed` (`docs/specs/customers.md`). `DeviceCustomer.member_hash` (PAR-23) adalah SHA-256 hex token kartu member; kasir mencocokkan hasil pindai QR dengannya di tablet (tanpa jaringan), dan tidak ada mutasi baru: kartu dibuat lewat API admin dan sampai ke tablet lewat `change_log` pelanggan.

## 5. Aturan bentrok

| Data | Bisa bentrok? | Aturan |
|---|---|---|
| Pesanan lunas, pembayaran, refund, gerakan kas, gerakan stok | Tidak | Hanya bertambah; ID unik |
| Shift | Tidak | Laci terikat ke satu perangkat; satu shift terbuka per laci dijaga di perangkat dan di DB. Shift kedua yang terbuka offline disimpan berstatus `conflict` dan `needs_review` `shift_conflict`, tidak dibuang |
| Nomor struk | Tidak | Mengandung kode perangkat |
| Tagihan terbuka | Ya | Lihat 5.1 |
| Pelanggan | Ya, jarang | Kolom per kolom, perubahan terbaru menang (waktu mutasi, `customers.field_at`); nomor HP ganda tidak disimpan tetapi ditaruh di `phone_conflict` dan ditinjau admin (`phone_taken`) |
| Kasbon | Tidak | Kasbon dibuat sekali per penjualan; pelunasan hanya bertambah. Dua perangkat yang melunasi kasbon yang sama: keduanya dicatat, kelebihan ditandai `repayment_over` |
| Katalog, staf, pengaturan | Tidak | Hanya diubah di server |
| Stok | Tidak | Stok = jumlah gerakan; dua perangkat menjual barang yang sama hanya menghasilkan dua gerakan |

### 5.1 Tagihan terbuka di dua perangkat

Setiap baris punya ID sendiri. Perubahan dikirim sebagai operasi per baris, bukan seluruh pesanan.

| Operasi di K1 | Operasi di K2 | Hasil |
|---|---|---|
| Tambah baris A | Tambah baris B | A dan B ada |
| Ubah jumlah baris A jadi 2 | Ubah jumlah baris A jadi 3 | Yang `created_at`-nya lebih akhir menang; kasir di perangkat yang kalah diberi tahu |
| Batalkan baris A | Ubah jumlah baris A | Batal menang; perubahan jumlah dicatat sebagai `needs_review` |
| Bayar pesanan | Tambah baris C | Pembayaran untuk total lama tetap diterima; baris C dipindahkan ke tagihan terbuka baru dengan label sama dan tanda "ditambahkan setelah dibayar". Ini kasus yang harus muncul di admin. |
| Bayar pesanan | Bayar pesanan | Kedua pembayaran diterima. Pesanan mendapat `paid_total > total`; kelebihan masuk daftar refund yang perlu ditinjau. Tidak boleh ada uang yang hilang dari catatan. |

Saat online, kunci lunak (CORE-14 aturan 5, `POST /v1/open-orders/{order_id}/claim`) mencegah dua baris terakhir hampir selalu.

Penerapan di server (`apps/api/internal/core/sales`, `docs/specs/sales.md` "Tagihan terbuka lewat sinkron"): `qty`, `note`, dan `label` membawa `at`; yang lebih tua dari yang tersimpan tidak diterapkan dan id barisnya dikembalikan di `stale_line_ids`. Baris yang tiba setelah tagihan dibayar, dibagi, atau dibatalkan masuk ke tagihan lanjutan berlabel sama (id turunan dari tagihan asal, jadi semua baris terlambat masuk ke satu tagihan) dan ditandai `added_after_paid` / `added_after_close`. Pembayaran kedua dicatat dan ditandai `double_payment`. Setiap operasi baris tercatat di `order_line_changes` (hanya bertambah).

## 6. Hal yang tidak boleh dilakukan perangkat

- Menghapus data yang belum tersinkron, termasuk saat keluar akun atau saat dicabut.
- Menulis ke kotak keluar di luar transaksi lokal yang sama dengan datanya.
- Mengandalkan jam perangkat untuk keamanan. `created_at` dipakai untuk laporan, tetapi server mencatat `recorded_at` dan menandai `created_at` yang lebih dari 10 menit di masa depan (`clock_skew`, batas dari `SYNC_FUTURE_TOLERANCE`). Waktu di masa lalu tidak ditandai: penjualan offline yang dikirim berjam-jam kemudian itu wajar.
- Menyimpan PIN dalam bentuk asli.

## 7. Jam perangkat

Jam tablet murah sering salah. Aturannya:

1. Setiap respons server membawa waktu server. Perangkat menghitung selisih dan menyimpannya.
2. `created_at` mutasi dikoreksi dengan selisih terakhir yang diketahui.
3. Jika selisih lebih dari 10 menit, layar kasir menampilkan peringatan untuk memperbaiki jam. Jam yang mundur terdeteksi di perangkat dari waktu server pada respons; server hanya menandai waktu yang melewati jam server (`clock_skew`).

## 8. Uji yang wajib ada

1. **Simulasi:** dua perangkat virtual, 500 transaksi masing-masing, jaringan diputus dan disambung acak, mutasi dikirim ganda dan tidak berurutan. Hasil akhir server harus sama dengan hasil yang diharapkan secara deterministik.
2. **Ketahanan:** aplikasi dimatikan paksa di setiap titik dalam alur bayar; data lokal tidak rusak dan tidak ada transaksi setengah jadi.
3. **Perangkat nyata:** 500 transaksi offline di tablet acuan, lalu sinkron di jaringan 3G yang disimulasikan, selesai dalam 60 detik (NFR-05).
4. **Pembaruan aplikasi:** versi baru membaca kotak keluar yang ditulis versi lama.

### Harness simulasi (server)

Uji nomor 1 dan sebagian nomor 3 dijalankan oleh `apps/api/internal/syncsim` terhadap server asli (HTTP handler + Postgres), tanpa perangkat:

- Dua perangkat virtual, tiap perangkat mengirim mutasi dengan generator acak yang deterministik per `seed` (PCG per perangkat). Seed yang sama menghasilkan kejadian yang sama.
- Tautan jaringan disimulasikan: RTT, laju unggah/unduh (profil 3G), permintaan hilang sebelum atau sesudah sampai server, batas waktu, backoff, dan mutasi yang dikirim ganda.
- Hasil akhir dibandingkan dengan hasil yang dihitung dari seed: tidak ada mutasi hilang, tidak ada ganda.
- `bun run check` menjalankan versi pendek dan uji 500 mutasi per perangkat pada profil 3G dalam waktu virtual (tidak menunggu sungguhan). `SYNC_SIM_REAL=1` menjalankan yang sama dalam waktu nyata (sekitar satu menit).
- Batas yang belum ditutup: celah `device_seq` belum disimpan.
