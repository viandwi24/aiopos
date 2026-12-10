# Review gelombang 7 (fnb.qr_order, sales.online_orders, billing, PKG-01 multi-outlet, mode latihan, perubahan kasir bersama)

Reviewer independen (tidak menulis kode). Cakupan: perubahan working tree yang belum di-commit untuk migrasi 0031-0034,
`internal/modules/{fnbqrorder,onlineorders}`, `internal/core/billing`, `core/stock/transfers.go`, `core/catalog/outlet_prices.go`,
`core/reports/outlets.go`, handler HTTP terkait, halaman publik `/pesan/[token]`, modul kasir `qr-order` dan `online`, mode latihan,
`LOCAL_DB_VERSION` 11 / `MODULE_DATA_VERSION`, `price-hooks.ts`, `engine.ts`, `repository.ts`. Modul gelombang 8 (0035-0038) diabaikan.
Tidak ada kode yang diubah dan tidak ada tes yang dijalankan; semua temuan dari membaca kode, spek, dan migrasi.

Tidak ada blocker. Isolasi antar usaha, kebijakan RLS pencarian, fungsi SECURITY DEFINER, tanda tangan webhook, idempotensi
faktur, dan buku transfer stok tahan serangan yang saya coba. Ada 4 major (ketersediaan halaman publik, harga outlet yang
terlewat, modul mati setelah 14 hari selama harga belum ditetapkan, pembayaran masuk ke faktur yang sudah dibatalkan) dan
beberapa minor.

## Ringkasan

| # | Tingkat | Ringkas |
|---|---|---|
| M1 | major | Batas laju halaman QR per alamat IP (60 baca/menit) habis oleh 4 tamu yang menunggu di Wi-Fi kafe yang sama |
| M2 | major | Menu dan harga pesanan QR memakai harga dasar varian, mengabaikan harga per outlet (PKG-01) |
| M3 | major | Selama Q8 (harga) belum diputuskan, semua modul mati 14 hari setelah dinyalakan dan tidak bisa dinyalakan lagi |
| M4 | major | Notifikasi bayar untuk faktur `void` dibuang diam-diam: uang masuk, tidak tercatat, tidak ada hak diberikan |
| m1 | minor | Middleware idempotensi menyentuh database sebelum pembatas laju di handler publik |
| m2 | minor | Tamu satu meja bisa menghabiskan 5 slot antrean selama 2 jam; batas antrean berpacu (cek lalu sisip) |
| m3 | minor | Dua tablet menekan Terima pada pesanan QR yang sama: dua tagihan terbuka, hanya ditandai tinjau |
| m4 | minor | Pembatas laju: kunci IPv6 per alamat penuh, bukan per /64; `ClientIP` salah konfigurasi menyatukan semua tamu |
| m5 | minor | Satu `provider_store_ref` bisa diklaim usaha mana pun lebih dulu (indeks unik global, tanpa bukti kepemilikan) |
| m6 | minor | Nomor struk ganda bila dua `saveExternalBill` jalan bersamaan (kunci dilepas antara `detachedCart` dan `saveNew`) |
| m7 | minor | Pendengar `onBillSaved` modul online terikat pada host pertama, bukan host saat ini |
| m8 | minor | Kelompok opsi wajib tanpa opsi aktif membuat setiap pesanan produk itu ditolak di halaman QR |
| m9 | minor | Batas pengguna aktif berpacu (tanpa kunci usaha); `FreePlanMaxOutlets` konfigurasi diam-diam diabaikan |
| m10 | minor | `inboundPrices` memakai harga baris terakhir bila satu varian muncul dua kali di pesanan masuk |
| m11 | minor | Teks bebas tamu tidak membuang karakter dua arah / lebar nol (spoofing nama di tagihan) |
| m12 | minor | Faktur terbuka tidak pernah kedaluwarsa; harga baru tidak berlaku untuk faktur lama |
| m13 | minor | `pos-training` tertinggal (hash PIN staf, katalog) sampai latihan berikutnya |

## Major

### M1. Batas laju QR per alamat IP tidak muat untuk satu kafe
- `apps/api/internal/http/fnb_qr_handlers.go:22-23` (`PublicQrReadLimit = 60`, `PublicQrSubmitLimit = 10` per alamat per menit),
  `apps/web/src/routes/(public)/pesan/[token]/+page.svelte:163` (`setInterval(refresh, 4000)` = 15 GET status per menit per tamu).
