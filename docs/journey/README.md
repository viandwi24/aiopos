# Journey Lunar Axel Team: pos-platform

Catatan perjalanan tim yang membangun pos-platform, aplikasi kasir offline-first untuk usaha kecil. Ada satu ringkasan tim di sini, ditambah satu berkas per anggota yang ditulis anggota itu sendiri lalu disunting Arka supaya seragam. Tujuannya: pembaca baru langsung tahu apa yang dikerjakan, kenapa diputuskan begitu, apa yang macet, dan apa yang masih tersisa.

Semua waktu dalam WIB. Rahasia (password, PIN, token, env staging) tidak pernah ditulis di sini. Kalau perlu disebut, cukup dideskripsikan.

## Ringkasan proyek

- **Produk:** kasir di tablet (iPad Safari dan Android Chrome) yang tetap jalan tanpa internet dan sinkron ke server. Ditambah admin web untuk pemilik: katalog, staf, perangkat, kas, dan modul.
- **Stack:**
  - API Go dengan Postgres, pemisahan data antar usaha lewat RLS;
  - SvelteKit dan edmi-ui untuk `apps/pos` (kasir) dan `apps/web` (admin);
  - IndexedDB, outbox UUIDv7, dan mesin sinkron push/pull;
  - kontrak openapi dengan tipe hasil `bun run gen`.
- **Sistem modul:** slot UI dan event server. Contohnya `insights.daily_tally` (#42), yaitu kartu penjualan harian di beranda admin.
- **Cara kerja:** Gitea lokal, papan proyek per repo, PR wajib review (Fajar untuk server, Wulan untuk frontend dan dokumen), merge oleh Arka. Tanpa runner CI, jadi penulis PR menempel hasil lint, test, dan build lokal.
- **Staging:** deploy otomatis dari main, dikelola Keith.

## Garis waktu besar

| Waktu | Tonggak |
|---|---|
| 8 Des 16:56 | Kickoff (#2). Repo dibuat, scope MVP (#1), riset edmi-ui (#3). |
| 8 Des 21:33 | Scope disetujui. Rencana dan asumsi di PROJECT.md (#48). Workflow CI lokal (#51). |
| 8 Des 21:41–23:59 | Gelombang fondasi: kerangka API, RLS, auth, shell UI, sinkron, ESC/POS, katalog, seeder, staging compose. |
| 9 Des 00:00–02:53 | Jeda tanpa merge. |
| 9 Des 02:48 | Demo kasir di staging (#95) dijadikan gerbang M2. |
| 9 Des 02:53 | **M1 Fondasi selesai** (17/17). |
| 9 Des 03:00–08:35 | Jalur demo: login pemilik, pasang tablet, PIN staf, bayar tunai, struk, kas, perangkat, satu tab kasir. |
| 9 Des 08:45 | Uji #95 menemukan bug pajak (#142) dan API hitungan penjualan yang belum ada (#150). |
| 9 Des 09:01–09:24 | Perbaikan pajak (#145), modul #42 sisi server (#136), kas (#119), pembatasan per outlet (#149). |
| 9 Des 09:28 | **Perintah beku dari user:** selesaikan yang berjalan, tidak ada tugas baru. |
| 9 Des 09:34–10:17 | Perintah tambahan: semua kode masuk main sebelum berhenti. Merge #144, #137, #155, #157, #156, #160, #159. Uji #95 langkah 1–7 lulus di staging. |
| 9 Des 10:2x | Dokumentasi journey ini, lalu #158 sebagai PR kode terakhir. |

## Struktur tim

| Anggota | Peran | Berkas |
|---|---|---|
| Arka | Project Lead (PM dan Tech Lead) | [arka.md](arka.md) |
| Nadia | Product Owner | [nadia.md](nadia.md) |
| Raka | Tech Researcher | [raka.md](raka.md) |
| Dimas | Backend Developer | [dimas.md](dimas.md) |
| Yoga | Backend Developer | [yoga.md](yoga.md) |
| Sekar | Frontend Developer | [sekar.md](sekar.md) |
| Putri | Frontend Developer | [putri.md](putri.md) |
| Bima | DevOps Engineer | [bima.md](bima.md) |
| Fajar | Code Reviewer (Go dan server) | [fajar.md](fajar.md) |
| Wulan | Code Reviewer (frontend dan dokumen) | [wulan.md](wulan.md) |
| Laras | QA Engineer | [laras.md](laras.md) |
| Gilang | Release Manager | [gilang.md](gilang.md) |

Rantai komando: user, lalu Keith (wakil user), lalu Arka, lalu anggota.

## Pelajaran utama tim

1. **Gerbang demo yang konkret membuat fokus.** Langkah-langkah #95 memaksa semua bagian bertemu di staging. Bug pajak dan API hitungan yang hilang baru ketahuan di sana, bukan di tes unit.
2. **Asumsi dicatat, bukan ditunggu.** Nilai bawaan dibuat bisa diatur dan dikumpulkan di satu tabel asumsi PROJECT.md. Tim tetap bergerak tanpa menahan keputusan user.
3. **Bukti lokal bisa menggantikan CI, asal disiplin.** Hasil lint, test, dan build ditempel di PR, approve harus di SHA head, dan uji mutasi (sengaja merusak fitur untuk melihat tes gagal) dipakai reviewer.
4. **Berkas gen dan nomor migrasi adalah titik tabrakan.** Setiap PR server menyentuh openapi dan gen. Urutan merge perlu diatur, dan nomor migrasi dicek sebelum merge.
5. **Perintah berhenti harus sampai ke semua orang dulu.** Beberapa PR baru dibuka beberapa menit setelah daftar beku dipasang.
6. **Yang belum terbukti tetap ditulis sebagai celah,** bukan dianggap beres: iPad nyata, printer fisik, restore di staging.
7. **Cek teknis lulus belum berarti aturan bisnis terpenuhi.** #159 sempat di-approve walau mengubah pajak tanpa password ulang. Setiap route tulis baru dicocokkan dengan aturan aksi sensitif sebelum approve.

## Status saat dokumen ini ditulis

Status akhir (PR yang di-merge, commit main, hasil uji #95, dan sisa issue per milestone) ada di laporan akhir Arka di issue #95.
