# Spec modul: Komisi staf (`staff.commission`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/commission` (API publik di `commission/api`); admin `apps/web/src/lib/commission` dan `apps/web/src/routes/(admin)/admin/komisi` |
| Fitur | PAR-09 (`docs/plans/active/parity-kasirpintar.md`) |
| Kunci modul | `staff.commission` |
| Nama modul | Komisi staf |
| Migrasi | `db/migrations/0049_staff_commission.sql`; lanjutan `db/migrations/0069_mdr_commission_advanced.sql` |
| Rujukan | `docs/architecture/module-system.md`, `docs/architecture/events.md`, `docs/specs/reports.md` (hari laporan, penjualan bersih), `docs/decisions/0006-money-integer-rupiah.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik menetapkan komisi per staf lewat grup (persen dari penjualan bersih, bisa berbeda per kategori atau produk) dan melihat laporan komisi per periode. Komisi adalah **laporan**: aplikasi tidak memindahkan uang. Pemilik membayarnya sendiri di luar aplikasi, lalu boleh **mencatat** pembayaran itu (bagian Lanjutan) supaya terlihat siapa yang sudah dibayar.

## Prinsip

1. **Mati secara bawaan, tanpa langkah tambahan.** Selama modul mati kasir dan penjualan tidak berubah sama sekali; kasir tidak punya layar atau ketukan baru pada keadaan apa pun (modul ini tidak punya slot kasir).
2. **Uang tidak disentuh.** Tidak ada baris di pesanan, pembayaran, shift, laci, kas, jurnal akuntansi, atau `orders.ext`. Modul hanya membaca pesanan dan refund yang sudah selesai dan menulis tabelnya sendiri.
3. **Buku hanya bertambah.** `commission_ledger` tidak diubah dan tidak dihapus (pemicu `forbid_change`; aturan keras 3, ADR-0007). Refund adalah baris baru bernilai negatif. Grup, aturan, dan keanggotaan adalah konfigurasi biasa.
4. **Bilangan bulat.** Dasar dan komisi rupiah bulat (`int64`); persen dalam basis poin (`rate_bp`, 10000 = 100%, 250 = 2,5%). Tanpa float.
5. **Dihitung di server** dari pesanan yang selesai; kasir (`engine.ts`, `cart.ts`) tidak berubah dan tidak tahu ada komisi.

## Aturan

### Siapa dan kapan

1. Yang mendapat komisi adalah **kasir yang menutup pesanan** (`orders.closed_by`, bila kosong pembuat pesanan), kecuali baris yang diberi **staf pengerjanya** di kasir (jasa, bagian Lanjutan): baris itu menjadi milik staf tersebut.
2. Staf dihitung menurut grupnya pada **hari lokal usaha** saat pesanan ditutup (zona waktu usaha, `occurred_at` kejadian = jam tutup di tablet). Penjualan offline jatuh pada hari ia dibuat, bukan hari ia tiba.
3. Staf yang tidak punya keanggotaan grup pada hari itu, atau yang grupnya diarsipkan, **tidak mendapat komisi** untuk penjualan itu, dan komisinya tidak ditulis belakangan bila ia dimasukkan ke grup sesudahnya: laporan menjawab "siapa berhak pada saat itu".
4. Pesanan batal (`voided`) tidak menghasilkan komisi.

### Dasar komisi

5. Dasar satu baris = **penjualan bersih baris** = `order_lines.net` (harga kotor dikurangi diskon baris dan bagian diskon pesanan) **dikurangi pajak di dalam harga** bila pesanan memakai mode harga sudah termasuk pajak. Pajak itu dibagi ke baris aktif menurut nilai bersihnya (baris bebas pajak tidak kebagian, kecuali semua baris bebas pajak), secara kumulatif sehingga jumlahnya tepat `orders.tax_total`: atribusi yang sama dengan laporan per produk (`docs/specs/reports.md`), sehingga jumlah dasar semua baris sebuah pesanan sama dengan penjualan bersihnya. Pajak di luar harga, biaya layanan, dan pembulatan tidak masuk dasar.
6. Baris yang dibatalkan (`voided`) tidak masuk. Baris dengan dasar nol atau komisi nol tidak ditulis ke buku.

### Persen yang berlaku

7. Setiap grup punya persen bawaan (`commission_groups.rate_bp`, bawaan usaha 0) dan aturan opsional (`commission_rules`) berupa persen untuk `all` (semua baris), `category` (kategori baris saat dijual, `order_lines.category_id`), atau `product` (produk dari varian baris).
8. Untuk satu baris yang berlaku, berurutan: aturan **produk**, aturan **kategori**, aturan **all**, persen bawaan grup. Aturan yang lebih khusus selalu menang, bahkan bila persennya lebih kecil. **Persen 0 adalah aturan** (mematikan komisi untuk produk atau kategori itu), bukan "tidak ada aturan".
9. Satu aturan per grup, cakupan, dan target (mengirim lagi mengganti persennya). `target_id` wajib untuk `category` dan `product` dan harus milik usaha; terlarang untuk `all`.
10. Persen yang dipakai disimpan di baris buku (`rate_bp`). Mengubah aturan, persen bawaan, atau grup **tidak** mengubah komisi yang sudah tercatat, hanya penjualan sesudahnya.

### Pembulatan

11. `komisi = lantai((dasar x rate_bp + 5000) / 10000)`: **setengah ke atas, per baris, ke rupiah bulat**. Contoh: dasar 15.000 pada 0,05% (`rate_bp` 5) = 7,5, jadi Rp8; dasar 30.000 pada 0,05% = 15. Pembulatan dilakukan per baris pesanan (bukan per pesanan atau per hari), perkalian dihitung dengan lebar penuh (tanpa luapan). Dasar atau persen nol atau negatif menghasilkan 0.
12. Karena pembulatan per baris, refund sebagian bisa selisih 1 rupiah dari separuh komisi penjualannya (contoh di atas: dapat 15, tarik 8, bersih 7). Ini disengaja dan terlihat di laporan; tidak ada koreksi penyeimbang.

### Refund

13. `refund.created` menulis, untuk setiap baris refund yang penjualannya punya baris buku, satu baris **negatif** pada **hari refund** (`occurred_at` = waktu refund, seperti laporan inti: "refund dihitung pada tanggal refund"). Dasarnya = nilai baris yang dikembalikan (`refund_lines.amount`, dikurangi `tax_amount` bila harga sudah termasuk pajak), komisinya = dibulatkan setengah ke atas seperti penjualan, lalu dinegatifkan.
14. Refund menarik komisi dari **staf dan dengan persen baris penjualan itu**, apa pun aturan hari ini. Baris refund tanpa baris penjualan di buku (tidak ada komisi yang pernah dicatat) tidak menarik apa pun.

### Idempoten

15. Dua lapis: dispatcher mencatat pengiriman bersama efeknya (satu pelanggan `ledger` untuk `order.paid` dan `refund.created`, sehingga refund tidak mendahului penjualan), dan buku menolak `source_key` kembar (`sale:<order_line_id>`, `refund:<refund_line_id>`): kejadian yang dikirim dua kali tidak menghitung dua kali.
16. Saat modul mati kejadian tidak dikirim ke modul ini dan tidak ada yang ditulis. Menyalakannya lagi **tidak menghitung ulang** penjualan yang lewat selama mati; yang dihitung hanya sesudahnya.

### Konfigurasi

17. **Grup**: nama 1 sampai 80 karakter, unik di antara grup aktif tanpa membedakan huruf besar kecil (409 `commission_name_taken`); persen bawaan 0 sampai 100% (422 di luar itu). Grup tidak dihapus, hanya diarsipkan (`archived_at`): grup diarsipkan tidak menghasilkan komisi baru dan tidak menerima anggota baru, barisnya di buku tetap.
18. **Anggota**: staf (anggota usaha, aktif atau tidak) masuk satu grup untuk rentang tanggal lokal `valid_from` sampai `valid_to` (kosong = tanpa batas; keduanya ikut dihitung). Rentang satu staf tidak boleh bertumpuk (409 `commission_member_overlap`). Pindah grup = tutup rentang lama lalu buat yang baru. Staf tidak bisa dipindahkan lewat pembaruan; hapus lalu buat baru.
19. Aturan dan keanggotaan boleh dihapus (konfigurasi); komisi yang sudah tercatat tetap.
20. Semua perubahan konfigurasi ditulis ke audit log (aksi `commission.group_created`, `commission.group_updated`, `commission.rule_set`, `commission.rule_removed`, `commission.member_added`, `commission.member_updated`, `commission.member_removed`).

### Laporan

21. `GET /v1/commission/report?from&to&membership_id&outlet_id&detail`: per staf untuk rentang hari lokal `from` sampai `to` (ikut dihitung, paling lama 366 hari): jumlah pesanan, dasar penjualan, dasar refund (negatif), **komisi didapat**, **komisi ditarik refund** (negatif), dan **komisi bersih**. Hari ditentukan oleh `occurred_at` baris menurut zona waktu usaha: penjualan pada hari ia ditutup, refund pada hari refund (jadi hari refund bisa negatif). `totals` adalah jumlah baris. Dengan `detail=true` ikut baris buku (paling banyak 2000, `entries_truncated` bila terpotong).
22. Laporan membaca buku apa adanya: termasuk baris grup yang sudah diarsipkan dan staf yang keanggotaannya sudah dihapus atau yang dinonaktifkan.
23. Cakupan outlet: laporan hanya menghitung outlet dalam cakupan pemanggil (`outlet_id` opsional untuk menyaring satu outlet yang harus dalam cakupannya). Baris buku membawa outlet pesanannya.
24. `GET /v1/commission/report/export?...&format=xlsx|csv&detail`: isi sama dengan laporan; tanpa `detail` satu baris per staf ditambah baris Total, dengan `detail` satu baris per baris buku. Nama berkas `komisi-{from}-{to}.{format}`. Sel teks yang diawali `= + - @` diberi apostrof di depan (cara `csvSafe` laporan inti).

## Izin

Satu izin baru `commission.manage` (pemilik dan manajer; `docs/architecture/auth-and-roles.md` bagian 4) untuk semua jalur: grup, aturan, anggota, laporan, ekspor. Laporan memperlihatkan penghasilan tiap staf sehingga tidak dibuka untuk supervisor dan kasir. Modul mati: 409 `module_not_active` di semua jalur admin.

## API

Tag `staff-commission` di `docs/architecture/openapi.yaml`. Jalur lanjutan ada di bagian Lanjutan di bawah.

| Jalur | Fungsi |
|---|---|
| `GET /v1/commission/groups` (`include_archived`), `POST` | Daftar dan buat grup (id UUIDv7 dari klien opsional; kirim ulang id yang sama mengembalikan grup itu) |
| `GET`, `PUT /v1/commission/groups/{group_id}` | Satu grup beserta aturannya; ganti nama, persen bawaan, status arsip |
| `PUT /v1/commission/groups/{group_id}/rules` | Pasang aturan (`scope`, `target_id`, `rate_bp`) |
| `DELETE /v1/commission/groups/{group_id}/rules/{rule_id}` | Hapus aturan |
| `GET /v1/commission/members` (`group_id`), `POST` | Daftar dan buat keanggotaan |
| `PUT`, `DELETE /v1/commission/members/{member_id}` | Ganti grup dan rentang; hapus |
| `GET /v1/commission/report`, `GET /v1/commission/report/export` | Laporan dan ekspor |

Kesalahan: 409 `module_not_active`, 409 `commission_name_taken`, 409 `commission_member_overlap`, 404 `commission_not_found`, 422 `commission_invalid` (dengan `field`), 400 untuk periode yang salah (akhir sebelum awal, lebih dari 366 hari, bukan tanggal).

## Data

Migrasi 0049, semua tabel dengan `business_id` dan RLS (`tenant_isolation`):

- `commission_groups` (nama, `rate_bp`, `archived_at`).
- `commission_rules` (`group_id`, `scope` `all|category|product`, `target_id`, `rate_bp`; unik per grup, cakupan, dan target).
- `commission_members` (`membership_id`, `group_id`, `valid_from`, `valid_to`).
- `commission_ledger` (`outlet_id`, `membership_id`, `order_id`, `order_line_id`, `refund_id` dan `refund_line_id` bila refund, `base_amount`, `rate_bp`, `amount` bertanda, `occurred_at`, `source_key` unik). Tanpa ubah dan hapus.

Kejadian yang dilanggani: `order.paid` dan `refund.created` (`docs/architecture/events.md` bagian 3). Modul membaca `orders`, `order_lines`, `refund_lines`, dan `product_variants` untuk kejadian itu (hanya baca).

## Slot UI

| Slot | Komponen | Isi |
|---|---|---|
| `admin.nav` | `CommissionAdmin` | Menu "Komisi staf" (`/admin/komisi`) dengan tiga tab: **Laporan** (rentang tanggal, saring staf, tabel per staf dengan total, rincian per baris, unduh Excel dan CSV), **Grup dan aturan** (grup, persen bawaan, aturan per kategori dan produk, arsip), **Anggota** (staf per grup dengan rentang tanggal). Kasir tidak berubah. |

## Batas yang diketahui

- Satu baris hanya satu staf; tidak ada pembagi komisi antar beberapa staf pada baris yang sama.
- Dasar adalah penjualan bersih baris. Target bertingkat berupa bonus bulanan di atas komisi buku (bagian Lanjutan), bukan persen baris yang naik di tengah bulan.
- Penjualan yang lewat saat modul mati atau saat staf belum di grup tidak dihitung belakangan (aturan 3 dan 16).
- Refund sebagian bisa selisih 1 rupiah (aturan 12).
- Komisi bukan pembayaran: pencatatan pembayaran hanya catatan (tidak ada uang bergerak, tidak masuk shift, laci, kas, atau jurnal akuntansi), dan tidak ada hutang komisi di buku besar.
- Staf per baris dipilih dari staf yang ada di perangkat kasir (yang punya PIN dan boleh bekerja di outlet itu); staf tanpa PIN belum bisa dipilih di kasir.

## Data demo

Untuk PAR-25 (`apps/api/cmd/seed`):

- Modul `staff.commission` menyala pada usaha demo.
- 2 grup: "Kasir" (persen bawaan 2%, aturan kategori Minuman 5%) dan "Barista" (persen bawaan 3%, satu aturan produk 0%, contoh produk yang tidak berkomisi).
- 3 staf berkeanggotaan: dua kasir di "Kasir" dan satu di "Barista", dari awal data demo tanpa batas akhir.
- Pesanan lunas yang ditutup oleh masing-masing dari ketiganya tersebar di beberapa hari, termasuk minimal satu refund sebagian, supaya laporan menampilkan komisi didapat, ditarik, dan bersih per staf.

## Lanjutan: staf per baris, target bertingkat, pembayaran (M8, migrasi 0069)

Semuanya di balik modul yang sama (mati = tidak ada yang berubah) dan tetap hanya bergerak lewat buku komisi; tidak ada baris di pesanan, pembayaran, shift, kas, atau jurnal.

### Staf per baris (jasa)

1. Di kasir, di bawah baris sebuah produk berjenis **jasa**, modul memasang tombol kecil "Staf: pilih" lewat slot `cashier.line_actions` (barang tidak menampilkan apa pun, jadi penjualan tunai barang tetap produk, Bayar, Uang pas). Pilihan datang dari staf yang ada di perangkat (tabel `staff`). `engine.ts` tidak berubah.
2. Pilihan dikirim sebagai mutasi `staff.commission.lines` tepat setelah `order.complete` (`order_id`, `lines[]` berisi `line_id` dan `staff_id`; tidak mengubah mutasi yang ada, aplikasi lama tidak mengirimnya, lihat `docs/architecture/offline-sync.md`). Server menyimpannya di `commission_line_staff`: satu baris per baris pesanan, tidak diubah dan tidak dihapus; jawaban pertama menang, ulang tidak berpengaruh.
3. Komisi baris itu dihitung untuk staf tersebut: grupnya pada hari penjualan dan persen grup itu (aturan 7 sampai 11). Baris lain pesanan tetap milik kasir penutup. Staf yang tidak punya grup pada hari itu tidak mendapat komisi untuk baris itu.
4. Kejadian `order.paid` dan mutasi bisa tiba dalam urutan apa pun. Mutasi lebih dulu: kejadian membaca nama itu. Penjualan sudah dihitung: mutasi memindahkan baris dengan **dua baris koreksi** di buku (kunci `restaff-out:<line>` menarik dari pemegang lama persis seperti baris penjualannya, `restaff-in:<line>` mengkredit staf baru dengan dasar yang sama dan persen grupnya, pada saat penjualan). Penjualan belum punya baris buku untuk baris itu (kasir penutup tanpa grup): mutasi mengkredit baris itu langsung (kunci `sale:<line>`), kejadian yang datang kemudian menemukannya sudah ada. Sudah pernah dipindah: tidak ada yang berubah.
5. Refund sebuah baris yang sudah dipindah menarik komisi dari staf yang memegangnya sekarang (aturan 14 berlaku pada baris `restaff-in`).
6. Ditolak (muncul di "Perlu ditinjau" perangkat): `invalid_payload`, `module_inactive`, `unknown_order`, `unknown_line`, `unknown_staff`, `wrong_scope`. Penjualan itu sendiri tidak pernah ditolak karenanya.

### Target bertingkat per bulan

7. Setiap grup boleh punya sampai 10 tingkat (`commission_tiers`): `min_base` (penjualan bersih satu bulan kalender, rupiah) dan `bonus_rate_bp`. Contoh: komisi grup 2%, tingkat Rp5.000.000 bonus 1%. Konfigurasi biasa, diganti seluruhnya lewat `PUT /v1/commission/groups/{group_id}/tiers` (target tidak boleh kembar; audit `commission.tiers_set`). Setiap simpan menulis **versi baru** yang berlaku mulai bulan berjalan (zona waktu usaha; `commission_tier_sets` dan `commission_tiers.effective_from`, migrasi 0070): bulan lalu tetap memakai versi yang berlaku saat itu, jadi mengubah tingkat di Desember tidak mengubah bonus November. Simpan lagi di bulan yang sama mengganti versi bulan itu; daftar kosong berarti tanpa tingkat mulai bulan itu.
8. **Dasar**: penjualan bersih bulan itu dari buku (penjualan dan koreksi positif, refund negatif pada hari refund; semua outlet), dihitung per staf menurut hari lokal usaha.
9. **Tingkat yang berlaku**: yang `min_base` tertinggi yang sudah dicapai dasar. **Bonus** = `lantai((dasar x bonus_rate_bp + 5000) / 10000)` dari **seluruh** dasar bulan itu (bukan hanya selisih di atas target), setengah ke atas ke rupiah bulat, seperti aturan 11. Contoh: dasar Rp6.000.000, tingkat Rp5.000.000 bonus 1% = bonus Rp60.000, di atas komisi per baris. Dasar nol atau negatif, atau belum mencapai tingkat pertama: bonus 0.
10. Tingkat yang dipakai adalah milik **grup staf itu pada hari terakhir bulan itu** (atau hari ini, selama bulan berjalan). Staf tanpa grup pada hari itu tidak mendapat bonus. Bonus dihitung saat bulan dibaca dan **tidak ditulis ke buku**: membaca bulan yang sama dua kali memberi angka yang sama selama buku dan tingkatnya tidak berubah; bonus sebuah bulan memakai versi tingkat yang berlaku untuk bulan itu (yang `effective_from` terbaru sampai bulan itu), jadi perubahan tingkat tidak menggeser bulan sebelumnya; mengubah tingkat di bulan berjalan masih mengubah bonus bulan berjalan sampai ditutup.

### Pembayaran komisi (sudah dibayar atau belum)

11. `commission_payouts` mencatat uang komisi yang dibayar pemilik di luar aplikasi: staf, **bulan** komisinya (`period`, tanggal 1), jumlah, tanggal bayar, catatan. Hanya catatan: tidak ada uang yang bergerak.
12. **Tidak pernah diubah atau dihapus** (pemicu `forbid_change`). Koreksi = baris baru bernilai **negatif** dengan `reverses_id` pembayaran yang dikoreksi (staf dan bulan sama, pembayaran awal harus positif, total koreksi tidak boleh melebihi pembayaran itu; baris pembayaran awal dikunci `FOR UPDATE` selama koreksi dicatat, jadi dua koreksi serentak tidak bisa sama-sama lolos melewati sisanya). Pembayaran biasa tidak boleh punya `reverses_id`; jumlah nol ditolak. Salah ketik dibetulkan dengan menarik lalu mencatat jumlah yang benar. Id UUID dari klien: kirim ulang mengembalikan baris yang sama (audit `commission.payout_recorded`).
13. `GET /v1/commission/payable?month=YYYY-MM`: per staf, **komisi buku bersih** + **bonus** = **harus dibayar**, dikurangi **sudah dibayar** (jumlah pembayaran bulan itu, bersih dari koreksi) = **belum dibayar** (negatif = kelebihan bayar), dengan status `none` (tidak ada apa-apa), `unpaid`, `partial`, `paid`, `over`; plus target berikutnya yang belum tercapai. Angka seluruh usaha, jadi hanya untuk pemanggil dengan cakupan semua outlet (selain itu 403). Staf yang hanya punya pembayaran dan tanpa penjualan bulan itu tetap tampil.
14. `GET /v1/commission/payouts?month&membership_id` (500 terbaru) dan `POST /v1/commission/payouts`. Semua jalur lanjutan memakai izin `commission.manage` dan 409 `module_not_active` saat modul mati; kesalahan isian 422 `commission_invalid`, pembayaran yang dikoreksi tidak ada 404 `commission_payout_not_found`.

### Admin

Tab baru **Pembayaran** di `/admin/komisi` (pilih bulan, tabel per staf dengan harus dibayar, sudah dibayar, belum, status, tombol "Catat pembayaran", riwayat dengan "Tarik" untuk koreksi), dan bagian **Target bertingkat per bulan** di lembar grup pada tab Grup dan aturan.

### Data demo (tambahan untuk PAR-25)

Satu grup dengan dua tingkat target, satu baris jasa yang ditandai staf lain, satu pembayaran sebagian dan satu koreksinya pada bulan berjalan, supaya tab Pembayaran menampilkan "Sebagian" dan "Belum dibayar".