- Skenario: tamu hampir selalu memakai Wi-Fi kafe, jadi semua tamu satu outlet berbagi satu alamat keluar (NAT). Empat tamu yang
  sedang menunggu "diterima" sudah menghabiskan 60 pembacaan/menit; tamu kelima gagal memuat menu (429), dan status tamu lain
  berhenti diperbarui (`refresh` menelan kegagalan dan terus menembak tiap 4 detik sehingga jendela tetap penuh). Batas kirim
  10 pesanan/menit juga dipakai bersama. Hasilnya fitur mati tepat saat ramai.
- Perbaikan: batas baca dihitung per token (meja) dan jauh lebih longgar per IP (misalnya 600), atau polling status
  dengan jeda yang mengikuti `Retry-After` dan naik (4 s, 8 s, 15 s) dan berhenti setelah 10 menit. Batas kirim per IP
  dinaikkan atau diganti per meja (sudah ada, 30/menit). Tambahkan tes: 8 klien dengan IP sama memuat menu dan polling 1 menit.

### M2. Pesanan QR mengabaikan harga per outlet
- `apps/api/queries/fnbqrorder/qr.sql` (`MenuVariants` baris 34-38 dan `VariantsForOrder` baris 56-62 membaca `v.price`),
  `apps/api/internal/modules/fnbqrorder/pricing.go:99` (`UnitPrice: v.Price`); bandingkan `core/catalog/sync.go` (`encodeProducts` memakai
  `variant_outlet_prices` untuk outlet perangkat) dan `queries/catalog/outlet_prices.sql`.
- Skenario: harga kopi Rp25.000 di katalog, Rp30.000 di Outlet B lewat harga per outlet. Meja Outlet B memindai QR: menu dan
  `subtotal` memakai Rp25.000, harga itu dibekukan ke `fnb_qr_order_lines.unit_price`, lalu `toBillLine` di kasir menyimpannya
  sebagai tagihan terbuka dengan harga itu. Kasir yang menambah menu yang sama lewat layar sendiri memakai Rp30.000. Selisih
  tidak ditandai server (server tidak membandingkan harga baris dengan katalog) sehingga pendapatan outlet itu kurang diam-diam.
  Spek `fnb-qr-order.md` tidak menyebut harga per outlet.
- Perbaikan: `VariantsForOrder` dan `MenuVariants` left join `variant_outlet_prices` pada `outlet_id` meja (`coalesce(o.price, v.price)`),
  dengan tes dua outlet berharga beda. Harga kanal online (MOD-06) bukan masalah di sini karena kanal dipilih kasir.

### M3. Tanpa harga, semua modul mati setelah 14 hari dan tidak bisa dinyalakan lagi
- `apps/api/internal/core/billing/trial.go:21,58` (`moduleTrialDays` memberi 14 hari bila tidak ada baris harga; `Activate` mengembalikan
  `ErrModulePriceNotSet` bila `TrialUsed`), `apps/api/internal/core/platform/modules.go:Enable` (penyalaan pertama = `status trial`).
  Spek `billing.md` aturan 1 dan 5 memang menulis ini, jadi ini bukan penyimpangan dari spek tetapi akibat keputusan yang belum diambil.
- Skenario: Q8 belum dijawab, tabel `billing_module_prices` kosong. Pemilik pilot menyalakan Meja, Dapur, QR pada hari 1. Hari 15
  `ActiveModuleKeys` tidak lagi memuatnya, tablet mematikan slotnya, `enable` menjawab 409 `module_price_not_set`, dan tombol bayar
  mati ("Harga belum ditetapkan"). Penjualan inti tetap jalan, tetapi fitur yang sudah dipakai restoran hilang tanpa jalan keluar.
- Perbaikan: sebelum rilis, putuskan Q8 atau isi `billing_module_prices.trial_days` sangat panjang untuk modul tanpa harga; atau
  tambahkan saklar penegakan (misalnya `BILLING_ENFORCE_MODULES`, mati bawaan) sehingga masa coba tidak berakhir selama harga null.
  Tambahkan tes migrasi/rilis yang menyalakan modul tanpa harga lalu memajukan jam 15 hari.

### M4. Pembayaran untuk faktur `void` hilang tanpa catatan
- `apps/api/internal/core/billing/webhook.go:65-67` (`if inv.Status != api.InvoiceIssued { return nil }`),
  `invoices.go:VoidInvoice` (pemilik membatalkan faktur terbuka; penyedia tidak diberi tahu).
- Skenario: pemilik membuka faktur, membayar lewat tautan penyedia, tetapi sebelumnya (atau di tab lain) menekan "Batalkan".
  Notifikasi bayar sah masuk (tanda tangan benar, jumlah benar), jawabannya 200, dan tidak ada baris `billing_invoice_payments`,
  tidak ada hak, tidak ada log. Uang pelanggan diterima penyedia tanpa jejak di sistem. Hal yang sama untuk jumlah tidak cocok:
  hanya 422, tanpa catatan.
