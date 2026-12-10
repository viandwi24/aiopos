# Review gelombang 9 (MOD-11 sales.marketplace, API publik + webhook keluar, PKG-03 routing dan rekonsiliasi pembayaran)

Reviewer independen (tidak menulis kode). Cakupan: perubahan working tree yang belum di-commit untuk migrasi 0039, 0041, 0042,
`internal/modules/marketplace`, `core/stock/marketplace.go`, `core/integrations`, `core/payments` (charge, routing, registry, settlement,
reconcile, provider mock2), handler HTTP terkait (`marketplace_handlers.go`, `publicapi_handlers.go`, `integrations_handlers.go`,
`payment_reconcile_handlers.go`, `authmw.go`, `routepolicy.go`) dan halaman admin web. Migrasi 0040 (peran perangkat), broadcast,
akuntansi, dan pembelian diabaikan. Tidak ada kode yang diubah dan tidak ada tes yang dijalankan; semua temuan dari membaca kode,
spek, dan migrasi.

Tidak ada blocker. Isolasi tenant (RLS paksa di semua tabel baru, dua fungsi `security definer` dengan `search_path` terkunci),
autentikasi kunci API, skema tanda tangan webhook, SSRF di waktu sambung, dan pembatasan skop publik bertahan dari serangan yang saya
coba. Ada 3 major (satu di antrean dorong marketplace yang membuat stok di marketplace bisa macet di angka lama, dua di routing
pembayaran yang menyentuh risiko tagihan ganda) dan beberapa minor.

## Ringkasan

| # | Tingkat | Ringkas |
|---|---|---|
| M1 | major | Marketplace: kunci idempotensi dorongan `<listing>:<jumlah>:<rev>` dipakai ulang karena `rev` mulai dari 1 lagi tiap antrean baru; dorongan jumlah yang sama (5 lalu 4 lalu 5) diabaikan penyedia dan dicatat `ok` |
| M2 | major | Pembayaran: `SetIntentCharge` tidak mengunci `provider_code`; resend bersamaan dengan fallback bisa menyimpan referensi penyedia A pada tagihan yang sudah milik penyedia B (uang jadi yatim) |
| M3 | major | Pembayaran: fallback setelah timeout bersandar pada "cancel sukses" tanpa kontrak bahwa cancel atas referensi yang belum ada tetap membatalkan create yang masih jalan; Mock2 selalu sukses |
| m1 | minor | Marketplace: pembatalan yang datang sebelum pesanan hilang selamanya (event id sudah terpakai) dan pesanan yang datang belakangan tetap aktif |
| m2 | minor | Marketplace: `occurred_at` dari penyedia tanpa batas; jadi `created_at` gerakan stok dan `ordered_at` |
| m3 | minor | Marketplace: manajer yang dibatasi outlet bisa menyambungkan toko ke outlet lain dan melihat semua toko dan kode sambung |
| m4 | minor | Marketplace: `UpdateShop` pada toko yang sudah diarsipkan menimpa `archived_at` dengan waktu sekarang |
| m5 | minor | Webhook keluar: kunci enkripsi rahasia diturunkan dari `SESSION_SECRET`; memutar rahasia sesi membuat semua rahasia webhook tak terbaca dan semua endpoint mati sendiri |
| m6 | minor | Webhook keluar: penutupan server menghasilkan kegagalan palsu yang dihitung ke penonaktifan otomatis; ping gagal juga dihitung |
| m7 | minor | Webhook keluar: kirim ulang pada pengiriman yang sedang dikunci (status `failed`) memicu dua percobaan bersamaan |
| m8 | minor | Webhook keluar: kejadian saat endpoint nonaktif hilang; saat diaktifkan lagi, pengiriman `pending` lama terkirim sekaligus; muatan `shift.closed` memuat kas harapan dan selisih |
| m9 | minor | API publik: kunci tak dikenal tidak dibatasi laju dan tiap permintaan menulis log Warn serta satu transaksi global |
| m10 | minor | SSRF: rentang IPv6 yang menerjemahkan ke IPv4 (6to4, Teredo, `64:ff9b:1::/48`, IPv4-compatible) tidak diblokir |
| m11 | minor | Pembayaran: `recordAttempt` menghitung `seq` tanpa kunci; dua percobaan bersamaan bentrok di `unique (intent, seq)` dan membatalkan `storeCharge` |
| m12 | minor | Rekonsiliasi: catatan boleh menautkan intent, pembayaran, atau pesanan mana pun milik usaha, tidak harus yang cocok dengan baris; kirim ulang id yang sama dijawab 409 |
| m13 | minor | Rekonsiliasi: jendela batch impor berkas diambil dari `paid_at` terkecil dan terbesar tanpa batas; konflik tidak punya jalan keluar |
| m14 | minor | Pembayaran: setelah timeout tanpa fallback, intent ditutup `failed` dengan `provider_ref` kosong; pembayaran telat dari penyedia tidak menemukan intent |

## Major

### M1. Dorongan stok marketplace: kunci idempotensi bertabrakan antar pekerjaan
- `apps/api/queries/marketplace/marketplace.sql:130-142` dan `:147-162` (antre), `:201-202` (`DeletePushJobIfRev`),
  `apps/api/internal/modules/marketplace/push.go:164` (kunci), `:211-213` (pintasan `skipped`),
  `db/migrations/0039_marketplace.sql` indeks unik `marketplace_push_log_ok`, `queries/marketplace/marketplace.sql:226-229` (`on conflict do nothing`).
- Pekerjaan dorong dihapus saat dorongan sukses (`finish`). Antrean berikutnya menyisipkan baris baru dengan `rev` default 1. Kunci
  idempotensi = `<listing>:<jumlah>:<rev>`, jadi kunci hanya unik di dalam satu umur pekerjaan, bukan per listing.
- Skenario: stok 5, listing dipetakan (pekerjaan rev 1) lalu dorong `L:5:1` sukses, pekerjaan dihapus. Satu penjualan: stok 4, pekerjaan baru rev 1,
  dorong `L:4:1` sukses. Retur atau pembatalan: stok 5 lagi, pekerjaan baru rev 1, jumlah 5 berbeda dari `last_pushed_qty` 4 sehingga tidak
  `skipped`, dorong `L:5:1`. Penyedia yang menjalankan idempotensi (spek menyebutnya, Mock mencatat `duplicates`) menganggap kunci itu sudah
  diproses dan tidak mengubah apa pun; marketplace tetap menampilkan 4. Sisi kita: `InsertPushLog ... on conflict do nothing` membuang baris `ok`
  kedua tanpa kesalahan, `MarkListingPush` mencatat `last_pushed_qty = 5` dan status `ok`. Hasilnya riwayat dan layar admin bilang sinkron,
  marketplace menjual dengan angka lama (kurang jual, atau lebih parah bila angka lama lebih besar dari stok nyata: jual kelebihan).
- Perbaikan: jadikan kunci unik per listing selamanya, misalnya `rev` dari urutan per listing yang tidak pernah turun (kolom `last_rev` di
  `marketplace_listings`, atau jangan hapus baris pekerjaan, hanya tandai selesai), atau sertakan id pekerjaan/waktu di kunci. Tambah tes
  siklus 5, 4, 5 dengan penyedia yang menegakkan idempotensi (Mock sudah mencatat kunci berulang: assert `duplicates == 0`).

### M2. `SetIntentCharge` menerima referensi dari penyedia yang bukan milik intent saat ini
- `apps/api/queries/payments/intents.sql:23-27` (tanpa predikat `provider_code`), `apps/api/internal/core/payments/charge.go:121-141` (`storeCharge`),
  `:99-118` (`switchProvider`), `apps/api/internal/core/payments/intents.go` jalur resend (baris `planFor`/`startAt`).
- Intent pending tanpa charge dipegang oleh dua pemanggil bersamaan (kasir menekan kirim ulang saat permintaan pertama masih menunggu).
  Pemanggil A: penyedia utama gagal pasti, `switchProvider` memindahkan `provider_code` ke cadangan. Pemanggil B membaca baris sebelum pindah
  (jadi `startAt` utama), memanggil `CreateCharge` utama yang kini berhasil (pulih), lalu `SetIntentCharge` hanya mensyaratkan `provider_ref is null`,
  jadi tersimpan: `provider_code = cadangan`, `provider_ref = referensi utama`. Trigger penjaga 0041 hanya melarang mengubah `provider_ref` bila sudah terisi, tidak
  memeriksa pasangan kode dan referensi.
- Dampak: QR utama sah dan bisa dibayar, tetapi webhook utama mencari intent lewat (provider, ref) dan pencarian gagal karena kode intent
  sudah cadangan; charge cadangan A menjadi yatim tanpa catatan. Uang masuk tanpa intent (muncul sebagai `missing_in_pos` di rekonsiliasi), atau
  pelanggan membayar dua QR.
- Perbaikan: `SetIntentCharge ... and provider_code = @provider_code`, dan bila nol baris, jangan menyimpan; coba batalkan charge milik penyedia
  yang kalah (cancel best effort) dan catat attempt. Tambah tes balapan dua `Create` bersamaan dengan penyedia utama yang gagal lalu pulih.

### M3. Fallback sesudah timeout: "cancel sukses" bukan bukti tagihan tidak ada
- `apps/api/internal/core/payments/charge.go:51-57`, `:79-93` (`cancelSure`), `apps/api/internal/core/payments/provider/mock2.go:79` (`CancelCharge` selalu `nil`),
  `provider/provider.go` (`RefDeriver` dan kontraknya).
