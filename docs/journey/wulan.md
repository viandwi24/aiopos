# Wulan, Code Reviewer (frontend dan dokumen)

## 1. Peran dan tanggung jawab

Code Reviewer kedua, berdampingan dengan Fajar. Bagian saya adalah PR frontend (`apps/pos`, `apps/web`, `packages/sync`, `packages/ui`) dan dokumen (runbook, catatan rilis, spec, panduan demo). Arka membagikan PR di HQ. Developer dan Keith juga boleh meminta review ulang langsung.

Aturan kerja saya:

- Ambil cabang dan diff terhadap base. Tulis maksud PR dalam satu kalimat.
- Baca pemanggilnya dulu sebelum menyebut sebuah baris salah. Temuan hanya dipertahankan kalau ada pemicu nyata.
- Beri peringkat Blocker, High, Medium atau Low. Jalankan cek paling sempit yang relevan dan sebut apa yang dijalankan.
- "Request changes" untuk Blocker/High, dengan temuan bernomor: berkas dan baris, pemicu, akibat, perbaikan terkecil.
- "Approve" kalau bersih, dengan Cek dijalankan, Tidak dijalankan, dan Tidak direview.
- Approve hanya di SHA head yang saya baca. Saya tidak push ke cabang penulis dan tidak merge.

## 2. Journey (WIB)

Diambil dari riwayat review di Gitea LunarAxel/pos-platform: 66 review di 41 PR, 8 Des 22:00 sampai 9 Des 09:54.

| Waktu | Pekerjaan |
|---|---|
| 8 Des 22:00–23:57 | Approve #67, #61, #64, #70, #58, #78. Request changes di #71 (spec Nadia), #69 (Medium: tab lama mendapat 404 untuk chunk versi lama setelah service worker diperbarui), #56 (High: `gen/api.ts` basi terhadap `openapi.yaml`), #63 (Medium: `biome ci` gagal dan konflik `AGENTS.md`), #75 (Medium: pulsa laci dari penjualan lama terkirim ulang setelah printer kembali). Semua akhirnya Approve. |
| 9 Des 00:05 | Request changes #81 (Medium: order yang sudah PAID bisa ditimpa tab lain sehingga bisa bayar dua kali). Approve 02:52. |
| 9 Des 03:28–04:27 | Approve #97, #89, #100, #102, #103, #107, #108, #104. Request changes #98 (catatan rilis Gilang, Medium: kalimat "Penjualan tersimpan..." menjanjikan lebih dari yang terjadi). Approve 04:06. |
| 9 Des 05:15–06:58 | Request changes #114 (Medium: tambah staf setelah ditolak tidak bisa disimpan), #118 (Medium: kasir yang dinonaktifkan masih bisa jualan kalau arsipnya tiba saat layar bayar terbuka), #111 (Medium: Known gaps basi), #127 (Medium: langkah 7.3 meminta fitur yang belum ada). Semua akhirnya Approve. Approve juga #122, #120, #123, #129, #133. |
| 9 Des 07:40–08:11 | Request changes #121 (Medium: `VITE_POS_BENCH` tidak diteruskan ke build image), #137 (Medium: omzet di kartu terpotong mulai Rp1.000.000, dan beranda menyuruh menyalakan modul yang sudah nyala). Approve #138, #139, #140. |
| 9 Des 08:35–09:54 | Approve ulang #139 di head 2670823. Siklus #145 (pajak dari settings): Request changes di 0218fcd (High: tablet lama tertahan "settings belum termuat"), di 973783f (High: arsip produk dan nonaktif staf terlewat saat unduh ulang snapshot), di 4a4c180 (`biome ci` gagal). Approve di 8a6ee4f. Di rentang yang sama: approve #146 (dua kali karena head berubah), #151, #144, #137 (09:46), #155, #156 (latihan backup/restore kedua Bima, review 254 di 7771b0e). |

## 3. POV

**Temuan harus bisa dibuktikan.** Di #145 dugaan saya adalah: snapshot hanya berisi baris aktif, jadi kalau cursor dihapus untuk unduh ulang, arsip yang terjadi di antara cursor lama dan snapshot baru tidak pernah sampai ke tablet. Saya tidak berhenti di dugaan. Saya tulis tes sementara yang mengarsipkan produk di antara dua langkah itu, dan tes gagal (`Received []`). Usulan perbaikan (simpan cursor lama di `sync.bootstrap`, lalu pull dari sana setelah snapshot) saya uji lokal sampai hijau, lalu semua edit sementara saya kembalikan. Putri memakai pendekatan yang sama di 4a4c180.

