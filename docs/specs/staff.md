# Spec: Staf, PIN, dan persetujuan

| | |
|---|---|
| Kode | apps/api/internal/core/tenancy (keanggotaan) dan apps/pos (verifikasi PIN) |
| Fitur | CORE-05, CORE-06, CORE-07 |
| Rujukan | `docs/architecture/auth-and-roles.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Setiap aksi tercatat atas nama orang yang melakukannya, tanpa memaksa staf punya email.

## Invarian

1. PIN tidak pernah tampil, dicatat di log, atau dikirim dalam bentuk asli setelah dibuat.
2. Izin diperiksa di perangkat dan di server; server tidak percaya perangkat.
3. Persetujuan berlaku untuk satu aksi dan mencatat penyetuju di `approved_by`.

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

## Fitur

### CORE-05 · Staf, peran, dan PIN

**Tujuan.** Setiap aksi tercatat atas nama orang yang melakukannya, tanpa memaksa staf punya email.

**Aturan bisnis**
1. Staf cukup punya nama, peran, dan PIN. Email dan nomor HP opsional, hanya untuk staf yang perlu masuk ke admin web.
2. Empat peran bawaan: `owner`, `manager`, `supervisor`, `cashier`. Matriks izin bawaannya ada di `docs/architecture/auth-and-roles.md`. Pemilik bisa menambah atau mengurangi izin per staf.
3. PIN 4–6 digit. Dua orang boleh memakai PIN yang sama: masuk dan persetujuan selalu memilih orangnya dari daftar nama lebih dulu, lalu memeriksa PIN terhadap hash orang itu saja, jadi tidak ada jalur yang mengenali orang dari PIN. Server sengaja tidak menolak PIN yang dipakai orang lain, karena jawaban 409 akan membocorkan PIN staf lain kepada pemegang `staff.manage` yang menebak. Peran `owner`, `manager`, dan `supervisor` wajib 6 digit.
4. PIN disimpan sebagai hash. Perangkat menyimpan hash PIN staf di outletnya agar bisa memverifikasi tanpa internet.
5. Lima kali PIN salah berturut-turut di satu perangkat mengunci staf itu di perangkat itu selama 5 menit.
6. Staf yang dinonaktifkan langsung tidak bisa masuk di perangkat yang sedang online, dan di perangkat offline begitu perangkat tersinkron.
7. Paket gratis dibatasi dua pengguna aktif, termasuk pemilik.
8. Server (`apps/api/internal/core/staff`, `GET/POST /v1/staff`, `PATCH /v1/staff/{id}`): hanya akun admin dengan `staff.manage` yang mengubah staf, dan mengubahnya meminta password ulang jika sesi lebih dari 15 menit. Hash PIN dibuat server dengan argon2id (`auth.PINArgon`); PIN asli tidak masuk respons, log, audit, atau database.
9. Perubahan PIN dibatasi per akun: lebih dari 10 dalam 10 menit ditolak 429 `rate_limited`, supaya tidak ada yang bisa mencoba banyak PIN lewat rute ini. Tidak ada pemeriksaan keunikan (aturan 3). Staf nonaktif tidak punya PIN: menonaktifkan menghapus hash-nya, sehingga PIN itu bebas dipakai lagi, dan mengaktifkan lagi atau pindah ke peran dengan PIN lebih panjang wajib mengirim PIN baru (422 `pin_required`). Pemilik yang baru mendaftar belum punya PIN sampai ia mengaturnya. Ia mengaturnya di layar pasang tablet tanpa kode (`apps/pos` `owner-enroll`, flows F1 langkah 5): PIN 6 digit lewat `PATCH /v1/staff/{id}` dengan `id` dari `member_id` di `GET /v1/auth/session` (sesi baru, jadi tidak diminta password ulang). Aturan server tidak berubah: 6 digit untuk pemilik, hash argon2id, pembatasan laju, audit perubahan staf tanpa PIN.
10. Manajer tidak mengubah pemilik dan tidak memberi izin yang tidak ia miliki (403 `cannot_grant`). Pemilik terakhir tidak bisa dinonaktifkan atau diturunkan (422 `last_owner`), dan siapa pun tidak bisa menonaktifkan dirinya sendiri (422 `cannot_disable_self`). Pembuatan lewat API hanya untuk peran `manager`, `supervisor`, `cashier`; pemilik dibuat saat usaha dibuat.
11. Batas diskon bawaan per peran: kasir 0, supervisor 20%, manajer 50%, pemilik 100% (CORE-12), disimpan per staf di `memberships.discount_limit_bp`.
12. Sinkron ke perangkat (entity `staff`, `docs/architecture/offline-sync.md` bagian 2): perangkat menerima staf yang aktif, punya PIN, dan boleh bekerja di outlet perangkat itu. Staf yang dinonaktifkan, kehilangan PIN, atau tidak lagi boleh di outlet itu datang sebagai `archive` pada pull berikutnya, sehingga perangkat menghapusnya. Setiap perubahan staf (termasuk reset PIN) menulis satu entri `change_log`.
13. **Cakupan outlet** (issue #143). Pemilik dan anggota `all_outlets` bekerja di semua outlet. Anggota yang dibatasi (`memberships.all_outlets` false, outletnya di `membership_outlets`) hanya membaca dan mengubah data outlet itu di **semua** API admin. Satu aturan dipakai di mana-mana: `auth.OutletScope` (`apps/api/internal/platform/auth/scope.go`), dimuat bersama keanggotaan dan dibawa `auth.Principal.Scope`; tidak ada handler atau query yang memutuskan sendiri. Bentuknya:
    - `outlet_id` di query (daftar perangkat, ringkasan laporan, insight) dicek middleware auth sebelum handler jalan; `outlet_id` di luar cakupan dijawab 403 `outlet_out_of_scope`. Endpoint baru dengan parameter `outlet_id` tercakup otomatis (tes `TestOutletParamRoutesAreMemberRoutes` memastikan rutenya rute anggota).
    - Daftar tanpa `outlet_id` hanya berisi outlet dalam cakupan (`OutletScope.Filter`): outlet (`GET /v1/outlets`), perangkat, staf (staf yang bekerja di outlet itu atau di semua outlet, dengan `outlet_ids` dipangkas ke cakupan), dan insight harian (`GET /v1/insights/daily-tally`: total hanya dari outlet dalam cakupan; akun tanpa outlet menerima hari kosong).
    - Satu sumber lewat id (kode pasang, cabut perangkat, mutasi ditahan) dicek dengan `OutletScope.Check` pada outlet sumbernya: 403 `outlet_out_of_scope`, juga bila outlet itu ada di usaha yang sama.
    - Staf: akun terbatas hanya memberi outletnya sendiri dan tidak bisa memberi `all_outlets`, dan hanya mengubah staf yang seluruh outletnya ada dalam cakupannya (bukan `all_outlets`).
    - Tanpa cakupan (nilai nol) tidak ada outlet yang boleh: principal yang dibuat tanpa cakupan gagal tertutup.
    - Baca shift dan riwayat transaksi (`GET /v1/shifts`, `GET /v1/orders`, US-093/US-102) memakai `OutletScope.Filter` untuk daftar dan `OutletScope.Check` untuk rincian, sama seperti ringkasan penjualan (#150). Mutasi shift dan kas tetap hanya lewat sinkron perangkat, yang terikat ke outlet perangkatnya. Katalog produk berlaku untuk seluruh usaha, bukan per outlet.
14. **Batas diskon per staf** (US-042): `POST /v1/staff` dan `PATCH /v1/staff/{id}` menerima `discount_limit_bp` (0 sampai 10.000; tanpa nilai saat menambah = bawaan peran). Selain pemilik, pemberi tidak bisa memberi batas di atas batasnya sendiri (403 `cannot_grant`). Ganti peran tanpa nilai ini memakai bawaan peran baru (aturan 11). Perubahan tercatat di audit (`discount_limit_bp` dari/ke).
15. **Riwayat hak** (migrasi 0014): setiap perubahan peran, status, `permissions_add`/`permissions_remove`, batas diskon, atau outlet anggota menambah satu baris `membership_rights_history` (pemicu database, siapa pun penulisnya; perubahan `membership_outlets` lewat insert, update, atau delete sejak migrasi 0017). Dipakai untuk memeriksa hak penyetuju pada saat menyetujui (CORE-07).

**Kriteria terima**
- [ ] Menambah kasir tidak meminta email atau password.
- [ ] Server tidak membedakan PIN yang dipakai orang lain dari yang tidak (tidak ada 409 `pin_taken`); perubahan PIN lebih dari 10 kali dalam 10 menit oleh satu akun ditolak 429.
- [ ] Manajer tidak bisa mengubah pemilik atau memberi izin yang tidak ia miliki; pemilik terakhir tidak bisa dinonaktifkan.
- [ ] Staf yang dinonaktifkan hilang dari perangkat pada sinkron berikutnya; PIN yang direset sampai ke perangkat lewat pull.
- [ ] PIN tidak pernah tampil, tidak tercatat di log, dan tidak dikirim dalam bentuk asli ke server setelah dibuat.
- [ ] Manajer outlet A tidak bisa membaca atau mengubah data outlet B lewat API admin mana pun (403 `outlet_out_of_scope`, daftar tanpa `outlet_id` hanya berisi outlet A); pemilik tetap bisa semuanya.
- [ ] Kunci 5 menit berlaku tanpa internet.
- [ ] **Kunci PIN**: 5 PIN salah berturut-turut mengunci staf itu di perangkat itu selama 5 menit dan menampilkan pesan "PIN salah 5 kali. Coba lagi dalam 5 menit." (teks pesan: usulan). Nilai bisa diatur.
- [ ] Kunci PIN dan kunci otomatis (CORE-06) adalah dua hal berbeda dengan nama konfigurasi dan pesan UI yang berbeda.

### CORE-06 · Ganti kasir dengan PIN

**Tujuan.** Pergantian kasir dalam hitungan detik, tanpa keluar akun.

**Aturan bisnis**
1. Layar kasir selalu menampilkan nama kasir aktif. Mengetuknya membuka layar PIN.
2. Untuk mengganti kasir, pilih nama staf dari daftar (hanya staf aktif yang punya PIN di outlet itu), lalu masukkan PIN staf itu. PIN yang benar langsung mengganti kasir aktif; tablet tidak mencoba PIN terhadap semua staf. Keranjang yang sedang terbuka tetap ada dan dicatat atas nama pembuatnya.
3. Perangkat terkunci otomatis setelah [N] menit tanpa aktivitas. Nilai bawaan 10 menit (nilai final [N] = 10), bisa diubah pemilik. Server (US-044): `business_settings.auto_lock_minutes` (1 sampai 240) diubah lewat `PATCH /v1/settings` dan sampai ke tablet sebagai `auto_lock_minutes` di entitas sinkron `settings`; penguncian sendiri berjalan di tablet.
4. Mengganti kasir tidak menutup shift. Shift melekat pada laci kas, bukan pada orang (lihat CORE-25).

**Kriteria terima**
- [ ] Mengganti kasir membutuhkan paling banyak dua ketukan ditambah PIN.
- [ ] Transaksi setelah pergantian tercatat atas nama kasir baru, dan transaksi sebelumnya tidak berubah.
- [ ] Bekerja tanpa internet.
- [ ] **Kunci otomatis**: setelah 10 menit tanpa aktivitas perangkat terkunci dan menampilkan pesan "Layar terkunci karena tidak dipakai. Masukkan PIN." (teks pesan: usulan). Nilai bisa diatur pemilik. Pesan ini berbeda dari pesan kunci PIN (CORE-05).

### CORE-07 · Persetujuan supervisor

**Tujuan.** Aksi sensitif bisa disetujui di tempat tanpa menelepon pemilik, dan jejaknya tersimpan.

**Aturan bisnis**
1. Jika kasir tidak punya izin untuk suatu aksi, aplikasi menampilkan permintaan "PIN supervisor" alih-alih menolak.
2. Siapa pun yang memiliki izin itu bisa memasukkan PIN di perangkat yang sama. Persetujuan berlaku untuk satu aksi saja.
3. Aksi yang disetujui mencatat dua orang: pelaku (`created_by`) dan penyetuju (`approved_by`).
4. Aksi yang memerlukan persetujuan secara bawaan: diskon manual di atas batas, batal item yang sudah dicetak, batal pesanan, refund, buka laci tanpa transaksi, dan kas keluar.

**Kontrak persetujuan (server, US-043).** Perangkat membuat catatan persetujuan offline saat PIN penyetuju benar, lalu menaruhnya di amplop mutasi (bukan di payload), satu per aksi:

```json
"approvals": [
  { "id": "uuidv7 dari perangkat", "permission": "cash.pay_out", "approver_id": "membership uuid",
    "approved_at": "2026-12-09T03:31:05Z", "target_id": "id gerakan kas / pesanan / baris / refund" }
]
```

- `permission` nama izin di `docs/architecture/auth-and-roles.md` bagian 4. `target_id` boleh null (melayani aksi pertama izin itu dalam mutasi). `approved_at` jam perangkat (dikoreksi selisih jam seperti `created_at`); kosong berarti `created_at`, dan waktu setelah `created_at` dipotong ke `created_at`. `id` opsional; tanpa id server memakai id turunan dari `mutation_id` + izin + target (persetujuan tanpa target: dari posisinya di `approvals`, sehingga tetap melayani satu aksi saja). PIN tidak pernah dikirim.
- Bentuk lama `approved_by` (satu penyetuju untuk izin apa pun yang dibutuhkan) tetap diterima bila `approvals` kosong.
- Domain memanggil `staffapi.Authorize(ctx, tx, device, mutation, izinPelaku, Action{Permission, TargetType, TargetID})` (pelaku punya izin: lolos tanpa persetujuan) atau `staffapi.Require(...)` (selalu butuh persetujuan; dengan `MinDiscountBP` untuk diskon di atas batas: batas diskon penyetuju harus mencakup). Kode: `apps/api/internal/core/staff/api/approval.go`. Dipakai `cash.movement` (kas keluar, buka laci) dan `order.complete` (diskon di atas batas).
- Pemeriksaan: penyetuju anggota usaha, bukan pelaku, aktif, boleh di outlet perangkat, punya izin (dan batas diskon). Hak dinilai **sekarang**; jika sekarang tidak memenuhi, dinilai pada `approved_at` dari `membership_rights_history`. Memenuhi saat itu tetapi tidak lagi: diterima, `needs_review` `approver_changed`. Tidak memenuhi saat itu: ditolak `approver_invalid`. Anggota yang lebih tua dari riwayat (sebelum 0014) dan berubah setelah `approved_at`: diterima dengan `approver_changed` (aturan lama).
- Satu persetujuan satu aksi: setiap persetujuan yang diterima menjadi satu baris `approvals` (id, izin, jenis dan id target, pelaku, penyetuju, `approved_at`, mutasi, perangkat, kode tinjau) dan satu entri audit `approval.granted`. Id yang sama untuk aksi lain ditolak `approval_reused`; untuk aksi yang sama (kirim ulang) diterima lagi tanpa baris baru.
- Kode tolak: `approval_required` (tidak ada persetujuan untuk izin itu), `approver_invalid`, `approval_mismatch` (persetujuan menyebut target lain), `approval_reused`. Kode tinjau: `approver_changed`. Domain yang lebih suka menyimpan fakta (diskon pada penjualan yang sudah terjadi) boleh mengubah penolakan ini menjadi tanda tinjau sendiri (`discount_unapproved`, lihat `docs/specs/sales.md`).
- Mutasi dari perangkat yang dicabut menyimpan `approvals` di `sync_held_mutations.approvals` sampai pemilik memutuskan.

**Kriteria terima**
- [ ] Penyetuju tidak bisa sama dengan pelaku, kecuali pelaku sendiri memiliki izin itu.
- [ ] Laporan batal dan refund menampilkan nama penyetuju.
- [ ] Bekerja tanpa internet.
- [ ] Batas diskon yang memicu persetujuan mengikuti batas per peran di CORE-12; uji persetujuan memakai angka di sana.
