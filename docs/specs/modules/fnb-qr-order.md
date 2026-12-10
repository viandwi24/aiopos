# Spec modul: Pesan lewat QR (`fnb.qr_order`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/fnbqrorder` (paket `fnbqrorder`, API publik di `fnbqrorder/api`) |
| Fitur | MOD-04 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `fnb.qr_order`, `depends_on: [fnb.tables]` |
| Migrasi | `db/migrations/0031_fnb_qr_order.sql` |
| Rujukan | `docs/architecture/module-system.md`, `docs/architecture/security.md`, `docs/specs/modules/fnb-tables.md`, `docs/specs/receipts.md` (pola halaman publik), `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pelanggan duduk di meja, memindai QR di meja, melihat menu di ponselnya tanpa memasang aplikasi dan tanpa masuk akun, memilih menu, lalu mengirim. Pesanan masuk ke daftar tagihan kasir sebagai "menunggu konfirmasi"; kasir menerima atau menolak dengan satu ketukan, dan sesudah diterima pesanan itu tagihan terbuka biasa (tiket dapur mengikuti kejadian yang sudah ada). Pembayaran tetap di kasir.

## Prinsip

1. **Mati secara bawaan, nol langkah tambahan.** Selama modul mati kasir dan admin tidak berubah sama sekali, dan semua QR yang pernah dicetak dijawab "tidak dikenal". Sesudah menyala, kasir menyimpan dan membayar seperti biasa; pesanan QR hanya tambahan daftar di atas tagihan terbuka.
2. **Tanpa pengaturan wajib.** Pemilik menyalakan modul (Meja ikut dinyalakan karena prasyarat), membuka Admin > Pesan QR, dan QR setiap meja sudah ada: token dibuat saat halaman pertama kali dibuka. Tidak ada pengaturan harga, menu terpisah, atau persetujuan awal. Menu pelanggan adalah katalog yang sama dengan kasir.
3. **Satu ketukan bagi kasir.** "Terima" membuat tagihan berlabel nama meja dan memasangnya di meja itu; "Tolak" cukup satu ketukan (alasan boleh kosong).
4. **Inti tidak berubah.** Pesanan yang menunggu bukan `orders`: ia baris milik modul (`fnb_qr_orders`). Tagihan baru dibuat oleh perangkat kasir lewat `order.save_open` saat diterima, jadi aturan append-only (ADR-0007), nomor struk per perangkat, dan hitungan total tetap milik inti. Modul tidak menulis `orders`, `order_lines`, atau `ext`.
5. **Harga hanya dari server.** Peramban mengirim `variant_id`, jumlah, `modifier_ids`, dan catatan; tidak ada kolom harga di kontrak. Server membaca harga dari katalog dan menghitungnya lewat `sales/money` (aturan keras 2).

## Alur

1. Pemilik mencetak QR meja di Admin > Pesan QR (alamat `<WEB>/pesan/<token>`, SVG dibuat di peramban).
2. Pelanggan memindai: halaman `/pesan/<token>` (apps/web, grup `(public)`, tanpa SSR) memuat `GET /v1/public/qr/{token}`: nama usaha, outlet, meja, dan menu per kategori.
3. Pelanggan memilih menu (varian, pilihan tambahan sesuai min dan maks grup, catatan baris), boleh mengisi nama dan catatan, lalu "Kirim pesanan". Peramban membuat `id` UUIDv7 dan memanggil `POST /v1/public/qr/{token}/orders`.
4. Server memeriksa, menghitung ulang dari katalog, menyimpan permintaan `pending` dengan baris dan harga yang dibekukan, menulis `change_log` entitas `fnb_qr_order` (sinyal SSE ke kasir), dan menjawab 201. Halaman menampilkan "Menunggu konfirmasi kasir" dan membaca status tiap beberapa detik.
5. Tablet kasir menarik entitas `fnb_qr_order`. Daftar tagihan terbuka menampilkan bagian "Menunggu konfirmasi" di atas tagihan (slot `cashier.bill_list`), tombol Tagihan memberi lencana jumlahnya, dan tablet yang menerima sinyal baru menampilkan pemberitahuan "Pesanan baru dari Meja 3".
6. **Terima:** perangkat membuat tagihan dari baris yang dibekukan (id baris dan tagihan UUIDv7 dari perangkat, label nama meja, jenis pesanan makan di tempat), lalu dalam satu transaksi lokal memasukkan ke outbox `order.save_open`, `fnb.tables.set` (tagihan di meja itu), dan `fnb.qr_order.resolve {decision: accept, order_id}`. Urutan outbox menjaga tagihan sudah ada di server saat keputusan tiba. Tagihan terbuka muncul di daftar yang sama; tiket dapur dibuat oleh kejadian `order.saved_open` seperti biasa.
7. **Tolak:** `fnb.qr_order.resolve {decision: reject, reason?}`. Halaman pelanggan menampilkan "Pesanan ditolak" dan alasannya.
8. Keputusan pertama menang. Tablet lain yang menerima `archive` menghapus pesanan dari daftarnya. Dua tablet yang menerima pesanan yang sama sebelum sinkron menghasilkan dua tagihan; keputusan kedua ditandai perlu ditinjau `qr_order_double_accept` agar pemilik melihatnya (tagihan kedua tidak dibatalkan otomatis).

## Data

| Tabel | Isi |
|---|---|
| `fnb_qr_settings` | Pengaturan per usaha: `accepting` (bawaan hidup), `token_ttl_hours` (3, 6, 12, 24; kosong = tanpa batas, bawaan), `pay_mode` (`later` bawaan, `now`), `category_filter` (bawaan mati). Migrasi 0053. |
| `fnb_qr_categories` | Kategori yang boleh tampil di menu QR bila `category_filter` hidup. Baris saklar: dihapus saat tidak dicentang (tidak menyimpan uang). |
| `fnb_qr_sold_out` | Produk yang ditandai "Habis" di menu QR. Baris saklar, dihapus saat dinyalakan lagi; stok tidak berubah. |
| `fnb_qr_tables` | Token QR per meja: `table_id` unik, `token` (22 karakter base64url dari 16 byte acak, unik global), `rotated_at`. Token diganti di tempat. |
| `fnb_qr_orders` | Permintaan: `id` (UUIDv7 dari peramban), `outlet_id`, `table_id`, `status` (`pending`, `accepted`, `rejected`), `customer_name` (opsional, 40), `note` (200), `subtotal`, `order_id` (tagihan yang dibuat), `decided_by`, `decided_at`, `reject_reason`. Bayar sekarang (0053): `pay_mode`, `payment_status` (`none`, `awaiting`, `paid`), `total`, `service_charge`, `tax`, `rounding` (dibekukan saat kirim), `bill_id` (UUIDv7 yang ditetapkan server: id tagihan yang nanti dibuat kasir), `intent_id` (tagihan QRIS di `payment_intents`). |
| `fnb_qr_order_lines` | Baris dibekukan: `variant_id`, nama produk dan varian saat itu, `qty` (1 sampai 20), `unit_price`, `modifiers` (bentuk `LineModifier` kasir), `modifiers_total`, `gross`, `tax_exempt`, `note` (100). |

Semua tabel punya `business_id`, kunci komposit, dan RLS; dicakup tes isolasi seluruh tabel. Token disimpan apa adanya (bukan hash) karena pemilik harus bisa mencetak ulang QR yang sama; bocornya basis data hanya memungkinkan mengirim permintaan yang tetap harus diterima kasir, bukan membaca data apa pun yang tidak ada di menu. Halaman publik tidak tahu usahanya: ia menemukan baris token lewat kebijakan baca-saja `qr_token_lookup` (`app.qr_token`, hanya diisi `tenant.LookupTx`), lalu bekerja di transaksi usaha biasa (pola `receipt_token_lookup`, migrasi 0022).

## Aturan

1. **Token.** 22 karakter, tidak bisa ditebak, satu per meja, dibuat di panggilan admin pertama. Admin mengganti (`rotate`): QR lama mati seketika, pesanan yang sudah masuk tetap. Token tidak tertulis di log (log akses memuat pola rute, bukan alamat).
2. **Modul mati, token tidak dikenal, meja diarsipkan:** 404 `qr_not_found` untuk semuanya, sengaja tidak dibedakan. Admin dan mutasi menjawab 409 `module_not_active` atau ditolak `module_not_active`.
3. **Menu.** Produk dan kategori aktif, varian aktif dengan harga jual, grup pilihan dengan opsi aktif (nama, selisih harga, min, maks). Tidak ada harga pokok, SKU, stok, atau data usaha lain. Produk tanpa varian aktif tidak tampil. Stok tidak diperiksa (batas v1).
4. **Validasi kiriman.** 1 sampai 30 baris; jumlah 1 sampai 20 per baris dan 60 total; 20 pilihan per baris; catatan baris 100, catatan pesanan 200, nama 40 karakter (karakter kontrol dan karakter format tak terlihat, mis. lebar nol dan penimpa arah teks, dibuang); `variant_id` harus milik usaha token dan aktif (422 `unknown_item`); setiap `modifier_id` harus milik grup produk itu dan aktif (422 `unknown_item`) tanpa duplikat; jumlah pilihan tiap grup harus antara min dan maks (422 `invalid_selection`); grup tanpa opsi aktif tidak ada di menu dan diabaikan (tidak membuat produk tidak bisa dipesan); subtotal paling banyak Rp1.000.000.000.
5. **Harga.** `unit_price` dan `modifiers_total` dari katalog saat kirim; subtotal dari `sales/money.Compute` (tanpa pajak dan biaya layanan: kasir menambahkannya saat membayar; halaman menyebutnya). Kolom harga, total, atau subtotal di badan permintaan tidak dibaca.
6. **Idempoten.** `id` yang sama berulang (ketuk dua kali, ulang karena jawaban hilang) mengembalikan permintaan yang sama tanpa menambah baris. `id` milik meja lain: 404 `qr_order_not_found` pada pembacaan status.
7. **Saklar terima pesanan.** `accepting` mati: halaman menampilkan "Pemesanan sedang ditutup" (tanpa katalog) dan kiriman ditolak 409 `qr_closed`. Permintaan yang sudah menunggu tetap bisa diputuskan kasir.
8. **Batas antrean.** Paling banyak 5 permintaan `pending` (hitungannya dikunci per meja sehingga permintaan paralel tidak melewatinya) (dalam 2 jam terakhir) per meja; yang keenam 409 `qr_pending_limit` ("tunggu atau panggil pelayan"). Permintaan `pending` lebih tua dari 2 jam dianggap basi: tidak dihitung dan disembunyikan kasir (tidak ada tugas pembersih; baris tetap di tabel).
9. **Pembatasan laju** (di memori per instans, halaman struk punya pola yang sama): tamu satu kafe berbagi satu alamat keluar, jadi batas per alamat hanya rem banjir: menu dan status 900 per menit per alamat, kiriman 60 per menit per alamat. Batas yang melindungi tempat adalah per meja (token): baca 300 per menit, kirim 30 per menit; satu alamat paling banyak 3 kiriman per meja per 10 menit (satu tamu iseng tidak bisa memenuhi antrean). Pembayaran QRIS dari halaman tamu ikut batas yang sama (kirim, status, dan `simulate-pay`). Rute `/v1/public/` tidak melewati middleware idempotensi (tidak ada tulis database sebelum batas laju). Halaman tamu memperlambat polling status (4, 8, 15, 30 detik) saat gagal atau 429, menurut `Retry-After`, memberi tahu bahwa pembaruan lambat, dan berhenti otomatis setelah 10 menit dengan tombol "Perbarui"; 429 `rate_limited` dengan `Retry-After`. Alamat dari `httpx.ClientIP` (hop proxy dikonfigurasi).
10. **CSRF dan peramban.** Endpoint publik tidak membaca cookie atau sesi dan tidak memakai kredensial; kiriman wajib `Content-Type: application/json` (selain itu 400 `unsupported_content_type`), sehingga formulir lintas situs tidak bisa mengirimnya dan permintaan lintas asal harus lolos CORS (hanya origin web terdaftar). Halaman memuat API dengan `credentials: "omit"` dan `referrerPolicy: "no-referrer"`. Jawaban membawa `Cache-Control: no-store` dan `X-Robots-Tag: noindex`; halaman web memakai header yang sama dari `hooks.server.ts`.
11. **Tanpa data pribadi.** Hanya nama opsional (tidak diverifikasi, tidak dikaitkan ke pelanggan); tidak ada nomor HP atau email. Nama dan catatan tampil di kasir sebagai teks (bukan HTML).
12. **Keputusan kasir.** Mutasi `fnb.qr_order.resolve`: izin `qrorder.confirm` (semua peran), anggota aktif dengan akses outlet perangkat; pesanan harus di outlet perangkat (`wrong_scope`). `accept` mewajibkan `order_id` yang sudah ada di server dan di outlet yang sama (`unknown_order`). Mutasi yang diulang atau kalah cepat tidak mengubah apa pun (aturan 8 alur). Setelah keputusan, `change_log` menulis `archive`.
13. **Izin.** `qrorder.manage` (pemilik, manajer): QR, saklar, ganti token. `qrorder.confirm` (semua peran): terima atau tolak. `qrorder.availability` (semua peran): tombol "Habis". Daftar di `docs/architecture/auth-and-roles.md` bagian 4.
14. **Kejadian.** Modul membaca `table.status_changed` (aturan 15); tiket dapur dan pelepasan meja memakai kejadian inti dari tagihan yang dibuat saat diterima.
15. **Masa aktif token (PAR-11).** Token berlaku `token_ttl_hours` jam sejak `rotated_at` (kosong = tanpa batas). Token yang lewat masa aktifnya dijawab 404 `qr_expired` pada menu dan kiriman (halaman: "QR sudah kedaluwarsa, minta kasir menunjukkan QR yang baru"); kirim ulang dan status pesanan yang sudah masuk tetap dijawab. Token diganti otomatis saat tagihan baru dibuka di meja itu (`table.status_changed` menjadi terisi dengan satu tagihan) bila sudah kedaluwarsa, atau lewat tombol "Ganti QR" (`rotate`, aturan 1). Admin menandai meja dengan QR kedaluwarsa. Mengubah masa aktif tidak mengganti token yang ada; hitungannya tetap dari `rotated_at`.
16. **Bayar nanti atau sekarang (PAR-11).** `pay_mode = later` (bawaan): perilaku lama, pelanggan membayar di kasir. `now` hanya bisa dipilih (409 `pay_now_unavailable` selain itu) bila penyedia QRIS menyala (`integrations`) dan ada metode pembayaran QRIS aktif; bila syarat itu hilang kemudian, menu kembali ke `later`. Alur `now`: server menghitung total (subtotal + biaya layanan untuk makan di tempat + pajak + pembulatan, `sales/api.QuoteOrder` dengan pengaturan usaha), menetapkan `bill_id` dan `intent_id`, dan membuat tagihan QRIS lewat `payments` (tanpa kasir atau perangkat: pencipta `guestActor`). Halaman menampilkan rincian dan kode QRIS, lalu membaca status; setiap pembacaan menyelaraskan tagihan QRIS lewat `Intents.Get`. Bila uang tertangkap sama dengan total: `payment_status = paid`, dan baru saat itu pesanan ditulis ke `change_log` sehingga kasir melihatnya (pesanan belum lunas tidak sampai ke kasir). Tagihan kedaluwarsa, dibatalkan, atau gagal: pesanan ditolak dengan alasan. Setiap pembacaan tamu atau pembukaan ringkasan admin juga menyelaraskan pesanan lain yang menunggu bayar di usaha itu (tidak ada pekerja latar). Tombol "Simulasikan pembayaran" (`POST .../orders/{order_id}/simulate-pay`) hanya ada bila simulator penyedia tiruan menyala; jika tidak 404.
17. **Pesanan lunas di kasir (PAR-11).** Entitas `fnb_qr_order` membawa `pay` (`bill_id`, `intent_id`, `method_code`, `total`) hanya saat lunas. Kasir tetap memilih Terima atau Tolak. Terima membuat tagihan dengan id `bill_id`; `fnb.qr_order.resolve` ditolak `not_paid` bila pesanannya belum lunas dan `bill_mismatch` bila `order_id` bukan `bill_id`. Saat tombol Bayar dibuka, layar bayar memasukkan QRIS lunas itu sebagai pembayaran pertama (kait `prepaid-hooks`; sama dengan alur QRIS kasir, `intent_id` terklaim sekali di `core/sales/qris.go`), kasir tinggal menyelesaikan; sisa kurang dibayar dengan metode lain, kelebihan ditolak ("melebihi"). Menolak pesanan yang sudah lunas membiarkan uangnya sebagai pembayaran yatim untuk dikembalikan lewat alur refund QRIS yang ada.
18. **Menu: habis dan kategori (PAR-11).** Produk di `fnb_qr_sold_out` tidak tampil di menu dan kiriman yang memuatnya ditolak 422 `unknown_item`; `category_filter` hidup membatasi menu dan kiriman ke kategori terpilih (produk tanpa kategori ikut tersembunyi). Izin `qrorder.availability` (semua peran) hanya untuk tombol "Habis"; sisanya `qrorder.manage`.
19. **Bunyi dan lencana di kasir (PAR-11).** Pesanan baru membunyikan dua nada singkat (tanpa berkas suara; bisa dimatikan, tersimpan di peramban perangkat) di samping pemberitahuan dan lencana jumlah yang sudah ada.

## Slot UI

| Slot | Komponen | Perilaku |
|---|---|---|
| `cashier.bill_list` | `QrPendingList` | Bagian "Menunggu konfirmasi" di atas daftar tagihan terbuka: meja, nama, ringkasan item, subtotal, "Terima" dan "Tolak". Slot baru (`module-system.md` bagian 3.4). |
| `cashier.nav` | `QrOrdersNavItem` | Entri menu "Pesanan QR" dengan lencana jumlah; membuka daftar tagihan pada bagian menunggu. Kasir juga memberi pemberitahuan singkat saat pesanan baru tiba. |
| `admin.nav` | (tidak dalam slot web: menu Admin > "Pesan QR" mengikuti `module: "fnb.qr_order"` di `shell/nav.ts`) | Halaman `/admin/pesan-qr`: saklar terima pesanan, pengaturan QR (masa aktif 3/6/12/24 jam atau tanpa batas, bayar nanti atau sekarang, menu hanya kategori terpilih, tombol "Habis" per produk), daftar meja dengan QR dan lencana kedaluwarsa, cetak (satu meja atau semua), unduh SVG, ganti token. Mengikuti pengaturan Kasir Pintar (aturan rencana 13). |

## API

Publik (tanpa kredensial, kontrak di `docs/architecture/openapi.yaml`, tag `public`):

| Operasi | Keterangan |
|---|---|
| `GET /v1/public/qr/{token}` | Menu (dengan `pay_mode`). 404 `qr_not_found` / `qr_expired`, 429. |
| `POST /v1/public/qr/{token}/orders` | Kirim pesanan; 201 dengan `PublicQrOrder` (status `pending`, subtotal dari server). 404, 400 `unsupported_content_type`, 409 `qr_closed` / `qr_pending_limit` / `pay_now_unavailable`, 404 `qr_expired`, 422 `invalid_payload` / `unknown_item` / `invalid_selection`, 429. |
| `GET /v1/public/qr/{token}/orders/{order_id}` | Status: `pending`, `accepted`, `rejected` (+ `reason`); bayar sekarang membawa blok `payment` (status, rincian, `qr_payload`, `expires_at`, `simulator`). 404 `qr_order_not_found`. |
| `POST /v1/public/qr/{token}/orders/{order_id}/simulate-pay` | Hanya penyedia tiruan: membayar tagihan QRIS lewat `Intents.Simulate`; 404 bila simulator mati. |

Admin (sesi web, header `X-Business-Id`, tag `tables`):

| Operasi | Izin | Keterangan |
|---|---|---|
| `GET /v1/fnb/qr?outlet_id=` | `qrorder.manage` | Pengaturan, kategori, produk (dengan status habis), `pay_now_available`, dan meja dengan token (dibuat bila belum ada), masa berlaku, dan jumlah pesanan menunggu. |
| `PUT /v1/fnb/qr/settings` | `qrorder.manage` | Bagian apa pun dari `{accepting, token_ttl_hours, pay_mode, category_filter, category_ids}`; 204; 409 `pay_now_unavailable`, 422 `invalid_payload`. |
| `PUT /v1/fnb/qr/products/{product_id}` | `qrorder.availability` | `{available}`: tombol "Habis"; 204; 404 `product_not_found`. |
| `POST /v1/fnb/qr/tables/{table_id}/rotate` | `qrorder.manage` | Token baru; 404 `table_not_found`; akun terbatas outlet hanya outletnya. |

Perangkat (sinkron): mutasi `fnb.qr_order.resolve` (`FnbQrResolvePayload`; ditolak `invalid_payload`, `module_not_active`, `unknown_actor`, `forbidden`, `unknown_qr_order`, `wrong_scope`, `unknown_order`, `bill_mismatch`, `not_paid`; perlu ditinjau `qr_order_double_accept`) dan entitas `fnb_qr_order` (`FnbQrOrderEntity`, hanya yang `pending` di outlet perangkat).

Kode masalah: `module_not_active` (409), `qr_not_found` (404), `qr_order_not_found` (404), `qr_closed` (409), `qr_pending_limit` (409), `invalid_payload` (422), `invalid_selection` (422), `unknown_item` (422), `table_not_found` (404), `rate_limited` (429).

## Harga per outlet (PKG-01)
Menu dan harga pesanan memakai harga outlet meja bila ada (`variant_outlet_prices`), jika tidak harga katalog, sama seperti kasir. Harga yang dibekukan di baris pesanan adalah harga itu.

## Batas yang diketahui (v1)

- Pembayaran online hanya QRIS lewat penyedia yang ada (mode `now`); tidak ada penyedia lain dan tidak ada pengembalian otomatis bila pesanan lunas ditolak (uang menjadi pembayaran yatim). Tidak ada pelacakan "sedang dibuat" selain status diterima atau ditolak.
- Stok tidak diperiksa; ketersediaan hanya lewat tombol "Habis" manual. Tidak ada jadwal menu.
- Pesanan menambah tagihan baru, bukan menambah tagihan yang sudah ada di meja itu (satu meja boleh punya banyak tagihan, `fnb-tables.md` aturan 2).
- Pesanan yang basi (lebih dari 2 jam) disembunyikan kasir, tidak dihapus dan tidak otomatis ditolak; pelanggan terus melihat "menunggu".
- Pembatasan laju per instans API (dihitung sendiri-sendiri bila ada banyak instans); batas 5 pesanan menunggu per meja berlaku di basis data.
- Token kedaluwarsa hanya bila masa aktif diatur (bawaan tanpa batas). Pemilik yang ingin menutup sementara memakai saklar.
- Pemilik yang mengganti token tidak membatalkan pesanan yang sudah masuk, dan pelanggan dengan halaman terbuka melihat QR-nya tidak dikenal saat memuat ulang.
- Bayar nanti: pajak dan biaya layanan tidak ditampilkan (kasir menghitungnya), nilai yang ditampilkan adalah subtotal. Bayar sekarang: total dibekukan saat kirim; bila pengaturan pajak berubah sebelum kasir membayar, layar bayar menampilkan "kurang" atau "melebihi" dan kasir menyelesaikan manual.
- Pesanan lunas sampai ke kasir hanya setelah ada yang membaca status (tamu membuka halaman, atau admin membuka Pesan QR); tidak ada pekerja latar.
- Dua tablet yang menerima pesanan yang sama bersamaan membuat dua tagihan (ditandai perlu ditinjau), tidak ada penguncian di perangkat.

## Pengujian

- Go (integrasi, `apps/api/cmd/api/fnb_qr_order_integration_test.go`): dari kirim sampai tagihan terbuka (harga dari katalog, kirim ulang, tarik entitas, terima, tolak, terima ganda), penolakan (menu tidak ada, pilihan wajib, batas jumlah, token salah, usaha lain, saklar tutup, batas antrean, ganti token, modul mati dan menyala lagi), keputusan yang ditolak (tidak dikenal, outlet lain, tanpa izin), jalur HTTP publik (harga palsu diabaikan, bukan JSON ditolak, 429), dan isolasi antar usaha sebagai `pos_app` termasuk kebijakan `qr_token_lookup`. Tes isolasi seluruh tabel (`internal/platform/tenant`) mencakup empat tabel modul.
- TypeScript: aturan murni keranjang pelanggan dan alamat QR di `apps/web/src/lib/qr-order/*.test.ts`; baris pesanan, daftar menunggu, dan penyusun tagihan dari pesanan di `apps/pos/src/lib/modules/qr-order/*.test.ts`.
- PAR-11 Go (`apps/api/cmd/api/fnb_qr_advanced_integration_test.go`, Postgres sebagai `pos_app`): masa aktif token (kedaluwarsa, tanpa batas, ganti), token diganti saat tagihan baru, habis dan kategori terpilih ditolak, bayar sekarang butuh penyedia dan metode QRIS, alur lunas sampai tagihan (webhook tiruan), tagihan kedaluwarsa, pesanan diselaraskan oleh tamu lain, simulasi 404 saat mati, dan batas laju serta isolasi usaha dari tes lama. Isolasi tabel baru dicakup tes isolasi seluruh tabel.
- PAR-11 TypeScript: `apps/web/src/lib/qr-order/view.test.ts` (kedaluwarsa, penyedia mati, simulasi), `apps/pos/src/lib/modules/qr-order/qr-order.test.ts` (blok `pay`, id tagihan, kait prabayar) dan `apps/pos/src/lib/cashier/prepaid.test.ts` (QRIS lunas masuk layar bayar, kurang, lebih, kait gagal).

**Tarif saat total dikutip (PAR-16).** Total bayar sekarang dikutip dengan pajak dan biaya usaha saat itu, dan blok tarifnya disimpan di `fnb_qr_orders.pay_pricing` lalu dikirim ke kasir di `pay.pricing`. Kasir membuat tagihan dengan blok itu (`saveExternalBill`), bukan dengan pengaturannya saat ini, sehingga tagihan sama dengan yang dibayar tamu walau pengaturan berubah sesudahnya. Tes: `TestQrPayNowBillKeepsTheQuotedRatesWhenSettingsChange`.

## Data demo

Seed (`apps/api/cmd/seed`, bukan bagian tugas ini) sebaiknya memuat: beberapa meja dengan QR, satu QR kedaluwarsa (`token_ttl_hours = 3` dengan `rotated_at` lampau), dan satu produk bertanda habis. Admin menampilkan ketiganya dari data itu.
