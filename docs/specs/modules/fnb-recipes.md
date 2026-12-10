# Spec modul: Resep dan bahan baku (`fnb.recipes`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/recipes` (paket `recipes`, API publik di `recipes/api`) |
| Fitur | MOD-03 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `fnb.recipes` |
| Migrasi | `db/migrations/0029_fnb_recipes.sql` |
| Rujukan | `docs/decisions/0008-stock-as-ledger.md`, `docs/architecture/module-system.md`, `docs/specs/stock.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik kafe atau warung makan mencatat bahan baku dan resep per menu. Setiap penjualan mengurangi bahan secara otomatis, dan pemilik tahu harga pokok (HPP) tiap menu. Kasir tidak berubah: modul ini tidak menambah satu langkah pun di layar kasir.

## Prinsip

1. **Mati secara bawaan, tanpa pengaturan wajib.** Sebelum modul dinyalakan tidak ada yang berubah. Setelah dinyalakan, penjualan menu tanpa resep tetap berjalan seperti biasa (tidak ada yang dikurangi). Pemilik boleh mulai dengan satu bahan dan satu resep.
2. **Bilangan bulat.** Jumlah bahan adalah bilangan bulat dalam satuan terkecil: `g` (gram), `ml` (mililiter), `pcs` (buah). Tidak ada pecahan di database, API, maupun tampilan. Pemilik yang membeli "1 kg" mengisi 1000 g.
3. **Harga bahan per 1000 satuan** (`cost_per_k`, rupiah bulat). Rp 120.000 per kg tepung = 120000 per 1000 g. Rp 2.000 per butir telur = 2.000.000 per 1000 pcs. Admin menampilkan dan menerima "harga per kg / liter / 1000 pcs" supaya tidak ada desimal. HPP satu resep = pembulatan ke rupiah terdekat (setengah naik) dari `jumlah × cost_per_k / 1000` dijumlahkan **untuk semua bahan** dulu, baru dibulatkan satu kali.
4. **Buku gerakan.** Sisa bahan adalah jumlah gerakan yang hanya bertambah (ADR-0008). Koreksi adalah gerakan baru, tidak pernah mengubah atau menghapus baris lama (aturan keras 3).
5. **Harga pokok tidak dikirim ke perangkat.** Biaya bahan, resep, dan HPP hanya ada di server dan admin (`docs/PROJECT.md`, keputusan 2026-12-09). Tidak ada entitas modul ini di `change_log`, sinkron, maupun bootstrap kasir.
6. **Penjualan tidak pernah diblokir** oleh bahan kurang. Sisa bahan boleh minus dan ditandai.
7. **Inti tidak berubah.** Modul hanya bereaksi pada kejadian `order.paid`, `order.voided`, `order.line_voided`, `refund.created`. Perhitungan pesanan tidak disentuh.

## Data

| Tabel | Isi |
|---|---|
| `fnb_ingredients` | Bahan: `id` (UUIDv7 dari klien), `name`, `unit` (`g`, `ml`, `pcs`), `cost_per_k`, `min_qty` (batas peringatan, 0 = hanya peringatan saat minus), `on_hand` (cache jumlah gerakan, diubah dalam transaksi yang sama dengan gerakan), `archived_at`. Nama unik per usaha (tanpa beda huruf besar kecil) di antara bahan yang tidak diarsipkan. Bahan tidak dihapus, hanya diarsipkan. |
| `fnb_recipes` | Resep: satu baris per (varian, bahan) dengan `qty` > 0 untuk **satu porsi** (satu unit varian terjual). Konfigurasi, bukan buku: mengganti resep menimpa barisnya. |
| `fnb_ingredient_movements` | Buku gerakan, hanya bertambah (trigger `forbid_change`). `qty_delta` bertanda, `reason`: `initial`, `receive`, `adjustment`, `opname`, `consume`, `void_return`, `refund_return`; rujukan `ref_type` (`order`, `refund`), `ref_id`, `ref_line_id`; `outlet_id`, `created_by` (membership), `note`. |

Semua tabel punya `business_id` dan RLS. Indeks unik `(business_id, reason, ref_line_id, ingredient_id)` untuk gerakan dari penjualan menjamin satu gerakan per baris sumber, berapa kali pun kejadian dikirim ulang.

Sisa bahan berlaku **per usaha** (satu gudang), bukan per outlet. Gerakan dari penjualan mencatat `outlet_id` pesanan supaya asalnya terlihat. Lihat "Batas yang diketahui".

## Aturan

1. **Pelanggan `consume`** (satu pelanggan, urutan per usaha dijaga dispatcher):
   - `order.paid`: untuk tiap baris pesanan aktif yang variannya punya resep, tulis satu gerakan `consume` (negatif) per bahan. Jumlah = `qty_resep × qty_baris`, dibulatkan ke bilangan bulat terdekat (setengah naik) dengan hitungan bilangan bulat per seperseribu. Contoh: resep 18 g kopi, baris 2,5 porsi → 45 g.
   - `order.voided` dan `order.line_voided`: untuk baris berstatus `voided` yang pernah punya gerakan `consume`, tulis `void_return` (positif) sebesar gerakan itu, sekali.
   - `refund.created`: hanya bila `restock` benar (pilihan "kembalikan ke stok" di refund, sama dengan stok inti). Tiap baris refund yang barisnya pernah `consume` mengembalikan `consume × qty_refund / qty_baris` (dibulatkan setengah naik), tidak melebihi sisa yang belum dikembalikan untuk baris itu. Id sumber = id baris refund. Refund tanpa kembalikan ke stok tidak mengembalikan bahan (makanan yang sudah dibuat tidak kembali ke rak).
   - Resep yang diubah sesudah penjualan tidak mengubah apa yang sudah dikurangi; pengembalian memakai gerakan `consume` asli, bukan resep terbaru.
   - Kejadian yang tiba saat modul mati dianggap selesai dan tidak dihitung ulang (aturan sistem modul).
2. **Bahan baru**: nama, satuan, harga per 1000 satuan, batas peringatan, dan jumlah awal (boleh kosong). Jumlah awal > 0 menulis gerakan `initial`.
3. **Barang masuk** (`receive`, hanya menambah), **penyesuaian** (`adjustment`, bertanda: rusak, tumpah, koreksi; catatan dianjurkan), dan **hitung fisik** (`opname`: pengguna mengisi jumlah sebenarnya, server menulis selisih terhadap sisa saat itu; selisih 0 tidak menulis gerakan). Id gerakan dari klien (UUIDv7) dan kunci idempotensi; id yang sama dikirim ulang menjawab gerakan yang sama.
4. **Resep per varian**: `PUT /fnb/recipes/{variant_id}` mengganti seluruh daftar bahan (maksimal 30 baris, bahan unik, `qty` bilangan bulat > 0, bahan tidak diarsipkan). Daftar kosong menghapus resep. Satu varian = satu resep; modifier tidak mengubah resep (batas v1).
5. **HPP per menu** (`GET /fnb/hpp`): per varian tidak diarsipkan, `hpp` = aturan 3 prinsip, `price` dari varian, `margin` = `price − hpp`, `margin_bp` = `margin × 10000 / price` dibulatkan ke bawah (`null` bila harga 0). Varian tanpa resep: `hpp` `null`. Dihitung di server dari harga bahan saat ini; tidak disimpan.
6. **Peringatan bahan menipis**: bahan tidak diarsipkan dengan `on_hand < 0` (minus) atau `on_hand <= min_qty` bila `min_qty` > 0. `GET /fnb/ingredients?low_only=true`. Kartu `owner.home_cards` `RecipesLowCard` menampilkan jumlahnya dan lima bahan teratas (hanya bila modul aktif, sama seperti ringkasan harian).
7. Semua jalur API mengembalikan 409 `module_not_active` saat modul mati. Data tidak dihapus saat modul dimatikan.

## Izin

Satu izin baru `recipes.manage` (owner dan manager; tabel di `docs/architecture/auth-and-roles.md` bagian 4). Selebihnya memakai izin yang sudah ada.

| Operasi | Izin |
|---|---|
| Lihat bahan dan sisa (`GET /fnb/ingredients`, `GET /fnb/ingredient-movements`) | `recipes.manage` atau `stock.adjust`; kolom `cost_per_k` hanya terisi untuk `recipes.manage` |
| Barang masuk, penyesuaian, hitung fisik (`POST /fnb/ingredient-movements`) | `recipes.manage` atau `stock.adjust` |
| Buat dan ubah bahan, lihat dan ubah resep | `recipes.manage` |
| HPP (`GET /fnb/hpp`) | `report.view_profit` |
| Menyalakan atau mematikan modul | `module.manage` (sudah ada) |

`business_id` selalu dari sesi, tidak dari badan permintaan. Perangkat kasir tidak punya jalur ke modul ini.

## Kejadian

| Kejadian | Arah | Catatan |
|---|---|---|
| `order.paid`, `order.voided`, `order.line_voided`, `refund.created` | dibaca | Pelanggan `consume`; idempotensi lewat `event_deliveries` dan indeks unik sumber |
| (tidak ada) | diterbitkan | v1 tidak menerbitkan kejadian; peringatan dibaca lewat API |

## API

Kontrak di `docs/architecture/openapi.yaml`, tag `fnb-recipes`. Semua di bawah `/v1/fnb`.

| Operasi | Jalur |
|---|---|
| Daftar bahan | `GET /fnb/ingredients?low_only&include_archived` |
| Buat bahan | `POST /fnb/ingredients` (id dari klien, `Idempotency-Key`) |
| Ubah bahan (nama, harga, batas, arsip) | `PATCH /fnb/ingredients/{ingredient_id}` |
| Riwayat gerakan | `GET /fnb/ingredient-movements?ingredient_id&limit&offset` |
| Catat gerakan manual | `POST /fnb/ingredient-movements` `{id, ingredient_id, kind: receive\|adjustment\|count, qty, note?}` |
| Resep varian | `GET` dan `PUT /fnb/recipes/{variant_id}` |
| HPP | `GET /fnb/hpp` |

Kesalahan: `module_not_active` (409), `ingredient_name_taken` (409), `ingredient_archived` (422), `invalid_recipe` (422), `unknown_variant` (404), `not_found` (404), `movement_id_taken` (409).

## Tampilan (admin)

Menu "Bahan baku" hanya muncul bila modul aktif. Halaman: daftar bahan (tambah, ubah, masuk/sesuaikan/hitung dalam satu lembar), resep per varian (pilih menu, tambah bahan, simpan), riwayat gerakan, HPP. Bahasa Indonesia sederhana, tanpa langkah wajib: modul bisa dipakai hanya dengan menambah satu bahan dan satu resep. Tidak ada tampilan kasir.

## Batas yang diketahui

- Sisa bahan satu gudang per usaha; stok per outlet belum ada.
- Resep tidak memperhitungkan modifier (misalnya "tambah susu") dan tidak ada resep bertingkat (bahan setengah jadi).
- Tidak ada konversi satuan (kg ke g); pemilik mengisi dalam satuan terkecil.
- HPP memakai harga bahan saat ini, bukan harga saat penjualan; laporan laba historis memakai `cost_snapshot` inti.
- Tidak ada peringatan bahan lewat kejadian atau notifikasi; hanya daftar dan kartu beranda.
- Aksi bahan dan resep belum masuk log audit; gerakan mencatat pelaku.
- Pelanggan yang gagal menahan kejadian berikutnya milik modul itu sampai kejadian tadi mati (8 percobaan); penjualan inti tidak terpengaruh.
