# Spec modul: Marketplace (`sales.marketplace`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/marketplace` (paket `marketplace`, API publik di `marketplace/api`, antarmuka penyedia di `marketplace/provider`); sisi stok inti di `apps/api/internal/core/stock/marketplace.go`; admin `apps/web/src/lib/marketplace` |
| Fitur | MOD-11 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `sales.marketplace` |
| Migrasi | `db/migrations/0039_marketplace.sql` |
| Rujukan | `docs/architecture/module-system.md`, `docs/architecture/events.md`, `docs/specs/stock.md`, `docs/specs/catalog.md`, `docs/specs/modules/sales-online-orders.md` (pola penyedia tiruan dan webhook bertanda tangan), `docs/decisions/0007-no-delete-transactions.md`, `docs/decisions/0008-stock-as-ledger.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik yang juga berjualan di marketplace (gaya Tokopedia, Shopee, TikTok Shop) tidak mau stok kasir dan stok toko online berbeda: barang habis di kasir tetapi masih bisa dipesan online, atau sebaliknya. Modul ini menjaga angka stok di listing marketplace mengikuti stok kasir, dan memasukkan pesanan marketplace ke buku stok yang sama. Pendekatannya berbeda dari "Olshopin" pesaing: tidak ada pesanan POS palsu dan tidak ada gudang kedua; stok inti tetap satu-satunya kebenaran. Tanpa kontrak mitra, hanya penyedia tiruan yang dibangun; tidak ada rincian API, tarif, atau batas laju marketplace nyata yang ditulis dari ingatan.

## Prinsip

1. **Mati secara bawaan, kasir tidak berubah.** Tidak ada layar, chip, atau mutasi baru di kasir. Selama modul mati tidak ada yang dikirim, dibaca, atau dicatat; data tidak dihapus.
2. **Sederhana seperti Qasir.** Alur utama: sambungkan toko (satu isian nama dan outlet), "Tarik daftar produk", "Petakan otomatis menurut SKU", selesai. Stok cadangan dan perkiraan biaya opsional (nol sampai diisi).
3. **Stok inti satu-satunya kebenaran.** Modul membaca saldo stok dan menulis gerakan lewat API publik stok; tidak pernah mengubah baris gerakan (aturan keras 3). Pesanan marketplace bukan pesanan POS (ADR-0007).
4. **Tidak ada tarif dari ingatan.** Persentase biaya diisi pemilik, hanya dipakai satu laporan (aturan keras 8).

## Data

| Tabel | Isi |
|---|---|
| `marketplace_shops` | Toko tersambung per usaha: `id` (UUIDv7 dari klien), `provider_code` (hanya `mock`), `name`, `shop_ref` (klaim; tidak unik), `outlet_id` (outlet yang stoknya dijual), `buffer_qty` (stok cadangan, satuan utuh, 0 sampai 1.000.000), `fee_bp` (perkiraan biaya milik pemilik, 0 sampai 10000), `archived_at`. |
| `marketplace_listings` | Listing per toko: `listing_ref` (kode listing di marketplace, unik per toko), `title`, `sku` (SKU penjual bila ada), `variant_id` (pemetaan, boleh kosong; satu varian paling banyak satu listing per toko), `sync_enabled`, status sinkron terakhir (`push_status` `never`/`ok`/`failed`, `last_pushed_qty`, `last_push_at`, `last_push_error`). |
| `marketplace_push_jobs` | Antrean dorong stok: paling banyak satu baris per listing. `rev` naik tiap antre, `not_before`, `first_at`, `attempts`, `locked_until`, `dead`, `force`, `last_error`. |
| `marketplace_push_log` | Riwayat dorong, hanya bertambah (pemicu `forbid_change`): `idempotency_key`, `qty`, `status` (`ok`/`failed`/`skipped`), `attempt`, `error`. Paling banyak satu baris `ok` per kunci. |
| `marketplace_orders`, `marketplace_order_lines` | Pesanan marketplace: toko, outlet, `external_ref` (nomor pesanan di marketplace, unik per toko), `status` (`active`/`cancelled`), pembeli dan catatan, `total` (rupiah bulat), salinan `fee_bp` saat pesanan masuk, `unmapped_lines`, `ordered_at`, `cancelled_at`. Baris: `listing_ref`, `name`, `sku`, `variant_id`, `qty`, `unit_price`, `stock_applied`. Id baris adalah sumber gerakan stok. |
| `marketplace_webhook_events` | Kejadian webhook yang sudah diterima (`provider_code`, `event_id` unik per usaha): penjaga ulang. |

Semua tabel punya `business_id`, kunci komposit, dan RLS; dicakup tes isolasi seluruh tabel. Satu fungsi `SECURITY DEFINER` (`marketplace_shop_lookup`) hanya menjawab (usaha, toko) untuk pasangan penyedia dan referensi toko, dengan kebijakan baca hanya untuk pemilik tabel (daftar `ownerPolicies` di tes isolasi).

Migrasi juga melebarkan batas alasan `stock_movements.reason` dengan `marketplace_sale` dan `marketplace_return` (pola 0024).

## Aturan

1. **Toko.** Pemilik menyambungkan toko tiruan: nama, outlet, stok cadangan, perkiraan biaya. `shop_ref` kosong dibuatkan server. Paling banyak 20 toko. Mengubah stok cadangan atau outlet mengantre ulang sinkron semua listing yang sudah terhubung. Toko diarsipkan, tidak dihapus.
2. **Bukti kepemilikan toko.** `shop_ref` hanyalah klaim: usaha mana pun boleh mengetiknya, jadi tidak unik. Buktinya `connect_code` = 32 heksa pertama HMAC-SHA256 atas `connect:<shop_id>:<shop_ref>` dengan rahasia webhook; hanya kami yang menerbitkannya, admin pemilik melihatnya di halaman Marketplace dan memberikannya ke penyedia. Pola yang sama dengan kanal di `docs/specs/modules/sales-online-orders.md`.
3. **Pemetaan listing.** Setiap listing bisa dihubungkan ke satu varian katalog. Cara: (a) pilih produk dari daftar pencarian, (b) "Petakan otomatis menurut SKU": listing yang SKU-nya sama persis (tanpa beda huruf besar kecil) dengan SKU tepat satu varian aktif yang belum dipakai listing lain di toko itu dihubungkan; dua listing yang menyarankan varian yang sama: id lebih awal menang, (c) listing yang belum terhubung menampilkan saran bila ada SKU yang sama. Melepas atau mengganti hubungan boleh kapan saja. Satu varian dua listing di satu toko ditolak 409 `variant_already_mapped`. Listing bisa ditambah manual atau ditarik ("Tarik daftar produk", hanya penyedia tiruan: satu listing per varian berstok, referensi `MP-<sku>`, paling banyak 50, lalu dipetakan menurut SKU). Listing yang muncul pertama kali lewat pesanan dibuat otomatis (belum terhubung).
4. **Stok yang didorong.** `tersedia = max(0, lantai(stok di tangan di outlet toko) - stok_cadangan)`. Hanya varian dengan "lacak stok" menyala; yang tidak dilacak tidak didorong.
5. **Antrean dorong: debounce, idempoten, ulang.**
   - Pemicu: kejadian `stock.movement_recorded` (semua gerakan inti: penjualan kasir, batal, refund, penyesuaian, opname, pembelian, transfer, dan gerakan marketplace sendiri). Pelanggan hanya menulis baris antrean (satu per listing yang terhubung di toko yang menjual dari outlet gerakan itu), tidak memanggil penyedia. Pemicu lain: memetakan listing, mengubah stok cadangan atau outlet, "Sinkronkan sekarang".
   - Debounce: antrean digabung per listing. `not_before` = sekarang + 5 detik; antre lagi sebelum jatuh tempo menaikkan `rev` dan tetap satu baris; batas tunggu 60 detik sejak `first_at`, supaya listing yang terus berubah tetap terkirim.
   - Pekerja (`marketplace.push`, tiap 5 detik di runner pekerjaan) mengambil antrean jatuh tempo (dikunci 60 detik, `skip locked`), membaca jumlahnya SAAT ITU (tidak dari kejadian), lalu mendorong ke penyedia di luar transaksi basis data.
   - Idempoten: kunci = `<listing>:<jumlah>:<push_seq + 1>`, dengan `push_seq` penghitung dorongan berhasil yang disimpan di listing; mengulang satu pekerjaan memakai kunci yang sama, dan kunci yang dorongannya sudah berhasil tidak pernah dipakai lagi (stok 5, 4, 5 mengirim tiga kunci berbeda, jadi penyedia tidak mengabaikan yang ketiga). Jumlah sama dengan dorongan `ok` terakhir dan bukan paksaan: dicatat `skipped`, penyedia tidak dihubungi. Bila antre baru masuk saat mendorong (`rev` berubah), baris tetap dan dijalankan lagi.
   - Gagal: ulang dengan jeda 30 detik yang berlipat dua sampai 15 menit; setelah 8 kali gagal `dead` (tidak dicoba lagi sampai "Sinkronkan sekarang" atau perubahan stok berikutnya). Penolakan permanen penyedia (`ErrPermanent`) langsung `dead`. Status listing `failed` dengan pesannya.
   - Tidak ada baris antrean yang dibuat atau dikirim bila modul mati; pekerja melewati usaha yang modulnya mati.
6. **Riwayat sinkron.** Tiap percobaan masuk `marketplace_push_log`; admin menampilkan status terakhir per listing (jumlah, waktu, galat, "menunggu", "menyerah") dan riwayatnya.
7. **Pesanan marketplace lewat webhook (tiruan).** Hanya bila `MARKETPLACE_PROVIDER=mock` (bawaan: `mock` di dev, `none` di produksi; produksi menolak `mock`). `POST /v1/webhooks/marketplace/{provider}` dengan tanda tangan `X-Mock-Signature` (`t=<detik>,v1=<HMAC-SHA256 hex>` atas `<t>.<badan>`, rahasia `MARKETPLACE_MOCK_WEBHOOK_SECRET`; format buatan kami, bukan format penyedia nyata). Tanda tangan salah atau kedaluwarsa (lebih dari 5 menit, jadi pesan lama tidak bisa diputar ulang): 401 `invalid_signature`, tidak ada yang disimpan. Isi: `event_id`, `type` (pesanan dibuat atau pesanan dibatalkan; nilai pastinya konstanta di `apps/api/internal/modules/marketplace/provider/provider.go`), `shop_ref`, `connect_code`, `order_ref`, `customer_name?`, `note?`, `lines[]` (`listing_ref`, `sku?`, `name`, `qty` bilangan bulat, `unit_price`), `occurred_at`. Server mengambil semua toko yang mengklaim (penyedia, `shop_ref`) lewat fungsi pencarian dan memilih yang `connect_code`-nya cocok (waktu tetap). Tanpa kode atau tidak cocok, modul mati, atau toko diarsipkan: 404 `unknown_shop`. `event_id` yang sama menjawab 200 tanpa efek. `occurred_at` dari penyedia dibatasi: kosong, lebih dari 5 menit di depan, atau lebih tua dari 30 hari dianggap "sekarang".
8. **Pesanan masuk dan stok.** Pesanan dibuat: satu baris pesanan dan barisnya (nomor pesanan yang sama sudah ada: tidak ada efek). Untuk baris yang listing-nya terhubung ke varian berstok: satu gerakan `marketplace_sale` (negatif, di outlet toko; boleh membuat stok minus, penjualan tidak pernah ditolak karena stok) lewat API publik stok, dalam transaksi yang sama, dikunci menurut id baris pesanan (idempoten; hanya bertambah). Baris tanpa pemetaan atau varian tak dilacak: tidak ada gerakan; pesanan menandai `unmapped_lines` dan admin menunjukkan "perlu dipetakan". Tidak ada pesanan POS, pembayaran, struk, atau kas yang dibuat. Pesanan dibatalkan: pesanan menjadi `cancelled` dan setiap baris yang gerakannya tercatat mendapat satu gerakan `marketplace_return` (positif); pembatalan kedua, atau pembatalan yang datang sebelum pesanannya dijawab 503 `order_not_seen` tanpa menyimpan apa pun (id kejadian tetap bebas), sehingga kiriman ulang penyedia diterapkan setelah pesanannya masuk. Gerakan masuk lewat jalur yang sama dengan penjualan kasir, sehingga opname yang sudah selesai tetap konsisten (`docs/specs/stock.md`).
9. **Biaya hanya untuk laporan.** `fee_bp` tidak memengaruhi total, stok, atau pesanan. Perkiraan biaya sebuah pesanan = `(total * fee_bp + 5000) / 10000` (bilangan bulat, setengah naik), memakai `fee_bp` yang disalin saat pesanan masuk.
10. **Laporan "Penjualan per kanal" (marketplace).** `GET /v1/marketplace/report?from=&to=&outlet_id=` (izin `report.view`): per toko, pesanan `active` menurut hari lokal usaha saat dipesan: `order_count`, `gross`, lalu pesanan batal terpisah (`cancelled_count`, `cancelled_total`, tidak masuk `gross`), `fee_estimate`, `net` = `gross` - `fee_estimate`. Jumlah `totals`. Kolom dan judul menyebut "perkiraan".
11. **Izin.** `marketplace.manage` (pemilik, manajer) untuk semua API admin modul; laporan memakai `report.view`. Daftar di `docs/architecture/auth-and-roles.md` bagian 4. Cakupan outlet pemanggil berlaku di semua API admin: manajer yang dibatasi outlet hanya melihat dan mengelola toko (beserta listing, dorongan, simulator) dari outlet miliknya, tidak bisa menyambungkan atau memindahkan toko ke outlet lain (403 `outlet_out_of_scope`), dan toko outlet lain dijawab 404 `shop_not_found`; begitu pula daftar pesanan dan laporan.
12. **Modul mati.** API admin menjawab 409 `module_not_active`; webhook 404 `unknown_shop`; pelanggan stok dan pekerja tidak melakukan apa pun. Data tidak dihapus.

## Antarmuka penyedia (Go)

`marketplace/provider`:

```go
type Provider interface {
    Code() string
    ParseWebhook(h http.Header, body []byte) (Incoming, error)
    PushStock(ctx context.Context, req PushRequest) error // galat biasa = sementara; ErrPermanent = ditolak
}
```

`Mock` (satu-satunya implementasi, tidak menyerupai API penyedia mana pun) mencatat dorongan yang diterimanya (`Pushes`), mengabaikan kunci idempotensi yang berulang seperti yang diharapkan dari API nyata, dan gagal sementara untuk listing berawalan `FAIL-` atau ditolak permanen untuk `REJECT-` (untuk percobaan dan tes). Adaptor tidak tahu apa pun tentang toko, pemetaan, atau stok.

## Slot UI

| Slot | Komponen | Perilaku |
|---|---|---|
| `admin.nav` | menu "Marketplace" | `/admin/marketplace`: toko (sambungkan, stok cadangan, perkiraan biaya, kode sambung), tabel pemetaan dengan saran SKU dan status sinkron, "Pesanan marketplace", laporan "Penjualan per kanal", simulator (hanya bila penyedia tiruan menyala). |

Tidak ada slot kasir dan tidak ada perubahan pada aplikasi kasir.

## API

Admin (sesi web, header `X-Business-Id`), tag `marketplace` di `docs/architecture/openapi.yaml`.

| Operasi | Izin | Keterangan |
|---|---|---|
| `GET /v1/marketplace/shops` | `marketplace.manage` | Toko dengan jumlah listing, terhubung, gagal. |
| `POST /v1/marketplace/shops` | `marketplace.manage` | Id dari klien; kirim ulang id yang sama mengembalikan yang ada. |
| `PATCH /v1/marketplace/shops/{shop_id}` | `marketplace.manage` | Nama, outlet, stok cadangan, perkiraan biaya, `archived`. |
| `GET` dan `POST /v1/marketplace/shops/{shop_id}/listings` | `marketplace.manage` | Daftar dengan pemetaan, saran, status sinkron; tambah manual. |
| `POST /v1/marketplace/shops/{shop_id}/listings/import` | `marketplace.manage` | Tarik daftar produk (tiruan). |
| `POST /v1/marketplace/shops/{shop_id}/listings/auto-map` | `marketplace.manage` | Aturan 3. |
| `PATCH /v1/marketplace/listings/{listing_id}` | `marketplace.manage` | `sync_enabled`. |
| `PUT /v1/marketplace/listings/{listing_id}/mapping` | `marketplace.manage` | `variant_id` atau null. |
| `POST /v1/marketplace/listings/{listing_id}/push` | `marketplace.manage` | Antre sekarang (202). |
| `GET /v1/marketplace/listings/{listing_id}/pushes` | `marketplace.manage` | Riwayat sinkron. |
| `GET /v1/marketplace/variants` | `marketplace.manage` | Pencarian produk untuk pemetaan. |
| `GET /v1/marketplace/orders` | `marketplace.manage` | Pesanan marketplace. |
| `GET /v1/marketplace/report` | `report.view` | Aturan 10. |
| `POST /v1/marketplace/mock/simulate` | `marketplace.manage` | Hanya penyedia tiruan; pesanan atau pembatalan bertanda tangan lewat jalur webhook yang sama. |
| `POST /v1/webhooks/marketplace/{provider}` | publik, tanda tangan | Aturan 7. |

Kode masalah: `module_not_active`, `marketplace_invalid` (422), `shop_not_found`, `listing_not_found` (404), `variant_already_mapped` (409), `provider_off` (404), `invalid_signature` (401), `unknown_shop` (404).

Kejadian (`docs/architecture/events.md` bagian 7): diterima `stock.movement_recorded`; diterbitkan `marketplace.order_received` dan `marketplace.order_cancelled`.

## Batas yang diketahui (v1)

- Tidak ada integrasi nyata; semua pesanan dan penarikan listing berasal dari penyedia tiruan. Pemetaan manual atau menurut SKU saja; tidak ada pemetaan varian marketplace (warna/ukuran) otomatis.
- Pesanan baris yang belum dipetakan tidak mengurangi stok, dan tidak dikerjakan ulang saat dipetakan kemudian (koreksi lewat penyesuaian stok).
- Pembatalan yang tiba sebelum pesanannya ditolak sementara (503) dan bergantung pada penyedia mengirim ulang; hanya dua status (`active`, `cancelled`); tidak ada pengembalian sebagian, retur, atau status kirim.
- Pesanan marketplace tidak masuk laporan inti, laba, kas, atau pajak; hanya laporan modul ini. Tanpa pembayaran, tanpa ongkos kirim, tanpa potongan promo marketplace.
- Satu persentase biaya per toko, perkiraan pemilik; tidak ada biaya tetap.
- Stok yang didorong dihitung per outlet toko; stok gabungan beberapa outlet tidak didukung.
- Antrean dorong berada di basis data tetapi pekerjaannya berjalan di dalam proses API (runner pekerjaan MVP); satu proses melayani semuanya. Dua proses aman (kunci kerja), tetapi belum diuji.
- Tidak ada log audit untuk pemetaan; toko dan perubahannya masuk log audit.

## Pengujian

- Go (integrasi, `apps/api/cmd/api/marketplace_integration_test.go`): pemetaan dan saran SKU, satu varian satu listing, debounce dan satu dorongan dari beberapa perubahan, dorongan sama dilewati, dorongan manual, ulang dengan backoff sampai menyerah dengan kunci yang sama, penolakan permanen, stok minus didorong 0; webhook (tanda tangan salah, kedaluwarsa, kode sambung salah, referensi yang diklaim dua usaha), pesanan menggerakkan stok sekali (ulang, event baru untuk pesanan yang sama), baris belum dipetakan, pembatalan mengembalikan stok sekali, tidak ada pesanan POS, laporan dan pembulatan biaya, modul mati, isolasi antar usaha sebagai `pos_app`. Tes isolasi seluruh tabel mencakup tujuh tabel modul.
- Go (unit, `provider/mock_test.go`): tanda tangan, kunci idempotensi dorongan, kode sambung.
- TypeScript: aturan murni di `apps/web/src/lib/marketplace/*.test.ts`.
