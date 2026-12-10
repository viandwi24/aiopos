# Spec modul: Pesanan online (`sales.online_orders`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/onlineorders` (paket `onlineorders`, API publik di `onlineorders/api`, antarmuka penyedia di `onlineorders/provider`) |
| Fitur | MOD-06 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `sales.online_orders` |
| Migrasi | `db/migrations/0032_online_orders.sql` |
| Rujukan | `docs/architecture/module-system.md`, `docs/architecture/payments.md` (pola penyedia tiruan), `docs/product/competitor-research.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik warung yang berjualan lewat aplikasi ojek online (GoFood, GrabFood, ShopeeFood) mencatat pesanan itu di kasir yang sama, dengan harga online-nya, dibayar lewat saldo kanalnya, dan melihat di admin berapa penjualan, komisi perkiraan, dan sisa bersih per kanal. Tanpa kontrak penyedia, semuanya jalan manual seperti Qasir; antarmuka untuk penyedia nyata disiapkan dengan penyedia tiruan.

## Prinsip

1. **Mati secara bawaan, nol langkah tambahan.** Selama modul mati tidak ada chip kanal, menu, atau layar di kasir. Setelah menyala, penjualan biasa tidak berubah: tanpa memilih kanal, pesanan adalah pesanan kasir biasa.
2. **Tanpa pengaturan wajib.** Kanal pertama dibuat dengan satu ketukan ("Pakai kanal bawaan": GoFood, GrabFood, ShopeeFood, Lainnya; semua nama bisa diubah, diarsipkan, atau ditambah). Harga per kanal, komisi, metode bayar, dan sambungan penyedia semuanya opsional.
3. **Inti tidak berubah.** Tidak ada hitungan uang inti yang diubah dan tidak ada baris pesanan yang diperbarui di tempat (aturan keras 2 dan 3).
4. **Tidak ada tarif dari ingatan.** Persentase komisi per kanal diisi pemilik; aplikasi tidak membawa angka bawaan (nol sampai diisi). Tidak ada rincian API atau biaya mitra yang ditulis dari ingatan.

## Data

| Tabel | Isi |
|---|---|
| `online_channels` | Kanal per usaha: `id` (UUIDv7 dari klien), `name` (1-40, unik tanpa beda huruf besar kecil selama aktif), `commission_bp` (0-10000, perkiraan, bawaan 0), `payment_method_code` (kode metode bayar manual yang sudah ada, boleh kosong), `provider_code` dan `provider_store_ref` (sambungan penyedia; boleh kosong), `inbound_outlet_id` (outlet penerima pesanan masuk), `sort`, `archived_at`. |
| `online_channel_prices` | Harga per kanal per varian: `channel_id`, `variant_id`, `price` (rupiah bulat, 0 sampai 2.000.000.000). Satu baris per pasangan; mengubah harga mengganti nilai (ini konfigurasi, bukan transaksi). |
| `online_order_links` | Tautan satu pesanan ke kanalnya: `order_id` (unik), `channel_id`, salinan `channel_name` dan `commission_bp` saat ditautkan, `external_ref` (nomor pesanan di aplikasi ojek, boleh kosong), `source` (`manual` atau `inbound`), `tagged_by`. |
| `online_inbound_orders` | Pesanan masuk dari penyedia: `channel_id`, `outlet_id`, `provider_code`, `provider_event_id` (unik per penyedia, idempotensi webhook), `external_ref`, `customer_name`, `note`, `lines` (JSON: nama, sku, `variant_id` bila dikenal, `qty_milli`, `unit_price`), `total`, `status` (`pending`, `accepted`, `rejected`), `order_id`, `decided_by`, `decided_at`. |

Semua tabel punya `business_id`, kunci komposit, dan RLS; dicakup tes isolasi seluruh tabel. Satu fungsi `SECURITY DEFINER` (`online_channel_lookup`) hanya menjawab (usaha, kanal, outlet) untuk pasangan penyedia dan referensi toko, supaya webhook yang bertanda tangan sah dapat menemukan usahanya tanpa membaca tabel lain.

**Mengapa bukan `orders.ext["sales.online_orders"]`** (sketsa tugas awal): `ext` pada pesanan ditulis inti saat pesanan dibuat dan tidak diterima dari perangkat (`docs/specs/modules/fnb-tables.md`, alasan yang sama). Untuk pesanan yang dibayar langsung, memberi kanal sesudahnya berarti memperbarui pesanan di tempat, yang dilarang aturan append-only. Tautan di tabel modul menyimpan hal yang sama (`channel`, `external_ref`), bisa ditulis sesudah `order.save_open` atau `order.complete`, dan tidak menyentuh baris pesanan. Kunci `ext` tetap tidak dipakai.

## Aturan

1. **Kanal dipilih satu ketukan.** Di kepala keranjang muncul chip "Kanal" (hanya bila modul menyala dan ada kanal aktif). Mengetuk membuka daftar kanal; memilih satu menandai keranjang, memilih "Tanpa kanal" menghapus tanda. Nomor pesanan ojek (`external_ref`) opsional, satu isian di pemilih yang sama.
2. **Harga per kanal tanpa mengubah hitungan uang.** Harga kanal adalah harga satuan baris, dipilih saat barang ditambahkan ke keranjang: bila keranjang bertanda kanal dan varian punya harga untuk kanal itu, `unit_price` baris memakai harga kanal; selain itu harga katalog. Memilih atau mengganti kanal menghitung ulang harga baris yang belum tersimpan di server (tagihan terbuka yang sudah tersimpan tidak diubah harganya). `sales/money` dan `packages/contracts/src/money` tidak berubah, jadi tidak ada vektor baru: harga satuan baris sudah menjadi masukan inti (`order_lines.unit_price`). Total yang dilaporkan sudah memuat harga kanal; tautan mencatat kanalnya supaya laporan benar.
3. **Metode bayar per kanal.** Kanal boleh menunjuk satu metode bayar manual yang sudah ada (misalnya "Saldo GoFood" yang dibuat pemilik di Metode bayar). Di layar bayar muncul satu tombol "Bayar dengan <metode>" untuk keranjang bertanda kanal; kasir tetap bisa memilih metode lain.
4. **Pemberian kanal lewat mutasi.** Perangkat memasukkan `online.orders.tag {order_id, channel_id, external_ref?}` tepat sesudah `order.save_open` atau `order.complete`. Server mengunci pesanan, memeriksa modul menyala, kanal aktif, izin `online.accept`, dan pesanan milik outlet perangkat; menyimpan salinan nama dan komisi kanal saat itu. Kirim ulang hal yang sama tidak mengubah apa pun. Selama pesanan masih `open`, tautan boleh diganti; sesudah pesanan ditutup, tautan yang sudah ada tidak diubah (ditolak `already_tagged`).
5. **Komisi hanya untuk laporan.** `commission_bp` tidak memengaruhi total pesanan, struk, kas, atau pajak. Perkiraan komisi sebuah pesanan = `round_half_up((total - refund) * commission_bp / 10000)` dengan bilangan bulat, memakai `commission_bp` yang disalin pada tautan.
6. **Laporan "Penjualan per kanal".** `GET /v1/online/report?from=&to=&outlet_id=` (izin `report.view`): per kanal (menurut salinan nama pada tautan; pesanan tanpa kanal tidak ikut), `order_count`, `gross` (jumlah `orders.total` pesanan berstatus `paid`, `partially_refunded`, `refunded`, ditutup dalam rentang hari lokal usaha), `refunds` (jumlah `orders.refunded_total` pesanan yang sama; bukan menurut hari refund seperti laporan inti, batas v1), `commission_estimate`, dan `net` = `gross - refunds - commission_estimate`. Jumlah `totals`. Judul dan kolom menyebut "perkiraan".
7. **Pesanan masuk dari penyedia (tiruan).** Hanya bila `ONLINE_ORDERS_PROVIDER=mock` (bawaan: `mock` di dev, `none` di produksi; produksi menolak `mock`). Penyedia memanggil `POST /v1/webhooks/online-orders/{provider}` dengan tanda tangan `X-Mock-Signature` (`t=<detik>,v1=<HMAC-SHA256 hex>` atas `<t>.<badan>`, rahasia `ONLINE_ORDERS_MOCK_WEBHOOK_SECRET`; format ini buatan kami, bukan format penyedia nyata). Tanda tangan salah atau kedaluwarsa (lebih dari 5 menit): 401 `invalid_signature`, tidak ada yang disimpan. Isi: `event_id`, `store_ref`, `connect_code`, `external_ref`, `customer_name?`, `note?`, `lines[]` (`sku?`, `name`, `qty_milli`, `unit_price`), `occurred_at`. `store_ref` hanyalah klaim: usaha mana pun boleh mengetiknya, jadi tidak unik. Bukti kepemilikan adalah `connect_code` = 32 heksa pertama HMAC-SHA256 atas `connect:<channel_id>:<store_ref>` dengan rahasia webhook; hanya kami yang bisa menerbitkannya, admin pemilik melihatnya di halaman Pesanan online (`provider_connect_code`) dan memberikannya ke penyedia (perangkat tidak menerimanya). Server mengambil semua kanal aktif yang mengklaim (penyedia, `store_ref`) lewat fungsi pencarian dan memilih yang kodenya cocok (perbandingan waktu tetap). Tanpa kode atau tidak cocok: 404 `unknown_store`, jawaban yang sama dengan toko yang tidak diklaim siapa pun, sehingga tidak terbaca apakah usaha lain memakai referensi itu. Penyedia tanpa kode sambung tidak menerima apa pun. Penyedia nyata wajib punya bukti kepemilikan sejenis (kode tautan dari penyedia) sebelum dirilis. Server kemudian menghitung `total` = jumlah `unit_price * qty` baris (bilangan bulat; `qty_milli` kelipatan 1000 pada versi ini), mencocokkan `sku` ke varian usaha itu, lalu menyimpan satu baris `pending` (idempotensi: `event_id` yang sama menjawab 200 tanpa baris baru). Modul mati atau kanal tidak dikenal: 404 `unknown_store`. Hasilnya sampai ke kasir lewat sinkron entitas `online_inbound`.
8. **Menerima atau menolak.** Kasir melihat badge jumlah pesanan masuk di menu "Pesanan online". "Terima" memuat barang ke keranjang baru dengan kanal terpilih dan harga dari penyedia (semua baris harus dikenal; baris tak dikenal membuat "Terima" nonaktif dengan alasan, hanya "Tolak" tersedia), lalu kasir menyimpan atau membayar seperti biasa. Saat tagihan tersimpan atau dibayar, perangkat mengirim `online.orders.tag` lalu `online.orders.decide {inbound_id, decision: "accepted", order_id}`. "Tolak" mengirim `decide` dengan `decision: "rejected"`. Pesanan masuk yang sudah diputuskan di tablet lain dijawab `needs_review` kode `already_decided` (data tidak ditimpa). Pesanan tidak otomatis menjadi tagihan: kasir yang menerima, sesuai "tagihan terbuka untuk diterima kasir".
9. **Izin.** `online.manage` (pemilik, manajer): kanal, harga, simulator. `online.accept` (semua peran kasir): menandai pesanan dengan kanal, menerima dan menolak pesanan masuk. Daftar di `docs/architecture/auth-and-roles.md` bagian 4.
10. **Modul mati.** Semua API admin modul menjawab 409 `module_not_active`; `online.orders.tag` dan `online.orders.decide` ditolak `module_not_active` dan masuk "Perlu ditinjau" di perangkat; webhook 404. Data tidak dihapus.

## Antarmuka penyedia (Go)

`onlineorders/provider`:

```go
type Provider interface {
    Code() string
    // ParseWebhook memverifikasi tanda tangan lalu menerjemahkan badan ke Incoming.
    ParseWebhook(h http.Header, body []byte) (Incoming, error)
}
```

`Incoming` memuat `EventID`, `StoreRef`, `ConnectCode`, `ExternalRef`, `CustomerName`, `Note`, `Lines`, `OccurredAt`. Penyedia nyata tidak ditulis di fase ini (butuh kontrak mitra); `Mock` adalah satu-satunya implementasi dan tidak menyerupai API penyedia mana pun. Adaptor tidak tahu apa pun tentang pesanan, kanal, atau laporan.

## Slot UI

| Slot | Komponen | Perilaku |
|---|---|---|
| `cashier.order_header` | `ChannelChip` | Chip kanal keranjang dan pemilih (aturan 1); memasang kait harga (aturan 2). |
| `cashier.payment_panel` | `ChannelPayButton` | Satu tombol metode bayar kanal (aturan 3). |
| `cashier.nav` | `OnlineInboxNavItem` | "Pesanan online" dengan badge; dialog daftar pesanan masuk (aturan 8). |
| `admin.nav` | menu "Pesanan online" | `/admin/pesanan-online`: kanal (tambah, ubah, arsip, komisi, metode bayar, sambungan), harga per kanal, laporan per kanal, simulator (hanya bila penyedia tiruan menyala). |

## API

Admin (sesi web, header `X-Business-Id`), tag `online-orders` di `docs/architecture/openapi.yaml`.

| Operasi | Izin | Keterangan |
|---|---|---|
| `GET /v1/online/channels` | `online.manage` | Kanal aktif dan diarsipkan, dengan `price_count`. |
| `POST /v1/online/channels` | `online.manage` | Id dari klien; kirim ulang id dan nama yang sama mengembalikan kanal yang ada. `defaults: true` membuat kanal bawaan yang belum ada. |
| `PATCH /v1/online/channels/{channel_id}` | `online.manage` | Nama, komisi, metode bayar, sambungan, urutan, `archived`. |
| `GET /v1/online/channels/{channel_id}/prices` | `online.manage` | Harga per varian. |
| `PUT /v1/online/channels/{channel_id}/prices` | `online.manage` | Daftar `{variant_id, price}` (paling banyak 500); `price: null` menghapus harga. |
| `GET /v1/online/report` | `report.view` | Aturan 6. |
| `POST /v1/online/mock/simulate` | `online.manage` | Hanya penyedia tiruan menyala; membuat pesanan masuk bertanda tangan dari badan yang diberikan. |
| `POST /v1/webhooks/online-orders/{provider}` | publik, tanda tangan | Aturan 7. |

Perangkat (sinkron): mutasi `online.orders.tag` dan `online.orders.decide` (skema `OnlineOrdersTagPayload`, `OnlineOrdersDecidePayload`; ditolak `invalid_payload`, `module_not_active`, `unknown_actor`, `forbidden`, `unknown_order`, `wrong_scope`, `unknown_channel`, `already_tagged`, `order_voided`, `unknown_inbound`; `inbound_mismatch` dan `already_decided` bukan penolakan, tetapi masuk Perlu ditinjau) dan entitas `online_channel` (nama, metode bayar, peta harga `variant_id` ke harga; tanpa komisi) dan `online_inbound` (pesanan masuk berstatus `pending` di outlet perangkat; yang sudah diputuskan tiba sebagai `archive`).

Kode masalah: `module_not_active`, `channel_name_taken` (409), `channel_not_found` (404), `online_invalid` (422), `provider_off` (404), `invalid_signature` (401), `unknown_store` (404).

## Batas yang diketahui (v1)

- Tidak ada integrasi penyedia nyata; semua pesanan masuk berasal dari penyedia tiruan. Pemetaan barang penyedia ke katalog memakai `sku` saja.
- Satu varian dengan dua harga berbeda pada satu pesanan masuk tidak dapat diterima di kasir (`ambiguous_price`); kasir menolaknya. Harga sama pada dua baris tidak masalah.
- Pesanan masuk tidak otomatis menjadi tagihan terbuka di server; kasir yang menerima (memerlukan tablet aktif). Pesanan yang menunggu terlalu lama tidak kedaluwarsa otomatis.
- Satu pesanan satu kanal; tidak ada pembagian pembayaran per kanal otomatis (kasir memilih metode bayar).
- Komisi satu persentase per kanal; tidak ada biaya tetap, promo mitra, atau ongkos kirim. Laporan memakai perkiraan dari persentase pemilik.
- Refund pada laporan kanal dihitung dari total refund pesanan yang ditutup dalam rentang, bukan menurut hari refund (tidak seperti laporan inti); refund pesanan yang ditutup sebelum rentang tidak muncul. Diterima sebagai batas v1.
- Harga kanal tidak mengubah baris tagihan terbuka yang sudah tersimpan; ganti kanal sebelum menambah barang, atau tambahkan barang baru.
- Pemilihan kanal pada pesanan yang sudah lunas tidak bisa diubah.
- Kanal yang dipilih pada pesanan terbuka disimpan di tablet yang menandainya (draf lokal) sampai pesanan disimpan atau dibayar; tablet lain baru melihat kanalnya setelah penandaan itu terkirim.
- Tidak ada entri log audit (hanya `change_log`).

## Pengujian

- Go (integrasi, `apps/api/cmd/api/online_orders_integration_test.go`): kanal dan harga (nama unik, kirim ulang), `online.orders.tag` (tautan, kirim ulang, ganti saat terbuka, `already_tagged` saat lunas, modul mati, tanpa izin, kanal outlet lain), laporan per kanal (angka dan pembulatan komisi), webhook (tanda tangan salah, tanda tangan kedaluwarsa, idempotensi `event_id`, toko tidak dikenal, klaim referensi toko oleh usaha lain tanpa kode sambung, modul mati), `online.orders.decide` (diterima, ditolak, diputuskan dua kali), isolasi antar usaha sebagai `pos_app`. Tes isolasi seluruh tabel mencakup empat tabel modul.
- TypeScript: aturan murni di `apps/pos/src/lib/modules/online/*.test.ts` (pemilihan harga, antrean mutasi, baca entitas), `apps/web/src/lib/online/*.test.ts`.
