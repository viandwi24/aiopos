# Spec modul: Toko online (`sales.storefront`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/storefront` (paket `storefront`, kontrak di `storefront/api`, kurir di `storefront/provider`, sqlc di `storefront/store`); pengawalan di `apps/api/cmd/api/modules_storefront.go`; penangan HTTP di `apps/api/internal/http/storefront_handlers.go`; kasir di `apps/pos/src/lib/modules/storefront`; web publik `apps/web/src/routes/(public)/toko/[slug]`, `(public)/pesanan-toko/[token]`; admin `apps/web/src/routes/(admin)/admin/toko-online` |
| Fitur | PAR-18 (`docs/plans/active/parity-kasirpintar.md`); riset E-Katalog dan Linkpintar di `docs/product/research/kasirpintar-backoffice-2026-12.md` |
| Kunci modul | `sales.storefront` ("Toko online"), mati bawaan |
| Migrasi | `0055_storefront.sql`, `0056_storefront_shipping.sql`, `0065_storefront_pricing_stock_map.sql` |
| Keputusan | Q17 (membalik PRD 5.2): toko online dibangun sebagai modul mati bawaan dengan penyedia kurir tiruan; arahan user 10 Des 2026 menjadi dasar, menunggu konfirmasi pendiri |
| Rujukan | `docs/specs/modules/sales-online-orders.md` dan `sales-marketplace.md` (pola penyedia tiruan, webhook bertanda tangan), `fnb-qr-order.md` (QRIS tamu dan `bill_id` yang ditetapkan server), `docs/specs/payments.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik punya halaman toko publik (`/toko/<slug>`) berisi katalog produk pilihan, keranjang, dan checkout tanpa akun, plus halaman tautan (`/toko/<slug>/tautan`) bergaya Linkpintar. Pembeli membayar lewat QRIS (penyedia pembayaran yang sudah ada, tiruan di staging), transfer manual yang dikonfirmasi pemilik, atau bayar di tempat, lalu memilih ambil di toko, kurir toko, atau kurir tiruan. Pesanan yang sudah dikonfirmasi menjadi tagihan terbuka di kasir lewat jalur inti, sehingga stok, laporan, dan struk ikut.

## Prinsip

1. **Mati bawaan, kasir tidak berubah.** Modul mati: semua rute publik dijawab 404 (`store_not_found` atau `store_order_not_found`), admin menjawab `module_not_active`, tidak ada menu, tidak ada daftar di kasir. Data tidak dihapus. Tes "tanpa langkah tambahan saat mati" ada di `newSalesWorld` (semua modul dinyalakan; alur inti harus tetap hijau).
2. **Server menghitung semua uang.** Pembeli tidak mengirim harga, pajak, atau total (bidang lain di badan permintaan tidak dibaca). Harga diambil dari katalog outlet toko dan dihitung dengan `salesapi.LineTotals` dan `salesapi.QuoteOrder` (`sales/money`). Satu aturan uang baru: biaya `after_rounding` (lihat prinsip 3), kembar di Go dan TS dengan vektor V27.
3. **Ongkir adalah biaya pesanan tersendiri, bukan penjualan barang.** `goods_total` (barang, pajak, pembulatan) dihitung inti; `shipping_fee` ditambahkan di atasnya menjadi `total`. QRIS ditagih untuk `total` penuh. Kasir membuka tagihan dengan ongkir sebagai biaya tambahan tetap bernama "Ongkir" (PAR-16: `kind amount`, tidak kena pajak, tidak terikat jenis pesanan, tersimpan di `fees` pesanan) bertanda `after_rounding`: barang, pajak, dan biaya lain dibulatkan sesuai aturan pembulatan usaha, ongkir ditambahkan sesudahnya apa adanya (`total = bulat(barang) + ongkir`; `rounding` hanya selisih pembulatan barang). Tanda ini menimpa `taxable` dan tidak pernah ikut dasar pajak. Setiap pesanan menyimpan salinan tarif saat dipesan (`storefront_orders.pricing`: pajak, biaya, aturan pembulatan, bentuk blok `Pricing` kasir, tidak pernah berubah) dan tagihan kasir dihitung dengan salinan itu, bukan pengaturan saat tagihan dibuka. Hasilnya total tagihan selalu sama dengan `total` pesanan dan klaim intent cocok, juga bila pembulatan menyala dan ongkir bukan kelipatan satuan; QRIS boleh untuk semua cara kirim. Pesanan lama tanpa salinan memakai pengaturan saat itu seperti sebelumnya.
4. **Pesanan tidak dihapus atau diubah di tempat** (aturan keras 3). Status hanya maju (pemicu), kolom uang, id, hash token, `bill_id`, kode, cara kirim, dan cara bayar tidak berubah, baris dan riwayat hanya ditambah. Koreksi adalah baris baru (peristiwa, status `cancelled` atau `returned`).
5. **Data pembeli minimal dan tidak ke perangkat.** Nama, telepon, alamat, dan kota ada di `storefront_buyers`, terpisah dari pesanan. Tidak ada di entitas sinkron, payload mutasi, log akses, halaman lacak, atau halaman publik mana pun. Pemilik melihatnya di admin. Tugas `storefront.anonymize` (6 jam sekali) mengosongkan keempatnya 90 hari setelah pesanan berakhir (asumsi `docs/PROJECT.md`); pesanan tetap ada.
6. **Titik masuk publik dijaga.** Batas laju, pemeriksaan tipe isi JSON, batas ukuran badan 64 KB, `Cache-Control: no-store`, `X-Robots-Tag: noindex`, `Referrer-Policy: no-referrer`, tanpa cookie. Slug tidak dikenal, mati, atau modul mati dijawab sama (404) tanpa bocor antar usaha. Token lacak (22 karakter acak dari peramban) tidak pernah dicatat; yang disimpan hanya SHA-256-nya.
7. **Tidak ada tarif, penyedia, atau pajak dari ingatan** (aturan keras 8). Kurir lewat antarmuka `provider.Provider` dengan `mock` dan `none`. Tiruan mengembalikan tarif contoh berlabel "(contoh)" dan `sample: true`; tarif kurir nyata dan API kurir nyata tidak ditulis.

## Data

- `storefront_settings`: satu baris per usaha. `slug` unik antar usaha (3-40 huruf kecil, angka, tanda hubung; alamat publik), `outlet_id` (harga dan stok dibaca dari outlet ini), `enabled`, `accepting`, teks toko dan halaman tautan, saklar `pay_qris`, `pay_transfer`, `pay_cod`, `ship_pickup`, `ship_courier`, `ship_own`, `transfer_info` (teks yang diketik pemilik, tidak divalidasi sebagai nomor), `origin_city`.
- `storefront_products`: produk yang dipilih pemilik (E-Katalog), deskripsi, berat gram, urutan.
- `storefront_orders`: kode pendek acak, `token_hash`, status, `fulfillment` (`pickup|courier|own_courier`), `pay_method` (`qris|transfer|cod`), `payment_status` (`unpaid|awaiting|paid|failed`), `goods_total`, `shipping_fee`, `total`, `bill_id`, `intent_id`, `bill_linked_at`.
- `storefront_order_lines`, `storefront_order_events` (hanya tambah), `storefront_buyers`, `storefront_links` (jenis `store|social|custom`, penghitung klik, tanpa IP).
- `storefront_stock_holds` (0065): cadangan stok per pesanan dan varian (lihat "Cadangan stok"). `storefront_settings.latitude/longitude` (0065): titik peta toko, keduanya ada atau tidak sama sekali.
- `storefront_rates`: tabel ongkir kurir toko per kota (diarsipkan, tidak dihapus). `storefront_shipments`: satu per pesanan terkirim (jenis `provider|own_courier`, referensi penyedia, nomor resi, status maju saja, `sample`), `storefront_shipment_events` (kunci idempotensi webhook kurir).

## Status

`awaiting_payment -> confirmed -> processing -> shipped -> delivered -> completed`, ditambah `cancelled` dan `returned`. Tidak pernah mundur (pemicu menolak, juga untuk pemilik tabel). Aksi pemilik (`POST /v1/storefront/orders/{id}/actions`): `confirm` (COD dan ambil sendiri: terima; transfer: pembayaran terlihat dan diterima, dengan catatan bukti), `mark_paid`, `process`, `ship` (kurir tiruan: pesan ke penyedia; kurir toko: nomor resi), `deliver`, `complete`, `cancel`, `return`, `set_tracking`. Aksi yang tidak sah pada status sekarang ditolak `invalid_transition`; `cancel` pada pesanan yang sudah punya tagihan di kasir ditolak `order_linked` (batalkan tagihannya di kasir). Pesanan COD atau ambil sendiri belum bisa `complete` sebelum diproses dan lunas.

## Alur pembeli

1. `GET /v1/public/store/{slug}`: profil, metode, kategori, produk (tanpa biaya modal, SKU, atau saldo stok; produk berstok yang habis ditandai `in_stock: false`).
2. `POST .../quote`: baris (`variant_id`, `qty`), kota, pilihan kirim. Jawaban: baris, subtotal, pajak, pembulatan, `goods_total`, daftar opsi kirim (ambil di toko, kurir toko bila kota ada di tabel ongkir, layanan kurir tiruan bila kota diisi), `shipping_fee`, `total`. Produk habis ditolak `sold_out`, varian yang bukan milik toko atau tidak ditayangkan `unknown_item`.
3. `POST .../orders`: `id` (UUIDv7 dari peramban), `token` (22 karakter), baris, cara kirim, cara bayar, penerima, telepon, alamat, kota. Mengulang dengan `id` dan token sama mengembalikan pesanan yang sama (idempoten); `id` sama dengan token lain ditolak. QRIS: tagihan dibuat lewat `paymentsapi.GuestCharges` untuk `bill_id` dan `total` yang ditetapkan server; Token pelacakan yang sudah dipakai pesanan lain ditolak `token_taken` (409). Pesanan QRIS yang sudah atau sedang dibayar tidak bisa dibatalkan pemilik (`qris_paid_no_cancel`) sampai ada jalur refund. Cara bayar atau kirim yang tidak dinyalakan ditolak `method_unavailable`, kota tanpa tarif `no_shipping_rate`, toko ditutup `store_closed`.
4. `GET /v1/public/store-orders/{token}`: lacak (status, QR bila menunggu, kurir, nomor resi, riwayat; tanpa data pembeli). `POST .../simulate-pay` hanya ada bila penyedia QRIS tiruan menyala dan melewati jalur webhook bertanda tangan yang sama.
5. Halaman tautan: `GET /v1/public/store/{slug}/links`, `POST .../links/{id}/click` (hanya menghitung).

Batas laju (per instans, `internal/http/storefront_handlers.go`): baca 600/menit per alamat dan 3000/menit per toko; kutipan 60/menit per alamat; pesan 10/menit per alamat, 30/menit per toko, 3 per 10 menit per alamat dan toko; klik 60/menit; baca lacak 240/menit per token. Jawaban 429 membawa `Retry-After`.

## Kurir tiruan dan webhook

Konfigurasi: `SHIPPING_PROVIDER` (`mock` atau `none`; kosong sama dengan `none`), `SHIPPING_MOCK_WEBHOOK_SECRET`. `none`: opsi kurir tidak muncul, rute webhook 404. Tarif tiruan: layanan `mock-reguler` dan `mock-cepat`, angka contoh berlabel "(contoh)", tiap pesanan memberi nomor resi "MOCK..." dan referensi "SHP-...".

`POST /v1/webhooks/shipping/{provider}` (publik, tanda tangan di dalam): header `X-Mock-Signature: t=<detik unix>,v1=<hex HMAC-SHA256 atas "<t>.<badan mentah>">` dengan rahasia di atas; selisih waktu lebih dari 5 menit ditolak (`invalid_signature`, 401). Badan: `{"event_id", "provider_ref", "status": picked_up|in_transit|delivered|failed, "note"?, "occurred_at"?}`. `event_id` yang sama tidak diproses dua kali; status pengiriman tidak mundur (peristiwa telat dicatat tanpa mengubah status). `delivered` memajukan pesanan ke `delivered`. Admin punya tombol "Simulasikan kurir" (Mode uji (tiruan)) yang memakai jalur bertanda tangan yang sama; hanya terlihat bila penyedia tiruan menyala.

## Kasir (sinkron)

Entitas `storefront_order` (`docs/architecture/offline-sync.md`): pesanan yang sudah dikonfirmasi pemilik dan belum punya tagihan, di outlet perangkat, dengan baris dan harga beku, `bill_id`, dan untuk QRIS `intent_id`; juga `shipping_fee` dan `total` (klaim QRIS kasir = `total`). Tanpa data pembeli. Slot `cashier.bill_list` menampilkan daftar dan satu tombol "Buat tagihan": satu transaksi lokal menyimpan `order.save_open` (id tagihan = `bill_id`) lalu `storefront.order.link {storefront_order_id, order_id}`. Pesanan QRIS lunas dibuka dengan pembayarannya sudah terhitung lewat kait `prepaid-hooks` (intent terklaim sekali di inti). Mutasi `storefront.order.link`: izin `storefront.link`, pesanan harus di outlet perangkat (`wrong_scope`), sudah dikonfirmasi (`not_confirmed`), `order_id` harus `bill_id` (`bill_mismatch`) dan sudah ada di server (`unknown_order`); mengulang tidak mengubah apa pun; sesudahnya `change_log` menulis `archive`.

## Izin dan modul

`storefront.manage` (pemilik, manajer): semua admin Toko online. `storefront.link` (semua peran kasir): mutasi tautan. Harga modul adalah data admin platform (Q8), tidak ada angka di kode. Menu admin "Toko online" (`module: "sales.storefront"`, ikon `ShoppingBag`), kartu di halaman Modul.

## Cadangan stok

Pesanan memegang jumlah barangnya dari saat dipesan: `storefront_stock_holds` (satu baris per pesanan dan varian; `qty` tidak berubah, tidak dihapus, `released_at` diisi sekali). Yang masih bisa dipesan pembeli = stok di tangan outlet toko dikurangi cadangan pesanan lain; halaman, kutipan, dan pesanan memakai angka itu (produk yang tidak melacak stok tidak dibatasi). Cek dan pencatatan cadangan berjalan di transaksi yang sama dengan pesanannya di bawah kunci advisory per varian (urut id varian), sehingga dua pembeli unit terakhir dilayani bergantian: satu berhasil, satu `sold_out` dan pesanannya batal bersama transaksinya.

- Cadangan dilepas saat pesanan `cancelled`, `returned`, atau `completed` (aksi pemilik, intent QRIS yang kedaluwarsa, gagal, atau dibatalkan), atau lewat batas waktu.
- Cadangan tetap dihitung sampai stok inti benar-benar turun: tagihan kasir yang sudah ditutup baru melepas cadangan varian itu bila pergerakan stok penjualan tagihan tersebut sudah ada (event `order.paid` berjalan asinkron), atau tagihan `voided`, atau barisnya tidak aktif lagi. Dengan begitu tidak ada jendela oversell.
- Paket (`retail.bundles`) tidak punya stok sendiri: pesanan paket memegang komponennya (isi menurut versi pada waktu pesanan, dikali jumlah paket; komponen yang sama dari beberapa baris digabung jadi satu cadangan). Tampilan katalog masih menandai paket tersedia; penolakan `sold_out` terjadi saat memesan.
- Job `storefront.expire_holds` (tiap menit) menyelesaikan cadangan yang lewat untuk semua usaha, jadi status pesanan dan `released_at` akurat tanpa menunggu orang membuka halaman.
- Baris pesanan yang dikirim ke kasir membawa `fee_flag` dibaca dari produk (bukan disimpan, bukan dari pembeli) dan total pesanan memakai biaya bertanda yang sama (PAR-16).
- Batas waktu: pesanan QRIS `PaymentWindow` (2 jam); bayar di tempat dan transfer `HoldWindow` (48 jam, nilai produk yang bisa diubah di `api.go`). Cadangan yang lewat tidak dihitung; pesanan `awaiting_payment` non-QRIS yang cadangannya lewat dibatalkan dengan catatan "Kedaluwarsa" oleh job di atas (juga saat ada yang membuka ringkasan admin atau memesan).
- Pemilik menekan Konfirmasi: batas waktu dicabut. Bila cadangan sudah lewat dan stoknya sudah diambil pesanan lain, konfirmasi ditolak `sold_out`. QRIS yang lunas mengonfirmasi pesanan apa pun jamnya (uang sudah diterima); stok untuk kasus langka itu tidak lagi dijamin.

## Foto produk dan titik peta

- Foto: `GET /v1/public/store/{slug}/photo/{product_id}` mengirim thumbnail 256 px (layanan berkas PAR-01, `products.image_file_id`) hanya untuk produk yang tayang di katalog toko itu; slug tak dikenal atau mati 404 `store_not_found`, produk tak tayang atau tanpa foto 404 `not_found`; batas laju sama dengan halaman toko; `Cache-Control: public, max-age=300`. Daftar produk memuat `photo_url` bila ada; halaman memakai `<img loading="lazy" width height>` tanpa Referer.
- Titik peta (G2): pemilik mengisi lintang dan bujur di Pengaturan (dua isian angka dan tombol "Pakai lokasi saya" dari geolokasi peramban; kosongkan keduanya untuk menyembunyikan). Server menolak salah satu saja atau di luar -90..90 / -180..180 (`invalid_map_point`). Halaman publik menampilkan alamat outlet toko dan tautan "Buka di peta" ke `https://www.google.com/maps/search/?api=1&query=<lat>,<lng>`; tanpa SDK peta dan tanpa kunci API.

