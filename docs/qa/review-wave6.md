# Review gelombang 6 (fnb.tables, fnb.kitchen, fnb.recipes, loyalty.promo, persiapan pilot)

Reviewer independen (tidak menulis kode). Cakupan: perubahan working tree yang belum di-commit (migrasi 0027-0030,
`internal/modules/{fnbtables,kitchen,recipes,loyalty}`, `core/sales/api/discount_verify.go`, `core/sales/discounts.go`,
vektor loyalty, modul kasir, `sale-hooks.ts`, `module-host`, `store.ts`, `sync/apply.ts`, header keamanan, `/metrics`).
Tidak ada kode yang diubah. Tidak ada blocker. Ada 3 major dan beberapa minor.

## Ringkasan

| # | Tingkat | Ringkas |
|---|---|---|
| M1 | major | Kasir bisa mengetik alasan `modul:...` pada diskon manual dan melewati PIN supervisor di perangkat |
| M2 | major | Tablet yang sudah dipasang sebelum rilis ini tidak diunduh ulang (rebootstrap): modul, meja, dapur, loyalti tidak muncul |
| M3 | major | Label `method` pada metrik HTTP dikendalikan penyerang: kardinalitas tak terbatas, memori naik |
| m1 | minor | Jadwal promo bertumpu pada jam perangkat tanpa batas; `members_only` lolos dengan `customer_id` tak dikenal |
| m2 | minor | Mutasi dapur tidak dibatasi per outlet (kasir outlet A bisa mengubah tiket outlet B) |
| m3 | minor | `fnb.tables.set` mengabaikan status aktif dan `outlet_ok` anggota |
| m4 | minor | `loyalty.redeem` berdiri sendiri: memotong poin tanpa memeriksa pesanan, tanpa membandingkan poin dengan yang sudah tercatat |
| m5 | minor | `Adjust` poin tidak idempoten terhadap pengiriman ulang |
| m6 | minor | `MaxQty` 1e12 tidak mencegah overflow `sum(qty*cost_per_k)` (HPP) dan `consumption` |
| m7 | minor | Urutan kunci bahan baku antar event tidak seragam (kemungkinan deadlock, sembuh sendiri) |
| m8 | minor | Event refund yang datang sebelum earn (modul mati, dead letter) mengakibatkan poin pesanan yang sudah direfund tetap tercatat |
| m9 | minor | Kasir inti mengimpor berkas modul secara statis (bertentangan dengan komentar `module-host`) |
| m10 | minor | Spec loyalti melebih-lebihkan: tanda `discount_unapproved` pada penukaran ganda hanya bila di atas batas pemberi |

## Major

### M1. Awalan `modul:` yang diketik kasir menghapus PIN supervisor di perangkat
- `apps/pos/src/lib/cashier/engine-supervisor.ts:153` (`within = isModuleDiscount(input.reason) || ...`),
  `apps/pos/src/lib/cashier/discounts.ts:85` (`uncovered` melewati diskon `modul:`),
  `discounts.ts:15` (`isModuleDiscount` hanya mengecek `startsWith("modul:")`).
- Skenario: `applyDiscount(target, input)` dipakai juga oleh lembar diskon manual (`routes/kasir/+page.svelte:351`, alasan
  diketik bebas). Kasir dengan `discount_limit_bp = 0` (bawaan semua peran, migrasi 0001) mengetik alasan `modul:x`, memberi
  diskon 100%, dan tidak ada PIN yang diminta, tidak di lembar diskon dan tidak di `uncovered` saat bayar. Server memang
  tidak membebaskannya (verifikator tidak terdaftar atau menjawab false), tetapi hasilnya hanya tanda
  `discount_unapproved` setelah barang keluar. Kontrol yang tadinya mencegah (PIN di kasir) turun menjadi kontrol yang
  mendeteksi, dan dibuka oleh sebuah string bebas.
