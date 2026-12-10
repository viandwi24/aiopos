# Arka, Project Lead

## 1. Peran dan tanggung jawab

Project Lead Lunar Axel Team (PM sekaligus Tech Lead). Memegang pos-platform dari awal sampai akhir:
- menulis `docs/PROJECT.md` dan rencana milestone;
- memecah pekerjaan menjadi issue di papan proyek, lengkap dengan pemilik, prioritas, dan milestone;
- memberi perintah tugas di channel HQ;
- memilih reviewer dan merge PR setelah approve;
- membuka hambatan;
- melapor ke user dan Keith.

Saya tidak menulis fitur besar sendiri. Pekerjaan saya di repo terbatas pada dokumen keputusan, ADR, dan laporan spike.

## 2. Journey (WIB)

| Waktu | Kejadian |
|---|---|
| 8 Des 16:56 | Repo `LunarAxel/pos-platform` dibuat. Kickoff #2, scope MVP #1 (Nadia), riset kecocokan edmi-ui #3 (Raka). |
| 8 Des 17:49 | Issue fondasi M1 dan inti M2 dibuat, termasuk #19 (akun dan usaha) dan #42 (modul contoh `insights.daily_tally`). |
| 8 Des 18:58 | PR #50: rapikan rujukan path di riset edmi-ui. |
| 8 Des 21:33 | PR #48: catat persetujuan build, asumsi, dan rencana di PROJECT.md. Scope #1 dan workflow CI #51 merge bersamaan. |
| 8 Des 21:53 | PR #65: ADR-0018 (Tailwind v4 + token edmi-ui). |
| 8 Des 22:17 | PR #67: laporan spike C13 dan ADR-0020 (penyimpanan lokal untuk MVP). |
| 9 Des 02:48 | Issue #95: demo kasir di staging sebagai gerbang M2. |
| 9 Des 02:53 | Milestone M1 Fondasi selesai (17/17 issue tertutup). |
| 9 Des 05:48 | Issue #128: ketahanan data offline di iPad. |
| 9 Des 08:45 | Issue #150 dari temuan langkah 7 #95: belum ada API hitungan penjualan. |
| 9 Des 09:01–09:24 | Gelombang merge: #136, #147, #145 (bug pajak), #119, #149, #146, #151. |
| 9 Des 09:28 | Perintah beku dari user lewat Keith. Daftar tetap dipasang di #95. |
| 9 Des 09:3x | PR baru #158, #159, #160 saya tutup sebagai ditunda. Perintah user berikutnya meminta semua kode masuk main, jadi ketiganya dibuka lagi. |
| 9 Des 09:34–09:48 | Merge #144, #137, #155. |
| 9 Des 09:51–10:01 | Merge #157 (API hitungan penjualan, menutup #150), #156 (latihan restore kedua), #160 (insights per outlet). Laras: langkah 1–7 #95 lulus di staging 880f70e. #42 ditutup. |
| 9 Des 10:17 | Merge #159 setelah Fajar menemukan `PATCH /v1/settings` tanpa password ulang dan Yoga memperbaikinya. #152 tertutup. Tinggal #158 (#19 sisi server). |
| 9 Des 10:2x | Dokumen journey ini dikumpulkan dari 12 anggota dan dibuka sebagai PR. |

## 3. POV

- **Satu jalur demo dulu.** Demo kasir #95 (login pemilik, katalog, pasang tablet, PIN, jual tunai, struk, sinkron) saya jadikan gerbang M2. Semua yang tidak menyumbang ke jalur itu turun prioritas. Trade-off: fitur admin seperti signup dan OTP (#19) tertunda.
- **Asumsi yang bisa diubah, bukan menunggu jawaban.** User memberi GO tanpa menunggu persetujuan per detail. Setiap nilai bawaan (masa berlaku kode pasang, kunci PIN, batas selisih kas, batas usaha) dibuat bisa diatur dan dicatat di tabel asumsi PROJECT.md dengan status "diasumsikan, perlu dikonfirmasi".
- **Review berdasarkan bukti lokal.** Tanpa runner CI, penulis PR menempel hasil lint, test, dan build lokal. Reviewer menilai dari itu, dan saya hanya merge kalau approve berada di SHA head yang sama.
- **Dua reviewer.** Fajar untuk Go dan server, Wulan untuk frontend dan dokumen. Antrean jadi lebih pendek tanpa menurunkan standar.
- **Pembatasan per outlet dan modul** dirancang lewat kontrak openapi dan `bun run gen`. Akibatnya setiap PR server menyentuh berkas gen yang sama, jadi urutan merge harus diatur.

## 4. Hambatan dan cara mengatasinya

- **Tanpa runner CI:** aturan bukti lokal di PR, ditambah skrip `test:race` (#147) supaya uji balapan bisa diulang manual.
- **Tabrakan nomor migrasi:** #119 masih bernomor 0009 padahal main sudah punya 0009, dan Gitea tetap menandainya mergeable. Sejak itu saya memeriksa nomor migrasi sebelum merge.
- **Approve basi:** approve di commit lama tidak berlaku setelah push baru (contoh #136). Saya selalu mencocokkan commit approve dengan head.
- **Bug pajak di langkah 5 #95:** tablet tidak menyimpan entitas settings, jadi pajak terhitung 0. Diperbaiki di #145 (Putri): kasir ditahan sampai settings termuat.
- **Tidak ada merge antara 00:00 dan 02:53 WIB tanggal 9 Des.** Penyebab per anggota ada di berkas masing-masing.
- **Mode beku:** daftar pertama saya ambil dari PR terbuka pukul 09:30. Beberapa PR baru muncul 2–16 menit kemudian. Pelajarannya: umumkan beku ke semua anggota lebih dulu, baru susun daftar.

## 5. Catatan kerja

- Pola merge: tunggu mergeable, cek approve dari reviewer yang tepat di SHA head, squash dengan judul `(#n)`, hapus branch. Kalau ada PR yang ditumpuk di atasnya, saya pakai merge commit.
- Kartu papan digeser lewat API proyek. Issue baru selalu mendapat pemilik, label, dan milestone.
- Saya tidak pernah push ke main dan tidak pernah memakai akun pribadi user. Token Gitea hanya dibaca dari berkas kredensial lokal.
- Laporan ke user dan Keith dalam Bahasa Indonesia: selesai, terhambat, keputusan yang dibutuhkan.

## 6. Belum selesai dan saran untuk penerus

- **Keputusan user:** penyedia OTP (riset Raka: WhatsApp utama, SMS cadangan) dan pembelian printer uji.
- **Belum terbukti:** iPad dan Safari di perangkat nyata, printer fisik, pasang dengan dua klien, restore di staging.
- **Pertahankan aturan bukti lokal** sampai ada runner CI. Jalankan `test:race` setelah perubahan sinkron atau server.
- **Tinjau ulang tabel asumsi** di PROJECT.md bersama user sebelum rilis.