- Aturan docs/architecture/payments.md bagian 6: fallback setelah timeout hanya bila tagihan pasti dibatalkan. Kode menyimpulkan "pasti" dari
  `CancelCharge(ChargeRef(intent)) == nil`. Setelah timeout, permintaan create bisa masih berjalan di sisi penyedia. Penyedia yang menjawab
  cancel atas referensi yang belum ada dengan sukses (idempotent no-op, seperti Mock2 yang selalu `nil`) lalu menyelesaikan create sesudahnya
  menghasilkan charge hidup, sementara intent sudah pindah ke cadangan; kasir menampilkan QR cadangan, pelanggan bisa membayar QR utama
  yang referensinya tidak pernah disimpan, atau keduanya.
- Dengan Mock dan Mock2 tidak ada timeout nyata sehingga tidak terpicu, tetapi kontrak adaptor tidak menyebut syaratnya dan tidak ada tes yang
  memodelkan "create terlambat sesudah cancel". Adaptor nyata mendapat tanda tangan `RefDeriver` + `Cancel` dan otomatis memenuhi syarat.
- Perbaikan: tuliskan kontrak di `RefDeriver`/`CancelCharge` (cancel atas referensi yang belum ada harus membuat tombstone yang menolak create
  berikutnya dengan referensi itu, atau harus mengembalikan `ErrNotFound` yang diperlakukan sebagai tidak pasti), dan ubah Mock2 agar mencatat
  tombstone dan menolak create sesudahnya. Dokumentasikan di spek bahwa `failure_or_timeout` hanya boleh dinyalakan untuk penyedia yang menjamin ini.

## Minor

### Marketplace
- m1. `apps/api/internal/modules/marketplace/orders.go:203-206` dan `:97-111`: pembatalan untuk pesanan yang belum terlihat mengembalikan `uuid.Nil`; baris event
  `marketplace_webhook_events` sudah dibuat dan tidak ditautkan, jadi kiriman ulang penyedia dengan event id yang sama dianggap "event sama lagi"
  dan tidak berefek, dan `createOrder` berikutnya membuat pesanan aktif dengan stok terpotong. Spek (sales-marketplace.md baris 112) memang menyebut
  "pembatalan sebelum pesanannya diabaikan", jadi ini batasan yang diketahui, tapi permanen: tidak ada pemulihan bahkan dari retry penyedia. Saran: simpan
  pembatalan yang belum punya pesanan (tandai) dan terapkan saat pesanan tiba, atau jangan catat event id bila pesanan tidak ada.
- m2. `provider/mock.go:193-198`, `orders.go:185-190`: `occurred_at` bertanda tangan tapi tidak dibatasi; tahun 0001 atau tanggal jauh lampau menjadi `created_at`
  gerakan stok (dan memicu `LockCountsFrom`/pengimbang `opname_late_sync` untuk opname lama) dan `ordered_at`. Batasi ke jendela wajar (mis. 7 hari ke belakang, tidak
  ke depan) dan pakai `now` di luar itu.
- m3. `apps/api/internal/http/routepolicy.go:350-364`, `marketplace/service.go` `ConnectShop`/`UpdateShop`: `marketplace.manage` dimiliki pemilik dan manajer; pesanan dan laporan
  memakai `Scope.Filter`, tetapi daftar toko, kode sambung, pemetaan, dan penyambungan toko ke outlet mana pun tidak memeriksa jangkauan outlet. Manajer satu outlet bisa
  menautkan toko ke outlet lain atau mengubah buffer stoknya. Samakan dengan `reconCaller` (wajib `Scope.All()`) atau saring menurut outlet.
- m4. `marketplace/service.go` `UpdateShop`: bila `archived` benar, `archivedAt` selalu diisi `now`, jadi mengubah nama toko yang sudah diarsipkan menggeser waktu arsipnya.
  Pertahankan nilai lama.

### Webhook keluar dan API publik
- m5. `apps/api/internal/core/integrations/integrations.go:69-72`, `deliver.go:163-165`, `cmd/api/integrations.go`: kunci AES-GCM = HMAC(`SESSION_SECRET`, label). Memutar
  `SESSION_SECRET` (rutin atau karena bocor) membuat `open` gagal, tiap pengiriman dicatat `secret_unreadable`, dihitung sebagai kegagalan beruntun, dan semua endpoint dinonaktifkan otomatis
  sesudah `AutoDisableAfter` kegagalan, tanpa sinyal yang membedakan. Pemulihan lewat `rotate-secret` per endpoint (tidak perlu dekripsi) berfungsi, tetapi pemilik tidak tahu itu.
  Pakai kunci terpisah (`WEBHOOK_SECRET_KEY`) dengan nomor versi, dan jangan hitung `secret_unreadable` ke penonaktifan otomatis (tandai endpoint "perlu rotasi").
- m6. `deliver.go:174-198` dan `:212`: saat server berhenti, konteks dibatalkan di tengah `send`; hasilnya `timeout`/`connect_failed` tetap dicatat (dengan `WithoutCancel`) dan menaikkan
  `consecutive_failures`. Sebuah ping yang gagal juga menaikkan hitungan (`:234-244`). Abaikan hasil bila `ctx.Err() != nil`, dan jangan hitung `ping` ke penonaktifan.
- m7. `queries/integrations/integrations.sql` `ResendDelivery` (`status <> 'pending'`): pengiriman `failed` yang sedang dikunci (lease di `next_attempt_at`) bisa dikirim ulang; dua
  percobaan jalan bersamaan dan hasil yang selesai belakangan menimpa `attempts`/`status`. Tolak bila `next_attempt_at > now()` dengan lease aktif, atau tambah kolom `leased_until`.
- m8. `queries/integrations/integrations.sql` `ActiveWebhooksForEvent`/`ClaimDueDeliveries`: kejadian yang terjadi saat endpoint `disabled` tidak pernah diantre (hilang), sedangkan yang sudah
  `pending` menunggu dan terkirim sekaligus (bisa berjam-jam usang) saat diaktifkan lagi. `shift.closed` (`core/cash/shift.go:260`) membawa `counted_cash`, `expected_cash`, `variance` ke URL
  pihak ketiga padahal API publik tidak punya skop untuk itu; muatan webhook tidak disaring menurut skop kunci. Dokumentasikan atau keluarkan kas dari muatan.
- m9. `apps/api/internal/core/integrations/keys.go:126-148`: kunci dengan awalan benar tetapi tidak dikenal tidak kena batas laju per kunci (tidak ada kunci), tiap permintaan membuka `GlobalTx` dan
  menulis `Warn`. Tambah pembatas per IP (seperti `webhookLimit` marketplace) sebelum pencarian, dan turunkan log ke tingkat yang tidak membanjir.
- m10. `ssrf.go:20-23`: `blockedPrefixes` tidak memuat `2002::/16` (6to4), `2001::/32` (Teredo), `64:ff9b:1::/48`, dan `::/96`. `IsGlobalUnicast` lolos untuk semuanya. Penyambungan ke alamat itu
  hampir tidak pernah mencapai host internal pada Linux biasa, tetapi di jaringan dengan gateway NAT64/6to4 bisa. Tambahkan; port tujuan juga tidak dibatasi (mis. 25, 6379 pada IP publik; tidak
  merugikan jaringan internal tetapi bisa dipakai memindai). Pemeriksaan utama (di `Control` pada alamat yang benar-benar dipakai, `Unmap`, tanpa redirect, tanpa proxy) sudah benar.

### Pembayaran dan rekonsiliasi
- m11. `apps/api/internal/core/payments/registry.go:139-157` dan `charge.go:121-141`: `recordAttempt` membaca `max(seq)` lalu menyisipkan `seq+1` tanpa kunci. Dua percobaan bersamaan pada satu intent
  bentrok di `unique (business_id, intent_id, seq)`; karena `storeCharge` memanggilnya di transaksi yang sama dengan `SetIntentCharge`, simpan charge ikut dibatalkan walau charge sudah dibuat di penyedia
  (referensi turunan membuat percobaan ulang aman, tetapi permintaan itu gagal 500). Ambil `seq` dalam satu pernyataan (`insert ... select coalesce(max)+1`) atau tangani 23505 dengan mencoba lagi.
- m12. `apps/api/internal/core/payments/reconcile.go:206-226`: `intent_id`, `payment_id`, `order_id` pada catatan hanya dicek oleh FK usaha, bukan terhadap baris rekonsiliasi (`row.IntentID`, dkk.); catatan
  bisa ditempel pada transaksi mana pun. Kirim ulang `id` yang sama dijawab 409 (`reconciliation_note_conflict`) alih-alih hasil pertama (idempotensi). Samakan dengan baris, dan kembalikan catatan lama bila isinya sama.
- m13. `apps/api/internal/core/payments/settlement.go:203-212`: jendela batch berkas dari `paid_at` terkecil dan terbesar; dua baris bertanggal jauh membuat semua intent captured di antaranya menjadi
  `missing_in_provider` (bukan `unsettled`). Hanya pemilik (`settings.manage`) yang bisa mengimpor, tetapi tidak ada batas wajar (mis. `paid_at` tidak boleh di masa depan atau lebih tua dari 1 tahun). Baris yang
  konflik (angka beda dari yang tersimpan, `:231-234`) dilaporkan lalu tidak pernah bisa diperbaiki; tidak ada alur koreksi penyedia. Pull dari Mock membaca inbox yang sama dengan yang menghasilkan intent,
  jadi hampir selalu `matched`: bukan bukti rekonsiliasi nyata (diterima sebagai mock).
- m14. `apps/api/internal/core/payments/charge.go:63-67`, `:143-161`: pada `failure` (bawaan) dan timeout, intent ditutup `failed` dengan `provider_ref` kosong. Bila penyedia ternyata membuat charge dan pelanggan
  membayarnya (QR tidak pernah ditampilkan, jadi kecil kemungkinannya), `LookupIntentByProviderRef` tidak menemukan intent; uang hanya terlihat di rekonsiliasi sebagai `missing_in_pos`. Dengan `RefDeriver`, simpan referensi turunan
  pada intent yang gagal timeout agar webhook telat bisa memetakan ke intent sebagai pembayaran yatim (`late_capture`).

