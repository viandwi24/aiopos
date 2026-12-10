# Spec modul: Layar dapur dan printer dapur (`fnb.kitchen`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/kitchen` (paket `kitchen`, API publik di `kitchen/api`) |
| Fitur | MOD-02 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `fnb.kitchen` |
| Migrasi | `db/migrations/0028_fnb_kitchen.sql` |
| Rujukan | `docs/architecture/module-system.md`, `docs/architecture/events.md`, `docs/architecture/devices-and-printing.md` bagian 4.4, `docs/decisions/0019-print-path.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pesanan yang disimpan atau dibayar sampai ke dapur dan bar sebagai tiket per stasiun, tanpa kasir mengetik apa pun lagi. Dapur melihat tiket di layar, melihat sudah berapa lama menunggu, menandai "Siap", dan bila perlu mencetaknya.

## Prinsip

1. **Mati secara bawaan, nol langkah tambahan.** Selama modul mati tidak ada satu tombol pun muncul di kasir. Setelah menyala, kasir tetap menyimpan dan membayar seperti biasa; tiket terbentuk sendiri dari kejadian, bukan dari tombol "Kirim ke dapur".
2. **Tanpa pengaturan wajib.** Bila pemilik belum membuat stasiun, tiket pertama membuat stasiun bawaan "Dapur" yang menerima semua kategori. Pemilik baru menambah stasiun (misalnya "Bar") dan memetakan kategori bila ingin memisahkan.
3. **Kegagalan dapur tidak menyentuh penjualan.** Tiket dibuat oleh pelanggan kejadian di transaksinya sendiri (aturan sistem modul). Printer mati atau tidak ada tidak memengaruhi apa pun selain status cetak.
4. **Inti tidak berubah.** Modul tidak menulis ke tabel inti dan tidak mengubah perhitungan pesanan. Ia membaca baris pesanan (`order_lines`) pada saat kejadian.

## Data

| Tabel | Isi |
|---|---|
| `fnb_kitchen_stations` | Stasiun: `id` (UUIDv7 dari klien), `name`, `printer_name` (nama printer bebas, boleh kosong), `auto_print`, `late_after_min` (batas "lama", bawaan 15), `is_default`, `sort`, `archived_at`. Stasiun diarsipkan, tidak dihapus. Paling banyak satu stasiun bawaan aktif per usaha (indeks unik). |
| `fnb_kitchen_station_categories` | Pemetaan kategori ke stasiun. Satu kategori ke paling banyak satu stasiun (kunci utama `(business_id, category_id)`). |
| `fnb_kitchen_tickets` | Tiket: usaha, outlet, stasiun, pesanan, `order_number`, `label`, `order_type`, `status` (`new`, `ready`, `done`, `cancelled`), `resend`, `created_at` (waktu pesanan dikirim, dari kejadian), `ready_at`, `done_at`. Id tiket diturunkan dari id kejadian dan stasiun, jadi kejadian yang dikirim ulang tidak membuat tiket kedua. |
| `fnb_kitchen_ticket_lines` | Isi tiket: `order_line_id`, nama menu (beserta varian), `qty`, catatan, opsi (teks). Indeks unik parsial `(business_id, order_line_id)` untuk baris bukan kirim ulang: satu baris pesanan masuk satu tiket saja. |

Semua tabel punya `business_id`, kunci komposit, dan RLS. Pemicu menulis `change_log` (entitas `fnb_kitchen_ticket` dan `fnb_kitchen_station`) sehingga perangkat dan layar dapur menerimanya lewat pull dan sinyal SSE, sama seperti tagihan terbuka. Status tiket adalah alur kerja dapur, bukan transaksi uang; baris pesanan, pembayaran, dan stok tidak disentuh (aturan keras 3).

## Aturan

1. **Pembentukan tiket.** Pelanggan `tickets` mendengar `order.saved_open`, `order.lines_changed`, dan `order.paid`. Untuk pesanan itu ia mengambil baris aktif yang belum masuk tiket mana pun, mengelompokkannya per stasiun lewat kategori produk, lalu membuat satu tiket per stasiun. Baris yang tidak berkategori atau yang kategorinya belum dipetakan masuk stasiun bawaan. Baris yang ditambahkan ke tagihan terbuka sesudah tiket pertama membuat tiket baru berisi baris itu saja ("tambahan"). `order.paid` dari tagihan yang tiketnya sudah ada tidak membuat tiket lagi.
2. **Pesanan batal.** `order.voided` menandai tiket pesanan itu yang masih `new` atau `ready` menjadi `cancelled`; layar dapur menghapusnya dari daftar. Pembatalan satu baris (`order.line_voided`) belum diteruskan ke tiket (batas v1).
3. **Status.** `new` → `ready` ("Siap", dapur menandai) → `done` ("Selesai", diambil atau diantar). `new` boleh langsung `done`. Tidak ada jalan kembali kecuali "Batal siap" dari `ready` ke `new` (salah tekan). Perangkat mengubah status lewat mutasi `fnb.kitchen.ticket_status`; id tiket dan status tujuan idempoten (menyetel status yang sama berkali-kali tidak mengubah apa pun, waktu pertama dipertahankan). `done` dan `cancelled` adalah ujung.
4. **Kirim ulang.** Kasir menekan "Kirim ulang ke dapur" pada satu baris (slot `cashier.line_actions`) bila tiketnya hilang atau dapur minta cetak ulang. Mutasi `fnb.kitchen.resend` membuat tiket baru (`resend` benar) berisi baris itu untuk stasiunnya sekarang. Id tiket dari klien; mengirim ulang mutasi yang sama tidak menggandakan.
5. **Waktu tunggu.** Layar dapur menghitung `sekarang − created_at` tiap detik di perangkat. Warna: normal sampai `late_after_min`, kuning dari batas itu, merah dari dua kali batas. Waktu tunggu tersimpan = `ready_at − created_at` (atau `done_at` bila tidak pernah `ready`), dipakai kartu rata-rata di beranda pemilik.
6. **Layar dapur** (slot `cashier.nav`, "Layar dapur"). Satu layar penuh di aplikasi kasir: tab stasiun (hanya bila stasiun lebih dari satu; satu stasiun tidak menampilkan tab), kartu tiket urut terlama dulu, tiap kartu memuat nomor/label, jenis pesanan, waktu tunggu, daftar menu dengan jumlah dan catatan, tombol "Siap" lalu "Selesai". Tiket `ready` pindah ke bagian "Siap diambil". Layar membaca tabel lokal (pull/SSE) dan menulis lewat kotak keluar; layar tetap jalan offline dengan tiket yang sudah tiba.
7. **Cetak tiket.** Pembangun byte ESC/POS `renderKitchenTicket` (`packages/ui/print/kitchen.ts`): judul stasiun, nomor/label, jenis pesanan, jam, baris besar tebal dengan jumlah, opsi dan catatan di bawahnya, tanda "TAMBAHAN" atau "KIRIM ULANG", tanpa harga. Stasiun dengan `auto_print` mencetak tiket barunya otomatis dari perangkat yang membuka layar dapur stasiun itu; tombol "Cetak" per kartu mencetak kapan saja. Printer per stasiun adalah nama bebas (`printer_name`) yang tampil di judul tiket dan pengaturan; pencocokan ke printer fisik menunggu plugin Android (ADR-0019 masih usulan): sampai ada, perangkat memakai satu-satunya printer yang terpasang. Bila tidak ada printer, tombol "Cetak" menjawab "Printer belum dipilih" dan tiket tetap tampil di layar; tidak ada kegagalan lain yang terlihat. Cetak fisik hanya di pembungkus Android (`docs/architecture/devices-and-printing.md` bagian 2).
8. Semua jalur API mengembalikan 409 `module_not_active` saat modul mati. Data tidak dihapus saat modul dimatikan; kejadian yang tiba saat mati tidak dibuatkan tiket (aturan sistem modul).

## Izin

Satu izin baru `kitchen.manage` (owner dan manager; `docs/architecture/auth-and-roles.md` bagian 4): mengatur stasiun, pemetaan kategori, printer. Menandai siap, selesai, dan kirim ulang di kasir memakai `order.create` yang sudah dimiliki semua peran. Kartu rata-rata waktu tunggu memakai `report.view`.

## Kejadian

| Kejadian | Arah | Isi |
|---|---|---|
| `order.saved_open`, `order.lines_changed`, `order.paid` | dibaca | `order_id` |
| `order.voided` | dibaca | `order_id` |
| `order.sent_to_kitchen` | diterbitkan | `order_id`, `ticket_id`, `station_id`, `lines` (jumlah baris) |
| `order.line_ready` | diterbitkan saat tiket `ready` | `order_id`, `ticket_id`, `station_id` |
| `order.ready` | diterbitkan saat semua tiket pesanan itu `ready` atau `done` | `order_id` |

## Slot UI

| Slot | Komponen | Isi |
|---|---|---|
| `cashier.nav` | `KitchenNavItem` | Tombol "Layar dapur" di menu kasir; membuka layar dapur |
| `cashier.line_actions` | `ResendLine` | Tombol kecil "Kirim ulang ke dapur" di baris keranjang yang sudah tersimpan |
| `admin.nav` | `KitchenAdminNav` | Menu "Dapur" |
| `owner.home_cards` | `KitchenWaitCard` | Rata-rata waktu tunggu hari ini dan tiket menunggu |

## Sinkron

Entitas `fnb_kitchen_ticket` (tiket `new`/`ready` di outlet perangkat; selesai atau batal tiba sebagai `archive`), `fnb_kitchen_station` (stasiun aktif beserta `category_ids`, seluruh usaha). Mutasi `fnb.kitchen.ticket_status` `{ ticket_id, status }` dan `fnb.kitchen.resend` `{ ticket_id, order_line_id, station_id? }`. Ditolak: `invalid_payload`, `unknown_ticket`, `unknown_line`, `unknown_actor`, `module_not_active`. Dua perangkat yang menandai tiket yang sama: status yang lebih jauh menang (`new` < `ready` < `done`), kecuali "Batal siap" yang hanya berlaku bila tiket masih `ready`.

## API admin

Tag `kitchen`, semua butuh `kitchen.manage` kecuali ringkasan.

| Operasi | Fungsi |
|---|---|
| `GET /fnb/kitchen/stations` | Daftar stasiun aktif dengan `category_ids` |
| `POST /fnb/kitchen/stations` | Buat stasiun (`id` klien, `name`, `category_ids`, `printer_name`, `auto_print`, `late_after_min`) |
| `PATCH /fnb/kitchen/stations/{station_id}` | Ubah; `archived: true` mengarsipkan (tidak untuk satu-satunya stasiun) |
| `GET /fnb/kitchen/summary` | Hari ini: tiket, rata-rata dan terlama waktu tunggu detik, tiket menunggu (`report.view`) |

Memindah kategori ke stasiun lain menimpa pemetaan lama. Mengarsipkan stasiun memindahkan kategorinya ke stasiun bawaan (pemetaan dihapus; ini konfigurasi, bukan transaksi).

## Batas yang diketahui

- Pembatalan satu baris, atau jumlah yang dikurangi, setelah tiket dibuat tidak mengubah tiket.
- Tiket tidak punya jam tutup otomatis: tiket `ready` menunggu "Selesai". Layar menyembunyikan tiket `ready` yang lebih dari 60 menit.
- Dua perangkat dengan `auto_print` di stasiun yang sama mencetak dua kali.
- Printer per stasiun belum memilih printer fisik (satu printer per perangkat); tiket yang gagal cetak tidak diulang otomatis.
- Stasiun berlaku di seluruh usaha, bukan per outlet.
- Tiket dibuat saat server menerima mutasi pesanan, sesudah kasir tersinkron; kasir yang offline lama mengirim tiket terlambat (waktu tunggu dihitung dari waktu pesanan di tablet).
- Cetak ulang lewat kotak keluar cetak belum ada; tombol "Cetak" mengirim langsung.