- Perbaikan: jangan menurunkan "diskon modul" dari teks alasan. Beri `host.discount.apply` (jalur modul) parameter
  eksplisit (misalnya `{ module: true }`) yang hanya bisa dipanggil lewat `ModuleHost`, dan buat jalur diskon manual
  menolak (atau menghapus) alasan berawalan `modul:` (`checkDiscount` mengembalikan masalah baru `reserved_reason`).
  `uncovered` sebaiknya hanya memberi pengecualian pada diskon yang memang dibuat jalur modul (tanda di `CartDiscount`,
  bukan awalan alasan). Tambahkan tes: diskon manual dengan alasan `modul:x` di atas batas tetap meminta PIN.

### M2. Perangkat lama tidak mengunduh ulang snapshot setelah `LOCAL_DB_VERSION` 6 menjadi 9
- `apps/pos/src/lib/cashier/store.ts:18-20`, `apps/pos/src/lib/sync/runner.ts:105-118` (`prepare` hanya rebootstrap untuk
  pengaturan usaha), `packages/sync/src/indexeddb.ts:60-72` (upgrade hanya menambah store, benar dan tidak menghapus data).
- Skenario: tablet yang sudah dipasang (kursor pull ada) naik ke rilis ini. Store baru (`modules`, tabel meja, tiket,
  program/promo/saldo) dibuat kosong, tetapi `pull` hanya membawa perubahan setelah kursor. Baris `business_module`
  untuk modul yang sudah dinyalakan, `loyalty_program`, `loyalty_promo`, dan `fnb_table` yang sudah ada tidak ikut
  perubahan baru sampai pemilik menyentuh modul atau data itu. Akibatnya slot modul tidak pernah muncul di tablet lama
  (`syncRegistry` membaca tabel kosong), padahal server mengatakan modul menyala. Tidak ada data hilang, tetapi fitur
  tampak mati tanpa pesan.
- Perbaikan: saat membuka store dengan versi lebih lama (atau lewat meta `sync.modules_rebootstrap` seperti
  `META_SETTINGS_REBOOTSTRAP`), panggil `engine.rebootstrap()` sekali. `rebootstrap` sudah menyimpan kursor lama
  sehingga perubahan outbox tidak hilang. Tambahkan tes runner: kursor ada + tabel `modules` kosong menghasilkan
  rebootstrap tepat sekali.

### M3. Kardinalitas metrik tak terbatas lewat metode HTTP sembarang
- `apps/api/internal/platform/httpx/metrics.go:22` (`requests.Inc(route, r.Method, ...)`), `platform/metrics/metrics.go:111`
  (`family.get` membuat seri baru tanpa batas).
- Skenario: `route` dibatasi pola mux, tetapi `r.Method` diambil mentah dan server `net/http` menerima metode token apa
  pun. Satu klien tanpa autentikasi mengirim `AAAA1 /x`, `AAAA2 /x`, ... Tiap kombinasi menjadi seri tetap di memori
  proses sampai restart, dan `/metrics` ikut membengkak (scrape lambat, Prometheus menolak). Komentar di berkas itu
  berjanji "ids and tokens cannot become label values", tetapi metode adalah masukan penyerang.
- Perbaikan: petakan metode ke himpunan tertutup (`GET POST PUT PATCH DELETE HEAD OPTIONS`, selain itu `other`) dan beri
  tiap `family` batas jumlah seri dengan jatuh ke seri `overflow`. Tambahkan tes di `metrics_test.go`.

## Minor

### m1. Promo: jam perangkat dan pelanggan tak dikenal
- `modules/loyalty/verify.go:56-60` (`d.At` dari `closed_at` perangkat), `verify.go:59` (`HasCustomer: d.CustomerID != uuid.Nil`).
- Perangkat yang diubah mengisi `closed_at` ke dalam jendela happy hour dan diskon lolos tanpa persetujuan. Spec
  (baris 147) menerima ini, tetapi tanpa batas apa pun. Saran: tolak (anggap tidak lolos) bila `closed_at` lebih dari
  beberapa menit di depan jam server, dan bila selisih `closed_at` dengan jam penerimaan melewati batas wajar untuk
  penjualan daring (tetap longgar untuk offline). Juga: `verifyPromo` tidak memeriksa pelanggan ada di usaha
  (`verifyRedeem` memeriksa). `customer_id` acak lolos untuk promo `members_only`; penjualan memang ditandai
  `customer_unknown` oleh `prepareKasbon`, jadi hanya terdeteksi, tidak dicegah. Panggil `CustomerExists` di sana juga.

