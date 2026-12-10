# Spec: Peran perangkat (kios, layar pelanggan, layar antrean)

| | |
|---|---|
| Kode | `apps/api/internal/core/devices` (peran, layar pelanggan, antrean), `apps/api/internal/core/sync` (pembatasan per peran), `apps/api/internal/modules/fnbqrorder` (pesanan kios) |
| Fitur | PKG-02 (`docs/product/feature-catalog.md`) |
| Migrasi | `db/migrations/0040_device_roles.sql` |
| Rujukan | `docs/specs/devices.md` · `docs/architecture/devices-and-printing.md` · `docs/architecture/offline-sync.md` · `docs/architecture/auth-and-roles.md` · `docs/specs/modules/fnb-qr-order.md` · `docs/specs/modules/fnb-kitchen.md` · `docs/decisions/0011-pin-on-paired-device.md` |

Spec adalah kontrak perilaku. Mengubah perilaku ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Aplikasi kasir yang sama dipasang di perangkat lain dengan peran lain: layar yang menghadap pelanggan, layar nomor antrean, dan kios pesan sendiri. Pemilik memilih peran saat membuat kode pasang; sisanya otomatis. Tidak ada aplikasi baru, tidak ada pengaturan wajib.

## Prinsip

1. **Kasir tidak berubah.** Peran bawaan tetap `cashier`. Pemilik yang tidak memakai peran lain tidak melihat apa pun yang baru kecuali satu pilihan "Peran" di dialog kode pasang.
2. **Peran = hak sempit.** Token perangkat membawa peran dari server (`devices.role`), bukan dari permintaan. Setiap operasi yang ditulis sebelum peran ada tertutup untuk peran selain kasir sampai didaftarkan eksplisit (`DeviceRoles` di `apps/api/internal/http/routepolicy.go`).
3. **Layar tidak menghitung uang.** Layar pelanggan hanya mencetak angka yang sudah dihitung kasir lewat `computeOrder`. Layar antrean hanya memuat nomor. Kios tidak mengirim harga: server membaca dari katalog.
4. **Tanpa penyimpanan baru untuk layar.** Isi layar pelanggan tidak disimpan di mana pun.

## Invarian

1. Peran perangkat ditentukan saat pasang dan tidak bisa diubah; perangkat dipasang ulang untuk ganti peran. Kode pasang membawa peran, kode dengan peran tidak dikenal ditolak 422 `validation_failed` (kolom `role`).
2. Perangkat peran selain `cashier` tidak punya laci kas, tidak pernah membuka shift, dan tidak dihitung ke batas perangkat paket (batas itu menghitung kasir).
3. Matriks hak per peran (tabel di bawah) dipaksa di tiga tempat sekaligus: aturan rute (403 `device_role_not_allowed`), `core/sync` (jenis mutasi dan entitas), dan aliran SSE (jenis kejadian). Tes integrasi memeriksa ketiganya.
4. Layar pelanggan dan layar antrean tidak mendorong atau menarik apa pun lewat sinkron. Kios mendorong hanya `device.heartbeat` dan `kiosk.order.submit`; mutasi lain dari kios ditolak `role_not_allowed` dan tidak diterapkan.
5. Kios tidak pernah menerima harga pokok, pelanggan, kasbon, pesanan, pembayaran, tiket dapur, atau data outlet lain.
6. Pesanan dan pembayaran tidak pernah diubah atau dihapus (ADR-0007): panggilan antrean adalah peristiwa baru (`queue_events`), pesanan kios adalah permintaan menunggu yang diterima kasir dengan mutasi yang sudah ada.
7. Layar tidak butuh PIN. Kios tidak pernah menerima baris `staff` (hash PIN, nama, izin): perangkatnya berada di ruang pelanggan. Kios keluar dengan PIN keluarnya sendiri, 6 angka yang dipilih pemilik di dialog kode pasang (`exit_pin`, wajib untuk peran kios, ditolak untuk peran lain). Server menyimpan hanya hash argon2id di baris kode pasang dan menyerahkannya satu kali, ke tablet itu, di `PairResult.exit_pin_hash`; PIN dicek di perangkat dengan hitungan salah yang sama dengan PIN kasir (5 salah berturut-turut mengunci 5 menit). Mengganti PIN berarti memasang ulang kios. Kios yang dipasang sebelum ini tidak punya PIN keluar dan menampilkan petunjuk untuk memasang ulang.
8. Peran kosong gagal tertutup: perangkat tanpa peran tidak punya hak apa pun (`IsCashier` hanya benar untuk `cashier`, kebijakan rute menolak peran kosong).

