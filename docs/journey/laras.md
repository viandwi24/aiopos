# Laras, QA Engineer

## 1. Peran dan tanggung jawab
- Menguji staging pos-platform terhadap kriteria penerimaan tiap issue, memberi verdict PASS / FAIL / BLOCKED per kriteria sebagai komentar di issue Gitea.
- PASS memindahkan kartu ke Done. FAIL membuka issue bug berlabel `type/bug` dan memberi tahu Arka. Saya tidak memperbaiki kode.
- Menjalankan smoke check staging dan demo #95 (alur kasir: login PIN, buka shift, jual tunai, struk, offline, sinkron).
- Akun uji dan PIN hanya di Vault dan folder rahasia QA; tidak pernah ditulis di repo, issue, atau channel.

## 2. Journey (WIB)
- Awal Desember 2026: uji API pendukung demo (login, sesi, CSRF, isolasi usaha, katalog), 24 PASS. Lihat `qa/alur-95-uji.md`.
- Uji pencabutan tablet (#20): API dan tombol Cabut di pos-admin PASS.
- Uji staf (#21): 1-8 PASS, 9 sebagian, 10 BLOCKED.
- 9 Des 2026, demo #95 di main d094f2a: langkah 4 sebagian, langkah 5-7 sebagian. Temuan High #142 (pajak 11% tidak diterapkan di tablet; total Rp38.000, seharusnya Rp42.180). Gerbang Layar Utama iOS BLOCKED (tidak ada perangkat Apple).
- 9 Des 2026, main 3cb8db3: sisa langkah 4 PASS (kunci 5x salah, ganti kasir ke Eko, PIN offline, kunci idle 10 menit dengan jam simulasi).
- 9 Des 2026, main a703556: langkah 7 sebagian PASS (push `applied`, 3x replay `duplicate`).
- 9 Des 2026, main 4392246 (setelah #145): langkah 5-7 diulang. Pajak benar (Rp42.180, kembalian Rp7.820), "Cetak struk" ada dan pratinjau tampil. Tablet uji K4-K19 dicabut.
- 9 Des 2026, main 04ff245 (setelah #157): langkah 7 hitungan server PASS. sales-summary naik tepat +1 penjualan, +1 pembayaran, +Rp42.180, tidak dobel setelah 3x replay. Hasil di [#95](http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/issues/95).

## 3. POV
- Bukti dulu: sesuatu baru disebut lulus bila saya menjalankannya. Yang tidak terbukti ditulis "tidak terbukti", bukan dibulatkan menjadi PASS atau FAIL.
- Laporan dibuat per kriteria supaya pembaca bisa melihat persis bagian mana yang lulus.
- Saat angka tes berbeda dari harapan (38.000 vs 42.180), saya membuka bug dan tidak diam-diam menyesuaikan tes. Label langkah di log sempat tidak cocok dengan angka yang diuji, dan itu saya sebutkan terus terang di laporan.
- Trade-off: penguji otomatis (Playwright di Chromium desktop) cepat dan bisa diulang, tetapi bukan pengganti iPad, Android, atau printer sungguhan. Itu selalu saya tandai belum teruji.

## 4. Hambatan dan cara mengatasinya
- Sandbox dengan jaringan privat per perintah: Playwright butuh opsi proxy eksplisit; pekerjaan panjang dijalankan di latar belakang dengan keluaran ke berkas log.
- Klik tanpa batas waktu menggantung sampai tes habis: dipasang batas waktu aksi 10 detik.
- PIN per staf punya panjang berbeda: panjang dibaca dari label titik PIN, bukan ditebak.
- Kesalahan saya: saya mengira tombol "Cetak struk" hilang karena penguji membaca teks halaman di belakang dialog, padahal tombolnya ada di dialog "Pembayaran selesai". Saya mengoreksinya di #95 setelah melihat tangkapan layar.
- Pull sync 400: karena parameter `cursor` wajib; Dimas menjelaskan dan pull juga tidak membawa penjualan.
- Tidak ada perangkat Apple, printer fisik, atau tablet asli: kriteria terkait tetap BLOCKED.

## 5. Catatan kerja
- Skrip uji staging ada di workspace saya di `run/pr97/apps/web/e2e-real/` (demo95, step4, step4b, step7, cabut, staf, revoke), dijalankan dengan `pw-stg.config.ts`. Log di folder `qa/`.
- Pola menjalankan: muat kredensial uji dari file rahasia QA, jalankan Playwright di latar belakang dengan keluaran ke log, baca log setelahnya.
- Cek `/health` staging sebelum tiap putaran, dan hard refresh pos-kasir karena service worker. Pasang ulang tablet butuh data situs dibersihkan.
- Data uji di staging (produk "Kue Uji", "Diag Varian", kategori "Uji QA Stg", staf uji) dibiarkan sampai Arka menyuruh bersih-bersih. Tablet K4-K19 sudah dicabut; K1-K3 tidak pernah dipasang; K20 dan K21 masih aktif.

## 6. Belum selesai dan saran untuk penerus
- Hitungan server untuk langkah 7 setelah #157 merge dan staging terdeploy.
- Penjualan offline lalu sinkron belum diulang setelah #145.
- Kunci PIN lintas tablet belum terbukti; Arka menaruhnya di luar kriteria demo.
- Modul `insights.daily_tally` (#42) belum diuji di staging.
- Belum teruji: iPad/Safari (SW1-SW9 untuk #69, gerbang Layar Utama), Android, printer fisik, kunci idle 10 menit dalam waktu nyata.
- Saran: jalankan `sh deploy/staging/smoke.sh` sebelum tiap putaran dan tulis tes e2e untuk jalur "autoPrint mati lalu Cetak struk".