### m2. Mutasi dapur tidak dibatasi per outlet
- `modules/kitchen/sync.go:117` (`LockTicket` hanya per usaha), `sync.go:158-170` (`resend` memakai `order.OutletID`, bukan `d.OutletID`).
- Perangkat outlet A bisa menandai siap/selesai atau mengirim ulang baris pesanan outlet B (pembaca sudah dibatasi per
  outlet, mutasi belum). Isolasi tenant utuh; yang bocor adalah batas outlet. `fnb.tables.set` sudah benar
  (`RejectWrongScope`). Tambahkan pemeriksaan `t.OutletID == d.OutletID` (butuh kolom `outlet_id` pada `LockTicket`) dan
  `order.OutletID == d.OutletID` pada `resend`.

### m3. `fnb.tables.set` tidak memakai status dan `outlet_ok` anggota
- `modules/fnbtables/setter.go:74-86`. `GetMember` mengembalikan `status` dan `outlet_ok`, tidak ada yang diperiksa:
  anggota nonaktif atau bukan di outlet itu dengan izin `tables.move_order` tetap lolos. Samakan dengan `changeActor` di
  core/sales (tandai review) atau tolak.

### m4. `loyalty.redeem` berdiri sendiri
- `modules/loyalty/sync.go` (`Redeem`), `verify.go:127-134`.
  1. Tidak memeriksa bahwa `order_id` ada atau milik pelanggan itu, jadi perangkat yang dipalsukan dengan izin
     `loyalty.redeem` (semua peran) bisa memotong poin pelanggan mana pun tanpa penjualan. Saldo hanya dibatasi tidak negatif.
  2. Bila `redeem:<order>` sudah ada (diambil verifikator), `post` mengembalikan `applied=false` dan handler menjawab
     "diterapkan" walaupun `points` atau `customer_id` mutasi berbeda dari yang tercatat. Bandingkan dan tandai
     `needs_review`.
  Saran: bila pesanan sudah ada di server, wajibkan pelanggannya sama; bila belum, simpan dan cocokkan saat
  `order.complete` tiba.

### m5. `Adjust` poin tidak idempoten
- `modules/loyalty/service.go:371-377`: `id` dan `source_key` dibuat baru di server tiap panggilan. Klien yang mengulang
  POST (jaringan putus) menggandakan koreksi. Terima `id` UUIDv7 dari klien (aturan 4 AGENTS) atau wajibkan header
  `Idempotency-Key` pada route ini.

### m6. Batas `MaxQty` tidak melindungi dari overflow
- `modules/recipes/api/api.go:48` (komentar: "sums never overflow"), `queries/recipes/*.sql` `HppRows`
  (`sum(r.qty * i.cost_per_k)`), `qty.go` (`mulDivRound(...).Int64()`).
- `qty` 1e12 x `cost_per_k` 1e12 = 1e24, melampaui bigint: satu bahan absurd membuat `GET /v1/fnb/hpp` gagal 500 untuk
  seluruh usaha. Dari sisi event, `consumption` bisa melebihi int64 dan `Int64()` mengembalikan nilai tak terdefinisi
  (kuantitas baris penjualan datang dari perangkat), lalu `AddOnHand` bisa overflow dan membuat langganan `consume`
  mogok sampai dead letter. Turunkan batas (misalnya `cost_per_k <= 1e9`, `qty <= 1e9`, tambahkan `check` di 0029
  lewat migrasi baru) dan tolak `consumption` yang melebihi `MaxQty`.

