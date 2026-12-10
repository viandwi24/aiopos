# Spec modul: Loyalti dan promo (`loyalty.promo`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/loyalty` (API publik di `loyalty/api`); kasir `apps/pos/src/lib/modules/loyalty`; admin `apps/web/src/lib/loyalty` |
| Fitur | MOD-05 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `loyalty.promo` |
| Migrasi | `db/migrations/0030_loyalty_promo.sql`, `db/migrations/0054_loyalty_advanced.sql` (PAR-12) |
| Rujukan | `docs/architecture/module-system.md` (3.3 kait, 3.4 slot), `docs/architecture/events.md`, `docs/specs/sales.md` (CORE-12 diskon), `docs/specs/customers.md`, `docs/decisions/0006-money-integer-rupiah.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pelanggan yang dicatat di kasir mengumpulkan poin dan naik tingkat; pemilik membuat promo berjadwal (happy hour, akhir pekan, minimal belanja) dan poin bisa ditukar menjadi potongan harga. Kasir tetap secepat tanpa modul: tidak ada layar baru dan tidak ada pengaturan wajib.

## Prinsip

1. **Mati secara bawaan, tanpa langkah tambahan.** Selama modul mati kasir tidak berubah satu ketuk pun. Setelah dinyalakan, modul langsung bekerja dengan nilai bawaan (Rp10.000 = 1 poin, 1 poin = Rp100 saat ditukar, paling banyak 50% subtotal) tanpa mengisi pengaturan apa pun. Promo dan tingkat baru ada bila pemilik membuatnya.
2. **Uang tidak disentuh.** Promo dan poin yang ditukar sampai ke pesanan hanya sebagai **diskon biasa** (CORE-12: persen atau nominal, pada pesanan atau pada baris) dengan alasan berawalan `modul:`. Perhitungan total tetap di `sales/money` (Go) dan `packages/contracts/src/money` (TS); tidak ada kait `pricing.adjust`. Lihat "Mengapa bukan kait `pricing.adjust`".
3. **Buku poin hanya bertambah.** Poin dicatat di `loyalty_points_ledger` (aturan keras 3). Koreksi dan pengembalian adalah baris baru. Saldo adalah cache yang ditulis dalam transaksi yang sama dengan barisnya.
4. **Bilangan bulat.** Poin bilangan bulat; semua pembagian dibulatkan ke bawah (kecuali persen diskon, setengah naik seperti inti). Tanpa float.
5. **Offline.** Kasir menghitung promo dan batas tukar dari data lokal. Server memeriksa saldo dan menolak penukaran yang melebihi saldo.

## Aturan

### Poin diperoleh

1. Saat `order.paid` untuk pesanan yang punya `customer_id`, pelanggan mendapat `lantai(total / earn_amount) × earn_points` poin, lalu dikali pengali tingkatnya (`earn_multiplier_bp`, 10000 = 1x) dan dilantaikan. `total` adalah total pesanan sebagaimana dibayar (setelah diskon, termasuk pajak, layanan, pembulatan): hanya itu yang dibawa kejadian.
2. Pengali memakai tingkat pelanggan dari poin seumur hidup **sebelum** pesanan ini.
3. Pesanan tanpa pelanggan, atau pelanggan yang tidak dikenal server, tidak menghasilkan poin. Total nol tidak menghasilkan baris.
4. Idempoten dua lapis: dispatcher mencatat pengiriman bersama efeknya, dan buku menolak `source_key` kembar (`earn:<order_id>`). Satu pesanan paling banyak satu baris `earn`.
5. Perolehan satu pesanan dibatasi 1.000.000.000 poin (agar hitungan bulat tidak meluap).

### Poin dikembalikan

6. `refund.created`: poin yang diperoleh pesanan itu ditarik sebesar `lantai(poin_diperoleh × total_refund / total_pesanan)`, tidak lebih dari sisa yang belum ditarik. Refund yang menutup pesanan (`order_status = refunded`) menarik semua sisa dan mengembalikan poin yang ditukar pesanan itu. `source_key` `reverse:<refund_id>`.
7. `order.voided`: seluruh poin pesanan ditarik dan poin yang ditukar dikembalikan (`reverse:<order_id>`, `restore:<order_id>`). Pesanan lunas tidak dibatalkan tetapi di-refund (CORE-23); aturan ini menutup tagihan yang sempat menukar poin.
8. Penarikan boleh membuat saldo di bawah nol (pelanggan sudah memakainya). Saldo minus tidak bisa dipakai menukar, dan tampil apa adanya di admin.

### Poin per barang (PAR-12)

24. Pemilik boleh membuat **aturan poin** untuk satu produk atau satu kategori (`loyalty_point_rules`): `per_unit` (N poin tiap satuan terjual, jumlah pecahan dilantaikan: 1,5 gelas x 3 poin = 4) atau `per_amount` (N poin tiap kelipatan Rp X dari nilai baris setelah diskon, dilantaikan). Satu produk atau kategori punya satu aturan aktif (409 `loyalty_rule_taken`); aturan produk menang atas aturan kategori. Aturan boleh dimatikan atau diarsipkan.
25. Tanpa aturan, atau bila tak ada baris pesanan yang cocok, perolehan persis seperti aturan 1 (baris pesanan bahkan tidak dibaca). Baris yang cocok memberi poin menurut aturannya dan **keluar dari hitungan per rupiah**: nilai barisnya (setelah diskon) dan bagian pajaknya yang tersimpan dikurangkan dari `total` sebelum `lantai(base / earn_amount) x earn_points`; dasar tidak pernah di bawah nol. Pengali tingkat (aturan 1) berlaku pada jumlah semuanya, dilantaikan satu kali. Batas 1.000.000.000 poin tetap.
26. Aturan dievaluasi di penanganan `order.paid` yang sama (satu baris `earn:<order_id>`; urutan jaminan idempoten tidak berubah). Kategori dan produk dibaca dari katalog server, bukan dari klaim perangkat. Refund menarik poin proporsional seperti aturan 6 (porsi dari total pesanan, atas seluruh poin yang diperoleh pesanan itu, termasuk poin aturan).
27. Baris hadiah (aturan 29) tidak memberi poin dan tidak ikut dasar rupiah. Hitungan ini hanya di server (`EarnPointsWithRules`, tes Go); perangkat tidak menampilkan poin yang akan didapat, jadi tidak ada kembaran TypeScript dan tidak ada vektor bersama. Tidak ada rupiah yang berubah: yang dihitung hanya poin.

### Hadiah barang (PAR-12)

28. Katalog hadiah (`loyalty_rewards`): nama, satu varian barang, biaya poin per satuan, aktif atau tidak, dapat diarsipkan. Kasir menerima daftar hadiah yang aktif di entitas `loyalty_program` (`rewards`, dengan `product_id` dari katalog).
29. Di layar bayar (slot `cashier.payment_panel`) pelanggan yang aktif dan punya poin cukup (saldo yang diketahui perangkat, dikurangi tukar di kotak keluar, penjualan di kotak keluar yang memuat hadiah, poin yang sudah dipakai keranjang ini) melihat satu tombol per hadiah yang terjangkau: "Nama (N poin)". Satu ketuk menambah satu satuan barang itu ke keranjang dan memberinya **diskon baris 100%** dengan alasan `modul:hadiah:<id hadiah>`. Itu diskon biasa: harga baris 0, pajak dan total dihitung `sales/money` seperti diskon baris lain; tidak ada rumus uang baru dan tidak ada vektor uang baru. Stok berkurang seperti penjualan biasa. Tanpa hadiah yang terjangkau tidak ada tombol dan tidak ada langkah tambahan.
30. **Verifikator V3 (`modul:hadiah:<id>`).** Ya hanya bila modul menyala, diskonnya diskon baris persen 100% (jumlahnya sama dengan harga kotor baris), hadiahnya ada, aktif, belum diarsipkan dan variannya sama dengan varian baris, pesanan punya pelanggan yang dikenal dan aktif, jumlah baris tepat satu satuan (baris berisi lebih dari satu satuan bukan baris hadiah), dan saldo server cukup untuk biaya hadiah. Verifikator sekaligus mengambil poinnya (baris `redeem` dengan kunci `reward:<id baris>` dan catatan "Hadiah: nama") dalam transaksi penjualan: pesanan yang dikirim ulang tidak menarik dua kali, dan baris gratis tidak pernah ada tanpa poinnya. Jawaban "tidak" (saldo kurang, hadiah mati, varian lain, member nonaktif, modul mati) membuatnya diskon biasa: batas kasir dan persetujuan berlaku, dan tanpa persetujuan tersimpan dengan `discount_unapproved`. Ini perubahan satu baris di `core/sales` (`ModuleDiscountLine.QtyMilli`); tidak ada mutasi baru.
31. Refund penuh atau pembatalan mengembalikan poin hadiah bersama poin tukar lain (`restore:<order_id>`, aturan 6 dan 7). Refund sebagian tidak mengembalikan poin hadiah.
32. Dua tablet offline bisa menukar hadiah dengan saldo yang sama: yang kedua tidak lolos verifikasi (aturan 30). Karena hadiah tidak punya mutasi sendiri, tablet mengurangi saldo yang ia ketahui dengan membaca penjualan yang masih di kotak keluar (`pendingRewardPoints`), jadi satu tablet tidak menukar dua kali sebelum sinkron.

### Impor, reset, dan aktif massal (PAR-12)

33. **Impor poin** (`POST /v1/loyalty/points/import`, `.xlsx` atau `.csv`, paling banyak 5.000 baris dan 2 MB): kolom `nomor HP` atau `nama` (mengenali pelanggan yang sudah ada; tidak pernah membuat pelanggan), `poin`, `catatan` (opsional). `mode=set` membuat saldo sama dengan angka berkas (selisihnya satu baris koreksi), `mode=add` menambahkan angkanya (negatif mengurangi; hasil di bawah nol ditolak `below_zero`). `note` (alasan) wajib dan ditulis di tiap baris koreksi (ditambah catatan baris bila ada). Tidak menimpa: yang ditambah selalu baris `adjust` baru; saldo yang sudah sama tidak menulis apa pun, jadi berkas yang sama dua kali dengan `set` tidak mengubah apa-apa. Satu baris salah membatalkan seluruh berkas; `dry_run` hanya melapor. Dicatat di log audit.
34. **Reset massal** (`POST /v1/loyalty/points/reset`): untuk tiap pelanggan yang saldonya tidak nol (atau hanya yang dipilih, paling banyak 1.000) ditulis satu baris `adjust` yang menolkan saldo, alasan wajib. Riwayat tidak dihapus dan poin seumur hidup (tingkat) tidak berubah. `id` dari klien menjadi kunci (`reset:<id>:<pelanggan>`): dikirim ulang tidak mengulang. Dicatat di log audit.
35. **Aktif atau nonaktif massal** (`POST /v1/loyalty/members/status`, paling banyak 1.000): member nonaktif (`loyalty_balances.active = false`) tidak mendapat poin baru dari `order.paid`, tidak lolos verifikasi tukar poin dan hadiah, dan mutasi `loyalty.redeem`-nya ditolak `inactive_member`. Saldo, riwayat, dan koreksi tetap. Perangkat menerima `active` di `loyalty_balance` dan tidak menawarkan poin atau hadiah.

### Tingkat

9. Tingkat ditentukan oleh `lifetime_points` (jumlah baris `earn` dan `reverse_earn`; tukar dan koreksi tidak mengubahnya). Tingkat dengan `min_points` tertinggi yang tidak melebihi poin seumur hidup berlaku. Tanpa tingkat dibuat, semua pelanggan pengali 1x.
10. Tingkat tidak dihapus, hanya diarsipkan. `min_points` unik di antara tingkat aktif (409 `loyalty_tier_taken`). Pengali 1x sampai 10x.

### Menukar poin

11. Di layar bayar (slot `cashier.payment_panel`) pelanggan yang dipilih dan punya saldo menampilkan satu tombol "Pakai N poin" (N = batas tertinggi yang boleh). Satu ketuk menjadikannya diskon pesanan nominal `N × redeem_value` dengan alasan `modul:poin:N`. Pesanan hanya punya satu diskon pesanan, jadi tombol tidak muncul bila sudah ada diskon pesanan.
12. Batas N: `min(saldo, lantai(lantai(subtotal × redeem_max_bp / 10000) / redeem_value))`; di bawah `redeem_min_points` berarti tidak bisa. `subtotal` setelah diskon baris. Saldo yang dipakai kasir adalah saldo yang diketahui perangkat (lihat offline).
13. **Server memverifikasi setiap diskon `modul:`.** Diskon berawalan `modul:` baru lolos dari batas diskon kasir dan PIN supervisor bila modul pemiliknya menyatakan benar saat `order.complete` diproses (lihat "Verifikasi diskon modul"). Selain itu ia diperlakukan seperti diskon biasa: batas kasir dan persetujuan berlaku, dan tanpa persetujuan penjualan tetap tersimpan dengan tanda `discount_unapproved` di "Perlu ditinjau".
14. Saat pesanan disimpan, perangkat menulis mutasi `loyalty.redeem` tepat setelah `order.complete` dalam transaksi lokal yang sama (pola `receipt.link`). Poin sebenarnya sudah diambil server saat memverifikasi diskon poin (aturan V2), sehingga `loyalty.redeem` yang menyusul hanya mendapati penukaran itu sudah tercatat (`redeem:<order_id>`) dan tidak menarik dua kali. Mutasi itu tetap berdiri sendiri bila diskonnya tidak lolos verifikasi: server menolaknya bila saldo di bawah `points` (`insufficient_points`), pelanggan tidak dikenal (`unknown_customer`), pesanan belum ada di server (`unknown_order`: penukaran butuh penjualannya) atau milik pelanggan lain (`order_customer_mismatch`), isi salah (`invalid_payload`), atau modul mati (`module_inactive`); kasir tanpa izin `loyalty.redeem` ditandai `actor_permission`. Bila pesanan itu sudah punya penukaran (diambil saat verifikasi) dengan poin atau pelanggan yang berbeda, mutasi ditandai `redeem_mismatch` untuk ditinjau dan tidak menarik apa pun.

### Promo berjadwal

15. Promo: nama, `active`, rentang tanggal (opsional, tanggal lokal usaha, termasuk), hari (`days_mask`: bit 0 = Senin sampai bit 6 = Minggu), jam (menit sejak tengah malam lokal `[mulai, selesai)`, opsional), minimal subtotal, khusus member (butuh pelanggan di pesanan), cakupan dan hadiah.
16. Cakupan `order`: diskon pesanan; `items`: diskon baris untuk setiap baris yang cocok dengan produk atau kategori (kosong keduanya = semua baris), melewati baris yang sudah punya diskon. Hadiah `percent` (basis poin, 1 sampai 10.000) atau `amount` (rupiah, dipotong ke dasarnya).
17. Perangkat menilai promo di keranjang dari data lokal (`evaluatePromos`, vektor L3). Bila ada yang berlaku, kepala keranjang (slot `cashier.order_header`) menampilkan satu baris "Promo X: hemat RpY" dengan satu tombol "Pakai". Yang ditawarkan satu saja: hemat terbesar, seri ke id lebih kecil. Tidak ada promo yang jalan sendiri; kasir menekan Pakai. Menekan lagi (atau memakai menu diskon biasa) menghapusnya.
18. Promo berjadwal memakai alasan `modul:promo:<id>`; tanpa persetujuan hanya bila lolos verifikasi server (aturan V1).
19. Zona waktu: tanggal, hari, dan menit dihitung dengan zona waktu usaha dari pengaturan yang sudah ada di perangkat.

### Verifikasi diskon modul

Inti tidak percaya pada alasan `modul:` yang dikirim perangkat: perangkat yang diubah bisa memberi diskon bebas dengan alasan itu. Karena itu `core/sales` menyediakan antarmuka kecil di `core/sales/api` (`DiscountVerifier`, didaftarkan per awalan alasan lewat `RegisterDiscountVerifier`) dan tidak mengimpor modul apa pun. Modul ini mendaftarkan verifikatornya saat start (`loyalty.RegisterVerifiers`). Saat `order.complete` memeriksa tiap diskon (`checkDiscounts`), alasan berawalan `modul:` dikirim ke verifikator, di transaksi penjualan yang sama, dengan jumlah yang dihitung server. Jawaban "ya" membebaskan diskon dari batas dan persetujuan; jawaban "tidak", modul mati, atau awalan tanpa verifikator berarti diskon biasa (batas kasir berlaku; di atasnya tanpa persetujuan ia ditandai `discount_unapproved` untuk ditinjau; penjualan tetap tersimpan karena pelanggan sudah membayar). Tanda itu hanya muncul bila diskon melebihi batas pemberinya (batas bawaan kasir 0%); bila pemilik menaikkan batas peran, diskon `modul:` yang tidak lolos verifikasi di bawah batas itu diterima seperti diskon biasa, dan jejaknya hanya alasan di baris diskon dan, untuk poin, penolakan `loyalty.redeem`.

- **V1, promo (`modul:promo:<id>`).** Ya hanya bila modul menyala, promo ada, `active` dan tidak diarsipkan, dan server mengevaluasi ulang promo dengan aturannya sendiri (`promo_eval.go`, kembaran Go dari `promo.ts`, memakai vektor L3 yang sama): jadwal (tanggal, hari, jam) pada zona waktu usaha di waktu penjualan menurut jam perangkat (`closed_at`, bila kosong `created_at`), minimal subtotal terhadap subtotal setelah diskon baris yang dihitung server, khusus member (pesanan punya pelanggan), cakupan (diskon pesanan untuk promo `order`; diskon baris untuk promo `items` dengan produk dan kategori dari katalog, bukan dari klaim perangkat), serta jenis, nilai, dan jumlah diskon sama persis dengan hadiah promo (nominal dipotong ke dasarnya, persen dibulatkan setengah naik).
- **V2, poin (`modul:poin:<n>`).** Ya hanya bila modul menyala, `n` adalah bilangan bulat positif tanpa nol di depan, pesanan punya pelanggan yang dikenal, diskonnya satu diskon pesanan nominal bernilai `n × redeem_value`, `n` tidak melebihi batas tukar (`RedeemCap`: saldo server dan bagian subtotal yang diizinkan), dan saldo cukup. Verifikator sekaligus mengambil poinnya (`redeem:<order_id>`) dalam transaksi penjualan, jadi diskon poin tidak pernah ada tanpa poin yang berkurang; pesanan yang dikirim ulang tidak menarik dua kali.
- **Pelanggan dan jam.** Untuk promo khusus member, pelanggan harus ada di usaha ini (id sembarang tidak dianggap member). Penjualan yang dicap lebih dari 10 menit di depan jam server tidak dianggap "sekarang" dan promonya tidak lolos verifikasi.
- **Jam perangkat.** Jadwal promo bertumpu pada jam perangkat, seperti seluruh penjualan offline; perangkat yang jamnya diatur ulang bisa memenuhi jadwal. Batas risikonya: hanya promo yang memang ada, aktif, dan sama persis hadiahnya.

### Mengapa bukan kait `pricing.adjust`

`module-system.md` 3.3 menyediakan kait itu untuk modul yang ikut menghitung total. Modul ini memilih tidak memakainya:

- Diskon pesanan dan diskon baris sudah ada, sudah punya alasan, persetujuan, dan vektor uji (V6, V7, V10). Promo dan poin cukup memilih nilai dan memasangnya; angka yang tercetak di struk dan masuk laporan datang dari jalur yang sama dengan semua diskon.
- Kait menambah satu titik di `sales/money` yang harus identik di Go dan TS untuk setiap modul pemakainya, dan mengubah rumus uang (aturan keras 2). Biayanya lebih besar dari manfaatnya karena kasir toh menekan satu tombol untuk memakai promo.
- Harga **hanya turun**, tidak pernah naik: diskon biasa tidak bisa negatif (CORE-12 aturan 5).

Konsekuensi: kasir yang menekan Pakai tetap yang memilih promo; server tidak menerapkan promo sendiri, tetapi memverifikasi setiap diskon `modul:` (bagian di atas) sehingga yang lolos tanpa persetujuan hanyalah diskon yang memang dihasilkan aturan modul.

### Offline

20. Perangkat menerima `loyalty_program` (aturan dan tingkat), `loyalty_promo` (promo yang tidak diarsipkan), dan `loyalty_balance` (saldo per pelanggan) lewat sinkron. Tanpa ketiganya modul diam: tidak ada saldo, tidak ada tawaran.
21. **Keputusan penukaran offline:** kasir hanya boleh menukar sampai saldo yang ia ketahui secara lokal, dikurangi penukaran yang masih di kotak keluar untuk pelanggan itu. Dua kasir offline bisa menukar saldo yang sama; server menolak yang kedua (`insufficient_points`, dan diskonnya ditandai `discount_unapproved`). Penjualan sudah selesai dan uang diterima, jadi pesanannya tetap disimpan oleh `order.complete`; masalahnya muncul di layar "Perlu ditinjau" supaya pemilik memutuskan (misalnya koreksi poin). Kerugian dibatasi oleh saldo yang dikenal perangkat.
22. Poin yang baru diperoleh dari pesanan yang masih di kotak keluar tidak dihitung ke saldo lokal (server yang menghitung); saldo bertambah setelah pesanan terkirim dan ditarik kembali.

### Struk

23. Slot `receipt.extra_lines` (maksimal 3 baris) belum ada di pencetak struk kasir saat ini, sehingga baris "Poin didapat" belum dicetak. Poin didapat dan saldo terbaru tampil di layar berhasil (`cashier.after_payment` tidak dipakai; saldo ada di kepala keranjang). Lihat "Batas yang diketahui".

## Izin

| Izin | Isi | Pemilik | Manajer | Supervisor | Kasir |
|---|---|---|---|---|---|
| `loyalty.manage` | Pengaturan poin, tingkat, promo, riwayat dan koreksi poin | ✓ | ✓ | — | — |
| `loyalty.redeem` | Menukar poin di kasir | ✓ | ✓ | ✓ | ✓ |
| `loyalty.points_bulk` | Impor poin, reset poin massal, aktif atau nonaktif member massal (PAR-12) | ✓ | ✓ | — | — |

Daftar lengkap ada di `docs/architecture/auth-and-roles.md`. Menyalakan modul tetap `module.manage`.

## Data

| Tabel | Isi |
|---|---|
| `loyalty_settings` | Satu baris per usaha: `earn_amount`, `earn_points`, `redeem_value`, `redeem_min_points`, `redeem_max_bp`. Tanpa baris = nilai bawaan. |
| `loyalty_tiers` | `name`, `min_points`, `earn_multiplier_bp`, `archived_at`. |
| `loyalty_promos` | Promo (aturan 15 sampai 16), `archived_at`. |
| `loyalty_points_ledger` | Hanya bertambah (trigger `forbid_change`). `kind` (`earn`, `redeem`, `reverse_earn`, `restore_redeem`, `adjust`), `points` bertanda tidak nol, `order_id`, `refund_id`, `base_amount` (total pesanan untuk `earn`), `source_key` unik per usaha (kunci idempotensi), `note`, `created_by`. `order_id` tanpa kunci asing: penukaran bisa sampai sebelum pesanannya. |
| `loyalty_balances` | Saldo `points` dan `lifetime_points` per pelanggan; hanya diubah bersama baris buku. `active` (0054): false = member dinonaktifkan. |
| `loyalty_point_rules` (0054) | Aturan poin per produk atau kategori: `scope`, `product_id` atau `category_id`, `mode` (`per_unit`, `per_amount`), `points`, `amount`, `active`, `archived_at`. Unik per produk dan per kategori di antara yang belum diarsipkan. |
| `loyalty_rewards` (0054) | Hadiah barang: `name`, `variant_id`, `points_cost`, `active`, `archived_at`. |

Semua tabel punya `business_id` dan RLS (`force`). Modul membaca `customers` dan `memberships` hanya untuk memastikan pelanggan dan kasir ada.

## Kejadian

Menerima (satu pelanggan `points`, urutan dijaga per usaha agar refund tidak mendahului perolehannya): `order.paid` (kini membawa `customer_id`), `order.voided`, `refund.created`. Tidak menerbitkan kejadian.

## Sinkron

| Entitas | Isi |
|---|---|
| `loyalty_program` | Satu catatan per usaha (id turunan `uuid.NewSHA1(business_id, "loyalty_program")`): aturan, tingkat, dan `rewards` (hadiah aktif dengan `product_id`). |
| `loyalty_promo` | Satu per promo yang belum diarsipkan; arsip tiba sebagai `archive`. |
| `loyalty_balance` | Satu per pelanggan yang punya baris saldo; id = id pelanggan; membawa `active`. |

Mutasi: `loyalty.redeem` (`docs/architecture/offline-sync.md`). Kode tolak: `insufficient_points`, `inactive_member`, `unknown_customer`, `unknown_order`, `order_customer_mismatch`, `invalid_payload`, `unknown_actor`, `module_inactive`. Kode tinjau: `actor_permission`, `redeem_mismatch`.

## API admin

Semua butuh `loyalty.manage` dan modul aktif (409 `module_not_active`). Skema di `docs/architecture/openapi.yaml`.

| Operasi | Isi |
|---|---|
| `GET` `PUT /v1/loyalty/settings` | Aturan poin; `is_default` bila belum pernah disimpan. |
| `GET` `POST /v1/loyalty/tiers`, `PATCH /v1/loyalty/tiers/{id}` | Tingkat; `archived: true` mengarsipkan. |
| `GET` `POST /v1/loyalty/promos`, `PATCH /v1/loyalty/promos/{id}` | Promo; `id` UUIDv7 dari klien. |
| `GET /v1/loyalty/members` | Pelanggan dengan poin, `q` mencari nama atau HP. |
| `GET /v1/loyalty/members/{id}` | Saldo, tingkat, riwayat (`before` untuk halaman berikutnya). |
| `GET` `POST /v1/loyalty/point-rules`, `PATCH /v1/loyalty/point-rules/{id}` | Aturan poin per produk atau kategori (aturan 24 sampai 27); `loyalty.manage`. |
| `GET` `POST /v1/loyalty/rewards`, `PATCH /v1/loyalty/rewards/{id}` | Hadiah barang (aturan 28 sampai 32); `loyalty.manage`. |
| `POST /v1/loyalty/points/import`, `GET /v1/loyalty/points/import/template` | Impor atau set poin dari berkas (aturan 33); `loyalty.points_bulk`. |
| `POST /v1/loyalty/points/reset` | Reset poin massal (aturan 34); `loyalty.points_bulk`. |
| `POST /v1/loyalty/members/status` | Aktif atau nonaktif massal (aturan 35); `loyalty.points_bulk`. |
| `POST /v1/loyalty/members/{id}/adjust` | Koreksi poin dengan catatan wajib; saldo tidak boleh jadi minus lewat koreksi. `id` UUIDv7 dari klien: kirim ulang dengan id yang sama tidak menggandakan koreksi (kunci `adjust:<id>`). Dicatat di log audit. |

Perubahan pengaturan, tingkat, dan promo menulis `change_log` (agar tablet menarik) dan `audit_log`.

## Tampilan

- Kasir: `cashier.order_header` (`LoyaltyHeader`): saldo dan tingkat pelanggan yang dipilih, serta tawaran promo satu ketuk. `cashier.payment_panel` (`RedeemPanel`): tombol "Pakai N poin". Tidak ada layar, rute, atau pengaturan baru di kasir.
- Admin: `Loyalti` di menu (slot `admin.nav`): satu halaman dengan tab Pengaturan, Tingkat, Promo, Poin per barang, Hadiah, Member (riwayat poin, koreksi, dan tombol "Atur massal" untuk impor, reset, aktif massal bagi pemegang `loyalty.points_bulk`). Laporan `Poin` dan `Promo` ada di `/admin/laporan` (API `GET /v1/reports/loyalty-points` dan `/promo-usage`, PAR-08; modul harus menyala, selain itu halaman menampilkan penolakan 409). Pengaturan memakai nilai bawaan; tombol "Isi tingkat contoh" membuat Perunggu, Perak, Emas satu ketuk.
- Teks Indonesia dari berkas pesan, bukan di komponen.

## Batas yang diketahui

- Diskon `modul:` yang tidak lolos verifikasi server (promo palsu, promo mati atau di luar jadwal, poin berlebih, modul mati) menjadi diskon biasa: penjualan tersimpan dan ditandai `discount_unapproved` untuk ditinjau pemilik. Jadwal promo bertumpu pada jam perangkat.
- Poin dihitung dari total yang dibayar (termasuk pajak dan layanan), bukan dari harga barang saja, karena kejadian `order.paid` hanya membawa total.
- Hanya satu diskon pesanan per pesanan: promo cakupan `order` dan penukaran poin tidak bisa dipakai bersamaan (promo `items` bisa bersama penukaran).
- Event `order.paid` yang datang terlambat untuk pesanan yang sudah berstatus `refunded` atau `voided` tidak memberi poin (refund yang mendahuluinya tidak menemukan poin untuk ditarik). Refund sebagian yang mendahului earn tetap tidak ditarik dari earn yang menyusul; urutan per langganan dijaga dispatcher, jadi ini hanya terjadi bila `order.paid` gagal total atau modul baru menyala sesudahnya.
- Poin tidak kedaluwarsa. Tidak ada ulang tahun atau referral.
- Baris struk "Poin didapat" (`receipt.extra_lines`) belum dicetak; pencetak struk kasir belum punya titik itu.
- Pesanan terbuka yang diselesaikan (`open_bill`) mengirim `customer_id` dari isi pembayaran; pelanggan yang dipasang pada tagihan terbuka dibawa oleh perangkat saat membayar.
- Penukaran offline bisa melebihi saldo bila dua perangkat menukar bersamaan; diskon poin yang kedua tidak lolos verifikasi (saldo server tidak cukup), dan mutasi `loyalty.redeem`-nya ditolak `insufficient_points`. Penjualannya ditandai `discount_unapproved` hanya bila diskon itu di atas batas pemberinya (batas bawaan 0%, aturan 13); di bawah batas, satu-satunya jejak adalah penolakan `loyalty.redeem` di "Perlu ditinjau" (aturan 21).
- Tidak ada penagihan per paket untuk modul ini (`docs/architecture/module-system.md` 4: pemeriksaan paket belum dipasang).
- Hadiah barang tidak punya mutasi sendiri: bila verifikasi menolaknya (dua tablet menukar saldo yang sama), jejaknya hanya `discount_unapproved` di atas batas pemberi diskon; tidak ada baris `insufficient_points` di "Perlu ditinjau" seperti tukar poin biasa.
- Penambah barang kasir menggabungkan satuan ke baris varian yang sama, jadi hadiah tidak ditawarkan (tombol menolak dengan pesan) selama varian itu sudah ada di keranjang: tukar hadiahnya lebih dulu atau hapus barangnya. Perubahan mesin yang akan memperbaikinya: `add` dengan opsi baris terpisah (tanpa penggabungan). Server tetap menolak baris hadiah berjumlah selain satu satuan.
- Hadiah selalu satu satuan per baris.
- Poin per barang memakai nilai baris setelah diskon dan pajak baris yang tersimpan; pajak yang tidak tersimpan per baris tetap berada di dasar rupiah.

## Data demo

Untuk PAR-25 (staging): satu aturan kategori "Kopi" 2 poin per satuan; satu aturan produk per kelipatan Rp5.000 = 1 poin; hadiah "Kopi gratis" 50 poin dan "Teh gratis" 30 poin; satu pelanggan dengan 120 poin; satu pelanggan nonaktif dengan saldo; satu baris koreksi hasil impor dengan alasan "saldo awal dari buku lama".

## PAR-23 · Impor dan ekspor promo (M2)

Kode: `apps/api/internal/modules/loyalty/promo_file.go`, handler `internal/http/loyalty_promo_file_handlers.go`, UI `apps/web/src/lib/loyalty/promo-file-panel.svelte` (tab Promo). Tanpa migrasi. Izin `loyalty.manage`; modul harus menyala (409 `module_not_active`).

**Aturan**
1. `POST /v1/loyalty/promos/import` (multipart, `.xlsx` atau `.csv`, paling banyak 5.000 baris dan 2 MB, `dry_run`), `GET /v1/loyalty/promos/import/template`, `GET /v1/loyalty/promos/export?format=xlsx|csv` (promo aktif, kolom sama dengan templat sehingga hasil ekspor bisa diubah lalu diimpor kembali).
2. Kolom: `nama` (wajib), `aktif`, `mulai`, `selesai` (TTTT-BB-HH atau HH/BB/TTTT), `hari` (`semua`, `sen,rab,jum`, atau `sen-jum`), `jam mulai` dan `jam selesai` (JJ:MM, diisi bersama), `minimum belanja`, `khusus member`, `cakupan` (`pesanan` atau `produk`), `produk` dan `kategori` (nama yang ada; kosong keduanya pada cakupan produk berarti semua baris), `jenis hadiah` (`persen` atau `nominal`) dan `nilai` (persen dengan paling banyak dua desimal disimpan sebagai basis poin, tanpa float; atau rupiah bulat). Judul kolom dikenali tanpa membedakan huruf dan tanda.
3. **Tidak ada nilai bawaan**: baris tanpa `jenis hadiah` atau `nilai` ditolak. Contoh di templat hanyalah contoh di berkas yang diedit pemilik; tidak ada yang tersimpan sebelum diimpor.
4. Nama yang sama (tanpa membedakan huruf) dengan promo aktif mengubah promo itu (baris yang sama persis dihitung `unchanged`, tidak menulis); nama baru membuat promo baru; promo yang diarsipkan tidak disentuh. Dua promo aktif bernama sama membuat baris itu ditolak `promo_ambiguous`; nama produk atau kategori yang kembar atau tidak ada ditolak. Aturan nilai sama dengan `checkPromo` (persen 0,01 sampai 100, nominal sampai Rp2.000.000.000, jam dalam satu hari).
5. Satu baris salah membatalkan semuanya (kesalahan dilaporkan per nomor baris spreadsheet dan kolom). Setiap promo yang dibuat atau diubah menulis `change_log` (sampai ke tablet) dan satu audit `loyalty.promos_imported` merangkum berkas.

**Tes**: `cmd/api/par23_promo_file_integration_test.go` (dry run, nilai tersimpan 7,5% = 750 bp dan hari sen-jum, impor ulang tanpa perubahan, ubah satu baris, bolak-balik ekspor lalu impor, baris salah per kolom, tanpa nilai bawaan, usaha lain).

**Data demo (untuk PAR-25)**: berkas `docs/demo/promo-impor.csv` berisi tiga promo contoh (happy hour persen, potongan nominal per produk, promo akhir pekan khusus member) dan dua baris salah yang disengaja.

### Keputusan dari review gelombang 2-5 (PAR-12)

- Impor dan reset poin mengunci baris saldo (`for update`, urut id) sebelum menghitung selisih, jadi penjualan atau penukaran yang berjalan bersamaan menunggu; simulasi (dry run) memakai transaksi baca tanpa kunci.
- Refund baris hadiah (nilai 0) mengembalikan poin barisnya (kunci `restore_reward:<baris>`), sekali per baris; refund yang menutup pesanan mengembalikan semua poin tukar yang belum dikembalikan.
- Terbuka: arti `tax_alloc` pada pengurangan basis poin untuk mode pajak-termasuk perlu tes tersendiri.