- Perbaikan: simpan setiap notifikasi bayar yang sahih (misalnya `billing_unmatched_payments`, append-only) dan audit
  `billing.payment_on_void_invoice`; atau tolak `void` untuk faktur yang penyedianya mendukung status, dan panggil pembatalan di penyedia.
  Wajib selesai sebelum penyedia nyata menggantikan mock (saat ini mock tidak menggerakkan uang).

## Minor

### m1. Idempotensi menyentuh database sebelum pembatas laju publik
- `apps/api/internal/http/server.go:259` (`httpx.Idempotency` berada di luar handler), `platform/httpx/idempotency.go:104-105` (`Store.Begin`),
  `fnb_qr_handlers.go:204` (pembatas laju ada di dalam handler).
- Skenario: POST ke `/v1/public/qr/x/orders` dengan `Idempotency-Key` UUID baru tiap permintaan menulis dan menghapus satu baris
  idempotensi sebelum pembatas laju atau pemeriksaan token jalan (respon `no-store` tidak disimpan tetapi `Begin` + `Release` tetap
  berjalan). Pola yang sama berlaku untuk webhook dan rute publik lama. Pembatas laju handler tidak melindungi dari beban ini.
- Perbaikan: lewati middleware idempotensi untuk rute `public` (atau terapkan pembatas laju per IP sebelum `Begin`).

### m2. Antrean per meja bisa diduduki satu tamu; pemeriksaannya berpacu
- `apps/api/internal/modules/fnbqrorder/service.go:259-268` (hitung `pending` lalu sisip tanpa kunci), `api` (`MaxPendingPerTable = 5`, `PendingWindow = 2h`).
- Skenario: satu tamu iseng mengirim 5 pesanan (di bawah 10/menit) dan meja itu terkunci selama 2 jam atau sampai kasir menolak satu per satu.
  Dua permintaan paralel pada READ COMMITTED sama-sama melihat 4 lalu menyisip, sehingga batas 5 bisa terlewati sedikit (dibatasi 30/menit per meja).
- Perbaikan: `select ... for update` pada `fnb_qr_tables` (atau advisory lock per meja) sebelum hitung; tombol kasir "Tolak semua dari meja ini";
  pertimbangkan batas per perangkat (cookie acak di sessionStorage) di samping batas per meja.

### m3. Terima ganda di dua tablet menghasilkan dua tagihan
- `apps/api/internal/modules/fnbqrorder/sync.go:226-228` (`ReviewDoubleAccept`), `apps/pos/src/lib/modules/qr-order/logic.ts:acceptBill`.
- Skenario: dua kasir menekan Terima pada pesanan yang sama hampir bersamaan. Kedua tablet sudah mengirim `order.save_open` sehingga dua tagihan
  dengan isi sama ada di server; keputusan kedua hanya ditandai "perlu ditinjau". Dapur dapat menyiapkan dua kali. Spek (aturan 8) memang
  menerima ini; saya catat agar pemilik sadar dan layar tinjauan menautkan kedua tagihan agar yang kedua mudah dibatalkan.
- Perbaikan opsional: tablet yang kalah mengirim `order.void` untuk tagihannya sendiri bila `qr_order_double_accept` kembali sebagai jawaban.

### m4. Kunci pembatas laju dan konfigurasi IP
- `apps/api/internal/http/fnb_qr_handlers.go:204,166`, `platform/httpx/clientip.go`. Kunci IPv6 memakai alamat penuh: satu penyerang dengan blok /64 melewati
  batas per IP tanpa batas. `ProxyHops` atau `ClientIPHeader` yang salah mengatur membuat semua tamu terlihat sebagai satu alamat (ulangi M1 menjadi global).
- Perbaikan: potong IPv6 ke /64 sebelum menjadi kunci; tambahkan pemeriksaan startup/readyz yang memperingatkan bila `ProxyHops=0` di lingkungan produksi di belakang proxy.

### m5. Klaim toko penyedia tidak diverifikasi
- `db/migrations/0032_online_orders.sql:29` (`online_channels_store` unik global), `internal/modules/onlineorders/service.go` (pembuatan kanal).
- Skenario: usaha A mengisi `provider_store_ref` milik toko usaha B sebelum B. Pesanan nyata toko B (dengan nama pelanggan dan catatan) akan masuk
  ke kotak masuk A; pembuatan oleh B ditolak dengan galat unik yang juga membocorkan bahwa referensi itu sudah dipakai. Aman selama hanya mock, tetapi sebelum penyedia nyata
  harus ada bukti kepemilikan (kode tautan dari penyedia).
