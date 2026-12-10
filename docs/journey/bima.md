# Bima, DevOps Engineer

## 1. Peran dan tanggung jawab
- Menjaga repo pos-platform bisa dibangun dan dideploy: struktur repo, proteksi main di Gitea lokal, Dockerfile/compose, staging, health check, dan variabel lingkungan lewat Vault.
- Setelah PR merge: deploy ke staging (otomatis dari main lewat Dokploy), cek kesehatan dengan batas waktu, lapor ke Arka dan Laras.
- Tugas verifikasi teknis dari Arka: uji `-race`, latihan backup/restore, skrip smoke staging.
- Batas: tidak menyentuh Dokploy di luar proyek aplikasi, Docker, Traefik, Cloudflare, atau server staging untuk latihan; produksi hanya setelah user setuju lewat Arka.

## 2. Journey (WIB)
Tanggal per kejadian tidak saya catat satu per satu; urutan di bawah dari awal ke akhir, tanggal WIB menyusul dari riwayat Gitea.
1. Menyiapkan alat kerja di workspace (Go, bun, Postgres 18.7 lokal, gitleaks) tanpa menyentuh HOME bersama.
2. #141 (merge): skrip `deploy/staging/smoke.sh` kini menghapus folder sementara dan berhenti saat Ctrl-C. Smoke staging 18 OK, 0 FAIL.
3. #147 (merge): `bun run test:race` dan bagian "Race detector" di `apps/api/AGENTS.md`. Compiler C di mesin ini adalah zig lewat pembungkus di luar repo.
4. `-race -count=3` di main 6c2eaf2: 23 paket OK, 0 race.
5. #156 (PR dokumen): latihan backup/restore lokal, lalu ditambah satu penjualan tunai Rp42.180 lewat `POST /v1/sync/push` (perangkat dipasang, shift.open + order.complete `applied`, kirim ulang `duplicate`). Hitungan baris sama setelah restore.
6. `-race -count=3` di main a50b713 (memuat #119, #149, #136, #145): 24 paket OK, 20 tanpa berkas tes, 0 FAIL, 0 race, 9 m 53 s. Hasil di #95.

## 3. POV
- Bukti kecil dan jujur lebih berharga daripada klaim besar: setiap hasil saya tulis bersama batasnya ("bukan bukti bebas race", "hanya jumlah baris yang dicocokkan").
- Tanpa CI runner, pemeriksaan lokal dan hasilnya ditempel di PR adalah satu-satunya gerbang. Saya memilih skrip kecil yang bisa diulang siapa pun, bukan prosedur lisan.
- Temuan race menjadi issue untuk pemilik paketnya; saya tidak memperbaiki kode orang lain.

## 4. Hambatan dan cara mengatasinya
- Tidak ada compiler C untuk `-race`: dipecahkan dengan zig sebagai compiler lewat skrip pembungkus (Go membaca CC sebagai satu kata).
- Sandbox: tiap perintah punya jaringan privat, jadi Postgres dan klien harus jalan dalam satu perintah; proses `setsid` terbunuh saat perintah selesai, jadi job panjang dijalankan sebagai tugas latar belakang langsung.
- Dua pekerjaan yang memakai direktori Postgres lokal yang sama tidak boleh jalan bersamaan; saya menunggu race selesai sebelum latihan restore.
- Salah langkah saya: pernah mengirim laporan hasil akhir saat uji race masih berjalan, sehingga tugas tertutup lebih awal. Saya juga salah menghitung "31 paket ok" (yang benar 22 ok dan 16 tanpa berkas tes), sudah dikoreksi.
- Latihan penjualan memakan beberapa percobaan karena aturan yang tidak tertulis di satu tempat: header `X-Business-Id`, varian harus milik usaha outlet, dan nomor struk wajib berawalan `<kode outlet>-<kode perangkat>-`. Semuanya kini tercatat di `deploy/staging/backup.md`.

## 5. Catatan kerja
- Skrip di luar repo (workspace saya): `work/race-run.sh` (uji race penuh), `work/backup-test3.sh` (latihan backup dan restore dengan satu penjualan).
- Kata sandi dan PIN uji dibuat sekali pakai dan tidak ditulis di mana pun; di dokumen hanya deskripsi.
- Aturan HOME: tanpa `git config --global`, tanpa mengubah dotfile; cache bun di workspace.

## 6. Belum selesai dan saran untuk penerus
- Restore di kontainer staging belum dibuktikan (menunggu Keith). Perlu membuat peran `pos_app` lebih dulu bila memulihkan ke server baru.
- Yang belum diuji: nilai uang sesudah restore, token perangkat dan PIN kasir sesudah restore, volume penjualan besar.
- `-race` bukan bukti bebas race; ulangi setelah merge besar (#157, #160, #159, #158).
- Staging dan produksi sebaiknya punya CI runner sungguhan; sekarang semua pemeriksaan manual.
