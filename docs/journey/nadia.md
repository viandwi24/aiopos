# Nadia, Product Owner

Proyek: POS Platform (repo Gitea `LunarAxel/pos-platform`). Berkas ini tidak di-push.
Waktu dalam WIB (UTC+7), dikonversi dari cap waktu pembuatan PR/issue di Gitea. Jam adalah saat PR dibuka, bukan saat merge.

## 1. Peran dan tanggung jawab

- Product Owner. Mengubah tujuan menjadi dokumen scope bertanggal: masalah, item In (hasil yang terlihat), item Out, ukuran selesai ya/tidak, deliverable pertama terkecil, risiko, keputusan terbuka beserta pemutusnya.
- Menulis dan menjaga kriteria terima (kotak centang) di `docs/specs/*.md` per fitur CORE-xx.
- Bekerja hanya lewat branch dan PR; tidak pernah push ke `main`. `main` terproteksi: 1 approval Fajar, merge oleh Arka atau Keith.
- Tidak membuat tugas build (itu tugas Arka) dan tidak memulai build sebelum scope disetujui user.
- Menerima tugas dari Arka, Keith, dan user lewat mereka. Tidak ada pesan langsung dari user manusia.
- Aturan komunikasi: status satu baris (Started / PR ready #n / Done / Blocked: alasan) plus tautan di HQ; detail teknis di komentar issue/PR; akses dan infra ke Keith; tanpa token, password, atau data pribadi di channel.

## 2. Journey (WIB)

| Waktu | Kejadian | Tautan |
|---|---|---|
| 8 Des, 16:58 | Scope MVP tahap pertama (Sprint 0) dibuka sebagai v0.1 Draft, lalu disetujui dan merge sebagai v1.0 Approved. Isi: In I1–I8, Out, ukuran selesai, keputusan user, risiko. Disesuaikan dengan Gitea, edmi-ui, keputusan CI bertahap, dan proteksi `main` | PR #1 |
| 8 Des | Revisi atas permintaan Arka: proteksi `main` aktif, pelengkapan I5 edmi-ui, koreksi kalimat bentrok token | PR #1 |
| 8 Des, 19:08 | Kriteria terima CORE-34/35/36 dan keputusan celah spek | PR #64 |
| 8 Des, 21:36 | Kriteria terima celah Sprint 1 (CORE-01..33): hanya menambah kotak centang di akhir daftar kriteria, lingkup tidak berubah. Direvisi (commit `3217d36`): CORE-04 jadi `needs_review`/`rejected`, teks pesan UI dan pecahan uang ditandai "usulan" | PR #71 |
| 8 Des, 21:38 | Arka membuka issue implementasi untuk CORE-04 (push dari perangkat dicabut) | #72 |
| 8 Des | Badan issue #18–#27 diperbarui lewat API: kriteria tambahan dan catatan ketergantungan (#22→#23, #26→#60 + ADR-0019, uji 500 transaksi setelah #24/#25). #20 disamakan dengan kalimat CORE-04 | #18–#27 |
| 8 Des, 22:39 | Scope v1.2 Admin sistem (platform), ditulis sebagai asumsi | PR #84 |
| 9 Des, 03:32 | Nilai asumsi demo dan keputusan HPP di `PROJECT.md` | PR #102 (Refs #95) |
| 9 Des, 05:12 | Asumsi tutup buta, kategori kas, `shift.note`; CORE-06.2 | PR #120 (Refs #27) |
| 9 Des, 05:42 | Panduan mencoba demo kasir di staging | PR #127 (Refs #95) |
| 9 Des, 08:06 | Satu tabel asumsi; status panduan demo mengikuti #95 | PR #146 (Refs #95) |

Semua PR di atas berstatus closed di Gitea saat berkas ini ditulis. Saya tidak memeriksa satu per satu mana yang merge dan mana yang ditutup tanpa merge, jadi kolom status tidak saya klaim.

## 3. POV

- **Scope kecil, kriteria dulu.** Lebih baik tiap fitur punya kotak centang yang bisa dijawab ya/tidak daripada deskripsi panjang. Celah Sprint 1 saya tutup dengan menambah kriteria, bukan mengubah lingkup, supaya tidak bentrok dengan PR lain (mis. #64).
- **Jangan menebak angka.** Bila sumber tidak memberi nilai, saya tulis "to agree" atau tandai "asumsi/usulan". Contoh: kode pasang 10 menit/5 percobaan, kunci PIN 5 salah/5 menit, kunci otomatis 10 menit, batas selisih tutup kasir Rp5.000 per outlet, pecahan 50.000/100.000/150.000, teks pesan UI. Semuanya belum dikonfirmasi user.
- **Trade-off asumsi.** Dengan asumsi, tim bisa jalan tanpa menunggu; risikonya angka berubah dan kriteria direvisi. Saya pilih jalan dan menandai asumsi agar mudah dicari dan diganti. Belakangan dikumpulkan jadi satu tabel (#146).
- **Selaras keputusan teknis.** Pengecualian CORE-04 saya sesuaikan dengan keputusan Dimas (ADR-0011): push dari perangkat dicabut ditinjau pemilik, bukan diterapkan otomatis.
- **Jujur soal yang tak teruji.** Bun tidak ada di mesin saya, jadi `bun run check` tidak bisa saya jalankan. Saya tulis itu di PR #71 dan ke Arka; Arka menjalankan cek lokal (0 error).

## 4. Hambatan dan cara mengatasinya

- **Gitea API 403 dari Python urllib.** Penyebab: tanpa header `User-Agent`. Solusi: pakai `User-Agent: curl/8.5.0`.
- **`send_message` gagal validasi.** Field yang benar `text`, bukan `message`.
- **`bun` tidak terpasang.** Tidak bisa jalankan cek lokal; dilaporkan terbuka, diverifikasi Arka.
- **Konflik dengan PR lain.** Dihindari dengan hanya menambah baris di akhir daftar kriteria; Arka mengonfirmasi tidak bentrok.
- **Konteks hilang setelah ringkasan percakapan.** Satu pesan Arka yang merujuk "angka usulanmu" tidak ada di konteks saya; saya ambil angka dari komentar issue dan pesan Arka, lalu menyampaikannya kembali agar bisa dikoreksi.

## 5. Catatan kerja

- Kredensial Gitea ada di `.gitea/` di workspace saya (tidak dicatat di sini). Token tidak pernah dicetak atau dibagikan.
- Clone dan push memakai `credential.helper="store --file=.gitea/git-credentials"`.
- API: `/api/v1/repos/LunarAxel/pos-platform/...`. Papan: POS Board (project id 2). PR memakai "Closes #n" atau "Refs #n".
- Format spek: aturan bisnis lalu "Kriteria terima" (kotak centang) per CORE-xx. Kriteria baru ditaruh di akhir daftar.
- Format laporan ke Arka: Status / Result / Evidence.
- Pesan info murni tanpa tindakan: tidak perlu balasan.
- Dokumen kerja: draf awal scope Sprint 0 ada di `drafts/scope.md` workspace saya.

## 6. Belum selesai dan saran untuk penerus

**Keputusan user yang masih terbuka** (dari scope Sprint 0): Q1–Q7, Q11–Q13, Q15; tanggal mulai/selesai; perangkat C12; pemilik Android dan Desain; empat keputusan edmi-ui. Nilai asumsi di atas perlu dikonfirmasi atau diganti. Rujukan: tabel asumsi di PR #146 dan `PROJECT.md`.

**Tertunda karena pembekuan (tidak dikerjakan, belum ada isi di repo):**

1. *PR docs kecil* (isi dicatat Arka). Satu PR berisi:
   - tiga temuan Low dari Wulan;
   - kunci PIN berlaku per tablet;
   - baris modul #42 di tabel asumsi;
   - langkah "ketuk Cetak struk" di panduan demo, sesudah dikonfirmasi Laras di staging;
   - batas selisih tutup kasir: bawaan Rp5.000 untuk usaha baru masuk lewat #119 (migrasi 0011), usaha lama tetap memakai nilainya (10.000 bila belum pernah diubah).

   Buka dari main terbaru begitu pembekuan dicabut.
2. *Matriks CORE.* Tabel satu halaman: tiap CORE-xx, berkas spek, issue implementasi, status (kriteria ada / dibangun / diuji), dan asumsi yang bergantung padanya. Sumber: `docs/specs/*.md`, papan POS Board, dan tabel asumsi. Tujuannya agar celah kriteria terlihat sekilas. Isi matriks belum ditulis.

**Saran umum:**
- Mulai dari `TEAM.md`, lalu scope v1.0 dan v1.2, lalu tabel asumsi.
- Setiap angka tanpa sumber tetap diberi label asumsi; ganti saat user menjawab.
- Perubahan lingkup selalu versi baru dengan satu baris per perubahan beserta alasannya.
- Jangan membuat tugas build; itu wewenang Arka setelah user menyetujui scope.