- Perbaikan: catat di spek sebagai syarat rilis penyedia nyata; jangan mengembalikan galat yang membedakan "sudah dipakai usaha lain".

### m6. Nomor struk ganda pada `saveExternalBill` bersamaan
- `apps/pos/src/lib/cashier/engine-bills.ts:477`, `repository.ts:234` (`detachedCart` memegang `LOCK_NAME`, `saveNew` memegang `PAY_LOCK`).
- Skenario: dua kali Terima berturut-turut (pesanan QR berbeda) sebelum yang pertama selesai: keduanya menghitung `highest + 1` yang sama dari tabel `orders`
  karena nomor baru ditulis di kunci lain. Server menyimpan yang kedua dengan akhiran dan bendera `number_conflict` (complete/openbill), tetapi struk lokal
  tampil ganda. Tidak ada tes untuk `saveExternalBill`.
- Perbaikan: tulis nomor dan baris di bawah satu kunci (pakai `PAY_LOCK` + `LOCK_NAME` bersarang di `saveNew` untuk bill luar), atau serialkan `accept` di `qrOrderUi`. Tambahkan tes dua `accept` paralel.

### m7. `onBillSaved` terikat pada host pertama
- `apps/pos/src/lib/modules/online/state.svelte.ts:75` (`this.#unsubscribe ??= onBillSaved((id) => this.saved(host, id))`).
- Skenario: host kasir diganti (tab kehilangan kunci lalu membuka `openCashier` baru yang membuat objek store baru, atau mode latihan). Pendengar terus
  menulis ke host lama. Saat ini selamat karena store lama masih terbuka pada IndexedDB yang sama dan kanal tidak disalin ke latihan (draf latihan kosong sehingga
  `saved` kembali lebih awal), tetapi bergantung pada kebetulan. Bila hari ini kanal ikut disalin ke latihan, tag `online.orders.tag` untuk pesanan latihan akan masuk ke outbox asli.
- Perbaikan: baca `getModuleHost()` pada saat peristiwa, bukan menangkap `host`.

### m8. Kelompok opsi wajib tanpa opsi aktif
- `apps/api/internal/modules/fnbqrorder/pricing.go:92-96` (semua kelompok produk dari `GroupsOfProducts` dicek min/max), `service.go:loadMenu` (kelompok tanpa opsi disembunyikan dari menu).
- Skenario: kelompok "Level pedas" `min_select = 1` yang semua opsinya diarsipkan: menu tidak menampilkannya, tetapi setiap pesanan produk itu ditolak `invalid_choice` ("harus 1 sampai 1").
- Perbaikan: abaikan kelompok tanpa opsi aktif di `priceLines` (atau sembunyikan produknya dari menu).

### m9. Batas pengguna berpacu; nilai konfigurasi lama diabaikan
- `apps/api/internal/core/staff/staff.go:177,265` (`userRoom` tanpa kunci usaha: dua `Create` paralel sama-sama melihat 1 dari 2 dan keduanya lolos),
  `core/tenancy/tenancy.go:outletRoom` (jika `plans != nil`, `FreePlanMaxOutlets` konfigurasi tidak dipakai lagi; batas kini `billing_plans.max_outlets` = 1).
- Perbaikan: ambil `for update` pada baris `businesses` seperti batas outlet; dokumentasikan bahwa env `FREE_PLAN_MAX_OUTLETS` tidak berlaku lagi (atau seed `billing_plans` dari nilai itu).

### m10. Dua baris pesanan masuk dengan varian yang sama
- `apps/pos/src/lib/modules/online/logic.ts:inboundPrices`. Peta `variant_id -> unit_price` ditimpa oleh baris terakhir; bila penyedia mengirim dua baris untuk varian yang sama dengan harga berbeda, tagihan kasir menjumlah dengan harga yang salah untuk baris pertama (total tidak sama dengan `total` penyedia).
- Perbaikan: tolak penerimaan (`checkAccept`) bila satu `variant_id` muncul dengan dua harga, atau tandai tinjau.

### m11. Karakter dua arah dan lebar nol dalam teks tamu
- `apps/api/internal/modules/fnbqrorder/service.go:63-74` (`clean` membuang karakter kontrol, bukan U+200B-U+200F, U+202A-U+202E, U+2066-U+2069). ESC/POS aman karena ESC (0x1B) dan GS (0x1D) dibuang.
- Skenario: nama tamu dengan karakter RLO membalik tampilan label tagihan di kasir ("Meja 3 · ..."). Tidak menjalankan skrip (Svelte meloloskan teks; saya tidak menemukan `{@html}` di web maupun pos).
- Perbaikan: buang kategori Unicode `Cf` di `clean`.