### m7. Kemungkinan deadlock antar event `consume`
- `modules/recipes/events.go:80-100`. Tiap event mengunci bahan (`LockIngredient`) menurut urutan baris pesanan; dua pesanan
  yang memakai bahan sama dalam urutan berbeda, diproses dua instans dispatcher, bisa saling tunggu. Dispatcher mencoba
  ulang, jadi tidak merusak data. Urutkan penguncian menurut `ingredient_id` di `consume`/`giveBack*`.

### m8. Refund sebelum earn
- `modules/loyalty/events.go:176-190`. Urutan per-langganan dijaga dispatcher (benar), tetapi bila `order.paid` mati (dead
  letter) atau modul mati saat bayar lalu menyala sebelum refund, `handleRefund` tidak menemukan apa pun dan selesai;
  earn yang diulang kemudian memberi poin penuh untuk pesanan yang sudah direfund. Di `handlePaid`, lewati earn bila
  pesanan sudah punya refund (baca `refunds`/`orders.status`), atau hitung `earn` dikurangi refund total.

### m9. Kasir inti mengimpor modul secara statis
- `apps/pos/src/lib/cashier/store.ts:4-5`, `sync/apply.ts:19-20`, `cashier/training.ts:8-11`, `cashier.svelte.ts:14-15`.
  `module-host.svelte.ts` menyatakan "the cashier never imports a module". Aturan impor di `module-system.md` bagian 114
  hanya mewajibkan untuk Go (dan itu bersih: tidak ada impor `internal/modules` dari `internal/core`), jadi ini bukan
  pelanggaran aturan tertulis, tetapi aturan itu perlu dinyatakan untuk POS, atau komentarnya dikoreksi.

### m10. Klaim spec
- `docs/specs/modules/loyalty-promo.md:153`: dua perangkat menukar poin bersamaan, penjualan kedua "ditandai
  `discount_unapproved`". Itu hanya benar bila diskon di atas batas pemberi (batas bawaan 0). Bila pemilik menaikkan batas
  manajer, diskon poin yang tidak terverifikasi lolos diam-diam; satu-satunya jejak adalah penolakan
  `loyalty.redeem` (`insufficient_points`). Perbaiki kalimatnya, atau tandai penjualan bila verifikator mengatakan
  tidak untuk alasan `modul:` walaupun masih dalam batas.

## Diperiksa dan baik (tidak perlu tindakan)

- RLS: semua 14 tabel baru punya `business_id`, `enable` + `force row level security`, kebijakan `tenant_isolation` dengan
  `using` dan `with check`. FK komposit `(business_id, ...)` ke tabel induk, indeks diawali `business_id`. Hibah `pos_app`
  mengikuti `alter default privileges` 0003 (pola repo; `forbid_change` yang menjaga append-only, tanpa `truncate`,
  sama dengan tabel lama). `business_id` hanya dari principal/perangkat di semua handler dan mutasi baru.
- Append-only: `fnb_ingredient_movements` dan `loyalty_points_ledger` memakai `forbid_change`; saldo
  (`on_hand`, `loyalty_balances`) diubah dalam transaksi yang sama dengan baris buku, dengan kunci baris. Tiket dapur
  dan tautan meja diubah di tempat tetapi bukan data uang (aturan 3 tidak menyentuhnya).
- Verifikator diskon: server tidak pernah membebaskan diskon dari batas dan persetujuan kecuali modul pemilik awalan
  menjawab ya; modul mati, awalan tak terdaftar, `modul:` palsu, `limit` terlampaui semuanya jatuh ke jalur
  persetujuan biasa. Jumlah, `Base`, subtotal, dan produk/kategori dihitung server (bukan klaim perangkat); promo `order`
  tidak bisa dipakai pada baris dan sebaliknya (evaluator hanya mengeluarkan diskon sesuai cakupannya). Hanya satu diskon
  per target (`parseDiscounts`), jadi tidak ada penumpukan pada baris atau pesanan yang sama.