## Tidak dibangun (Terbuka)

- Pesanan QRIS lunas masuk ke kasir lewat kejadian `payment_intent.captured` (tanpa polling); intent yang tutup (`payment_intent.closed`) membatalkan pesanan. Polling `Track`/daftar admin tetap jadi jaring pengaman.
- Penutupan tagihan QRIS di kasir bergantung pada alur bayar-dengan-intent PAR-11; tanpa itu, intent yatim ditangani lewat jalur pembayaran yatim yang ada.
- Kurir nyata (RajaOngkir, Biteship, dan sebagainya; Q24): tidak ditulis, butuh sumber resmi (aturan keras 8). Kurir tetap tiruan.

## Tes

Integrasi (`apps/api/cmd/api/storefront_integration_test.go`, Postgres nyata sebagai `pos_app` lewat jalur inti): harga klien tidak dibaca, produk habis dan varian toko lain ditolak, QRIS tiruan sampai tagihan tertaut, pesanan kurir berongkir dibayar QRIS tiruan sampai kasir dengan total tagihan sama dengan total pesanan, COD dan ambil sendiri tanpa kurir, transfer dengan konfirmasi, status tidak mundur dan tidak bisa dihapus (pemicu), kurir tiruan (resi, "dalam perjalanan", "sampai", peristiwa telat), mutasi tautan (idempoten, `bill_mismatch`), anonimisasi 90 hari, isolasi dua toko dan modul mati, batas laju, data pribadi dan token tidak ada di log, webhook tanpa tanda tangan ditolak. Tes isolasi RLS umum (`internal/platform/tenant`) memakai override `rowgen` untuk tabel baru. Tambahan 0065: pembulatan menyala dengan ongkir ganjil dibayar QRIS tiruan sampai tagihan kasir bertotal sama (dan salinan tarif tidak mengikuti perubahan pengaturan), dua pesanan serentak untuk unit terakhir, pelepasan cadangan (batal, kedaluwarsa, intent tutup) dan konfirmasi yang menghentikan jam, pemicu cadangan, foto lewat slug (produk lain, toko lain, tanpa foto), titik peta. Vektor uang V27 (Go dan TS). Unit: `provider/mock_test.go`, `apps/pos/src/lib/modules/storefront/storefront.test.ts`, `apps/web/src/lib/storefront/map.test.ts`.

## Data demo

Untuk PAR-25 (seed, bukan bagian modul ini): toko demo ber-slug `kopi-kenangan-demo` dengan nama, slogan, dan jam buka; 12 produk tayang (campuran minuman, makanan, satu produk habis); 6 pesanan di setiap status (`awaiting_payment`, `confirmed`, `processing`, `shipped`, `delivered`, `completed`, `cancelled`, `returned` bila muat); tabel ongkir kurir toko untuk 3 kota (contoh: Bandung Rp12.000, Cimahi Rp15.000, Lembang Rp20.000; angka contoh, bukan tarif nyata); tiga tautan (toko, Instagram, WhatsApp). Memakai penyedia kurir dan QRIS tiruan.