## Diperiksa dan baik

### Marketplace (0039 dan modul)
- Tanda tangan webhook mock diperiksa sebelum apa pun (HMAC-SHA256 atas `<t>.<body>`, `hmac.Equal`, toleransi 5 menit dua arah) dan tidak meninggalkan baris. Replay: baris `marketplace_webhook_events` unik per
  (usaha, penyedia, event id); pesanan unik per (usaha, toko, `external_ref`), sehingga event id baru untuk pesanan sama tidak berefek.
- Kepemilikan toko: `marketplace_shop_lookup` mengembalikan semua klaim (usaha, toko) untuk (penyedia, ref) dan kode sambung (HMAC rahasia webhook atas id toko + ref, perbandingan waktu-konstan) memilih; tanpa
  kode atau tanpa kecocokan dijawab seperti toko tak dikenal. Bisnis lain yang mengetik ref sama tidak bisa menerima pesanan. Fungsi `security definer`: `search_path = pg_catalog, public`, semua objek berkualifikasi
  `public.`, hanya `select`, kebijakan hanya untuk pemilik migrasi dan hanya selama GUC menyala, `revoke ... from public` lalu `grant` ke `pos_app`.
- Idempotensi gerakan stok per baris: id gerakan = `derivedID(alasan, id baris)` + `ref_line_id`, ditulis lewat `recordSalesMovement` (jalur yang sama dengan kasir, opname selesai tetap konsisten). Stok minus diizinkan (tidak ada
  pemeriksaan saldo); varian terarsip atau tak dilacak dilewati dan tidak masuk `stock_applied`.
- Pembatalan tidak mengembalikan dua kali: `LockOrderByRef ... for update`, `CancelOrder` hanya `status = 'active'`, pembatalan kedua mengembalikan lebih awal; retur hanya untuk baris `stock_applied`, dengan id turunan per baris
  (unik per alasan). Pembatalan dan pesanan bersamaan: pesanan menyisip dulu atau cancel tidak menemukan (lihat m1), tidak ada pengembalian ganda.
- Klaim pekerjaan dorong: `for update skip locked` + `locked_until`; `finish` menghapus hanya bila `rev` sama, jika tidak membuka kunci dan berjalan lagi (kuantitas dibaca saat dorong, bukan dari event). Dua pekerja memakai
  kunci idempotensi yang sama dalam satu umur pekerjaan (kecuali M1). Modul mati: `active` menolak, pekerja melewati usaha itu.
- Semua tabel baru: RLS enable + force, kebijakan `business_id = app_business_id()`, FK komposit, log dorong dilindungi `forbid_change`. `business_id` tidak pernah dari body: webhook memakai usaha dari kode sambung, admin dari
  principal. Pesan webhook dibatasi 64 KB (`maxWebhookBytes`) dan dibatasi laju per IP. `MARKETPLACE_PROVIDER=mock` ditolak di produksi; rahasia bawaan dev ditolak di luar dev.
- Pesanan marketplace tidak membuat pesanan POS, pembayaran, atau kas (ADR-0007 terjaga); `fee_bp` disalin saat pesanan masuk dan dipakai satu laporan saja (nilai dari pemilik, bukan hardcode).

### API publik dan webhook keluar (0042)
- Kunci: `pak_` + 256 bit acak, hanya SHA-256 hex yang disimpan, pencarian oleh hash (`unique`), bukan awalan, jadi tidak ada enumerasi awalan dan tidak ada celah waktu yang berarti; kunci dicabut dan tak dikenal dijawab sama
  (`ErrKeyInvalid`); kunci hanya ditampilkan sekali. `api_key_lookup` `security definer` dengan `search_path` terkunci, kebijakan khusus pemilik hanya selama GUC menyala, mengembalikan kolom minimum; trigger `api_keys_guard` hanya
  mengizinkan `last_used_at` dan pencabutan satu arah.
- Kebijakan rute: `byKey` hanya untuk `/v1/public-api/*`; kunci di rute lain dan token non-`pak_` di rute `byKey` ditolak `wrong_credential_kind`; sesi/cookie tidak diterima di rute kunci. Bisnis dan skop berasal dari baris kunci.
- Skop: `orders.read` tanpa `customers.read` menyembunyikan `customer_id`/`customer_name` (di daftar dan detail); biaya (`cost`) tidak pernah disalin; laba tidak pernah ditampilkan (`ShowProfit` tidak diisi); nama pembatal dan
  penyetuju disembunyikan. Pelanggan butuh `customers.read`. Id dan kursor lintas usaha: semua pembacaan lewat `tenant`/RLS; kursor pesanan yang tidak ada (atau milik usaha lain) menghasilkan halaman kosong, bukan kebocoran.
- Batas laju per kunci (jendela tetap per menit, dalam memori per instans, header `X-RateLimit-*`, `Retry-After`) dan audit penolakan dibatasi satu per menit per kunci dan alasan. Dicatat di spek bahwa hitungan per instans.
- SSRF: pemeriksaan ada di hook `Control` dialer pada alamat IP yang benar-benar disambung (setelah DNS, tiap percobaan sambung, jadi DNS rebinding dan jawaban berubah tertangani), `Unmap` untuk IPv4-mapped IPv6, blok loopback,
  privat, link-local (termasuk metadata 169.254.169.254), tak ditentukan (0.0.0.0), multicast, CGNAT, dokumentasi, `240/4`; redirect tidak diikuti, `Proxy: nil`, `DisableKeepAlives`, batas header dan waktu. Alamat desimal/heks tanpa titik
  ditolak saat simpan atau terselesaikan lalu diblokir di dialer. `http` dan loopback hanya di dev.
- Tanda tangan keluar `v1=` HMAC-SHA256 atas `<timestamp>.<body>` dengan rahasia endpoint, `Verify` waktu-konstan dengan jendela 5 menit; rahasia `whsec_` 256 bit, dienkripsi AES-GCM dengan nonce acak dan id endpoint sebagai data tambahan
  (tidak bisa dipindah antar endpoint), hanya `secret_hint` 4 karakter yang tampil, rotasi mengganti segera.
- Pengiriman: antrean `unique (endpoint, event)` (event diulang tidak menggandakan), klaim dengan `for update skip locked` dan lease 3 menit (lebih panjang dari batas job), HTTP di luar transaksi, backoff 30 detik sampai 6 jam,
  mati setelah `MaxDeliveryAttempts`, penonaktifan otomatis dengan audit, endpoint nonaktif tidak diklaim, badan jawaban tidak disimpan. Izin admin: `integration.manage` (pemilik), `Sensitive` untuk pembuatan kunci, pembuatan dan rotasi webhook; semua tindakan
  tulis diaudit.

### PKG-03 (0041 dan payments)
- Trigger `payments_intents_guard` baru hanya melonggarkan `provider_code` saat `pending -> pending` dan `provider_ref is null`; semua aturan 0026 lain (fakta tetap, captured tetap captured, `payment_id` satu kali) tetap. Tidak ada jalur lain mengubah
  uang atau intent: rekonsiliasi hanya menulis catatan (`forbid_change` pada keempat tabel baru, RLS paksa, FK komposit).
- `SwitchIntentProvider` hanya untuk intent `pending` tanpa referensi; `runCharge` tidak pernah mencoba cadangan setelah hasil `unknown` kecuali `failure_or_timeout` dan cancel berhasil; hasil `failed` pasti (`ErrRejected`, `ErrNotConfigured`) saja
  yang jatuh ke cadangan pada mode `failure`. `Classify` bersikap hati-hati (bawaan `unknown`). Resend tidak kembali ke penyedia sebelumnya (`startAt`).
- Tanda tangan mock2: skema berbeda (`v2=` base64, jam di header terpisah, `hmac.Equal`, toleransi 5 menit), diperiksa sebelum parsing; `PAYMENT_MOCK2_ENABLED` ditolak di produksi, rahasia bawaan dev ditolak di luar dev, minimal 16 byte.
- Biaya tidak pernah di-hardcode: `fee` hanya dari CSV atau dari notifikasi/Ledger penyedia; layanan menolak baris dengan `net != gross - fee` dan `fee` di luar 0..gross.
- Impor CSV: ukuran 1 MB (dan batas 2 MB global di body), paling banyak 5000 baris, BOM ditangani, angka hanya digit (tanpa tanda, tanpa pemisah), RFC 3339 dan `YYYY-MM-DD` ketat, tidak ada eksekusi apa pun dari sel. Idempotensi: unik per
  (usaha, penyedia, referensi); berkas yang sama diimpor ulang menghasilkan `duplicates`, angka berbeda menjadi `conflicts` dan tidak menimpa, `provider_ref` ganda di satu berkas dengan angka berbeda ditolak. Ekspor CSV memakai `csvSafe` (awalan `'`
  untuk `= + - @ \t \r`); angka diformat langsung (selisih negatif tetap numerik).
- View `payment_reconciliation` `security_invoker = true`: RLS tabel dasar berlaku bagi pemanggil; kueri tetap menyaring `business_id`. Status dihitung saat dibaca (tidak basi). Syarat jangkauan seluruh outlet ditegakkan oleh `reconCaller`
  (`Scope.All()`) di impor, tarik, batch, rekonsiliasi, ekspor, catatan, dan laporan; rute memakai `settings.manage` untuk menulis dan `report.view` untuk membaca. Endpoint `attempts` hanya `report.view` tanpa pemeriksaan jangkauan, tetapi hanya memuat kode penyedia dan hasil.
- Ledger Mock memfilter `business_id` dan `signature_valid and processed_at is not null` (tembok antar-tenant ada di kueri; dicatat sebagai satu-satunya pagar karena inbox global).