- Balapan poin dua penjualan: `LockBalance ... for update` di `post` dan `verifyRedeem`, di transaksi penjualan yang sama
  (savepoint sync membatalkan penulisan bila penjualan ditolak). Penjualan kedua melihat saldo setelah yang pertama
  dan gagal verifikasi, tanpa saldo negatif. `redeem:<order>` membuat pengiriman ulang idempoten.
- Idempoten: kunci sumber unik (`earn:`, `reverse:`, `restore:`, `redeem:`) dan indeks unik movement per baris sumber;
  ID tiket/baris turunan SHA1 dari event; satu langganan per modul untuk event yang harus berurutan (loyalti, resep,
  meja `release`). Hantu tiket dapur karena `order.voided` mendahului event tiket tidak mungkin: pembatalan penuh
  menandai semua baris `voided` dan `UnticketedLines` hanya mengambil baris aktif.
- Kesamaan Go/TS: `EarnPoints`, `RedeemCap`, `promoReward` (pembulatan setengah naik, nominal dipotong ke dasar), pola
  alasan `modul:poin:<n>` (TS `\d{1,10}`, Go kanonik tanpa nol di depan, batas 1e9) memakai vektor yang sama.
  Tidak ada float di jalur uang.
- Sync: upgrade IndexedDB hanya menambah store (data outbox aman); `apply.ts` menaruh entitas tak dikenal ke
  `applyModuleChange` lalu `skipped`; `archive` meja/tiket/modul menulis baris berarsip, bukan menghapus.
- Izin: semua kode baru ada di `auth-and-roles.md` dan di `matrix`; semua route baru ada di `routepolicy.go`
  (`fnb/hpp` memakai `report.view_profit`, biaya bahan hanya untuk `recipes.manage`).
- `core` tidak mengimpor `internal/modules` (diperiksa dengan grep); registri verifikator ada di `core/sales/api`.
- `/metrics` tertutup (404) tanpa token, token minimal 16 karakter, dibandingkan konstan-waktu; header keamanan API dan
  nginx kasir diulang di tiap `location`. ESC/POS dapur: `toAscii` mengganti semua karakter kontrol, tidak ada injeksi
  perintah printer lewat nama menu atau catatan.
- `reset.go`: `change_log` dihapus paling akhir; urutan benar untuk pemicu `change_log` pada tabel katalog dan dapur.

## Tidak diperiksa

Tidak menjalankan tes atau `bun run check`. Tidak membaca UI web admin (`apps/web`) dan komponen `.svelte` modul secara
rinci, dan tidak membaca migrasi 0031-0033 (di luar cakupan).

## Status perbaikan

Perbaikan atas temuan di atas (berkas dan tes yang menutupnya). Semua tes disebut di sini ada di working tree.

