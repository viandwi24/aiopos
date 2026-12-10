# Spec modul: Meja (`fnb.tables`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/fnbtables` (paket `fnbtables`, API publik di `fnbtables/api`) |
| Fitur | MOD-01 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `fnb.tables` |
| Migrasi | `db/migrations/0027_fnb_tables.sql` |
| Rujukan | `docs/architecture/module-system.md` bagian 6, `docs/architecture/events.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Warung makan dan kafe melihat denah mejanya, tahu meja mana yang terisi, memindah atau menggabung meja, dan membuka tagihan lewat meja, tanpa kasir mengetik label lagi.

## Prinsip

1. **Mati secara bawaan, nol langkah tambahan.** Selama modul mati tidak ada tombol atau layar meja di kasir. Setelah menyala, menyimpan dan membayar tetap seperti biasa; meja hanya pilihan di kepala keranjang, tidak pernah syarat untuk menyimpan atau membayar.
2. **Tanpa pengaturan wajib.** Pemilik boleh langsung memakai modul: tidak ada area atau meja yang harus dibuat dulu untuk menjual. Menambah meja: ketik nama, atau "tambah 10 meja" sekaligus ("Meja 1" sampai "Meja 10"). Area (Lantai 1, Teras) opsional.
3. **Satu ketukan untuk kasus biasa.** Meja dipilih dengan satu ketukan; "Simpan" pada keranjang yang sudah punya meja langsung menyimpan tagihan berlabel nama meja, tanpa mengetik.
4. **Inti tidak berubah.** Modul tidak menulis ke `orders`, `order_lines`, atau `ext`. Pesanan append-only (aturan keras 3, ADR-0007): meja adalah tautan milik modul, bukan kolom pesanan.

## Data

| Tabel | Isi |
|---|---|
| `fnb_areas` | Area per outlet: `id` (UUIDv7 dari klien), `outlet_id`, `name` (1-60), `sort`, `archived_at`. Nama unik per outlet (tanpa beda huruf besar kecil) selama aktif. |
| `fnb_tables` | Meja per outlet: `id`, `outlet_id`, `area_id` (boleh kosong), `name` (1-40), `seats` (1-99, boleh kosong), `sort`, `archived_at`. Nama unik per outlet selama aktif. Paling banyak 200 meja aktif per outlet. |
| `fnb_table_bills` | Tautan tagihan ke meja: `order_id`, `table_id`, `role` (`main` tempat tamu duduk, `joined` meja yang digabung), `assigned_by`, `assigned_at`, `released_at`, `release_reason` (`paid`, `voided`, `split`, `moved`, `separated`). Tautan tidak dihapus, hanya dilepas (`released_at`). Satu tautan hidup per pasangan tagihan dan meja (indeks unik parsial). |

Semua tabel punya `business_id`, kunci komposit, dan RLS; dicakup tes isolasi seluruh tabel. Pemicu `change_log` tidak dipakai: modul menulis `change_log` entitas `fnb_table` sendiri, dalam transaksi perubahan yang sama.

**Mengapa bukan `orders.ext["fnb.tables"]`** (sketsa `module-system.md` bagian 6): kunci `ext` pada tagihan terbuka ditulis inti saat tagihan dibuat dan tidak diterima dari perangkat; membiarkan modul mengubah `orders.ext` berarti memperbarui pesanan di tempat. Tautan di tabel modul menjaga aturan append-only, membuat pindah dan gabung meja sekadar baris baru, dan memberi riwayat. Data meja tidak muncul di struk atau laporan inti. (Bila nanti struk perlu nama meja, modul menambahnya lewat kait `receipt.extra_lines`.)

## Aturan

1. **Status meja turunan.** `occupied` bila ada tautan hidup ke tagihan yang masih `open`, selain itu `free`. Status tidak disimpan: tagihan yang tidak terbuka lagi tidak menahan meja walau kejadian terlambat. Belum ada status "dipesan" atau "perlu dibersihkan" (batas v1).
2. **Satu meja, banyak tagihan.** Satu meja boleh memegang beberapa tagihan terbuka (tamu yang membayar sendiri-sendiri, split bill). Layar menampilkan jumlahnya; mengetuk meja terisi membuka tagihannya (satu tagihan: langsung, beberapa: daftar).
3. **Memilih, pindah, gabung, pisah.** Semuanya satu mutasi `fnb.tables.set {order_id, table_ids}`; daftar adalah keadaan akhir. Daftar yang pertama `main`, sisanya `joined`; daftar kosong melepas tagihan dari semua meja. Pindah = daftar berisi meja baru; gabung = dua meja atau lebih (satu tagihan, satu pembayaran, semua meja terisi); pisah = daftar tanpa meja itu. Paling banyak 6 meja per tagihan. Mengirim hal yang sama dua kali tidak mengubah apa pun. **Gabung tidak pernah menggabung pesanan**: tidak ada baris yang dipindah dan tidak ada pesanan yang diubah.
4. **Meja yang dipilih pada keranjang baru.** Keranjang yang belum disimpan belum ada di server. Pilihan meja disimpan di perangkat bersama keranjang; saat "Simpan" menjadikannya tagihan terbuka, perangkat memasukkan `fnb.tables.set` ke outbox tepat sesudah `order.save_open`, sehingga urutannya terjaga offline. Label tagihan diisi nama meja (`Meja 3`; gabung: `Meja 3 + 4`) bila kasir tidak mengetik label lain.
5. **Meja dibebaskan oleh kejadian.** Pelanggan `release` mendengar `order.paid`, `order.voided`, `order.split`. Tagihan lunas atau batal melepas semua mejanya (`paid`, `voided`). Tagihan yang dipecah menyerahkan mejanya ke setiap tagihan anak dan melepas tautan induk (`split`). Pelanggan idempoten. Kejadian yang tiba saat modul mati dianggap selesai; status tetap benar karena diturunkan dari status pesanan (aturan 1), dan menyalakan lagi mengembalikan semua data.
6. **Kejadian yang diumumkan.** `table.status_changed {table_id, status, bills}` setiap kali tautan meja berubah, dengan status sesudah perubahan (untuk layar dapur, antrean, atau modul lain; belum ada pelanggan).
7. **Sinkron ke perangkat.** Entitas `fnb_table` (meja outlet perangkat, dengan `area_name`, `status`, dan `bills`) ditarik lewat pull seperti `open_order`. Meja yang diarsipkan tiba sebagai `archive`. Denah bekerja offline dari salinan terakhir; status yang dilihat adalah salinan server ditambah mutasi yang masih menunggu di outbox perangkat itu.
8. **Mengelola denah.** Pemilik dan manajer (`tables.manage`) menambah, mengubah nama, urutan, kursi, dan area, serta mengarsipkan area dan meja di admin. Meja tidak dihapus; meja yang masih punya tagihan terbuka tidak bisa diarsipkan (409 `table_in_use`). Mengarsipkan area menjadikan mejanya tanpa area. Akun yang dibatasi outlet hanya mengelola outletnya.
9. **Izin.** Memilih, memindah, dan menggabung meja: `tables.move_order` (semua peran; dicek server di mutasi, tanpa persetujuan supervisor). Mengatur denah: `tables.manage` (pemilik, manajer). Daftar izin di `docs/architecture/auth-and-roles.md` bagian 4.
10. **Modul mati.** `GET /v1/fnb/floor` dan semua perubahan denah menjawab 409 `module_not_active`; mutasi `fnb.tables.set` ditolak `module_not_active` dan masuk "Perlu ditinjau" di perangkat. Data tidak dihapus.

## Slot UI

| Slot | Komponen | Perilaku |
|---|---|---|
| `cashier.order_header` | `TableBadge` | Chip di kepala keranjang: "Pilih meja" atau nama meja ("Meja 3", "Meja 3 + 4"). Satu ketukan membuka pemilih meja per area; mengetuk meja bebas langsung memilihnya. Tampil hanya bila modul menyala dan outlet punya meja. |
| `cashier.order_actions` | `MoveTableButton` | "Pindah / gabung meja" pada tagihan terbuka yang sudah bermeja: pemilih yang sama dengan mode gabung (pilih beberapa meja, lalu "Selesai"). |
| `cashier.nav` | `TablesNavItem` | Entri "Denah meja" di menu kasir: denah layar penuh per area dengan status; meja terisi membuka tagihannya, meja bebas dipilih untuk keranjang yang sedang ada. Berupa dialog, bukan rute, agar mesin kasir tidak dibuka dua kali. |
| `admin.nav` | `TablesAdminNavItem` | Menu "Meja" di admin (`/admin/meja`): area, daftar meja, tambah banyak sekaligus, ubah, arsipkan, dan status hidup. |

## API

Admin (sesi web, header `X-Business-Id`). Kontrak di `docs/architecture/openapi.yaml`, tag `tables`.

| Operasi | Izin | Keterangan |
|---|---|---|
| `GET /v1/fnb/floor?outlet_id=` | `tables.manage` atau `tables.move_order` | Area dan meja aktif dengan `status` dan `bills`. |
| `POST /v1/fnb/areas` | `tables.manage` | Id dari klien; kirim ulang id dan nama yang sama mengembalikan area yang ada. |
| `PATCH /v1/fnb/areas/{area_id}` | `tables.manage` | Nama, urutan. |
| `POST /v1/fnb/areas/{area_id}/archive` | `tables.manage` | 204. |
| `POST /v1/fnb/tables` | `tables.manage` | Sampai 50 meja sekaligus dalam satu transaksi; id yang sudah ada dilewati. |
| `PATCH /v1/fnb/tables/{table_id}` | `tables.manage` | Nama, urutan, kursi (`null` menghapus), area (`null` melepas). |
| `POST /v1/fnb/tables/{table_id}/archive` | `tables.manage` | 204; 409 `table_in_use`. |

Perangkat (sinkron): mutasi `fnb.tables.set` (payload `FnbTablesSetPayload`; ditolak `invalid_payload`, `too_many_tables`, `module_not_active`, `unknown_actor`, `forbidden`, `unknown_order`, `wrong_scope`, `order_not_open`, `unknown_table`) dan entitas `fnb_table` (`FnbTableEntity`).

Kode masalah: `module_not_active`, `table_name_taken` (409), `table_in_use` (409), `too_many_tables` (422), `area_not_found` (404), `table_not_found` (404), `invalid_payload` (422).

## Batas yang diketahui (v1)

- Hanya status `free` dan `occupied`; tidak ada reservasi, timer meja, atau status "perlu dibersihkan".
- Denah berupa daftar kartu per area, bukan kanvas yang bisa digeser; urutan mengikuti `sort`. Menggambar posisi bebas ditunda.
- Pilihan meja pada pesanan yang langsung dibayar tanpa disimpan dulu (`order.complete` dari keranjang baru) tidak tercatat: meja hanya bermakna untuk tagihan terbuka. Kasir yang ingin meja menyimpan tagihan dulu, yang memang satu ketukan dengan meja terpilih.
- Nama meja belum masuk struk dan laporan; label tagihan (`Meja 3`) sudah ikut ke daftar tagihan terbuka dan struk lewat label inti.
- Memindah tagihan ke meja lain tidak mengubah label tagihan; kasir mengganti nama bila perlu (aksi "Ubah nama" yang sudah ada).
- Tagihan yang dibawa-lanjut karena item ditambah sesudah dibayar (`<asal>~T`, CORE-14) tidak mewarisi meja.
- Meja yang diarsipkan tidak bisa dipakai lagi; tautan lama tetap di riwayat. Penggabungan antar outlet tidak ada.
- Tidak ada entri log audit untuk perubahan denah (hanya `change_log` dan kejadian `table.status_changed`); ditambah bila pilot memintanya.
- Pemeriksaan "modul aktif" memakai `business_modules` saat mutasi diproses; mutasi yang dikirim saat modul baru dimatikan ditolak dan perlu ditinjau.

## Pengujian

- Go (integrasi, `apps/api/cmd/api/fnb_tables_integration_test.go`): aturan admin (nama unik, area outlet lain, arsip), pilih, pindah, gabung dan kirim ulang, bebas saat lunas dan saat dipecah, penolakan (tagihan tidak dikenal, meja outlet atau usaha lain, terlalu banyak, tanpa izin, modul mati), dan isolasi antar usaha sebagai `pos_app`. Tes isolasi seluruh tabel (`internal/platform/tenant`) mencakup tiga tabel modul.
- TypeScript: aturan murni denah dan tumpukan outbox di `apps/pos/src/lib/modules/tables/*.test.ts`, formulir admin di `apps/web/src/lib/tables/*.test.ts`.