### m12. Faktur terbuka tidak kedaluwarsa
- `apps/api/internal/core/billing/invoices.go:checkout` mengembalikan faktur terbuka lama berapa pun umurnya, dengan harga lama. Setelah harga naik, pemilik masih membayar harga lama selama faktur itu belum dibatalkan, dan `outlets` pada faktur tidak diperbarui bila jumlah outlet bertambah.
- Perbaikan: kedaluwarsa faktur (misalnya 7 hari) atau cocokkan harga dan jumlah outlet saat mengembalikan faktur terbuka. Panggilan `CreateInvoice` penyedia juga berjalan di dalam transaksi database yang terbuka; sebaiknya di luar kunci.

### m13. Sisa database latihan
- `apps/pos/src/lib/cashier/training.ts:127` (dihapus hanya pada latihan berikutnya, sesuai spek aturan 7). Isinya salinan staf (hash PIN) dan katalog tetap ada di perangkat setelah tab ditutup; tidak dibersihkan saat pencabutan perangkat atau logout. Data yang sama sudah ada di `pos-local`, jadi bukan kebocoran baru.
- Perbaikan opsional: panggil `deleteIndexedDbStore(TRAINING_DB_NAME)` saat kasir asli dibuka dan saat `deviceRevoked`.

## Diperiksa dan baik

Mode QR (publik, tanpa kredensial):
- Token 16 byte acak dari `crypto/rand`, 22 karakter base64url, diperiksa format dulu sebelum menyentuh database (`service.go:tokenPattern`); 128 bit tidak bisa ditebak, tidak ada pembeda waktu yang bisa dipakai.
- Kebijakan `qr_token_lookup` (0031) hanya SELECT, hanya aktif bila `app.qr_token` diset, yang hanya dilakukan `tenant.LookupTx` (`set_config(..., true)` transaksi-lokal); `FindTableByToken` hanya mengambil `business_id, table_id`; indeks unik global `token` benar; tes isolasi `lookupPolicies` sudah memuatnya.
- Setelah pencarian, semua kerja berjalan dalam `tenant.Tx` memakai `business_id` dari baris token, bukan dari masukan. Modul mati atau meja diarsip terlihat sama seperti token tidak dikenal (`ErrNotFound`), tidak ada kebocoran nama usaha.
- Harga: `qrOrderIn` tidak memiliki kolom harga; `priceLines` membaca varian, kelompok, dan opsi dari katalog usaha itu dengan `business_id`; varian/produk diarsip (`Gone`), opsi/kelompok diarsip, varian usaha lain, opsi milik produk lain, opsi ganda, dan min/max kelompok semuanya ditolak. Penjumlahan lewat `salesapi.LineTotals` -> `sales/money` (aturan keras 2), batas `maxSubtotal`, batas baris/kuantitas/modifier/teks, `MaxBytesReader` 64 KiB, `Content-Type` harus `application/json` (CSRF).
- Kirim ulang dengan id sama = pesanan sama; id milik meja lain 404 `ErrOrderNotFound`; id usaha lain ditolak (`n == 0`) tanpa membocorkan isi. Keputusan memakai `LockQrOrder ... for update`; terima/tolak ganda berikutnya tidak mengubah apa pun, `change_log archive` ditulis di akhir transaksi.
- Resolve: izin, anggota aktif di outlet perangkat, pesanan dan tagihan harus di outlet perangkat; modul mati ditolak.
- Teks tamu: karakter kontrol dibuang, `\n` menjadi spasi, panjang dicek dalam rune, dan kolom DB punya CHECK sama. Tampilan kasir dan halaman memakai interpolasi Svelte biasa.
- Header halaman: `noindex`, `no-store`, `no-referrer` untuk `/pesan/<token>`; panggilan API `credentials: "omit"`, `referrerPolicy: "no-referrer"`.