## Matriks peran

| Peran | Boleh memanggil | Mutasi sinkron | Entitas sinkron | Kejadian SSE |
|---|---|---|---|---|
| `cashier` | semua yang ada, `PUT /v1/display/state`, `GET /v1/queue` | semua kecuali `kiosk.order.submit` | semua | semua kecuali `display.state` |
| `customer_display` | `GET /v1/stream`, `POST /v1/display/hello` | tidak ada | tidak ada | `change` (nama entitas saja), `display.state` |
| `queue_display` | `GET /v1/stream`, `GET /v1/queue` | tidak ada | tidak ada | `change` (nama entitas saja) |
| `kiosk` | `GET /v1/stream`, sinkron (`bootstrap`, `pull`, `push`) | `device.heartbeat`, `kiosk.order.submit` | `category`, `product`, `modifier_group`, `settings`, `business_module` (tanpa `staff`) | `change` |

Peran `kitchen_display` ada di skema sejak awal tetapi belum bisa dipasang (modul Layar dapur memakai layar di aplikasi kasir).

## Gotcha

- Rute lama (`deviceOnly`) tertutup untuk peran selain kasir secara bawaan; layar atau kios yang butuh rute baru harus didaftarkan lewat `DeviceRoles`, jangan melonggarkan `deviceOnly`.
- Peristiwa SSE tanpa `Role` sampai ke semua peran yang boleh menerima jenisnya; peran selain kasir hanya menerima `change` dan kejadian yang menyebut perannya.
- Pesanan kios tidak punya meja (`fnb_qr_orders.table_id` boleh kosong): kode yang membaca pesanan QR harus siap dengan itu.

## Fitur

### PKG-02 · Peran perangkat

**Pasang.** `POST /v1/devices/pairing-codes` menerima `role` (`cashier` bawaan, `customer_display`, `queue_display`, `kiosk`). Admin menampilkan satu pilihan "Peran" di dialog kode pasang di Perangkat; daftar perangkat menampilkan peran. `POST /v1/devices/pair` mengembalikan `role` (dan `cash_drawer_id` hanya untuk kasir). Perangkat menyimpan peran di meta lokal dan saat dibuka langsung masuk ke layarnya.

**Layar masing-masing peran** (`apps/pos`, layar penuh, tanpa menu):

| Peran | Rute | Isi |
|---|---|---|
| `customer_display` | `/layar-pelanggan` | Keranjang kasir berjalan, total, kode QR QRIS saat ada, "Terima kasih" sesudah bayar, sambutan saat sepi |
| `queue_display` | `/layar-antrean` | Dua kolom besar: "Sedang disiapkan" dan "Siap diambil" |
| `kiosk` | `/kios` | Menu dari penyimpanan lokal, keranjang, kirim pesanan; keluar dengan PIN keluar milik kios |