### Web admin
- Halaman `marketplace`, `pengaturan/integrasi`, dan `rekonsiliasi`: tidak ada `{@html}`, `localStorage`, atau `console.*`; rahasia dan kunci tampil sekali dari respons pembuatan.

## Status perbaikan (marketplace)

| Temuan | Status | Perbaikan |
|---|---|---|
| M1 | selesai | Kunci idempotensi dorongan sekarang `<listing>:<jumlah>:<push_seq + 1>`. `push_seq` kolom baru di `marketplace_listings` (migrasi 0039, belum digabung), bertambah satu hanya saat dorongan berhasil (`MarkListingPush` dengan status ok). Ulang satu pekerjaan memakai kunci yang sama; kunci yang dorongannya sudah berhasil tidak kembali walau baris pekerjaan dihapus dan `rev` mulai dari 1. `rev` kini hanya memutuskan apakah pekerjaan boleh dihapus. Tes `TestMarketplacePushKeyNeverComesBack`: stok 5, 4, 5 mengirim tiga dorongan dengan tiga kunci berbeda dan tiga baris log `ok`. |
| m1 | selesai (opsi tolak-sementara) | Pembatalan sebelum pesanannya dijawab 503 `order_not_seen`; transaksi dibatalkan sehingga baris kejadian tidak tersimpan dan kiriman ulang dengan id yang sama diterapkan setelah pesanan masuk. Tes di `TestMarketplaceOrdersMoveStockOnce` (batal awal, pesanan, kirim ulang batal: pesanan menjadi batal dan stok kembali). Spek diperbarui. |
| m2 | selesai | `occurred_at` dibatasi di `HandleWebhook`: kosong, lebih dari 5 menit di depan, atau lebih tua dari 30 hari menjadi waktu server. Tes `TestMarketplaceOccurredAtIsBounded`. |
| m3 | selesai | Penjaga cakupan outlet di handler: daftar toko disaring, sambung dan pindah toko memeriksa outlet (403 `outlet_out_of_scope`), semua operasi toko, listing, dorong, riwayat, dan simulator memeriksa toko milik outlet pemanggil (404 `shop_not_found`). Metode baru `ListingShop` di layanan. Tes `TestOutletScopeMarketplace` (manajer outlet A vs pemilik). `marketplace/variants` tidak berubah (katalog, bukan data outlet). |
| m4 | selesai | `UpdateShop` hanya mengisi `archived_at` saat toko baru diarsipkan; mengubah toko yang sudah diarsipkan tidak menggeser waktunya. |

Bukti: `go test -tags=integration ./cmd/api -run 'TestMarketplace|TestOutletScope'` lulus; tes isolasi tenant, auth, dan http lulus (lihat laporan).

## Status perbaikan (API publik)

Perbaikan atas m5, m6, m7, m9, m10 (webhook keluar dan API publik). Migrasi 0042 belum digabung, jadi diubah di tempat.

| # | Status | Perbaikan | Tes |
|---|---|---|---|
| m5 | selesai | Kunci rahasia webhook sendiri: `WEBHOOK_SECRET` (min. 32 byte, tidak boleh sama dengan `SESSION_SECRET` atau bawaan dev di luar dev), `WEBHOOK_SECRET_KEY_ID` (bawaan `k1`), `WEBHOOK_SECRET_OLD_KEYS` (`id:rahasia,...`). Format simpan: versi, panjang id, id kunci, nonce, ciphertext (AAD = id endpoint). Rahasia lama tetap terbuka lewat kunci lama; yang baru disegel dengan kunci sekarang. Tanpa kunci di luar dev: 503 `webhooks_not_configured` saat membuat atau memutar, kunci API tidak terpengaruh. `secret_unreadable` tidak lagi dihitung ke penonaktifan otomatis | `TestSecretSealingKeyRing`, `TestWebhookSecretKeyRotation`, `TestLoadWebhookSecretKeys`, `TestWebhookNonCountingFailures` |
| m6 | selesai | Bila konteks batal (server berhenti) saat mengirim, hasil tidak dicatat dan tidak dihitung; sewa habis sendiri dan pengiriman diulang. Ping yang gagal tidak menaikkan `consecutive_failures` | `TestWebhookNonCountingFailures` |
| m7 | selesai | Kolom `leased_until` (migrasi 0042) diisi saat klaim dan dikosongkan saat hasil disimpan; `ResendDelivery` hanya jalan bila tidak ada sewa aktif (selain itu 409 `delivery_pending`); klaim dan pemindai usaha juga menghormati sewa. `next_attempt_at` tidak lagi dipakai ganda sebagai sewa | `TestWebhookResendWaitsForInFlightAttempt`, `TestWebhookRetryBackoffAndDead` |
| m9 | selesai | Pembatas per alamat untuk kunci tak dikenal atau salah bentuk: 30 per menit, lalu 429 `rate_limited` + `Retry-After` sebelum pencarian. Alamat datang dari `httpx.ClientIP` lewat konteks (`WithClientIP`); kunci sah tidak dihitung. Log kunci tak dikenal turun ke Debug | `TestMissLimiter`, `TestUnknownKeyThrottlePerIP` |
| m10 | selesai | Blocklist ditambah `64:ff9b:1::/48`, `2002::/16`, `2001::/32`, `::/96`, `2001:10::/28`, `2001:20::/28`, `2001:2::/48`, `3fff::/20` (selain `64:ff9b::/96` yang sudah ada). Pembatasan port tujuan tidak diubah (di luar cakupan) | `TestBlockedIP` |

Tambahan: `api_keys_guard` didaftarkan di `guardTriggers` `cmd/seed/reset.go` (pembersih data seed). Fungsi pelindung lain di migrasi 0027 sampai 0042 sudah terdaftar (`payment_intents_guard`, `billing_invoices_guard`, `accounting_accounts_guard`, `receivables_guard`, `support_access_grants_guard`) atau memakai `forbid_change`; fungsi `*_change_log` dan pemeriksa jurnal bukan pelindung hapus. Tes: `go test -tags=integration ./cmd/seed` lulus.

Variabel lingkungan baru: `WEBHOOK_SECRET`, `WEBHOOK_SECRET_KEY_ID`, `WEBHOOK_SECRET_OLD_KEYS`. m8 tidak disentuh (di luar daftar perbaikan ini).

---

## PKG-02 peran perangkat

Reviewer independen (tidak menulis kode). Cakupan: working tree yang belum di-commit untuk migrasi `0040_device_roles.sql`, `queries/devices/roles.sql`, perubahan `queries/fnbqrorder` (pesanan kios), `core/devices` (`roles.go`, `queue.go`, pairing), `core/sync/api/roles.go` dan pembatasan di `core/sync/sync.go`, `routepolicy.go` (`DeviceRoles`), `authmw.go`, `platform/stream`, `modules/fnbqrorder/kiosk.go`, `apps/pos/src/lib/roles/*`, rute `/layar-pelanggan`, `/layar-antrean`, `/kios`, dan pilihan peran di admin. Tidak ada kode yang diubah dan tidak ada tes yang dijalankan; semua temuan dari membaca kode dan spek.

Tidak ada blocker. Pagar peran di server (kebijakan rute tertutup secara bawaan, `AllowedMutation`/`AllowedEntity` di sync, filter peran di hub SSE) bertahan dari semua serangan lintas peran, lintas outlet, dan lintas usaha yang saya coba. Ada 2 major: kios menerima hash PIN seluruh staf outlet (perangkat berada di tangan publik), dan kios melaporkan "terkirim" untuk pesanan yang ditolak server.

| # | Tingkat | Ringkas |
|---|---|---|
| P1 | major | Kios menarik entitas `staff` (hash PIN argon2, peran, izin, nama semua staf outlet termasuk pemilik); PIN 4 sampai 6 digit bisa dipecahkan offline, dan PIN staf mana pun membuka kios |
| P2 | major | Kios menampilkan "Pesanan terkirim" tanpa menunggu hasil dorong; penolakan (`module_not_active`, `qr_closed`, `kiosk_pending_limit`, `unknown_item`, `invalid_choice`) tidak pernah sampai ke pelanggan, pesanan hilang diam-diam |
| p1 | minor | Kios mudah dilumpuhkan: 20 pesanan sampah (tanpa pembayaran, tanpa batas laju) mengunci kios selama 2 jam atau sampai kasir menolak satu per satu |
| p2 | minor | `POST /v1/display/hello` dan `PUT /v1/display/state` tanpa batas laju per perangkat; token layar yang dicuri bisa membanjiri semua kasir outlet; tiap reconnect SSE layar (tiap 5 menit) memicu hello |
| p3 | minor | Layar pelanggan bisa menampilkan keranjang atau QR pelanggan sebelumnya sampai 10 menit: publish gagal tidak diulang; `MaxDisplayBytes` dihitung setelah escape HTML sehingga `&`, `<`, `>` bisa membuat keadaan sah ditolak 413 |
| p4 | minor | Dua kasir satu outlet: layar menampilkan keranjang kasir mana pun yang terakhir menerbitkan; `cashier_device_id` ada di sinyal tetapi tidak dipakai layar (diakui spek; kebocoran isi keranjang antar pelanggan) |
| p5 | minor | `queue_events` diklaim append only (migrasi dan spek) tetapi tidak ada trigger `forbid_change`; `pos_app` boleh update dan delete |
| p6 | minor | Pagar peran gagal-terbuka untuk `Role == ""` (dianggap kasir) di `IsCashier` dan `takesRole` |
| p7 | minor | Label kios dari kios sendiri dan tanpa jaminan unik; jalur `n == 0` di `submitKiosk` melaporkan sukses untuk id yang dipakai pesanan lain |
| p8 | minor | Perangkat non-kasir tidak dibatasi jumlahnya per outlet (batas paket hanya menghitung kasir) |

## Major

