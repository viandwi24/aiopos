# Spec: Mode latihan

| | |
|---|---|
| Kode | `apps/pos/src/lib/cashier/training.ts`, `training-cashier.svelte.ts`, `components/training-banner.svelte`; `packages/sync/src/training.ts` |
| Fitur | Mode latihan untuk kasir baru (`docs/delivery/roadmap.md` bagian 6, Tahap 2) |
| Izin | `training.use` (`docs/architecture/auth-and-roles.md` bagian 4) |
| Rujukan | `docs/architecture/offline-sync.md`, `docs/specs/sync.md`, `docs/specs/receipts.md`, `docs/decisions/0007-no-delete-transactions.md` |

Spec adalah kontrak perilaku. Mengubah perilaku mode latihan berarti mengubah spec ini di PR yang sama.

## Tujuan

Kasir baru (atau siapa pun) boleh mencoba kasir dengan produk dan harga usahanya sendiri tanpa takut: tidak ada penjualan, stok, kas, struk, kasbon, poin, tiket dapur, atau laporan asli yang terpengaruh. Beralih masuk dan keluar tidak butuh jaringan dan tidak mengganggu penjualan nyata yang sedang dikerjakan.

## Invarian

1. **Data terpisah secara struktur, bukan dengan penanda.** Latihan berjalan di database lokal kedua (`pos-training`) yang disalin dari database asli saat latihan dimulai dan dihapus saat selesai. Tidak ada kolom "latihan" di tabel asli, tidak ada penyaringan di laporan: data latihan tidak pernah ada di tempat yang dibaca laporan.
2. **Tidak ada yang sampai ke server.** Mesin latihan tidak punya runner sinkron, tidak punya token perangkat (token tidak disalin), dan outbox-nya milik database latihan. Outbox asli tidak ditulis; `outboxSize()` asli sebelum dan sesudah latihan sama.
3. **Database asli hanya dibaca.** Menyalin memakai `list` dan `getMeta` pada database asli. Penghapusan (`deleteIndexedDbStore`) hanya untuk `pos-training`; aturan "data belum terkirim tidak pernah dihapus dari perangkat" berlaku untuk database asli dan tidak berubah.
4. **Daftar salin adalah daftar izin, bukan daftar larangan.** Disalin: katalog (kategori, produk, varian, grup opsi), staf, metode bayar, daftar modul aktif, meja, stasiun dapur, program dan promo loyalti, serta meta `device`, `session`, `settings`. Tidak disalin: pesanan, baris, pembayaran, shift, gerakan kas, refund, tagihan terbuka, pelanggan, kasbon, tiket dapur, saldo poin, token, kursor tarik, kunci layar, hitungan PIN, dan keranjang aktif. Tabel baru tidak ikut tersalin sampai ditambahkan ke daftar.
5. **Nomor struk asli tidak terpakai.** Nomor dibuat dari pesanan di database latihan, dengan kode outlet `LAT` (`LAT-K1-261209-0001`): tidak bisa bertabrakan dengan nomor asli, dan langsung tampak sebagai latihan.
6. **Tidak ada efek samping fisik.** Latihan tidak mencetak, tidak membuka laci, tidak mengirim tiket ke printer dapur, dan tidak meminta QRIS atau tautan struk digital.

## Gotcha

- Modul (meja, dapur, loyalti) membaca lewat `ModuleHost` global. Saat latihan, host itu diganti dengan host database latihan dan dikembalikan saat keluar; kalau tidak, tiket dapur atau poin latihan masuk ke data asli.
- Kait penjualan modul (`registerSaleHook`) menambah mutasi ke batch penulisan mesin. Di mesin latihan batch itu masuk ke outbox latihan, yang tidak pernah dikirim.
- Kasir asli tetap hidup di belakang layar (sinkron, siaran SSE, tahan tagihan). Sentuhan layar juga menggeser hitungan idle kasir asli, supaya selesai latihan layar asli tidak terkunci hanya karena berlatih lama.
- Penyalinan ke database latihan terjadi saat mulai; perubahan katalog yang tiba sinkron selama latihan baru tampil di latihan berikutnya.
- Izin `training.use` datang lewat baris staf yang disinkron. Perangkat yang barisnya belum diperbarui sejak izin ini ada tidak menampilkan menu sampai bootstrap berikutnya atau baris staf berubah.

## Fitur

### Mode latihan

**Aturan**

1. **Masuk.** Menu kasir > "Mode latihan" (hanya bila izin `training.use` dimiliki orang yang masuk). Dialog konfirmasi satu langkah menjelaskan bahwa data asli aman. Tidak bisa dimulai saat pembayaran berjalan.
2. **Izin.** `training.use` bawaannya aktif untuk semua peran. Pemilik dapat mencabutnya per staf lewat `permissions_remove`. Izin hanya memeriksa di perangkat: server tidak pernah melihat latihan, jadi tidak ada rute yang memeriksanya.
3. **Spanduk.** Selama latihan, strip penuh di paling atas layar kasir, warna `warning` solid (DESIGN.md), tulisan "MODE LATIHAN — transaksi tidak tercatat" dan tombol "Keluar latihan". Strip tidak bisa ditutup. Layar kasir lain (kunci, ganti kasir) tetap menampilkannya.
4. **Isi latihan.** Semua alur kasir jalan seperti biasa pada data salinan: keranjang, diskon (persetujuan supervisor memakai PIN staf yang sama), tagihan terbuka, bayar campuran, kasbon (pelanggan baru dibuat di latihan, tidak ada pelanggan asli), shift dan kas (shift latihan dibuka sendiri, tanpa laci), refund dan riwayat (hanya transaksi latihan).
5. **Struk.** Tidak dicetak sama sekali. Pratinjau struk di layar "Selesai" tetap tampil, berkepala "LATIHAN - {nama usaha}", bernomor `LAT-...`, tanpa QR tautan digital. Tombol cetak ulang dan salin di latihan tidak melakukan apa-apa. (Alasan: kertas struk latihan yang ikut tertumpuk dengan struk asli lebih berbahaya daripada pratinjau di layar.)
6. **Keluar.** "Keluar latihan" langsung kembali ke kasir asli tanpa jaringan dan tanpa PIN. Data latihan **dibuang**, tidak disimpan. Keranjang, sesi, shift, tagihan terbuka, dan antrean kirim asli persis seperti sebelum latihan.
7. **Terputus tiba-tiba.** Muat ulang halaman, tab kehilangan kunci tab aktif, atau aplikasi ditutup: kasir selalu dibuka kembali sebagai kasir asli. Database `pos-training` yang tertinggal dihapus pada latihan berikutnya.
8. **Tanpa ringkasan di admin.** Admin tidak melihat apa pun tentang latihan (tidak ada data yang dikirim). Ringkasan jumlah sesi latihan per staf bukan bagian fitur ini.

**Kriteria terima**

- Setelah beberapa penjualan latihan (tunai dan kasbon), `outboxSize()` database asli sama seperti sebelum latihan, dan jumlah pesanan, pembayaran, shift, dan gerakan kas asli tidak berubah.
- Keranjang aktif dan sesi asli sama setelah keluar; nomor struk asli berikutnya tetap `0001` hari itu bila belum ada penjualan.
- Penjualan latihan tidak memanggil printer, laci, atau jaringan.
- Latihan tidak membutuhkan jaringan untuk masuk atau keluar.

**Izin:** `training.use`.