**Layar pelanggan: pilihan transportasi.** Dipilih relai server lewat SSE yang sudah ada (`GET /v1/stream`), bukan BroadcastChannel.
- Layar pelanggan sering perangkat sendiri (tablet kedua yang menghadap pelanggan), dan BroadcastChannel hanya menghubungkan tab di satu peramban. Relai server satu-satunya jalan yang sama untuk dua perangkat di LAN maupun di cloud.
- Kasir mengirim keadaan lewat `PUT /v1/display/state` (diterbitkan dari lapisan sinkron, bukan dari UI kasir, jadi aturan "UI kasir tidak memanggil `fetch`" tetap). Server memeriksa bentuknya, tidak menghitung uang, tidak menyimpan, dan meneruskannya sebagai kejadian SSE `display.state` hanya ke layar pelanggan di outlet yang sama (`pg_notify`, jadi bekerja lintas instans API). Batas isi: 15 baris, kode QR 1.500 karakter (422), dan seluruh kejadian SSE sesudah di-escape paling besar 6.900 byte (413; `&`, `<`, `>` dihitung 6 byte seperti saat dikirim lewat NOTIFY). Satu perangkat paling cepat menerbitkan tiap 100 ms (lebih cepat: 429), dan `hello` dikumpulkan satu per 10 detik per outlet (sisanya dijawab 204 tanpa sinyal); batas ini per instans API.
- Kasir mengulang publish yang tidak dijawab (2, 4, 6 detik) supaya layar tidak menyimpan keranjang atau QR lama, dan menerbitkan lagi tiap menit selama keranjang atau QR tampil (keepalive); layar kembali ke sambutan sesudah 3 menit tanpa kabar (10 menit sebelumnya).
- Dua kasir satu outlet: layar mengikuti kasir yang sedang ditampilkannya (`cashier_device_id` di sinyal) sampai kasir itu idle atau diam 20 detik; keranjang kasir lain diabaikan selama itu, jadi pelanggan tidak melihat pesanan pelanggan lain.
- Perangkat yang dicabut: stream terbukanya ditutup seketika (`bye` alasan `revoked`).
- Jawaban `PUT /v1/display/state` memuat `displays`, jumlah layar pelanggan aktif di outlet. Bernilai 0: tidak ada sinyal yang dikirim dan kasir berhenti menerbitkan (hanya mencoba lagi tiap menit); begitu ada layar yang menyapa, kasir mulai lagi. Kasir tanpa layar pelanggan jadi tidak menambah lalu lintas.
- Layar yang baru menyala memanggil `POST /v1/display/hello`; server mengirim `display.hello` ke kasir di outlet itu dan kasir menerbitkan lagi. Layar yang kehilangan sinyal menampilkan keadaan berikutnya.
- Offline: relai butuh server, jadi layar pelanggan hanya jalan saat kasir online (atau server ada di LAN). Layar mati bukan masalah penjualan: kasir terus berjualan. Asumsi, bisa ditambah BroadcastChannel untuk dua tab di satu perangkat.
- Satu layar mengikuti kasir yang terakhir menerbitkan di outletnya. Outlet dengan dua kasir sekaligus dan satu layar menampilkan yang terbaru (asumsi; pasangan layar-kasir menyusul bila dibutuhkan).
- Fase: `idle`, `cart`, `qris`, `thanks`. `thanks` dikembalikan ke `idle` oleh layar sendiri setelah 8 detik. Kode QR QRIS hanya dikirim saat `qris` dan dibuang di fase lain.

**Layar antrean.** `GET /v1/queue` mengembalikan `preparing` dan `ready`: hanya nomor (kode perangkat dan urutan struk, mis. `K1-0042`) dan waktu. Sumber status satu pesanan di outlet itu (status `open` atau `paid`, dibuat dalam 4 jam terakhir):
1. Panggilan kasir `queue.update` menang bila `ready` atau `done`: `ready` = siap diambil, `done` = hilang dari layar.
2. Bila pesanan punya tiket dapur (modul `fnb.kitchen`): ada tiket `new` = sedang disiapkan; semua tiket hidup `ready` = siap diambil; semua tiket `done` atau batal = hilang.
3. Selain itu: sedang disiapkan.
Dapur mati berarti kasir memanggil manual (menu kasir "Antrean", yang tampil hanya bila modul `fnb.kitchen` menyala di usaha itu: daftar pesanan hari ini dengan "Panggil" dan "Sudah diambil"). Layar menarik ulang saat sinyal `change` (`queue_event`, `fnb_kitchen_ticket`) dan paling lama tiap 15 detik karena pesanan baru tidak selalu mengirim sinyal. Mutasi `queue.update` (izin `queue.call`, semua peran): `event_id`, `order_id`, `status`. Ditolak `invalid_payload`, `unknown_actor`, `forbidden`, `unknown_order`, `wrong_scope`; `event_id` yang sama berulang tidak menambah baris.