### P1. Hash PIN seluruh staf turun ke kios
- File: `apps/api/internal/core/sync/api/roles.go:22-24` (`kioskEntities` memuat `"staff"`), `apps/api/internal/core/staff/sync.go:38,54,70` (data memuat `PINHash`, `PINLength`, peran, izin efektif, batas diskon), `apps/pos/src/routes/kios/+page.svelte` (`openStaff`, `exit`), `docs/specs/device-roles.md` invarian 7.
- Skenario: kios berdiri di ruang pelanggan dan tokennya ada di penyimpanan peramban (IndexedDB berisi hash). Pelanggan atau karyawan yang tahu cara membuka alat pengembang membaca semua baris `staff` dari outlet itu (pemilik dengan semua outlet ikut). Hash argon2 bergaram tetap tidak melindungi PIN 4 sampai 6 digit (paling banyak satu juta kemungkinan, `PINLength` bahkan diberikan), jadi PIN pemilik dan manajer didapat offline. PIN itu lalu membuka tablet kasir mana pun secara fisik (aksi sensitif, diskon, void). ADR-0011 menerima risiko ini untuk tablet kasir yang dijaga; kios tidak dijaga. Selain itu dialog "Petugas" menampilkan nama semua staf kepada pelanggan, dan PIN staf mana pun (peran apa pun) cukup untuk keluar, termasuk kasir paling junior.
- Perbaikan: jangan sinkronkan `staff` ke kios. Beri kios PIN keluarnya sendiri (diatur admin saat membuat kode pasang atau di detail perangkat, hash terpisah per perangkat, dibatasi percobaannya), atau verifikasi PIN lewat endpoint daring khusus kios dengan batas percobaan di server dan hasil hanya ya atau tidak. Hapus `staff` dari `kioskEntities` dan perbarui invarian 5 dan 7 di spek. Tambahkan tes: token kios tidak menerima baris `staff` di bootstrap dan pull.

### P2. Kios tidak tahu pesanannya ditolak
- File: `apps/pos/src/routes/kios/+page.svelte` (fungsi `submit`: `store.write` lalu langsung `phase = "done"`), `apps/api/internal/modules/fnbqrorder/kiosk.go` (penolakan akhir lewat `kioskReject` dan `reject`).
- Skenario: modul `fnb.qr_order` mati, saklar "terima pesanan" ditutup (`qr_closed`), kios sudah mencapai 20 pesanan menunggu, menu sudah diarsipkan di server (`unknown_item`), atau opsi wajib berubah (`invalid_choice`). Mutasi masuk outbox, kios menampilkan "Pesanan terkirim" dan nomor `K3-005`, server menolak untuk selamanya, tidak ada baris di kotak masuk kasir. Pelanggan menunggu pesanan yang tidak ada. Kios juga menarik `business_module` tetapi tidak memakainya untuk menyembunyikan tombol "Kirim" saat modul mati. Pencarian `rejected`, `module`, `closed` di halaman kios dan layar kios tidak menemukan penanganan sama sekali.
- Perbaikan: jangan masuk fase `done` sebelum ada hasil `applied` untuk mutasi itu (atau tampilkan status "menunggu kasir" dari hasil outbox, dan galat berbahasa Indonesia untuk kode penolakan). Matikan tombol "Kirim" bila `business_module` untuk `fnb.qr_order` tidak aktif dan saat offline berkepanjangan. Tes: kios mendapat `module_not_active` lalu layar menunjukkan pesan, bukan nomor.

## Minor

- p1. Batas 20 pesanan menunggu per kios (`kiosk.go`, `api.MaxPendingPerKiosk`) melindungi kotak masuk tetapi menjadi alat sabotase: tanpa pembayaran, tanpa batas laju, satu orang mengirim 20 pesanan satu item dan kios menolak semua pelanggan berikutnya selama jendela 2 jam sampai kasir menolak. Perbaikan: batas per menit per kios, kasir bisa "tolak semua dari kios ini", jendela hitung lebih pendek untuk pesanan yang belum diterima. Catatan kecil: hitungan dilakukan sebelum pengecekan id ganda, jadi kirim ulang pesanan yang sudah ada dengan id mutasi baru saat jumlah 20 ditolak padahal pesanannya sudah ada (jalur normal aman karena struk mutasi mengembalikan hasil lama).
- p2. `routepolicy.go` untuk `POST /v1/display/hello` dan `PUT /v1/display/state` tanpa batas laju. `roles.go` `PublishDisplay` membuka satu transaksi dan satu `pg_notify` per panggilan; hello membuat SEMUA kasir outlet menerbitkan lagi (penguatan N kali). Layar pelanggan (perangkat publik) memanggil hello tiap kali stream mengirim `ready`, yaitu tiap sambung ulang (maksimal tiap 5 menit, atau tiap 3 detik saat server goyah). Perbaikan: batas laju per perangkat (mis. satu hello per 10 detik per outlet, dikumpulkan di server), dan `displays` di jawaban publish diabaikan oleh klien bila server memakai pembatas.
- p3. `display-feed.ts` `flush`: bila publish tidak dijawab (`n === null`) tidak ada percobaan ulang sampai perubahan berikutnya; bila publish terakhir (mis. kembali ke `idle` atau `thanks`) gagal, layar tetap menampilkan keranjang dan total atau QR QRIS pelanggan sebelumnya sampai `STALE_MS` (10 menit, `display-state.ts`). Server juga: `roles.go` memeriksa `MaxDisplayBytes` (6.000) pada hasil `json.Marshal` yang meng-escape `<`, `>`, `&` menjadi 6 byte (`&`), jadi 15 baris dengan nama berisi `&` dan QR 1.500 karakter bisa ditolak 413 walau sah, dan layar tidak diperbarui. Perbaikan: percobaan ulang sekali dengan jeda pendek untuk `idle` dan `thanks`, turunkan `STALE_MS` untuk fase `qris` dan `cart`, dan hitung ukuran dengan `SetEscapeHTML(false)` atau naikkan batas ke 6.500 (muatan Postgres 8.000, `stream.maxPayload` 7.000).
- p4. `display-state.ts` `received` dan `customer-display.svelte` mengabaikan `cashier_device_id`; layar yang melayani dua kasir berganti-ganti antara keranjang pelanggan A dan B, jadi pelanggan A melihat pesanan B. Spek mencatat ini sebagai asumsi; untuk privasi lebih aman layar mengikuti kasir yang terakhir menerbitkan dan mengabaikan kasir lain selama beberapa detik, atau layar dipasangkan ke satu `cashier_device_id`.
- p5. `0040_device_roles.sql`: `queue_events` bertuliskan "append only" tetapi tidak ada `create trigger ... forbid_change` seperti tabel catatan lain di `0002_rls.sql`, dan `pos_app` mendapat update dan delete lewat hak bawaan. Bukan uang (di luar ADR-0007), tetapi panggilan antrean bisa diubah atau dihapus oleh bug. Perbaikan: trigger `forbid_change`. `LockOrderForQueue` namanya mengunci tetapi tidak memakai `for update` (tidak berbahaya, hanya menyesatkan).
- p6. `core/sync/api/roles.go:34` (`IsCashier`) dan `routepolicy.go` `takesRole("")` menganggap peran kosong sebagai kasir. Hari ini `devices.role` `not null` dan `deviceByTokenHash` mengisinya, jadi aman; tetapi bila pembangun `Device` lupa mengisi `Role` (ada komentar bahwa jalur mutasi tertahan memakainya) perangkat tampil sebagai kasir penuh. Perbaikan: jadikan peran kosong ditolak di jalur HTTP dan terima kosong hanya lewat konstruktor yang eksplisit untuk jalur internal.
- p7. `kiosk.go`: `label` ditulis kios sendiri (maks 20, dibersihkan) dan ditampilkan kasir sebagai "Kios <label>" tanpa pengecekan format atau keunikan, jadi kios yang dibobol bisa meniru label kios lain; aman dari XSS karena Svelte meng-escape (tidak ada `{@html}` di `apps/pos` maupun `apps/web`). Jalur `n == 0` pada `InsertKioskOrder` menganggap id yang sudah ada sebagai kirim ulang walau milik kios atau meja lain (pesanan hilang diam-diam, tetapi hanya mungkin dengan id yang menabrak, hampir mustahil untuk UUIDv7).
- p8. Batas paket menghitung kasir saja (`CountCashierDevices`, benar menurut spek), tetapi jumlah kios, layar pelanggan, dan layar antrean per outlet tidak dibatasi dan tiap kios boleh punya 20 pesanan menunggu. Pertimbangkan batas teknis (mis. 10 per peran per outlet) di `CreatePairingCode`.
- Pencabutan: layar atau kios yang dicabut masih menerima isi keranjang lewat stream yang terbuka sampai 5 menit (`streamMaxAge`); sama dengan kasir, tetapi isi `display.state` lebih sensitif dari sinyal `change`. Pertimbangkan menutup stream perangkat yang dicabut dari `hub` saat `revoke`.

## Diperiksa dan baik