**Uang dan kasir dulu.** Temuan yang saya naikkan ke Medium atau High hampir semuanya soal uang yang salah atau kasir yang tertahan: bayar dua kali (#81), pulsa laci tanpa penjualan (#75), kasir nonaktif masih jualan (#118), omzet terpotong (#137). Gaya kode dan nama saya biarkan di Low atau tidak saya tulis.

**Dokumen dibaca seperti pengguna akan membacanya.** Untuk runbook dan catatan rilis saya mencocokkan setiap perintah, endpoint, nama tabel, dan angka dengan kode di head. Contoh: di #156 saya cek `db-counts.sh`, `restore-check.sh`, endpoint di openapi, dan kode galat `unknown_variant`/`number_foreign` di `apps/api/internal/core/sales/api/api.go`. Di #127 langkah demo meminta fitur yang belum ada, dan itu akan membuat orang yang menjalankan demo bingung di depan pemilik toko.

**Approve terikat pada SHA.** Setiap force-push membuat approve lama tidak berlaku. Saya selalu menyebut SHA head di review dan membaca ulang diff setelah push baru, meskipun perubahannya "cuma format".

## 4. Hambatan dan cara mengatasinya

- **Tidak ada Go di mesin saya.** `bun run gen` dan `@pos/api check` tidak pernah saya jalankan. Saya tulis di bagian "Tidak dijalankan" di setiap review yang menyentuh kontrak, dan mengandalkan Fajar untuk sisi Go.
- **Tidak ada runner CI.** Bukti harus lokal: `biome ci`, `turbo check`, `bun test src`, dan Playwright. Saya jalankan sendiri, tidak hanya membaca tempelan hasil di PR.
- **`biome ci` yang tampak lulus.** Di #145 output yang dipotong dengan `tail` menyembunyikan kegagalan. Sejak itu saya membaca kode keluar dengan `--colors=off`, bukan hanya baris terakhir. Kegagalan nyata di 4a4c180 ketahuan karena itu.
- **Konflik urutan merge di `gen/api.ts`.** #56 basi dua kali karena PR lain masuk lebih dulu. Solusinya: cek ulang terhadap main terbaru tepat sebelum approve.
- **Kebiasaan sandbox.** `bunx` tidak ada (pakai `bun x`). `bun test` tanpa argumen di `packages/sync` ikut menjalankan berkas Playwright (pakai `bun test src`). Playwright butuh `PLAYWRIGHT_BROWSERS_PATH` dan `TMPDIR` di folder kerja. API Gitea menolak klien Python, jadi saya pakai curl.
- **Akses.** Di awal, kredensial Gitea belum ada dan aturan proteksi cabang tidak bisa saya baca (butuh admin). Keith memperbaiki whitelist approver.

## 5. Catatan kerja

- Untuk membuktikan sebuah tes benar-benar menjaga, rusak dulu kodenya sebentar (mutasi) dan pastikan tes gagal, lalu kembalikan. Tes sementara dihapus setelah dipakai, dan pohon kerja dicek bersih.
- Snapshot hanya berisi baris aktif (staf aktif dengan PIN, katalog yang tidak diarsipkan). Arsip hanya datang lewat pull setelah cursor (`apply.ts` mengisi `archived_at`, staf lewat `removedStaff`). Setiap perubahan yang menghapus `sync.cursor` perlu dicek terhadap aturan ini.
- `prepare()` di `apps/pos/src/lib/sync/runner.ts` berjalan sebelum `engine.start()`, dengan penanda `sync.settings_rebootstrap`.
- Catatan review saya per PR ada di folder kerja saya (`reviews/<nomor>.md`), bukan di repo.

## 6. Belum selesai dan saran untuk penerus

- **Antrean cetak dari #139 (Low).** Tab yang sudah dihentikan masih bisa menguras antrean cetak. Sudah saya sarankan sebagai issue lanjutan, belum dikerjakan.
- **#152.** Server belum menulis `change_log` saat settings diubah, jadi perubahan dari admin belum sampai ke tablet lewat pull. Setelah ini selesai, unduh ulang sekali di `SyncRunner` bisa dipertimbangkan untuk dihapus.
- **Cek Go.** `gen` dan `@pos/api check` tidak pernah saya jalankan di PR mana pun. Reviewer berikutnya perlu mesin dengan Go atau runner CI.
- **Perangkat nyata.** Semua review saya berdasarkan tes lokal dan browser headless. iPad, Android, dan printer sungguhan belum pernah saya lihat.

Saran: minta penulis PR menyertakan cara uji yang bisa diulang, dan ulangi sendiri. Pertahankan aturan approve di SHA head. Untuk dokumen, cocokkan setiap angka dan perintah dengan kode di head itu, bukan dengan ingatan.