**Kios.** Pelanggan memilih menu di layar kios (katalog dari penyimpanan lokal, jadi jalan walau offline), mengisi nama bila mau, lalu "Kirim". Kios mengirim mutasi `kiosk.order.submit` (`id` UUIDv7, `label` nomor pesanan yang ditunjukkan ke pelanggan, `customer_name?`, `note?`, `lines[]` berisi `variant_id`, `qty`, `modifier_ids`, `note`). Server membaca harga dari katalog lewat jalur yang sama dengan pesanan QR (`sales/money`, aturan keras 2), menyimpannya sebagai permintaan `pending` di kotak masuk Pesan lewat QR (`fnb_qr_orders`, `source = kiosk`, tanpa meja), dan menulis `change_log` entitas `fnb_qr_order`. Kasir melihatnya di "Pesanan QR" berlabel "Kios K3-005", menerimanya dengan satu ketukan (jadi tagihan terbuka lewat `order.save_open`) dan membayar di meja kasir.
- Syarat: modul `fnb.qr_order` menyala (kios memakai kotak masuknya); selama mati kios ditolak `module_not_active`. Saklar "terima pesanan" modul itu juga menutup kios (`qr_closed`).
- Batas sama dengan pesanan QR (30 baris, 20 per baris, 60 porsi, catatan); paling banyak 20 pesanan menunggu per kios (`kiosk_pending_limit`) dan 5 pesanan per menit per kios (`kiosk_rate_limited`; kirim ulang id yang sama tidak dihitung). Label berbentuk `K3-005` (huruf besar atau angka, tanda hubung, angka); id pesanan yang sudah dipakai kios lain atau pesanan QR ditolak `invalid_payload`, bukan dianggap berhasil.
- Kios menampilkan "Pesanan terkirim" dan nomornya hanya setelah server menjawab `applied` (atau `duplicate`). Selama belum ada jawaban layar bertuliskan "Mengirim pesanan Anda", atau "Menunggu koneksi" bila perangkat offline (setelah 30 detik meminta pelanggan memanggil petugas). Penolakan (`module_not_active`, `qr_closed`, `kiosk_pending_limit`, `kiosk_rate_limited`, `unknown_item`, `invalid_selection`, lainnya) ditampilkan dengan kalimat Indonesia dan keranjang dikembalikan. Tombol "Kirim pesanan" mati bila modul `fnb.qr_order` mati (salinan lokal `business_module`) atau perangkat offline.
- Batas perangkat non-kasir: paling banyak 10 per peran per outlet (`DEVICE_ROLE_LIMIT`), kode pasang yang belum dipakai ikut dihitung; lebih dari itu 422 `device_role_limit`.
- Tidak ada pembayaran di kios di versi ini. QRIS di kios menyusul dan memakai tagihan QRIS yang sudah ada.
- `actor_id` di amplop mutasi kios adalah id perangkat kios sendiri (kios tidak punya kasir aktif); server tidak mencocokkannya dengan staf.
- Kios kembali ke layar sambutan sendiri setelah 20 detik tanpa sentuhan dan membuang keranjangnya.

**Kriteria terima**
- [ ] Kode pasang dengan peran `kiosk`, `customer_display`, `queue_display` menghasilkan perangkat dengan peran itu, tanpa laci kas, dan tidak menambah hitungan batas perangkat paket.
- [ ] Token layar pelanggan atau layar antrean ditolak 403 `device_role_not_allowed` di `sync/push`, `sync/pull`, `sync/bootstrap`, `GET /v1/products` dan `POST /v1/payment-intents`; tidak ada `sync_receipts` yang dibuat.
- [ ] Token kios hanya menarik entitas yang diizinkan, produk tanpa `cost`, dan hanya mendorong `kiosk.order.submit` dan `device.heartbeat` (lainnya `role_not_allowed`); kasir tidak bisa mendorong `kiosk.order.submit`.
- [ ] Pesanan kios dihargai server, tanpa meja, muncul di tarikan kasir dengan label "Kios ...", dan mengirim ulang tidak menggandakan.
- [ ] Layar pelanggan menerima `display.state` yang diterbitkan kasir di outletnya; kasir dan layar antrean tidak menerimanya; tidak ada baris `change_log` atau tabel yang menyimpannya.
- [ ] Papan antrean memuat nomor saja; panggilan kasir memindahkan `preparing` ke `ready` ke hilang; pesanan outlet atau usaha lain tidak muncul.
- [ ] Tes isolasi RLS (dibangkitkan dari katalog) mencakup `queue_events`.

**Di luar cakupan versi ini:** pembayaran di kios, layar dapur sebagai peran perangkat sendiri, pasangan layar pelanggan dengan kasir tertentu, BroadcastChannel antar tab, suara panggilan di layar antrean, dan pencetakan nomor antrean.