- Pasang: `role` hanya ada di baris `device_pairing_codes`, bukan di `PairInput`; `ConsumePairingCode` mengembalikan peran dari baris itu (`devices.go` `Pair`), jadi mengubah isi permintaan pasang atau kode tidak menaikkan atau menurunkan peran. Pembuatan kode butuh `device.manage` dan `PairableRoles`; kolom `role` diberi `check` di `0040`. Tidak ada endpoint yang mengubah `devices.role` (peran tetap, pasang ulang untuk ganti), dan kasir pertama (`Enroll`) selalu `cashier`.
- Kebijakan rute: `takesRole` menutup semua operasi yang tidak mendaftarkan `DeviceRoles` untuk peran selain kasir (`GET /v1/products`, `POST /v1/payment-intents`, `open-orders`, dsb. ditolak 403 `device_role_not_allowed`); operasi baru dari agen lain yang tidak mendaftarkan peran juga otomatis tertutup. Peran dibaca dari `devices.role` (`store.go deviceByTokenHash`) tiap permintaan, bukan dari token atau permintaan.
- Sync: `pushOne` memeriksa `AllowedMutation` sesudah validasi dan sebelum `hold`/`apply`, penolakan memakai `rejectWithReceipt` (`role_not_allowed`), jadi kios tidak bisa mendorong `order.complete` dan kasir tidak bisa mendorong `kiosk.order.submit`; layar tidak punya akses ke `push`/`pull`/`bootstrap` sama sekali. `Pull` memfilter `change_log` dengan `entity = any($5)` (`AllowedEntities` kasir `nil` jadi NULL, tanpa filter; kios daftar putih) dan `Bootstrap` melewati entitas yang tidak diizinkan; `fill` hanya membaca entitas yang lolos filter. Entitas kios: `category`, `product` (reader membuang `cost`), `modifier_group`, `settings` (hanya pajak, struk, nama), `business_module`; tidak ada pelanggan, kasbon, pesanan, pembayaran, tiket dapur, `fnb_qr_order`, atau data outlet lain (semua reader menyempit ke `d.OutletID`).
- SSE: `Hub.Deliver` menyaring bisnis, outlet, perangkat, lalu `Role`; peran non-kasir hanya menerima `change` atau peristiwa yang menyebut perannya. Kejadian `display.state` bertanda `customer_display` dan hello bertanda `cashier`; layar antrean, kios, dan kasir tidak menerima `display.state`. Pelanggan lintas outlet atau usaha tidak menerima apa pun karena `OutletID`/`BusinessID` berasal dari `p.OutletID` dan `p.BusinessID` token, bukan dari isi.
- `pg_notify`: satu kanal global `pos_stream`, tetapi hanya dibaca oleh proses API (`Hub.Listen`), penyaringan di dalam proses; muatan `display.state` dibatasi 6.000 byte, amplop memberi sekitar 150 byte, di bawah `maxPayload` 7.000 dan batas Postgres 8.000. Kejadian dikirim lewat `tx.Exec(pg_notify)` dalam transaksi (tidak sampai saat rollback). Isi keranjang tidak disimpan di tabel mana pun dan `Notify` tidak mencatat muatan.
- `validDisplay`: fase, jumlah baris (15), panjang nama dan qty, angka uang tidak negatif, kontrol dan karakter format Unicode dibuang, QR hanya untuk fase `qris`; angka tidak dihitung ulang di server (aturan keras 2). Layar mencetak teks lewat Svelte (tanpa `{@html}`), jadi nama menu berisi markup tidak jadi XSS.
- Antrean: `GET /v1/queue` hanya nomor dan waktu, `outlet_id` dari token, pesanan `open` atau `paid` empat jam terakhir; `queue.update` memeriksa pelaku aktif, izin `queue.call` (`auth.Effective`), pesanan dan outlet sama (`wrong_scope`), `on conflict (id) do nothing` untuk kirim ulang, dan hanya menulis baris baru (tidak mengubah pesanan atau pembayaran). Perangkat layar dan kios tidak bisa mendorongnya.
- Harga kios: `priceLines` membaca katalog dari server (harga per outlet, `Gone`, grup min dan max, opsi milik produk), kios tidak mengirim harga; memakai `salesapi.LineTotals` (satu sumber aritmetika); batas baris, jumlah, porsi total, catatan, dan `maxSubtotal` dipakai bersama pesanan QR. Modul mati dan `accepting` tertutup ditolak. Pesanan publik QR tidak bisa membaca pesanan kios (`table_id` berbeda dan `ErrOrderNotFound`).
- Penghitungan perangkat: `CountCashierDevices` dan `MaxCashierDevicesPerOutlet` menghitung peran `cashier` saja dan `register` tidak membuat laci kas untuk peran lain (`CashDrawerID` nol, `drawerOf` mengirim `null`).
- Migrasi `0040`: hanya memperluas (tidak ada drop atau rename), RLS paksa dan kebijakan `app_business_id()` pada `queue_events`, FK komposit ke outlet, pesanan, anggota, dan perangkat; `table_id` jadi nullable dan FK komposit `MATCH SIMPLE` tetap sah; `kiosk_label` dibatasi 20 karakter di basis data.
- Offline: layar pelanggan jatuh ke sambutan sendiri setelah 10 menit tanpa sinyal dan menampilkan tanda offline; layar antrean menyimpan papan terakhir dan menandai usang; kios memakai katalog lokal dan outbox (pesanan terkirim saat sambung), kasir terus berjualan tanpa layar (`displays === 0` menghentikan publish). Aturan "UI kasir tidak memanggil `fetch`" tidak dilanggar oleh komponen UI; panggilan `PUT /display/state` berasal dari `lib/api` lewat `DisplayFeed` dan tidak menulis data (relai sementara, dijelaskan di spek).
- Sinyal `change` ke layar dan kios hanya membawa nama entitas (tanpa id atau isi); paling banyak memberi tahu aktivitas outlet.

## Status perbaikan (rute pembayaran)

Semua dikerjakan di migrasi `0041` (belum digabung), `core/payments`, dan dokumen; tes integrasi pembayaran, QRIS, pencairan, dan rekonsiliasi hijau.

- **M2 diperbaiki.** `SetIntentCharge` kini mensyaratkan `provider_code = @provider_code`. Trigger `payment_intents_guard` melarang mengubah `provider_code` bersama `provider_ref` dalam satu pernyataan. `storeCharge` yang tidak mengenai baris membaca ulang tagihan: bila charge yang sama sudah tersimpan (adaptor menurunkan rujukan serupa) tidak ada tindakan, selain itu charge dianggap sisa: dicatat percobaan `failed` dan dibatalkan (upaya terbaik), tidak pernah disimpan. Tes `TestPaymentResendRacingFallbackStoresNoStrayCharge` menahan `CreateCharge` penyedia lama, memindahkan tagihan ke cadangan, lalu melepas: tagihan tetap di cadangan tanpa rujukan, cancel dipanggil dengan rujukan sisa, dan pembaruan DB yang mengubah kode dan rujukan bersamaan ditolak.
- **M3 diperbaiki.** Kontrak adaptor ditulis di `provider.RefDeriver` dan `docs/architecture/payments.md` bagian 6: cadangan sesudah timeout butuh `RefDeriver`, `Cancel`, dan kapabilitas baru `CancelTombstone` (cancel atas rujukan yang belum ada meninggalkan tombstone yang menolak create berikutnya); galat apa pun dari cancel, termasuk "tidak ditemukan", tidak pasti dan melarang cadangan. `Mock` dan `Mock2` memakai `provider.Tombstones` (memori proses) dan menolak create sesudah cancel sebagai `ErrRejected`; tanpa `Tombs` kapabilitas mati. `SetRoute` menolak `failure_or_timeout` untuk penyedia utama yang tidak memenuhi kontrak, dan `cancelSure` tetap memeriksanya saat berjalan (rute lama). Tes: `TestMocksCancelLeavesTombstoneAgainstLateCreate`, `TestPaymentTimeoutFallbackNeedsTombstone`, dan `TestPaymentFallbackRules` yang diperbarui.
- **m11 diperbaiki.** `recordAttempt` mengunci baris tagihan (`GetIntentForUpdate`) sebelum membaca `max(seq)`, sehingga penomoran per tagihan berurutan dan simpan charge tidak lagi dibatalkan oleh bentrok `unique`. Tes `TestPaymentConcurrentAttemptsGetDistinctSeq` (8 kirim ulang bersamaan, tanpa galat).
- **m12 diperbaiki.** `AddNote` membandingkan `intent_id`, `payment_id`, `order_id` dengan baris rekonsiliasi (`reconciliation_link_invalid` bila beda atau baris tidak punya), dan kiriman ulang dengan `id` serta isi yang sama mengembalikan catatan pertama (isi lain tetap 409). Diuji di `TestSettlementImportMatchAndNotes`.
- **m13 diperbaiki.** Baris pencairan: `paid_at` harus dalam 1 tahun terakhir dan tidak lebih dari 1 hari ke depan; baris dalam satu berkas paling jauh 93 hari (menjaga jendela batch). Diuji (kuno, masa depan, rentang lebar). Alur koreksi untuk baris yang konflik tetap belum ada (dicatat, di luar lingkup).
- **m14 diperbaiki.** Setelah hasil tidak pasti, tagihan yang ditutup `failed` menyimpan rujukan turunan adaptor (bila `RefDeriver`), sehingga notifikasi terlambat memetakan ke tagihan dan menjadi pembayaran yatim (`late_capture`) lewat jalur QRIS yang sudah ada. Pada cadangan yang dibatalkan dengan pasti tidak ada rujukan yang disimpan. Diuji di `TestPaymentTimeoutFallbackNeedsTombstone` (rujukan tersimpan pada tagihan `failed`); jalur menangkap uang untuk tagihan tertutup sudah dicakup tes QRIS yang ada.

## Status perbaikan (peran perangkat)

Semua dikerjakan di working tree yang sama dengan PKG-02 (migrasi `0040` diedit di tempat, belum digabung). Tes: `TestDeviceRolesOverHTTP` (9 subtes, termasuk satu baru "review fixes"), tes unit `core/devices`, `core/sync`, `platform/stream`, `http` (kebijakan rute lawan OpenAPI), `bun test src` di `apps/pos` dan `apps/web`, svelte-check keduanya.

