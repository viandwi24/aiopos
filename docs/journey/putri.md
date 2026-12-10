# Putri, Frontend Developer

## 1. Peran dan tanggung jawab

Frontend Developer kedua, bekerja berdampingan dengan Sekar. Bagian saya adalah sisi tablet kasir (`apps/pos`, SvelteKit SPA dengan Svelte 5) dan paket sinkron (`packages/sync`): layar kasir, pembayaran tunai, pasang tablet, cetak struk, PIN dan kunci, serta cara tablet menerapkan data dari server. Sekar memegang admin web (`apps/web`). Kami tidak mengerjakan berkas yang sama bersamaan, Arka yang membagi issue.

Aturan kerja saya: satu issue, satu cabang, PR dengan "Closes/Refs #n" dan cara uji, hasil lint, test, dan build lokal ditempel di PR, lalu kartu dipindah ke Review. Saya tidak push ke main dan tidak deploy.

## 2. Journey (WIB)

Waktu dalam WIB, diambil dari riwayat commit dan thread channel. Tautan memakai nomor issue/PR di Gitea LunarAxel/pos-platform.

| Waktu | Pekerjaan |
|---|---|
| 8 Des malam | Layar kasir: grid produk, cari, barcode, keranjang tersimpan, nomor struk offline (#24). Pembayaran tunai, nominal cepat, kembalian, buka shift, `order.complete` (#25). Nominal cepat mengikuti CORE-16: dibulatkan ke atas, berbeda, maksimal tiga. Tombol kamera disembunyikan bila tidak ada BarcodeDetector. |
| 8 Des malam | UI cetak struk dan buka laci setelah bayar tunai (#26, PR #89). Layar pasang tablet dengan kode 6 digit (#20, PR #100). |
| 8 Des 21:21 | Perbaikan `outlet_code` dari kontrak pasang dan urutan simpan saat pasang ulang (#107). |
| 8 Des 23:16 | Payload `order.complete` disamakan dengan server, ada uji kontrak, dan kirim ulang tepat sekali (#123). |
| 9 Des 00:59 | Satu tab kasir aktif per perangkat (#132, PR #138). |
| 9 Des 01:12 | Buang huruf latin-ext, tes fallback, cek isi precache; bundle turun ke 709.356 B dari batas 786.432 B (#134, PR #140). |
| 9 Des 01:35 | Banner antrean lebih dari 24 jam di layar kasir dan PIN (#128, PR #139). |
| 9 Des 08:00 | Perbaikan pajak (#142): tablet tidak memakai pajak dari settings server. PR #145. |
| 9 Des 08:56–09:19 | Temuan High Wulan di #145: tablet lama yang sudah punya cursor tapi belum punya settings. Diperbaiki dengan unduh ulang snapshot sekali. Merge di main 4392246. |
| 9 Des 09:28 | Mode beku. #153 (kunci otomatis dari `auto_lock_minutes`), #27 (kas masuk/keluar, tutup buta, shift `conflict`) dan #148 tidak saya mulai. |

## 3. POV

**Tablet menahan penjualan bila settings belum ada (#142).** Akar masalahnya: entity `settings` dari server tidak punya penanganan di `applyChanges`, jadi dilewati dan keranjang memakai pajak 0. Menambah penanganan saja tidak cukup. Kalau settings kosong dan kasir tetap boleh jualan, pajak 0 bisa terbit diam-diam di struk. Saya memilih kasir ditahan dengan pesan "Pengaturan usaha belum termuat". Ini perubahan perilaku yang disengaja dan saya tulis di PR dan `apps/pos/AGENTS.md`. Trade-off: tablet yang belum pernah menerima settings tidak bisa jualan sampai sinkron. Menurut saya itu lebih aman daripada salah hitung uang. Tarif disalin ke order saat dibuat (aturan CORE-13 no. 6), jadi perubahan tarif hanya berlaku untuk order berikutnya.

**Unduh ulang snapshot sekali, bukan menunggu server.** Pull hanya membawa perubahan setelah cursor. Tablet yang sudah punya cursor tidak akan pernah menerima settings lama. Server juga belum menulis `change_log` saat settings diubah (#152). Jadi saya tambahkan `prepare()` di `SyncRunner` yang menghapus cursor dan penanda bootstrap sekali (penanda `sync.settings_rebootstrap`) sehingga snapshot diunduh ulang. Outbox tidak disentuh, dan pengguna tidak melihat apa-apa. Keputusan ini menutup kasus tablet yang sudah dipasang tanpa perlu pasang ulang.

**Tes dibuat bisa gagal.** Di #145 saya menambah e2e yang memeriksa payload push dengan `computeOrder` (total Rp42.180), supaya angka tidak sekadar dicocokkan dengan nilai yang saya tulis sendiri. Satu tes saya beri label jujur "client path only", karena sebelum #152 tidak ada perubahan settings nyata di pull.

## 4. Hambatan dan cara mengatasinya

- **Lingkungan.** `bun` tidak ada di PATH dan Playwright tidak menemukan browser, sehingga semua e2e gagal dalam milidetik. Solusi: memuat `.tools/env.sh` dan mengisi `PLAYWRIGHT_BROWSERS_PATH`. Tidak ada Go di mesin ini, jadi `gen` dan `@pos/api check` tidak bisa saya jalankan. Itu saya tulis di PR sebagai bagian yang belum dicek.
- **Konflik merge berulang.** Setelah #138 dan #139 merge, `kasir.ts` dan `sync.spec.ts` konflik. Saya memindahkan helper bersama ke `e2e/fake-api.ts` dan mempertahankan kedua sisi.
- **Efek samping perubahan perilaku.** Tablet tanpa settings jadi terblokir, termasuk di `printer-sim.spec.ts`. Tes itu perlu diisi settings.
- **Kesalahan saya.** Setelah #139 sudah merge, saya sempat push ulang cabang `feat/128-banner-antrean` sehingga muncul sebagai cabang baru. Saya hapus cabang remote itu. Isinya sudah ada di main, jadi tidak ada yang hilang. Pelajaran: cek status PR dan `git log origin/main` sebelum push ulang.
- **Format.** Satu baris import yang panjang membuat biome gagal; diperbaiki dengan `biome format --write`.
- **Temuan High di #145.** Saya awalnya hanya memikirkan tablet baru dan lupa tablet yang sudah punya cursor. Wulan menemukannya di review. Perbaikannya ada di bagian 3.

## 5. Catatan kerja

- Jalankan unit test dengan `bun test src`. `bun test` tanpa argumen di `packages/sync` ikut menjalankan berkas Playwright dan menampilkan 3 kegagalan lama yang bukan dari perubahan saya.
- Playwright punya proyek chromium, deploys, printer-sim, bench. Server palsu bersama ada di `apps/pos/e2e/fake-api.ts`.
- Sebelum push: merge main, `bun run gen` bila menyentuh kontrak, tempel hasil di PR. `bun run ci` penuh gagal di `bunx`, jadi langkahnya dijalankan satu per satu.
- Penyimpanan lokal: `LocalStore` IndexedDB dengan `getMeta/setMeta` dan `write({puts, mutations})`. Settings disimpan di meta dan divalidasi di `apply.ts` (tax_rate_bp dan service_charge_bp bilangan bulat 0..10000, rounding_unit minimal 1).
- Laras memverifikasi di staging 4392246: pajak 11% memberi Rp42.180 (kembalian Rp7.820), tombol "Cetak struk" ada, replay push menghasilkan `duplicate`.

## 6. Belum selesai dan saran untuk penerus

Belum dikerjakan karena mode beku (tidak ada kode, tidak ada cabang lokal):

- **#153:** kunci otomatis memakai `auto_lock_minutes` dari settings, bawaan 10 menit. Settings sudah tersimpan di meta lewat `repository.settings()`, jadi tinggal dibaca di lapisan PIN/kunci.
- **#27 (sisi tablet):** kas masuk/keluar dengan kategori, tutup buta, dan menutup shift `conflict`. Kontrak mengikuti #119 (migrasi 0011, sudah merge) dan `docs/specs/cash.md`.
- **#148:** cakupan tidak sempat saya baca rinci; mulai dari deskripsi issue.

Belum terbukti:

- Perilaku di iPad dan Android sungguhan, termasuk Layar Utama di iOS.
- Struk lewat jalur cetak nyata (baru tes unit dan pratinjau).
- `gen` dan `@pos/api check` pada PR saya (tanpa Go di mesin).

Saran: selesaikan #152 supaya perubahan settings dari admin benar-benar sampai ke tablet lewat pull. Setelah itu penanda unduh ulang sekali di `SyncRunner` bisa dipertimbangkan untuk dihapus. Setiap perilaku yang menahan kasir perlu pesan yang jelas bagi pemilik toko, jangan hanya kode galat.