Pesanan online (MOD-06):
- Webhook: HMAC-SHA256 atas `t.body` dengan `hmac.Equal`, toleransi 5 menit, rahasia kosong ditolak, kegagalan tanda tangan tidak meninggalkan apa pun, `unique (business_id, provider_code, provider_event_id)` membuat ulang kiriman aman. Mock ditolak di produksi oleh `config.Load` dan rahasia bawaan dev ditolak di luar dev.
- `online_channel_lookup`: `security definer`, `search_path = pg_catalog, public`, nama tabel berkualifikasi, kebijakan hanya untuk pemilik tabel dan hanya selama fungsi, mengembalikan tiga kolom untuk satu pasangan penyedia/toko; hak `execute` dicabut dari public dan diberikan ke `pos_app`. Bocor paling jauh `business_id`/`outlet_id` untuk referensi toko yang diketahui.
- Komisi: `(total - refunded_total) * bp + 5000) / 10000` bilangan bulat setengah naik per pesanan; `commission_bp` disalin saat tag sehingga laporan lama tidak berubah; tidak keluar ke perangkat.
- Harga kanal: `channelPriceOf` hanya menjawab bila kartu punya draf kanal; nilai berasal dari tabel harga kanal (diedit admin) atau harga baris pesanan masuk bertanda tangan. Tidak ada jalur lain yang menaikkan atau menurunkan harga. `repriceLines` mengubah hanya `unit_price` baris aktif yang belum tersimpan dan mengembalikan ke harga katalog (harga outlet) saat kanal dilepas.
- Tag dan keputusan: izin, anggota aktif, modul menyala, outlet dan status pesanan dicek, `LockInbound ... for update`, hasil keputusan ganda `NeedsReview`.

Billing:
- Webhook: tanda tangan, lalu `billing_invoice_business` (definer, kebijakan pemilik tabel saja, `search_path` dikunci, hanya mengembalikan satu `business_id`), kunci faktur `for update`, ulangan tidak mengubah apa pun, jumlah harus sama persis (`ErrAmountMismatch`), pembayaran + faktur + hak dalam satu transaksi, `unique (provider, provider_event_id)` dan `unique (business_id, invoice_id)`. Hak plan/modul bertambah satu bulan dari yang lebih akhir antara sekarang dan akhir periode; pembayaran ganda tidak menggandakan hak.
- Faktur: trigger `billing_invoices_guard` mencegah hapus dan ubah selain `issued` -> `paid`/`void` sekali; indeks unik `billing_invoices_one_open` + penanganan balapan; jumlah dibatasi `maxAmount`.
- Katalog harga: `billing_plans` dan `billing_module_prices` hanya SELECT untuk `pos_app` (`revoke`), terdaftar di `exempt` tes isolasi; tidak ada harga di migrasi.
- Batas tidak menghalangi penjualan: hanya `CreateOutlet`/`RestoreOutlet`, `Create`/aktifkan staf, `CreatePairingCode`/`register`/`Enroll` (perangkat), dan tampilan laporan yang memeriksa. Perangkat, staf, dan outlet yang sudah ada tidak disentuh; tidak ada pemeriksaan di jalur sinkron/penjualan. Ekspor laporan memakai `historyExempt`. Pada batas habis (`StateLapsed`) paket kembali Gratis tanpa mengunci data.
- Usaha lama: tanpa baris langganan, `businesses.plan = grow` dihitung `StateUnmetered` (tanpa batas, tidak bisa ditagih), `free` tetap Gratis.
- Coba ulang: sekali per usaha lewat `trial_used`/`paid_until`; modul: nyala-mati-nyala saat masa coba masih berjalan mempertahankan tanggal akhir yang sama; setelah masa coba, `enable` diperiksa gerbang (lihat M3); tidak ada jalur menghapus baris `business_modules`. Simulator hanya dengan `BILLING_PROVIDER=mock` yang ditolak di produksi. `billing.manage` hanya pemilik.

PKG-01 multi-outlet:
- Transfer: `GetTransferForUpdate` menserialkan kirim/terima per dokumen; id gerakan diturunkan (`transfer-out` dari transfer+varian, `transfer-in` dari penerimaan+varian) dan `stock_movements_source_line` menolak kedua kali; `ReceiveLine` memakai `received_qty + qty <= qty` dalam satu UPDATE sehingga tidak bisa melebihi yang dikirim; penerimaan idempoten lewat `receipt_id` (milik transfer lain ditolak); `received` mutlak setelah penutupan. Buku tidak diubah, hanya `received_qty` dokumen yang bertambah. Cakupan outlet: kirim/ubah/batal butuh outlet asal, terima butuh tujuan, di luar keduanya 404; cakupan kosong (`[]`) tidak diperlakukan sebagai "semua".
- Id lintas usaha: `trackedVariant`, `OutletIsActive`, FK komposit semuanya `business_id`; `InsertTransfer` yang bentrok id usaha lain menjawab `transfer_id_taken`.
- Harga outlet: `variant_outlet_prices` (RLS, FK komposit), `encodeProducts` hanya membaca baris `d.OutletID` perangkat; `change_log` perubahan harga memuat outlet sehingga perangkat outlet lain tidak menariknya; atur/hapus harga mengecek cakupan staf (403) dan outlet aktif (404). Menghapus override dicatat audit.
- Laporan perbandingan: `Scope.Filter` memotong outlet; laba hanya untuk `report.view_profit`; baris dijumlahkan dari laporan yang sama sehingga tidak ada matematika baru.