- **P1 diperbaiki.** `staff` dihapus dari `kioskEntities`; kios tidak menerima baris staf lewat bootstrap maupun pull (tes: `staff` tidak ada di bootstrap, dan baris `change_log` entitas `staff` tidak ikut pull kios). Pilihan paling sederhana yang aman: PIN keluar per perangkat. Pemilik mengisi `exit_pin` (6 angka) di dialog kode pasang (wajib untuk kios, ditolak 422 untuk peran lain); server menyimpan hash argon2id (`auth.PINArgon`) di kolom `device_pairing_codes.exit_pin_hash` (dengan `check` hanya untuk peran kios), menyerahkannya sekali di `PairResult.exit_pin_hash`, dan tidak menulis PIN ke audit. Tablet menyimpannya di meta lokal `kiosk.exit_pin_hash`, memeriksa dengan verifier argon yang sama dan buku percobaan yang sama dengan PIN kasir (5 salah berturut-turut, kunci 5 menit; `lib/roles/exit.ts`, 4 tes). Mengganti PIN berarti memasang ulang kios; kios lama tanpa hash menampilkan petunjuk pasang ulang. Spek invarian 7 dan `offline-sync.md` diperbarui.
- **P2 diperbaiki.** Kios tidak lagi langsung ke "Pesanan terkirim": fase baru "waiting" sampai jawaban server untuk mutasi itu lewat `onAnswers` transport (`outcomeOf`). Hanya `applied` atau `duplicate` menampilkan nomor. `rejected` (dan `needs_review`) menampilkan kalimat Indonesia per kode (`module_not_active`, `qr_closed`, `kiosk_pending_limit`, `kiosk_rate_limited`, `unknown_item`, `invalid_selection`, lainnya umum) dan mengembalikan keranjang. Offline: "Menunggu koneksi"; lewat 30 detik tanpa jawaban: "mohon panggil petugas". Tombol "Kirim pesanan" mati bila `fnb.qr_order` mati di salinan lokal `business_module` atau perangkat offline (`kiosk-submit.ts`, 11 tes).
- **p1 diperbaiki.** Batas 5 pesanan per menit per kios (`kiosk_rate_limited`, `CountRecentOfKiosk`); kirim ulang id yang sama dicek lebih dulu dan tidak kena batas (juga tidak kena batas 20 menunggu). Tes integrasi: pesanan ke-6 ditolak, kirim ulang sukses.
- **p2 diperbaiki.** Publish layar paling cepat tiap 100 ms per perangkat (429); `hello` dikumpulkan satu per 10 detik per outlet (jawaban 204 tanpa sinyal). Batas ini di memori per instans API (dicatat di spek). Tes integrasi untuk keduanya.
- **p3 diperbaiki.** Server mengukur seluruh kejadian SSE sebagaimana dikirim (setelah escape; `MaxDisplayBytes` 6.900 di bawah 7.000 milik NOTIFY), jadi keadaan sah tidak lagi ditolak diam-diam karena `&`; lebih besar dijawab 413 yang jelas. Klien: publish tanpa jawaban diulang 2, 4, 6 detik, keepalive tiap menit selama keranjang atau QR tampil, dan `STALE_MS` layar turun dari 10 ke 3 menit. Tes TS: retry dan keepalive.
- **p4 diperbaiki.** Layar mengikuti kasir yang sedang ditampilkannya (`cashier_device_id`) sampai kasir itu idle atau diam 20 detik; keranjang kasir lain diabaikan (`received` dengan `from`, `FOLLOW_MS`). Tes unit dua kasir.
- **p5 diperbaiki.** Trigger `queue_events_append_only` (`forbid_change`) di `0040`; reset seed sudah menangani semua trigger `forbid_change`. (`LockOrderForQueue` yang tidak memakai `for update` tidak diubah: tidak berbahaya, dicatat.)
- **p6 diperbaiki.** Peran kosong gagal tertutup: `IsCashier` hanya benar untuk `cashier`, `takesRole("")` menolak, `AllowedEntities` perangkat tanpa peran kosong. Pembangun `Device` yang sah (`syncDevice` admin, tes) kini mengisi `RoleCashier` secara eksplisit. Tes unit.
- **p7 diperbaiki.** Label divalidasi `^[A-Z0-9]{1,8}-[0-9]{1,6}$` (`invalid_payload`). Jalur `n == 0` kini memeriksa pemilik id (`KioskOrderOwner`): sukses hanya bila pesanan itu milik kios yang sama, selain itu `invalid_payload`. Tes: label `<script>`, id kios lain. Label tetap tidak dijamin unik antar kios (dicatat; kasir juga melihat kode perangkat lewat kios yang mengirim).
- **p8 diperbaiki.** Paling banyak 10 perangkat aktif ditambah kode terbuka per peran non-kasir per outlet, dapat diatur lewat `DEVICE_ROLE_LIMIT` (config, 1 sampai 100); 422 `device_role_limit`. Tes integrasi. Catatan: `.env.example` belum memuat `DEVICE_ROLE_LIMIT` (hanya dokumen spek dan config).
- **Pencabutan diperbaiki.** `Revoke` mengirim sinyal `device.revoked` dalam transaksinya; `Hub.Deliver` menutup stream perangkat itu dengan `bye` alasan `revoked`. Tes integrasi: stream layar pelanggan berakhir seketika sesudah revoke.

## PIN pemilik & PIN keluar kios

Peninjau independen (bukan penulis kode). Cakupan: `owner-enroll.svelte`, `lib/api/enroll.ts`, `PATCH /v1/staff/{id}` dipakai ulang, `member_id` di `GET /v1/auth/session`, `owner_pin_http_integration_test.go`, urutan PIN supervisor refund, PIN keluar kios (migrasi 0040, `PairResult.exit_pin_hash`, `lib/roles/exit.ts`). Tidak ada kode yang diubah.

Tidak ada blocker.

### Major

**M1. Keunikan PIN menjadi oracle tebakan PIN pemilik (dan staf lain) bagi manajer.** `apps/api/internal/core/staff/staff.go:524-538` (`uniqueHash`), rute `apps/api/internal/http/routepolicy.go:145`. Skenario: manajer (punya `staff.manage`, boleh mengubah PIN-nya sendiri dan staf non-pemilik) mengirim `PATCH /v1/staff/{id-sendiri}` dengan `{"pin":"000000"}`, `000001`, dan seterusnya. Jawaban `409 pin_taken` berarti ada staf aktif lain, termasuk pemilik, yang memakai PIN itu. Satu juta tebakan menemukan PIN 6 digit pemilik (kasir 4 digit: 10.000 tebakan). Tidak ada pembatas laju di rute ini (hanya `Sensitive` = password ulang tiap 15 menit, dan ia bisa diperbarui dengan password manajer sendiri); tebakan yang gagal tidak diaudit. Dengan PIN pemilik, manajer menyetujui diskon/refund atas nama pemilik di tablet (pemilik kini selalu punya hash, jadi selalu jadi target). Tes yang ada hanya mencakup akun luar dan kasir, bukan manajer. Perbaikan: (a) batasi laju per sesi/pengguna untuk `PATCH /staff` dengan `pin` (mis. 10 per jam, 429) dan catat audit konflik PIN; (b) pertimbangkan membuang keunikan PIN (login memilih nama dulu, jadi keunikan bukan syarat login; ADR 0011) atau hanya menegakkannya untuk peran sama; (c) tambah tes manajer lawan pemilik. Biaya argon2 per staf per tebakan (8 MiB) juga membuat rute ini bisa dipakai untuk membebani CPU: perlu batas laju yang sama.

**M2. PIN supervisor refund diminta sebelum jumlah diketahui.** `apps/pos/src/routes/kasir/+page.svelte:327-340` (`startRefund`), `engine-refund.ts` (grant hanya terikat `refund id`; server `core/sales/refund.go:167` hanya mencocokkan `target_id`, tidak jumlah/pesanan). Skenario: supervisor memasukkan PIN pada layar yang hanya berisi teks umum (`approvalFirst`, tanpa nomor pesanan atau jumlah), lalu kasir bebas mengisi refund apa pun dalam 60 detik terhadap pesanan yang dipilih, termasuk "semua" ditambah semua tunai. Sebelumnya jumlah tampil saat PIN diminta, jadi supervisor menyetujui angka yang ia lihat. Mengendurkan pemisahan tugas yang jadi alasan `order.refund`. Perbaikan: tampilkan nomor pesanan dan total sisa maksimum di layar PIN pertama, dan wajibkan PIN kedua (atau konfirmasi supervisor) bila jumlah akhir melebihi yang ditampilkan; atau kembalikan ke urutan form lalu PIN. Tambahan: server tidak menegakkan TTL 60 detik pada `approved_at` (jam perangkat), jadi 60 detik hanya aturan klien; tidak baru, tetapi urutan baru membuat jendelanya relevan.

### Minor