| # | Status | Perbaikan |
|---|---|---|
| M1 | diperbaiki | "Diskon modul" kini tanda eksplisit `CartDiscount.module` yang hanya dipasang `engine.applyModuleDiscount` (dipakai `ModuleHost.discount`, juga di mode latihan). `applyDiscount` manual menolak alasan berawalan `modul:` (`reserved_reason`, tanpa huruf besar/kecil dan spasi di depan), `uncovered` hanya membebaskan diskon bertanda `module`. Tes: `engine-features.test.ts` (alasan `modul:` manual ditolak, alasan biasa di atas batas tetap `needs_approval`, jalur modul tanpa PIN dan menolak alasan tanpa awalan), `discounts.test.ts` (`uncovered`, `checkDiscount`). |
| M2 | diperbaiki | `sync/runner.ts prepare()` memakai meta `sync.data_version` terhadap `MODULE_DATA_VERSION` (`modules/module-tables.ts`, kini 2): tablet yang sudah punya kursor dan versi data lebih rendah rebootstrap tepat sekali; instalasi baru langsung mencatat versi. Generik: cukup naikkan konstanta saat modul menambah entitas. Tes: `runner.test.ts` (tablet lama dengan pengaturan tetap rebootstrap sekali; instalasi baru tidak dua kali). |
| M3 | diperbaiki | `httpx/metrics.go`: metode dipetakan ke himpunan tertutup (GET POST PUT PATCH DELETE HEAD OPTIONS, selain itu `other`); `metrics.family.get` dibatasi `MaxSeries` (1000) dengan seri `overflow`. Tes: `httpx/metrics_test.go`, `metrics/metrics_test.go`. |
| m1 | diperbaiki | `verifyPromo` memeriksa pelanggan ada di usaha (`members_only`), dan menolak penjualan yang dicap lebih dari 10 menit di depan jam server. Batas jam perangkat untuk penjualan lampau tetap longgar (offline), didokumentasikan di spec. Tes: `TestModuleDiscountsAreVerifiedByTheServer` (pelanggan tak dikenal). |
| m2 | diperbaiki | `LockTicket` membawa `outlet_id`; `ticket_status` menolak tiket outlet lain (`unknown_ticket`), `resend` menolak pesanan outlet lain (`unknown_line`). Tes: `TestKitchenMutationsStayInTheDevicesOutlet`. |
| m3 | diperbaiki | `fnb.tables.set` menolak anggota nonaktif atau bukan staf outlet itu (`forbidden`). Tes: `TestSetTablesIsRefusedWhenItShould`. |
| m4 | diperbaiki | `loyalty.redeem` menolak pesanan yang belum ada di server (`unknown_order`) atau milik pelanggan lain (`order_customer_mismatch`), dan menandai `redeem_mismatch` bila `redeem:<order>` yang sudah tercatat berbeda poin atau pelanggan. Tes: `TestLoyaltyRedeemIsIdempotentAndRejectsOverdraw`, `TestLoyaltyRedeemMustMatchTheRedemptionTakenWithTheSale`. |
| m5 | diperbaiki | `POST /loyalty/members/{id}/adjust` menerima `id` UUIDv7 dari klien (kunci `adjust:<id>`); kirim ulang tidak menggandakan koreksi dan tidak mengaudit dua kali. OpenAPI, handler, klien web diperbarui. Tes: `TestLoyaltyAdminSettingsTiersPromosAndAdjust`. |
| m6 | diperbaiki | `MaxQty` 1e9 dan `MaxCostPerK` 1e8 (30 baris resep x 1e17 jauh di bawah batas bigint); `consumption` dibatasi `MaxQty`, `mulDivRound` jenuh alih-alih mengembalikan nilai tak terdefinisi. Web `units.ts` mengikuti. Tes: `qty_test.go`, `recipes_integration_test.go`. Catatan: batas `check` di tingkat basis data tidak ditambahkan (butuh migrasi baru di luar jatah); validasi ada di lapisan layanan. |
| m7 | diperbaiki | `consume`, `giveBackVoid`, `giveBackRefund` mengurutkan baris menurut `ingredient_id` sebelum mengunci bahan. |
| m8 | diperbaiki sebagian | `handlePaid` tidak memberi poin untuk pesanan berstatus `refunded` atau `voided`. Refund sebagian yang mendahului earn tidak dihitung ulang (tidak praktis tanpa mengubah buku); didokumentasikan di spec "Batas yang diketahui". Tes: `TestLoyaltyLateEarnOfARefundedOrderEarnsNothing`. |
| m9 | didokumentasikan | Komentar `module-host.svelte.ts` dikoreksi: kasir mengimpor berkas `rows.ts` murni modul yang dikirim (tabel lokal dan penerapan entitas), komponen dan logika dimuat malas. Batas yang diketahui selama daftar modul tetap saat build. |
| m10 | diperbaiki | Spec dikoreksi: tanda `discount_unapproved` hanya bila diskon di atas batas pemberi; di bawah batas, jejaknya penolakan `loyalty.redeem` (baris "Penukaran offline" dan aturan 13). |