Mode latihan:
- Daftar salin adalah daftar izin; token perangkat, kursor, kunci, hitungan PIN, keranjang, tabel transaksi tidak disalin; mesin latihan dibuat tanpa runner, tanpa `hooks`, dengan `NoPrintService` (cetak, laci, salin, cetak ulang semuanya kosong) dan `printer: () => undefined`; `kick` kosong; host modul diganti lalu dikembalikan di `end()`; `touch` tidak menggeser idle kasir asli; database lawan `pos-training` dihapus saat mulai, saat akhir, dan saat gagal. `registerSaleHook` dan hook harga masuk ke batch tulis mesin latihan (outbox latihan). Penghapusan hanya terhadap `pos-training`.
- Penerimaan pesanan QR/tinjau di latihan memakai host latihan (`$derived(getModuleHost())`), tabel pesanan QR dan kanal online tidak disalin sehingga daftar kosong dan tidak ada yang sampai ke server.

Perubahan bersama kasir:
- `LOCAL_DB_VERSION` 11 hanya menambah tabel (`indexeddb.ts` tidak menghapus). `MODULE_DATA_VERSION` + `META_DATA_VERSION` memperbaiki temuan M2 gelombang 6: tablet lama meminta snapshot sekali (`rebootstrap`), tablet baru menandai versi tanpa mengunduh dua kali; kegagalan baca tidak menghentikan sinkron.
- `applyModuleChange` menangani `business_module` dan entitas modul, baris cacat dilewati; entitas tak dikenal "unknown" diteruskan.
- Komentar versi di `store.ts` berhenti di "10 had no QR orders" padahal nilainya 11 (tidak berbahaya, tetapi perbarui agar tidak membingungkan).

## Catatan tes dan spek
- Tidak ada tes untuk `saveExternalBill`/`detachedCart` (m6) dan tidak ada tes beban untuk batas laju bersama (M1); tes M2 (dua outlet berharga beda pada QR) belum ada.
- Spek `fnb-qr-order.md` dan `sales-online-orders.md` perlu satu baris tentang harga per outlet (M2) dan tentang syarat bukti kepemilikan toko (m5).

## Status perbaikan (modul pesan QR, fnb.qr_order)

| Butir | Status | Perubahan |
|---|---|---|
| M1 | selesai | Batas per alamat dilonggarkan (baca 900, kirim 60 per menit); batas baca per meja/token 300 per menit ditambah (`fnb_qr_handlers.go`). Halaman tamu: polling status 4, 8, 15, 30 detik, mengikuti `Retry-After`, memberi tahu "pembaruan lambat", berhenti setelah 10 menit dengan tombol Perbarui (`lib/qr-order/view.ts:nextPollDelay`, `+page.svelte`). Tes: `TestQrSharedWifiIsNotAFlood` (8 tamu satu alamat memuat menu dan polling 15 kali; satu meja yang dihajar kena 429 dengan `Retry-After`, meja lain tetap 200), `nextPollDelay` di `cart.test.ts`. |
| M2 | selesai | `MenuVariants` dan `VariantsForOrder` left join `variant_outlet_prices` pada outlet meja (`coalesce`); `priceLines` dan `loadMenu` menerima outlet. Spek menyebut harga per outlet. Tes: `TestQrUsesTheOutletPrice`. |
| m1 | selesai | Middleware idempotensi dilewati untuk `/v1/public/` (`server.go:skipPublic`), sehingga batas laju handler jalan sebelum ada tulis database. |
| m2 | selesai | `LockQrTable` (`select ... for update` pada `fnb_qr_tables`) sebelum menghitung antrean; batas per alamat per meja (3 kiriman per 10 menit) mencegah satu tamu memenuhi antrean. Tes: `TestQrPendingCapHoldsUnderParallelSubmits` (14 kiriman paralel, tepat 5 berhasil). Tombol "Tolak semua dari meja ini" belum dibuat. |
| m3 | tidak diubah | Sesuai spek aturan 8; tablet yang kalah belum membatalkan tagihannya sendiri. |
| m6 | selesai | `saveExternalBill` diserialkan lewat antrean dalam halaman (kunci bersarang tidak bisa dipakai: fallback `inPageLocks` satu antrean untuk semua nama, akan menemui jalan buntu); kasir berjalan satu tab per perangkat. Tes di `engine-bills.test.ts`: dua Terima bersamaan mendapat nomor struk berbeda, mutasi tambahan menyusul `order.save_open`, tanpa label atau baris tidak menyimpan apa pun. |
| m8 | selesai | `priceLines` mengabaikan grup tanpa opsi aktif. Tes: `TestQrRequiredGroupWithoutOptionsDoesNotBlock`. |
| m11 | selesai | `clean` membuang kategori Unicode `Cf` (lebar nol, penimpa arah). Tes: `TestQrGuestTextLosesInvisibleCharacters`. |
| m4, m5, m7, m9, m10 | di luar modul QR | Tidak disentuh. |