- **m1. `pinSaved` tidak direset saat ganti usaha.** `owner-enroll.svelte:48,54,114` dan `pickBusiness` (baris 74-93): bila PIN sudah disimpan untuk usaha A lalu pemasangan gagal dan pengguna pindah ke usaha B, `needsPin` tetap false sehingga B terpasang tanpa PIN pemilik (pemilik tidak muncul di layar PIN kasir). Perbaikan: reset `pinSaved`, `pin`, `pin2` di `pickBusiness`.
- **m2. `hasPin` gagal terbuka.** `enroll.ts` `hasPin`: galat jaringan, 403, atau 5xx dibaca "tidak punya PIN", lalu layar meminta PIN baru dan `PATCH` menimpa PIN lama tanpa PIN lama. Dibatasi karena butuh sesi segar dan `staff.manage`, tetapi pemilik yang sudah punya PIN bisa menimpa tanpa sengaja saat jaringan buruk. Perbaikan: pisahkan hasil `unknown` dari `false` dan minta coba lagi.
- **m3. Sesi pemilik bisa tertinggal di tablet.** `owner-enroll.svelte` `onDestroy` dan `enroll.ts` `signOut` menelan galat; bila offline atau aplikasi dimatikan antara masuk dan pasang, cookie `HttpOnly` sesi pemilik (token hidup sampai kedaluwarsa, reauth 15 menit) tetap di penyimpanan tablet toko. Token sesi tidak disimpan di IndexedDB atau meta (hanya cookie), dan `csrf` hanya di memori; jadi risikonya terbatas pada sisa cookie. Perbaikan: coba lagi `signOut` saat layar `/pasang` dibuka berikutnya, dan tetapkan umur sesi pendek untuk jalur ini.
- **m4. Input PIN `autocomplete="new-password"`** dapat memancing pengelola kata sandi peramban menawarkan menyimpan PIN pemilik sebagai kredensial. Pakai `autocomplete="off"` dengan `inputmode="numeric"`.
- **m5. Hash PIN pemilik turun ke semua tablet usaha** (`staff` bootstrap/pull, pemilik `all_outlets`). Hash argon2id `PINArgon` (8 MiB, t=2) atas 6 digit hanya 1.000.000 kandidat: orang dengan akses devtools ke penyimpanan tablet bisa memecahkannya secara luring dalam menit sampai jam. Dicatat dan diterima di ADR 0011 dan security.md, tetapi pemilik adalah PIN paling berharga; sebut eksplisit di security.md, dan pertimbangkan menurunkan pemilik ke tablet yang dibuat oleh pemilik saja atau menaikkan biaya argon2 hanya untuk peran di atas supervisor.
- **m6. PIN keluar kios: hash luring dan penahan percobaan hanya di klien.** `lib/roles/exit.ts`, `core/devices/devices.go:133-150` (argon `PINArgon`, 6 digit). Hash ada di meta `kiosk.exit_pin_hash`; buku percobaan (5 salah, kunci 5 menit) di meta yang sama, jadi siapa pun yang bisa membaca penyimpanan perangkat bisa memecahkan hash secara luring atau menghapus buku percobaan. Pelanggan di depan kios hanya lewat UI mendapat sekitar 1.440 tebakan per hari, aman; ancaman nyata hanya akses devtools/ADB. Konsisten dengan keputusan P1 dan ADR 0011 (diterima). Perbaikan bila ingin lebih keras: kunci kios secara Android (screen pinning) dan matikan devtools pada build kios.
- **m7. Baris kode pasang menyimpan `exit_pin_hash` sampai `DeleteStalePairingCodes` (24 jam)**, termasuk kode yang sudah terpakai. Hanya hash, di basis data; bisa dikosongkan saat kode dipakai (`update ... set exit_pin_hash = null`) agar tidak ada salinan kedua. Tidak urgensi.
- **m8. Tes tidak mencakup:** manajer terhadap pemilik (lihat M1), ganti usaha (m1), PIN kedua yang sama pada staf lain di usaha yang sama (409 sudah diuji di tes staf, bukan di tes ini), `reauth_required` setelah 15 menit di layar pasang (pesan `reauth` ada, jalur tidak diuji).

### Diperiksa dan baik

- **Non-pemilik atau usaha lain tidak bisa mengatur PIN lewat jalur ini.** `routepolicy.go:145` menetapkan `byUser`, `Business`, `StaffManage`, `Sensitive`. `authmw.go:125-160`: sesi cookie, CSRF wajib untuk metode non-aman, `svc.Member(user, X-Business-Id)` (bukan anggota = galat sebelum handler), izin `staff.manage` (kasir dan supervisor ditolak 403), reauth 15 menit. `staff.go:215-300`: `GetStaffForUpdate` di dalam `tenant.Tx` (RLS, id usaha lain = 404), `CanModifyMember` (manajer tidak boleh menyentuh pemilik), `checkTarget` untuk cakupan outlet. Tes mencakup akun luar (403/404) dan kasir (403).
- **`member_id` tidak membocorkan apa pun.** `auth_handlers.go:265-269`: hanya id keanggotaan milik pengguna itu sendiri pada usaha miliknya, di sesi yang diautentikasi, `noStore`. Bukan id usaha lain, dan id keanggotaan sendiri bukan rahasia (tampil di `GET /staff`); kemampuan tetap ditentukan oleh server per permintaan, bukan oleh id.
- **PIN tidak ada di log, audit, atau respons.** `AccessLog` hanya mencatat pola rute, bukan isi atau kueri; `changed()` mencatat nama kolom tanpa PIN; tes memastikan `data::text` audit tidak berisi PIN dan respons `Staff` hanya `has_pin`. Hash argon2id disimpan di `memberships.pin_hash`. PIN pemilik hanya di memori komponen dan dihapus sesudah simpan; di jaringan hanya lewat TLS.
- **CSRF dan CORS.** Cookie sesi `HttpOnly`, `SameSite=Lax`, `Secure` di https; `X-CSRF-Token` wajib tiap permintaan perubahan dan diverifikasi terhadap sesi; CORS memakai daftar asal persis dengan `Allow-Credentials` (tanpa wildcard, `ParseOrigins` menolak). Situs lain tidak bisa memicu `PATCH` karena tidak bisa membaca token CSRF (cookie `csrf_token` tidak bisa dibaca lintas asal). Catatan: `SameSite=Lax` berarti asal POS dan API harus satu situs; itu sudah diuji ujung ke ujung oleh gelombang sebelumnya.
- **Pesan `pin_taken` pada pemasangan pemilik** tidak membocorkan lebih dari yang boleh diketahui pemilik (pemilik berwenang atas seluruh staf); risiko oracle hanya untuk peran yang lebih rendah (lihat M1).
- **Token sesi di tablet.** Tidak ada penyimpanan token sesi di meta/IndexedDB; `signOut` dipanggil sesudah `enroll` dan saat layar dilepas; tablet hanya menyimpan token perangkat.
- **Pemasangan ulang aman.** Mengirim PIN yang sama lagi dengan `id` sendiri dikecualikan dari cek keunikan (`ExcludeID: self`), jadi percobaan ulang sesudah pemasangan gagal tidak menghasilkan `pin_taken`.
- **Grant refund.** `isFresh` 60 detik di klien, terikat `refund id` (dibuat sekali di `startRefund`), approver tidak boleh sama dengan pelaku (klien dan server `approver_invalid`), grant dibuang saat dialog ditutup (`refunding = null`), kedaluwarsa memunculkan PIN kedua dengan id yang sama (idempoten). Server memeriksa hak approver pada `approved_at` dan menolak `approved_at` di masa depan relatif terhadap mutasi (`approval.go:107`).
- **PIN keluar kios.** Hash argon2id bergaram per kode, dikirim sekali (`noStore` di `devices_handlers.go:85,104`), PIN tidak masuk audit (`devices.go:186-188` hanya `outlet_id` dan `role`), ditolak untuk peran selain kios (422), 6 digit divalidasi regex di server, hanya hash di meta tablet, penahan 5 salah/5 menit dibagi dengan buku PIN kasir dan memotong kunci bila jam dimundurkan (`AttemptBook.read`).

## Status perbaikan (PIN)

| Butir | Status | Catatan |
|---|---|---|
| M1 oracle keunikan PIN | Selesai | Masuk dan persetujuan selalu memilih orang dari daftar nama lebih dulu, lalu memeriksa PIN terhadap hash orang itu saja (`cashier/pin/login.ts`, `cashier/approval.ts`; server memakai `approver_id`, bukan pencarian dari PIN). Tidak ada jalur yang mengenali orang dari PIN, jadi cek keunikan dihapus (fungsi `hashPIN` di paket staf) dan 409 `pin_taken` hilang. Perubahan PIN dibatasi per akun: lebih dari 10 dalam 10 menit ditolak 429 `rate_limited`. Karena tidak ada lagi percobaan yang ditolak, tidak ada konflik yang perlu diaudit; tiap perubahan PIN tetap tercatat di audit (`pin_reset`, tanpa PIN). Tes: `TestOwnerPinWhilePairing` (manajer menebak: PIN pemilik dan tebakan salah dijawab sama; manajer tidak bisa mengubah pemilik; batas laju), `TestStaffOverHTTP` diperbarui. Spec: `docs/specs/staff.md` aturan 3 dan 9, `security.md`. |
| M2 PIN supervisor refund | Dikembalikan | Urutan formulir lalu PIN; teks persetujuan menyebut jumlah dan nomor struk. Server tidak menegakkan umur 60 detik: spec (`auth-and-roles.md` bagian persetujuan) menyerahkannya ke perangkat, dan `approved_at` serta `created_at` sama-sama jam perangkat, jadi pemeriksaan server hanya menambah penolakan palsu pada perangkat dengan jam bergeser tanpa menambah keamanan nyata. Dicatat, tidak dikerjakan. |
| m1 `pinSaved` saat ganti usaha | Selesai | `pickBusiness` mereset PIN dan `pinSaved`. |
| m2 `hasPin` gagal terbuka | Selesai | Hasil `yes`/`no`/`unknown`; `unknown` menampilkan "Coba lagi" dan menahan tombol pasang. Tes di `enroll.test.ts`. |
| m3 sesi pemilik tertinggal | Selesai (upaya terbaik) | `signOut` dicoba dua kali; layar pemilik memanggil `clearStale` saat dibuka (menutup sesi yang tertinggal). Umur sesi pendek tidak diubah. |
| m4 autocomplete | Selesai | `autocomplete="off"` dengan `inputmode="numeric"`. |
| m5 hash PIN pemilik di semua tablet, m6 PIN keluar kios di klien | Diterima | Dicatat eksplisit di `docs/architecture/security.md`. |
| m7 `exit_pin_hash` di baris kode pasang | Selesai | `ConsumePairingCode` mengosongkan kolom saat kode dipakai (tanpa migrasi); tes di `device_roles_integration_test.go`. |
| m8 tes | Selesai | Manajer terhadap pemilik, ganti usaha (logika di layar; tidak ada tes komponen), `unknown` pada `hasPin`; jalur `reauth` tetap hanya dipetakan di klien. |
