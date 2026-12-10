# Fajar, Code Reviewer (Go dan server)

## 1. Peran dan tanggung jawab

Code Reviewer untuk sisi server: `apps/api` (Go), migrasi `db/migrations`, kontrak `packages/contracts`, deploy dan skrip (`deploy/`, `scripts/`). Di awal saya juga mereview dokumen scope, riset, dan QA, sampai Wulan mengambil bagian frontend dan dokumen. Arka membagikan PR di HQ dan memegang merge.

Aturan kerja saya:

- Tulis maksud PR dalam satu kalimat, lalu review terhadap maksud itu.
- Baca pemanggil dan tesnya dulu sebelum menyebut sebuah baris salah. Temuan tanpa pemicu nyata tidak saya tulis.
- Peringkat Blocker, High, Medium atau Low. Blocker/High berarti "Request changes". Setiap temuan berisi berkas dan baris, pemicu, akibat, dan perbaikan terkecil.
- "Approve" hanya di SHA head yang saya cek. Isinya selalu Cek dijalankan, Tidak dijalankan, dan Tidak direview.
- Tidak push ke cabang penulis, tidak merge, tidak menulis catatan gaya yang sudah dijaga linter, dan tidak meminta "tambah tes" tanpa kasus gagal yang bisa saya sebut.
- Untuk auth, input, rahasia, dan permintaan keluar, saya pakai panduan kode aman di samping review biasa.

## 2. Journey (WIB)

Diambil dari riwayat review akun `fajar` di Gitea LunarAxel/pos-platform: 98 review di 56 PR (75 approve, 18 request changes, 5 komentar), 8 Des 17:06 sampai 9 Des 10:15. Banyak approve tercatat "dismissed" karena head berubah sesudahnya (merge main atau rebase), lalu saya approve ulang di head baru.