## Status perbaikan (billing)

| Butir | Status | Perubahan |
|---|---|---|
| M3 | selesai | Saklar `BILLING_ENFORCE` (bawaan mati, `config.BillingEnforce`, `billing.Options.Enforce`, `platform.ActivationGate.Enforced`). Mati: `Check` dan `CheckReportFrom` tidak menolak, `Activate` tidak menolak (tanpa `module_payment_required` atau `module_price_not_set`), `ActiveKeys`, tampilan modul, dan pembaca sinkron tablet mengabaikan tanggal akhir (modul tetap menyala, tablet tanpa tanggal akhir), spanduk dan pemakaian tetap tampil, `GET /v1/billing` memuat `enforced`. Menyala: perilaku lama. Spek `billing.md`, asumsi di `PROJECT.md`. Tes: `TestWithoutEnforcementTrialsAndLimitsOnlyInform` (mati), tes lama berjalan dengan penegakan menyala. |
| M4 | selesai | Tabel `billing_unmatched_payments` (migrasi 0033, RLS, append-only, unik per event penyedia). Notifikasi sahih untuk faktur `void`, faktur `paid` oleh event lain, atau jumlah beda disimpan dengan audit `billing.payment_unmatched`; jumlah beda tetap 422. Muncul di `GET /v1/billing` (`unmatched_payments`) dan di Langganan. Event yang sama berulang tidak menambah baris. Tes: `TestUnmatchedPaymentsAreKeptNotDropped`. |
| m (batas pengguna balapan) | selesai | `Check` pengguna dan perangkat mengunci baris `businesses` (`LockBusiness`) sebelum menghitung. |
| m (`FREE_PLAN_MAX_OUTLETS`) | didokumentasikan | Hanya cadangan bila billing tidak dipasang; tertulis di spek dan PROJECT.md. |
| m (faktur terbuka tak kedaluwarsa) | selesai | `checkout` membatalkan faktur terbuka yang lebih tua dari 14 hari atau berjumlah beda dan menerbitkan yang baru (audit `billing.invoice_expired`); pembayaran yang masih datang untuk yang lama disimpan sebagai tak cocok. Tes: `TestStaleOpenInvoiceIsReplaced`. |

Env baru: `BILLING_ENFORCE` (bool, bawaan false). Yang sudah ada: `BILLING_PROVIDER`, `BILLING_MOCK_WEBHOOK_SECRET`, `FREE_PLAN_MAX_OUTLETS` (cadangan).

## Status perbaikan (pesanan online)

| Butir | Status | Perubahan |
|---|---|---|
| m5 klaim toko | selesai | Indeks unik global `online_channels_store` diganti indeks biasa (migrasi 0032 belum dirilis, diedit di tempat). `store_ref` kini hanya klaim; bukti kepemilikan adalah kode sambung `HMAC(rahasia webhook, "connect:<channel_id>:<store_ref>")` yang hanya bisa kami terbitkan, tampil ke admin (`provider_connect_code`, bukan ke perangkat) dan wajib ada di badan webhook bertanda tangan. `online_channel_lookup` mengembalikan semua pengklaim aktif, layanan memilih yang kodenya cocok (waktu tetap). Tanpa kode, kode salah, atau penyedia tanpa `ConnectCoder`: 404 `unknown_store` yang sama dengan toko tak dikenal; klaim ganda tidak lagi ditolak dengan galat yang membocorkan. Spek mencatat bukti kepemilikan penyedia nyata sebagai syarat rilis. Tes: `TestStoreClaimNeedsTheConnectCode`. |
| m7 host `onBillSaved` | selesai | Pendengar mengambil `getModuleHost()` saat dipanggil, bukan host yang menyalakannya, sehingga mengikuti pergantian host mode latihan. |
| m10 varian ganda | selesai | `checkAccept` menolak penerimaan (`ambiguous_price`, pesan "tolak dan minta pesan ulang") bila satu varian muncul dengan harga berbeda; harga sama boleh. Tes di `online.test.ts`. |
| refund hari tutup | didokumentasikan | Batas v1 di spek (laporan kanal memakai `refunded_total` pesanan yang ditutup dalam rentang). |
