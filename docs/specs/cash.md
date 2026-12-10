# Spec: Shift dan kas

| | |
|---|---|
| Kode | `apps/api/internal/core/cash` |
| Fitur | CORE-25, CORE-26, CORE-27 |
| Rujukan | `docs/architecture/data-model.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Setiap rupiah tunai bisa dicocokkan ke satu shift.

## Invarian

1. Satu shift terbuka per laci, dijaga di perangkat dan di database.
2. Pembayaran dicatat ke shift yang terbuka saat dibayar, bukan shift saat pesanan dibuat.
3. Gerakan kas hanya bertambah.

## Gotcha

- Server tidak pernah mempercayai kas seharusnya atau selisih dari perangkat: payload `shift.close` hanya membawa hitungan fisik. Server menghitung sendiri dan menjawab sesuai izin `shift.view_expected`.
- Jawaban `shift.close` yang hilang di jalan dikembalikan apa adanya saat perangkat mengirim ulang (`duplicate` membawa `answer` yang sama, tersimpan di `sync_receipts.answer`).
- Shift kedua yang terbuka offline di laci yang sama tidak dibuang: disimpan berstatus `conflict` dan ditandai `shift_conflict`. Penjualannya sudah terikat ke shift itu.

## Fitur

### CORE-25 · Shift dan laci kas

**Tujuan.** Setiap rupiah tunai bisa dicocokkan ke satu shift.

**Aturan bisnis**
1. Laci kas adalah data tersendiri, terikat ke satu perangkat kasir pada satu waktu.
2. Satu laci hanya boleh punya satu shift terbuka.
3. Membuka shift meminta kas awal. Menutup shift meminta hitungan uang fisik (CORE-27).
4. Shift mencatat siapa membuka dan menutup. Banyak kasir bisa bertransaksi dalam satu shift; setiap transaksi tetap atas nama kasirnya.
5. Kas seharusnya = kas awal + penjualan tunai bersih (uang diterima dikurangi kembalian) + pelunasan kasbon tunai + kas masuk − kas keluar − refund tunai. Refund tunai (`refund.create`, `docs/specs/sales.md`) mengurangi shift yang terbuka di perangkat saat refund, bukan shift penjualan aslinya.
6. Usaha yang tidak memakai laci bisa mematikan kewajiban shift. Penjualan tunai tetap tercatat, tanpa rekonsiliasi.

**Kriteria terima**
- [ ] Tidak bisa ada dua shift terbuka untuk laci yang sama, termasuk saat offline.
- [ ] Laporan shift menampilkan rincian kas seharusnya per komponen.

### CORE-26 · Kas masuk dan keluar

**Aturan bisnis**
1. Kas masuk dan kas keluar dicatat dengan nominal, kategori, dan catatan. Contoh: beli es batu, uang receh dari bank.
2. Kas keluar memerlukan izin `cash.pay_out`. Bawaan kasir: perlu persetujuan.
3. Buka laci tanpa transaksi memerlukan izin `cash.drawer.open` dan tercatat.

**Kriteria terima**
- [ ] Setiap buka laci tanpa transaksi muncul di log audit dengan pelaku dan waktu.
- [ ] Kas keluar Rp20.000 oleh kasir meminta persetujuan supervisor (`cash.pay_out`), lalu mengurangi kas seharusnya sebesar Rp20.000.
- [ ] Kas masuk menambah kas seharusnya sebesar nominalnya.

### CORE-27 · Tutup kasir buta

**Tujuan.** Kasir menghitung uang tanpa melihat angka sistem, sehingga hitungannya jujur.

**Aturan bisnis**
1. Saat menutup shift, kasir memasukkan uang fisik per pecahan atau total.
2. Secara bawaan, kasir tidak melihat kas seharusnya dan selisih. Hanya peran dengan izin `shift.view_expected` yang melihatnya.
3. Selisih tercatat. Jika melebihi batas yang diatur pemilik, kasir wajib menulis catatan.
4. Rekap shift bisa dicetak dan dikirim ke pemilik.

**Kriteria terima**
- [ ] Kasir tanpa izin tidak melihat angka sistem sebelum maupun sesudah menutup.
- [ ] Pemilik melihat selisih per shift di laporan dan di HP.
- [ ] Batas selisih bawaan Rp5.000 per bisnis (berlaku untuk semua outlet), bisa diubah pemilik. Selisih yang melebihi batas mewajibkan catatan dari kasir. (Asumsi, dikonfirmasi user nanti.)


## Kontrak sinkron (server)

Semua mutasi memakai amplop `docs/architecture/offline-sync.md`. Laci ditentukan dari perangkat yang mengirim; pelaku adalah `actor_id` dan harus anggota usaha itu (jika bukan: `rejected` `unknown_actor`).

| Tipe | Payload | Catatan |
|---|---|---|
| `shift.open` | `{shift: {id, opened_at?, opening_cash, device_id?}}` | `opened_by` = pelaku. `device_id` jika ada harus perangkat pengirim (`wrong_scope`). Ulang dengan id yang sama tidak mengubah apa pun. |
| `shift.close` | `{shift_id, closed_at?, counted_cash?, denominations?, close_note?}` | Penutup = pelaku. `denominations` berbentuk `{"50000": 1, "20000": 2}`; jika `counted_cash` juga ada, jumlahnya harus sama (`validation_failed`); jika hanya pecahan, totalnya dipakai. |
| `shift.note` | `{shift_id, close_note}` | Hanya penutup shift dan hanya selama `note_required` (`not_closer`, `note_not_required`). |
| `cash.movement` | `{id, shift_id, kind, amount, category?, note?, created_at?}` | `kind` = `pay_in`, `pay_out`, `no_sale_open`. `amount` > 0 (0 untuk `no_sale_open`), maksimal Rp2 miliar. |

### Rincian `shift.open`

Payload `{shift: {id, opened_at?, opening_cash, device_id?}}`. Laci ditentukan dari perangkat yang mengirim (laci yang terikat ke perangkat itu); `opened_by` adalah `actor_id` mutasi, yang harus anggota usaha itu.

- **Tepat sekali.** Shift yang sama (id sama) yang datang lagi, dari mutasi mana pun, tidak mengubah apa pun dan tidak menerbitkan kejadian kedua.
- **Satu shift terbuka per laci.** Shift kedua yang dibuka offline di laci yang sama tidak dibuang: disimpan berstatus `conflict`, `needs_review` dengan kode `shift_conflict`. Penjualannya sudah terikat ke shift itu. Basis data tetap menjaga aturan lewat indeks unik shift berstatus `open`.
- **Izin efektif.** Pelaku dinilai dengan izin efektifnya (peran + tambah/cabut, `shift.open_close`). Tanpa izin itu shift tetap disimpan dan ditandai `actor_permission`, karena uang sudah ada di laci. Pelaku nonaktif ditandai `actor_disabled`, di luar outlet perangkat `actor_outlet`.
- **Ditolak (`rejected`)**: `invalid_payload` (id kosong, `opening_cash` kosong, negatif, atau lebih dari Rp2 miliar), `wrong_scope` (usaha, outlet, atau perangkat di payload berbeda dari perangkat pengirim), `unknown_actor` (bukan anggota usaha ini), `no_drawer` (perangkat tanpa laci kas), `shift_id_taken` (id dipakai shift perangkat lain).
- Kejadian `shift.opened` diterbitkan satu kali.

**Kategori** kas masuk/keluar: `belanja`, `receh`, `setoran`, `lainnya`. `lainnya` wajib `note`. `no_sale_open` tanpa kategori.

**Izin dan persetujuan.** `pay_in` ditolak izinnya hanya ditandai (`actor_permission`, uang sudah ada di laci). `pay_out` perlu `cash.pay_out`, `no_sale_open` perlu `cash.drawer.open`; tanpa izin pelaku harus membawa `approved_by` supervisor/manajer yang memegang izin itu (`approval_required`, `approver_invalid`; tidak boleh menyetujui diri sendiri). Jika hak penyetuju berubah setelah mutasi dibuat, mutasi disimpan dan ditandai `approver_changed` (auth-and-roles bagian 5). `no_sale_open` selalu menulis log audit (aksi cash.drawer_opened) dengan pelaku, penyetuju, perangkat, dan waktu; `pay_out` juga menulis log audit.

**Jawaban `shift.close`** (`Result.answer`, digabung ke objek hasil di HTTP):

| Penerima | Isi |
|---|---|
| Tanpa `shift.view_expected` dan `blind_close` aktif | hanya `note_required: true` jika wajib catatan; selain itu kosong |
| Dengan `shift.view_expected` (atau `blind_close` mati) | `expected_cash`, `variance` (hitungan − seharusnya), `breakdown` (`opening_cash`, `cash_sales`, `receivable_cash`, `pay_in`, `pay_out`, `refunds_cash`), dan `note_required` bila berlaku |

`note_required` benar bila |selisih| lebih besar dari `business_settings.cash_variance_note_threshold` (bawaan Rp5.000, per usaha; tepat Rp5.000 tidak wajib, Rp5.001 wajib) dan `close_note` kosong. Shift tetap tertutup; kasir melengkapi lewat `shift.note`. Bawaan Rp5.000 berlaku untuk usaha yang dibuat sejak migrasi 0011; usaha yang sudah ada tetap memakai nilainya (10.000 bila belum pernah diubah), tidak diubah otomatis.

Pergerakan kas (`cash.movement`) yang tiba sesudah shift-nya tertutup ditolak `shift_closed`, juga bila penutupan sempat diterapkan lebih dulu karena kirim ulang. Perangkat menyimpannya di "Perlu ditinjau"; ini disengaja dan dicatat di sini.

**Kode tolak** (`rejected`): `invalid_payload`, `validation_failed`, `wrong_scope`, `unknown_actor`, `no_drawer`, `shift_id_taken`, `unknown_shift`, `shift_closed`, `movement_id_taken`, `approval_required`, `approver_invalid`, `not_closer`, `note_not_required`. **Kode tinjau** (`needs_review`): `shift_conflict`, `actor_disabled`, `actor_outlet`, `actor_permission`, `approver_changed`.

Persetujuan `pay_out` dan `no_sale_open` diperiksa oleh `staffapi.Authorize` (`docs/specs/staff.md` CORE-07 "Kontrak persetujuan"): selain `approved_by`, mutasi boleh membawa `approvals` dengan `permission` `cash.pay_out` atau `cash.drawer.open` dan `target_id` = id gerakan kas. Kode tolak tambahan dari sana: `approval_mismatch`, `approval_reused`. Hak penyetuju dinilai pada `approved_at`.

## Baca shift untuk pemilik (US-093)

Kode: `apps/api/internal/core/reports` (`history.go`, `queries/reports/shifts.sql`), HTTP `apps/api/internal/http/history_handlers.go`.

- `GET /v1/shifts?outlet_id&device_id&status&from&to&cursor&limit`: shift terbaru dulu (`opened_at`, lalu `id`), halaman kursor (bawaan 50, paling banyak 200). `from`/`to` hari lokal usaha atas `opened_at`.
- `GET /v1/shifts/{shift_id}`: shift dengan `breakdown` (`opening_cash`, `cash_sales`, `receivable_cash`, `pay_in`, `pay_out`, `refunds_cash`), `expected_cash`, `counted_cash`, `variance`, catatan, gerakan kas (pelaku dan penyetuju), pembayaran penjualan per metode (`payments`, tanpa pelunasan kasbon; tunainya = `cash_sales`), pelunasan kasbon per metode (`receivable_repayments`; tunainya = `receivable_cash`), jumlah dan nilai penjualan, jumlah batal. Sebelumnya pelunasan kasbon tunai ikut terhitung di baris tunai `payments`.
- Izin: `report.view` (pemilik, manajer) atau izin "shift sendiri" (report.view_own_shift, supervisor: hanya shift yang ia buka atau tutup; shift lain 404). `expected_cash`, `variance`, dan `breakdown` hanya untuk `shift.view_expected` (pemilik, manajer); selain itu null (CORE-27 aturan 2, juga sesudah tutup). Cakupan outlet (#143): daftar dipangkas ke outlet dalam cakupan, `outlet_id` atau shift di luar cakupan 403 `outlet_out_of_scope`.
- Angka: shift terbuka menampilkan kas seharusnya saat ini (dihitung dari baris). Shift tertutup menampilkan `expected_cash` dan `variance` yang disimpan saat tutup, sedangkan `breakdown` dijumlah ulang sekarang; pembayaran yang tiba setelah tutup terlihat di `breakdown` tetapi tidak mengubah angka tersimpan (tes `TestShiftDetailMatchesTheClose` memastikan rumus keduanya sama).

## Layar

- Kasir (`apps/pos`): buka shift (kas awal), kas masuk dan keluar (kas keluar di atas izin meminta PIN supervisor), dan tutup buta ada di `shift-dialog.svelte`, dibuka dari Menu "Shift dan kas" di `/kasir`; catatan selisih yang wajib dilengkapi di `shift-note-dialog.svelte`. Kasir tanpa `shift.view_expected` tidak melihat kas seharusnya atau selisih (CORE-27 aturan 2).
- Admin web (`apps/web`): `/admin/shift` (daftar shift terbaru dulu: kas awal, kas dihitung, selisih) dan `/admin/shift/[id]` (komponen kas seharusnya, kas dihitung, selisih, catatan, gerakan kas, "Penjualan shift" per metode, dan "Pembayaran kasbon" per metode dari `receivable_repayments` sehingga baris "Pelunasan kasbon tunai" di rincian kas bisa dicocokkan). Nama metode dibaca dari `GET /v1/payment-methods/names`. Ringkasan per kasir di `/admin/laporan/shift-kasir`; ringkasan pemilik di HP (`/owner`) menampilkan shift hari ini dan selisihnya.