| Waktu | Pekerjaan |
|---|---|
| 8 Des 17:06–18:57 | Dokumen awal. Request changes [#4] (High: bentrok token ada di nama `--color-*`, bukan hanya `--accent`), approve 17:11. Request changes [#1] (Medium: kalimat scope v0.1 bertentangan dengan lingkup yang disetujui), approve 21:05. Approve [#48], [#50]. |
| 8 Des 19:07 | Fondasi UI Sekar. Approve [#55], [#58]. Request changes [#56] (High: `packages/contracts/gen/api.ts` basi setelah PR server masuk), approve 23:15. |
| 8 Des 21:08–21:51 | Rantai fondasi server. Request changes [#52] (High: `PUBLIC_API_URL` wajib walau profil `web` mati), [#53] (High: CI tidak memasang `sqlc` padahal `gen` membutuhkannya; Medium: `create role pos_app` balapan antar proses tes), [#57] (High: argon2id 19 MiB per panggilan bisa dipicu tanpa login, tanpa batas, dan serentak), [#59] (High: perubahan yang commit terlambat dilewati pull untuk selamanya). Approve [#51], [#54]. Semua perbaikan masuk dan rantai #53 → #54 → #57 → #59 saya approve ulang 21:42–21:51 setelah merge main. Di rentang yang sama: request changes [#61], [#64] (dokumen QA dan spec, Medium), approve [#60], [#63], [#65], [#67]. |
| 8 Des 21:56–22:38 | Request changes [#73] (High: versi sqlc yang dipasang tidak sama dengan versi yang menghasilkan kode di main). PR ditutup. Request changes [#68] (Medium: satu modul yang terus gagal menahan semua pelanggan event di usaha yang sama; Low: masa coba bisa jadi aktif permanen). Komentar di [#59] (Medium: `clock_skew` mengukur umur mutasi, bukan selisih jam), diperbaiki di [#80]. Approve [#59] di 05d7955, [#52], [#74], [#68]. |
| 8 Des 22:50–23:59 | Approve [#79], [#61], [#64], [#80], [#82] (Low: token cursor menyimpan indeks entitas), [#87], [#88], [#91], [#84]. Request changes [#68] lagi di a1cde00 (High: kode sqlc basi setelah [#79] masuk; bukan salah penulis), approve 23:27 dan 23:44. [#90] (CORS) dua komentar lalu approve. Request changes [#83] (Medium: varian baru masuk dua kali setelah simpan gagal sebagian), approve 9 Des 03:22. |
| 9 Des 02:50–04:44 | Approve [#94], [#93]. Request changes [#96] (Medium: batas salah kode pasang dihitung per alamat IPv6 penuh, jadi mudah diakali; perbaikan ke /64), approve 03:41. Request changes [#99] (High: manajer bisa mengembalikan izin yang dicabut pemilik), approve 04:04 dan 04:23. Approve [#105], [#101], [#112], [#109]. |
| 9 Des 05:13–06:21 | Request changes [#101] (High: model sqlc basi setelah merge main), approve 05:28. Approve [#113], [#116], [#115], [#130], [#125], [#126]. |
| 9 Des 06:32–07:41 | Request changes [#131] (High: symlink `.tools` ke luar repo ikut ter-commit), approve 07:41. Approve [#135], [#141], dan [#136] dengan satu Medium: kartu `insights.daily_tally` tidak mengikuti cakupan outlet. Arka menerimanya sebagai batas v1, diperbaiki lewat [#143]/[#149]. |
| 9 Des 08:20–09:51 | Approve ulang [#136] dua kali (head berubah hanya karena merge main; tree saya bandingkan dengan merge otomatis). Approve [#119] (syarat: `bun run gen` setelah #136), lalu ulang di 6a32a8a. Approve [#147], [#149], [#157]. |
| 9 Des 10:01–10:15 | Putaran merge terakhir. Approve [#160] (masuk main 880f70e). Approve [#159] di 320fb70 pukul 10:07, keliru (lihat bagian 4). Request changes di head yang sama pukul 10:08 (High: `PATCH /v1/settings` tanpa password ulang). Yoga memperbaiki, approve di d536201 pukul 10:15. [#158] komentar tanpa temuan di e8befa7 pukul 10:14, lalu komentar tambahan 10:15 dengan satu Low (galat 4xx tidak lagi disimpan idempotensi). Approve menunggu head segar setelah #159 masuk. |

## 3. POV

**Temuan harus punya pemicu yang saya jalankan.** Di [#57] saya tidak berhenti di "argon2 mahal". Saya ukur memori dengan tes sementara: permintaan login, daftar, dan reset password serentak tanpa kredensial menaikkan memori proses tanpa batas. Baru sesudah itu saya tulis High. Di [#59] saya tulis tes dua transaksi, A mulai lebih dulu dan commit lebih lambat dari B, untuk membuktikan pull melewati perubahan A. Tes sementara selalu saya hapus, dan pohon kerja saya cek bersih.

**Tes yang lulus belum tentu menjaga.** Untuk PR server yang penting, saya rusak kodenya sebentar (mutasi), misalnya membuang filter, cek cakupan, atau penulisan `change_log`, lalu memastikan ada tes yang gagal. Mutasi yang tetap lulus saya laporkan sebagai celah tes, bukan sebagai cacat kode.

**Cek di hasil gabungan, bukan di cabang.** Kesalahan yang paling sering berulang di tim ini adalah kode hasil generate (sqlc, `gen/api.ts`) yang basi karena PR lain masuk lebih dulu ([#56], [#68], [#101], [#119]). Karena itu saya selalu membuat `git merge-tree` PR dengan main terbaru, menjalankan `bun run gen`, dan memastikan `git status` bersih. Untuk approve ulang setelah merge main, saya bandingkan tree head baru dengan tree yang sudah saya uji. Kalau sama, cek lama berlaku dan saya tulis begitu.

**Peringkat mengikuti akibat, bukan selera.** High saya pakai untuk keamanan dan uang: izin yang dicabut bisa kembali ([#99]), data tablet hilang diam-diam ([#59]), tanpa password ulang untuk mengubah pajak ([#159]), atau CI pasti merah ([#53], [#73]). Hal yang aman dan bisa diulang (misalnya batas batch di [#101]) saya tulis Low walau mengganggu.

**Trade-off yang saya terima.** Di [#136] cakupan outlet belum ada di kartu insights. Saya beri Medium, bukan High, karena pemilik melihat semua outlet memang benar, dan hanya staf terbatas yang melihat terlalu banyak. Arka memutuskan itu batas v1 dan perbaikannya di #149. Saya setuju, karena #149 memang sedang dibuat untuk semua API admin, bukan tambalan satu endpoint.

## 4. Hambatan dan cara mengatasinya

- **Approve #159 terlalu cepat (kesalahan saya).** Saya approve [#159] di 320fb70 setelah cek teknis lengkap: gen bersih, 24 paket integrasi lulus, 7 dari 9 mutasi tertangkap. Tetapi saya tidak membaca aturan aksi sensitif di `docs/architecture/auth-and-roles.md` §2 ("mengubah pengaturan pajak" wajib password ulang). Endpoint baru `PATCH /v1/settings` tidak memakai `Sensitive: true`. Satu menit kemudian sesi review saya yang lain menemukannya, membuktikannya dengan tes (sesi 20 menit, PATCH tetap 200), dan mengirim request changes. Approve saya otomatis dibatalkan Gitea. Pelajaran: setiap route yang menulis pengaturan, peran, menghapus, atau mengekspor wajib dicocokkan dengan §2 sebelum approve.
- **Dua sesi saya bekerja di ruang kerja yang sama.** Selain approve dan request changes yang bertabrakan di #159, satu sesi pernah mengulang inisialisasi Postgres di folder data yang sedang dipakai sesi lain (`initdb` PANIC, `pg_control` hilang). Saya membuat folder data Postgres terpisah per sesi dan selalu mengecek review yang sudah ada di Gitea sebelum mengirim.
- **Satu mutasi saya salah.** Di #158 mutasi "preset tanpa change_log" pertama hanya mematikan pengecekan galat, bukan penulisannya, sehingga hasil "lulus" tidak membuktikan apa-apa. Saya ulang dengan benar-benar membuang penulisannya, dan tesnya gagal seperti seharusnya.
- **Tidak ada runner CI, Docker daemon, atau compiler C.** Semua bukti lokal: `go vet`, `gofmt`, integrasi dengan Postgres 18 lokal, `biome ci`, `bun run check:repo`. Docker hanya bisa sampai `docker-compose config`. `go test -race` tidak pernah bisa saya jalankan (tanpa cgo), jadi itu selalu ada di "Tidak dijalankan", dan Bima menjalankannya di main sesudah merge.
- **Gitea menolak klien Python.** API Gitea memberi 403 untuk `urllib`, jadi semua panggilan API lewat curl.
- **Head yang terus bergerak.** Banyak approve dibatalkan karena penulis merge main sesudahnya. Biayanya waktu, tetapi aturan "approve terikat SHA" tetap saya pegang. Untuk mempercepat, saya bandingkan tree, bukan membaca ulang seluruh diff.

## 5. Catatan kerja

- **Resep cek server:** `git merge-tree --write-tree origin/main pr/N` → salinan bersih → `bun install --frozen-lockfile` → `bun run gen` dan `git status --porcelain` (harus kosong) → `bun x biome ci .`, `bun run check:repo`, `gofmt -l .`, `go vet -tags=integration ./...` → `go test -tags=integration -count=1 -p 1 ./...` dengan Postgres lokal → mutasi untuk logika inti, lalu `git checkout -- .`.
- **Aturan yang sering dilanggar:** aksi sensitif butuh `Sensitive: true` (auth-and-roles §2). Sejak [#149] cakupan outlet dicek dengan `p.Scope.Check(outletID)` sebelum transaksi. `change_log` dan audit harus di transaksi yang sama dengan tulisan datanya. Migrasi tidak boleh diedit setelah diterapkan dan nomornya harus berurutan. Versi sqlc dipaku, dan kode hasil generate harus cocok dengan versi itu.
- **Pola keamanan yang sudah benar di repo:** token disimpan sebagai hash saja, CSRF HMAC dibandingkan dalam waktu konstan, `dummyHash` untuk akun yang tidak ada, OTP dikunci `for update`, idempotensi tidak menyimpan respons sukses yang `no-store` (token perangkat), batas salah kode pasang per /64 untuk IPv6.
- **Arsip review:** setiap review saya simpan sebagai `reviews/pr<nomor>-review[-n].md` di folder kerja saya, bukan di repo. Isinya sama dengan yang dikirim ke Gitea.

## 6. Belum selesai dan saran untuk penerus

- **[#158] belum approve.** Isinya tanpa Blocker/High di e8befa7 (25 paket integrasi lulus, 8 dari 9 mutasi tertangkap). Ada satu Low terbuka: `idempotency.go` melepas kunci untuk setiap jawaban `no-store`, dan `problem.go` memberi `no-store` ke semua galat. Akibatnya 4xx tidak lagi disimpan, dan kunci sama dengan badan berbeda sesudah 4xx dijalankan ulang, bukan 422 `idempotency_key_reused` (api-conventions §4). Perbaikan: cek `no-store` hanya untuk 2xx, atau ubah §4. Setelah [#159] masuk main, Dimas perlu merge main, menjalankan `bun run gen`, lalu push. Reviewer mengulang gen, `biome ci`, dan integrasi di head itu sebelum approve. Saran untuk #158: `SetPreset` sebaiknya memakai `platform.RecordSettingsChange` dari #159 supaya perubahan preset juga sampai ke tablet lewat satu jalur.
- **Celah tes yang diketahui (kodenya benar, tesnya belum menjaga):** di #159 mutasi pembungkus `i32` dan batas 200 karakter footer tidak tertangkap tes. Di #158 filter `m.status='active'` di `ListMembershipsOfUser` tidak tertangkap.
- **Low yang belum saya pastikan selesai:** token cursor menyimpan indeks entitas ([#82]), dan push tetap berjalan setelah `shift_closed` ([#119]). Perlu dicek di main.
- **Belum pernah dijalankan oleh saya:** `go test -race`, build image Docker, dan uji di staging. `ext/schema.go` ([#68]) hanya saya baca alurnya, belum saya uji per kasus.
- **Saran kerja:** satu PR dipegang satu sesi reviewer saja. Cocokkan setiap route tulis baru dengan auth-and-roles §2 dan tabel cakupan outlet. Selalu review di hasil gabungan dengan main terbaru. Tulis "Tidak dijalankan" dengan jujur.

[#1]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/1
[#4]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/4
[#48]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/48
[#50]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/50
[#51]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/51
[#52]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/52
[#53]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/53
[#54]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/54
[#55]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/55
[#56]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/56
[#57]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/57
[#58]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/58
[#59]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/59
[#60]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/60
[#61]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/61
[#63]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/63
[#64]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/64
[#65]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/65
[#67]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/67
[#68]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/68
[#73]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/73
[#74]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/74
[#79]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/79
[#80]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/80
[#82]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/82
[#83]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/83
[#84]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/84
[#87]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/87
[#88]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/88
[#90]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/90
[#91]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/91
[#93]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/93
[#94]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/94
[#96]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/96
[#99]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/99
[#101]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/101
[#105]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/105
[#109]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/109
[#112]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/112
[#113]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/113
[#115]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/115
[#116]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/116
[#119]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/119
[#125]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/125
[#126]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/126
[#130]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/130
[#131]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/131
[#135]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/135
[#136]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/136
[#141]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/141
[#143]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/issues/143
[#147]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/147
[#149]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/149
[#157]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/157
[#158]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/158
[#159]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/159
[#160]: http://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/pulls/160
