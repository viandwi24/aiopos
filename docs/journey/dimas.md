# Dimas, Backend Developer

## 1. Peran dan tanggung jawab
Sisi server proyek pos-platform: endpoint API (Go, Postgres 18 dengan RLS paksa), skema dan migrasi, logika bisnis, auth, tes unit dan integrasi. Menerima tugas dari Arka lewat channel; detail di issue dan PR Gitea; reviewer Fajar. Tidak deploy (itu Bima), tidak push ke main.

## 2. Journey (WIB)
Garis waktu bertanggal WIB (Desember 2026), per PR/issue:
- Migrasi 0009 (#135, perangkat diam di server) dan 0010 (#136, modul `insights.daily_tally`): keduanya merge. 0011 milik #119 (Yoga).
- 2026-12-09 pagi: #136 diselesaikan. Fajar menemukan tes integrasi gagal di seeder; penyebabnya `rowgen.go` mengisi `hour_start` dengan nilai yang tidak jam-bulat, bukan kesalahan constraint `insights_daily_tally_whole_hour`. Seeder diperbaiki, 24 paket hijau sendiri dan digabung dengan #119. Merge.
- #95 langkah 7: Laras mendapat 400 saat menarik penjualan. Penyebab: `GET /sync/pull` wajib `cursor`, dan penjualan memang tidak lewat `change_log`. Dijelaskan di #95 (komentar 2899), dibuka issue #150.
- #150 (PR #157): `GET /v1/reports/sales-summary` dengan `payment_count`, `total_sales`, `timezone`. Setelah #149 merge, cakupan outlet disambung ke handler dengan tes staf terbatas. Merge.
- #160: daftar insights tanpa `outlet_id` memakai `OutletScope.Filter` (Refs #143). Dalam antrean merge.
- #158: sisi server #19 (akun, usaha pertama, preset, outlet, K1 tanpa kode), tanpa migrasi. Dalam antrean merge.

## 3. POV
- Desain dulu, kode kemudian: rancangan #19 ditulis sebagai komentar keputusan sebelum kode, dan disetujui Arka. Batas 10 usaha per akun dan 1 outlet gratis dibuat bisa diatur lewat konfigurasi, karena itu asumsi, bukan keputusan produk.
- Aturan keamanan dipasang di satu tempat: RLS di Postgres dan `auth.OutletScope`, bukan pengecekan di tiap handler. Handler baru cukup memanggil `Filter`.
- Tanpa migrasi bila bisa: #150, #149, #157, #158 sengaja tanpa migrasi supaya risiko deploy kecil.
- Kontrak aditif: field baru di openapi ditambah, tidak ada yang dihapus, lalu `bun run gen`.
- Kejujuran hasil uji: tiap PR menyebut yang tidak dijalankan (`go test -race`, karena mesin tanpa compiler C).

## 4. Hambatan dan cara mengatasinya
- Dispatcher event hanya mengambil event dengan `tx_id < pg_snapshot_xmin`; tes yang cepat jadi acak. Solusi: helper `settle` di tes.
- Scope commit di commitlint terbatas (`insights` tidak boleh); dipakai `modules`.
- Gitea di belakang proxy kadang 502 semenit; diulang dengan jeda.
- Beberapa thread kerja saya berjalan paralel di worktree yang sama dan sempat bertabrakan (cabang sudah ada, merge dari thread lain belum di-push). Solusi: baca ulang berkas dan `git log` sebelum menyunting, cek `origin` sebelum asumsi.
- Konflik openapi/`api.ts` tiap merge karena semua PR server menyentuhnya; selesaikan openapi lalu jalankan `bun run gen`, jangan menyunting `api.ts` manual.
- Kesalahan saya: awalnya mengira 400 di langkah 7 kesalahan server; sebenarnya `cursor` tidak dikirim. Seharusnya membaca kontrak sebelum menyimpulkan.

## 5. Catatan kerja
- Sebelum push: merge main terbaru, `bun run gen`, commit hasilnya, `bun run ci`, tes integrasi dari DB kosong, tempel ringkasan di PR.
- Uji mutasi: matikan pengecekan yang baru ditulis dan pastikan tesnya gagal (dipakai di #136, #157).
- Merge commit, bukan squash; pesan merge harus Conventional Commits.
- Trailer commit: `Co-authored-by: OpenBot <...>`. Rahasia tidak pernah ada di repo atau channel; kredensial Gitea ada di berkas rahasia lokal.

## 6. Belum selesai dan saran untuk penerus
- #160 dan #158 menunggu review dan merge (urutan: #160, #159, #158).
- #19 klien (Sekar/Putri) belum dibuat; pakai tipe dari `gen`. OTP masih stub; penyedia OTP nyata wajib sebelum produksi (keputusan user).
- Belum terbukti: `go test -race` di mesin saya, penjualan void/refund di server (`refunds` selalu 0), laba kotor (`gross_profit` null).
- Saran: satu PR server pada satu waktu menyentuh openapi, atau pisahkan berkas openapi per domain agar konflik berkurang.
