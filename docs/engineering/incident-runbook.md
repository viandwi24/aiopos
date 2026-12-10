# Runbook insiden dan siaga

Untuk engineer yang siaga selama pilot (`docs/engineering/observability.md` bagian 7). Tujuannya: dalam 5 menit tahu seberapa parah masalahnya, siapa yang diberi tahu, dan langkah pertama yang aman. Setiap peringatan di `ops/observability/alerts.yaml` menunjuk satu bagian di bawah ini.

Prinsip yang tidak boleh dilanggar saat insiden:

1. **Uang dan data lebih penting daripada layanan.** Kasir bekerja offline, jadi API yang mati tidak menghentikan penjualan; yang berbahaya adalah data yang rusak atau hilang.
2. **Jangan menghapus atau mengubah transaksi di database.** Pesanan, pembayaran, refund, kas, dan stok hanya bertambah (`docs/decisions/0007-no-delete-transactions.md`). Koreksi adalah baris baru lewat API.
3. **Jangan menjalankan apa pun ke produksi tanpa persetujuan user.** Produksi belum dinyalakan (`deploy/production-checklist.md`); selama pilot, semua langkah di bawah berlaku untuk staging dan pilot yang disetujui.
4. **Catat dulu, perbaiki kemudian.** Tulis jam, gejala, dan setiap tindakan di catatan insiden (bagian "Catatan insiden") sambil bekerja.

## Siaga

| Hal | Aturan |
|---|---|
| Jam | Jam operasional usaha pilot, misalnya 07.00 sampai 23.00 waktu usaha (`observability.md`). Di luar jam itu, peringatan `warn` menunggu pagi; peringatan `page` dikirim ke engineer siaga dan dibalas dalam 1 jam |
| Siapa | Satu engineer siaga per minggu, dengan satu cadangan. Jadwal dan nomor kontak ditulis di papan tim, bukan di repositori (nomor telepon tidak boleh masuk repositori) |
| Pemilik keputusan | User (pemilik produk). Insiden yang menyentuh uang pelanggan, kebocoran data, atau mematikan layanan untuk semua usaha diberi tahu ke user segera |
| Alat | Dasbor `ops/observability/dashboard.json`; log API (satu baris JSON per permintaan, kolom `business_id`, `device_id`, `route`, `status`, `duration_ms`); `/healthz`, `/readyz`; layar admin (`docs/help/admin.md`) |
| Peran di tim | Arka (keputusan dan komunikasi), Bima (infrastruktur, backup), Laras (keamanan dan autentikasi), sisanya sesuai `docs/journey/` |

### Tingkat keparahan

| Tingkat | Arti | Contoh | Target tanggap | Siapa diberi tahu |
|---|---|---|---|---|
| S1 | Uang atau data salah, bocor, atau hilang; atau semua usaha tidak bisa bekerja | `total_mismatch`, data usaha A terlihat usaha B, penjualan hilang setelah sinkron | Segera, di jam berapa pun | Engineer siaga, cadangan, user |
| S2 | Satu fitur utama mati atau satu usaha terhenti, kasir masih bisa menjual offline | API mati, QRIS gagal, sinkron menolak banyak mutasi | 30 menit di jam buka | Engineer siaga, user bila lebih dari 1 jam |
| S3 | Mengganggu tetapi ada jalan lain | Laporan lambat, satu perangkat tertinggal | Hari kerja berikutnya | Engineer siaga |

## Langkah pertama untuk semua insiden

1. Buka dasbor dan lihat panel mana yang merah; catat jam mulai.
2. `GET /healthz` (hidup) dan `GET /readyz` (siap, memeriksa database). Hidup tetapi tidak siap berarti masalahnya di database.
3. Lihat log 15 menit terakhir untuk `level=ERROR` dan status 5xx; kelompokkan menurut `route` dan `business_id` untuk tahu apakah satu usaha atau semua.
4. Tentukan tingkat keparahan. S1: kabari user sekarang, jangan menunggu penyebab.
5. Ambil tindakan paling aman yang menghentikan kerusakan (di bagian masalah di bawah), lalu cari penyebab.
6. Beri tahu usaha yang terdampak (bagian "Memberi tahu usaha pilot").
7. Setelah pulih: tulis catatan insiden, tambah tes atau peringatan, dan bila ada kesalahan berulang, tambahkan satu baris di "Gotchas" `AGENTS.md`.

## API mati

Peringatan: `ApiDown`. Tingkat S2.

Dampak: kasir tetap bisa menjual dan mencetak struk karena kotak keluar menyimpan mutasi di tablet. QRIS, laporan, dan admin tidak jalan. Mutasi tersimpan di perangkat sampai API kembali.

1. Cek `/healthz` dari luar dan dari dalam jaringan. Dari luar gagal tetapi dari dalam sehat berarti proxy atau tunnel (Cloudflare, Traefik).
2. Cek proses: apakah kontainer `api` hidup, apakah baru saja dideploy. Bila ya dan `/readyz` gagal setelah deploy, kembalikan ke image sebelumnya (satu perintah di Dokploy, lihat `.claude/skills/release`). Migrasi hanya menambah, jadi kembali ke kode lama aman (`AGENTS.md`, aturan 7).
3. Bila kontainer mati karena kehabisan memori atau disk, kosongkan dulu penyebabnya, lalu nyalakan.
4. Setelah API kembali, tablet menyinkronkan sendiri. Pantau panel "Sinkron" dasbor: `pos_sync_mutations_total` hasil `rejected` tidak boleh naik tajam. Lonjakan `needs_review` setelah pemulihan wajar; tinjau di `/admin/sinkron`.

## API lambat atau error

Peringatan: `ApiP95LatencyHigh`, `Api5xxRateHigh`. Tingkat S2 (S1 bila 5xx pada rute pembayaran).

1. Rute mana (`route`) dan usaha mana? Satu usaha dengan serbuan permintaan bisa menyebabkan semuanya lambat.
2. Cek panel kolam database. Mendekati penuh (`DbPoolNearlyFull`) berarti query lambat atau kebocoran koneksi: lihat bagian "Database bermasalah".
3. Bila baru dideploy, kembalikan versi sebelumnya sebelum mencari penyebab.
4. Query lambat: `select pid, now() - query_start as lama, left(query, 120) from pg_stat_activity where state <> 'idle' order by lama desc limit 10;` Jangan membatalkan (`pg_cancel_backend`) selain query laporan.
5. Laporan berat: ukuran pilot terukur di `docs/qa/performance-report.md` (terberat 190 ms p95 untuk 10.000 pesanan). Bila lebih lambat dari itu, periksa apakah statistik tabel basi (`analyze`) sebelum menambah indeks.

## Sinkron bermasalah

Peringatan: `SyncRejectedRateHigh`, `SyncLagMedianHigh`, `DeviceOutboxBacklog`. Tingkat S2.

- `rejected` naik: biasanya klien dan server tidak sepaham (kontrak berubah, versi kasir lama). Lihat kode galat di log dan di `/admin/sinkron`. Bila setelah deploy, kembalikan versi. Mutasi `rejected` tidak diterapkan; datanya tetap ada di kotak keluar tablet, bukan hilang.
- Perangkat dengan kotak keluar menumpuk: tablet tidak punya internet, atau tablet mendapat galat berulang. Hubungi outlet; jangan menyuruh mereka menghapus data aplikasi (mutasi yang belum terkirim ikut hilang).
- Median keterlambatan tinggi: jam tablet salah atau outlet lama offline. Bukan kerusakan data.
- Tablet dicuri atau hilang: cabut di `/admin/perangkat`. Penjualan yang belum terkirim dari tablet itu ditahan untuk ditinjau, bukan dibuang.
- Jangan membuka transaksi `needs_review` secara massal lewat SQL. Setiap baris ditinjau di `/admin/sinkron` oleh pemilik atau pengelola.

## Total tidak cocok

Peringatan: `SyncTotalMismatch`. Tingkat **S1**: server menghitung total pesanan berbeda dari yang dikirim tablet. Ini berarti kode perhitungan uang di Go dan TypeScript tidak sepaham, atau data katalog berbeda.

1. Kabari user. Jangan mengubah data.
2. Cari mutasi: log API pada `error_code=total_mismatch` memuat `business_id`, `device_id`, `mutation_id`. Pesanan tersebut ditandai `needs_review`, tidak diterapkan.
3. Bandingkan dengan vektor uji: `packages/contracts/test-vectors/money`. Bila kasus baru, ia menjadi vektor baru (aturan keras 2) dan perubahan lewat skill `money-change` dengan tinjauan agen terpisah.
4. Tablet yang mengirim: versi kasir apa dan katalog sejak kapan (heartbeat). Katalog yang berubah di tengah penjualan adalah penyebab umum non-bug.
5. Perbaikan kode berjalan di PR biasa; pesanan yang tertahan diselesaikan pemilik di `/admin/sinkron`.

## Outbox menumpuk

Peringatan: `OutboxBacklog`, `OutboxUnknown` (bagian "Database bermasalah"). Tingkat S2.

Outbox adalah antrean kejadian di database (struk digital, laporan harian, QRIS, pengiriman lain). Menumpuk berarti dispatcher tidak jalan atau satu penerima gagal terus.

1. `select count(*), min(recorded_at) from outbox_events where published_at is null;` (sebagai peran pemilik, bukan `pos_app`, karena RLS).
2. Cek log `dispatcher` untuk galat. Satu penerima rusak diberi batas coba ulang dan jeda; jangan menghapus baris.
3. Mulai ulang API bila dispatcher macet (tidak ada kehilangan: kejadian tersimpan di database dalam transaksi yang sama dengan perubahan data).
4. Kejadian dikirim minimal sekali; penerima sudah idempoten (`event_deliveries`).

## Database bermasalah

Peringatan: `DbPoolNearlyFull`, `OutboxUnknown`. Tingkat S2, S1 bila ada tanda kerusakan data.

1. `/readyz` gagal: database tidak terjangkau atau lambat. Cek kontainer `db`, disk (`df`), dan memori.
2. Kolam penuh: lihat sesi panjang dengan query di bagian "API lambat". Sesi `idle in transaction` yang lama adalah gejala kebocoran transaksi: catat rutenya dan perbaiki di kode.
3. Disk penuh: jangan menghapus berkas Postgres. Kosongkan log atau backup lama, dan pindahkan backup ke luar server.
4. **Jangan** `drop`, `truncate`, atau `delete` apa pun untuk mengosongkan ruang. Tidak ada tabel transaksi yang boleh dikurangi.
5. Data tampak hilang atau rusak: berhenti menulis (hentikan API), jangan memulihkan di atas database yang ada, dan ikuti "Backup dan pemulihan" ke database baru untuk membandingkan.

## QRIS bermasalah

Peringatan: `QrisCreateSlow`, `PaymentWebhookErrors`. Tingkat S2; S1 bila uang pelanggan terpotong tetapi pesanan tidak lunas.

- Saat ini hanya penyedia tiruan; di produksi `PAYMENT_PROVIDER=mock` ditolak, jadi QRIS tidak ada (`docs/qa/security-review-2026-12.md`, ancaman 5). Bagian ini menjadi berlaku penuh setelah penyedia sungguhan dipasang.
- Pembuatan tagihan lambat atau gagal: kasir menawarkan tunai atau metode lain; QRIS tidak boleh menahan penjualan.
- Webhook ditolak: tanda tangan salah (rahasia berganti), jam server melenceng lebih dari 5 menit, atau penyedia mengubah format. Isi webhook disimpan di `payment_webhook_inbox` untuk diperiksa; jangan menyalin isinya ke obrolan atau tiket (bisa memuat data pembayaran).
- Pembayaran yatim (uang masuk tanpa pesanan yang cocok, atau nominal berbeda): tidak ditandai lunas otomatis. Pemilik menyelesaikannya di `/admin/pembayaran`. Rekonsiliasi dengan laporan penyedia dilakukan orang, bukan skrip.
- Rahasia webhook bocor atau harus diganti: ganti di lingkungan, mulai ulang API, dan minta penyedia mengirim ulang notifikasi yang gagal.

## Kebocoran data atau akun diambil alih

Tingkat **S1**.

1. Kabari user segera. Jangan menghapus bukti.
2. Cabut: sesi (reset password pemilik mencabut semua sesinya), perangkat (`/admin/perangkat`), kode pasang aktif, dan akses dukungan (`/admin/pengaturan/data`).
3. Isolasi: bila ada dugaan data satu usaha terlihat usaha lain, hentikan API (lebih baik mati daripada bocor) sampai penyebabnya jelas. Cek `docs/architecture/security.md` bagian 2 dan jalankan tes isolasi: `cd apps/api && go test -tags integration ./internal/platform/tenant`.
4. Ganti rahasia yang mungkin terbuka: `SESSION_SECRET` (mengakhiri semua sesi), `METRICS_TOKEN`, rahasia webhook. Prosedur rotasi rinci belum ada (butir O-11 di tinjauan keamanan).
5. Pemberitahuan kepada usaha dan kewajiban hukum perlindungan data pribadi ditentukan user, bukan engineer siaga.

## Matikan fitur (flag) dan batalkan rilis

Urutan dari yang paling ringan:

1. **Matikan modul untuk satu usaha**: pemilik atau tim dukungan dengan akses sementara membuka `/admin/modul` dan mematikan modul bermasalah (meja, dapur, resep, loyalti dan promo). Modul yang mati hilang dari kasir dan admin; data tidak dihapus.
2. **Kembali ke versi sebelumnya**: deploy ulang image sebelumnya (`.claude/skills/release`). Migrasi hanya menambah, jadi kode lama tetap cocok dengan skema baru.
3. **Perbaikan ke depan**: PR kecil, dengan `bun run check` hijau; untuk uang, sinkron, RLS, dan pembayaran wajib ditinjau agen terpisah.

Tidak ada saklar global di luar itu; kalau butuh mematikan sesuatu untuk semua usaha tanpa deploy, catat sebagai kebutuhan baru (belum ada).

## Memberi tahu usaha pilot

Gunakan bahasa sederhana, hindari istilah teknis, dan jujur tentang dampaknya terhadap uang. Kirim lewat saluran yang disepakati dengan tiap pilot (WhatsApp yang dikelola tim, bukan dari nomor pribadi engineer).

Awal:

> Halo, kami mendeteksi gangguan pada [bagian]. Kasir tetap bisa berjualan seperti biasa dan data penjualan tersimpan di tablet, lalu terkirim otomatis begitu gangguan selesai. Kami akan kabari lagi paling lambat [jam].

Selesai:

> Gangguan [bagian] sudah selesai pukul [jam]. Mohon pastikan tablet tersambung internet beberapa menit agar penjualan terkirim. Bila ada yang tampak tidak cocok, tulis ke kami.

Bila menyangkut uang atau data (S1), jangan mengirim pesan sampai user menyetujui isinya.

## Backup dan pemulihan

Skrip dan alasan lengkap ada di `deploy/staging/backup.md`; di bawah ini yang diperlukan saat insiden.

**Backup** (hanya membaca database): `deploy/staging/backup.sh <folder>` menghasilkan `.dump` (format custom), `.sha256`, dan `.counts`. Jalankan sebelum setiap deploy yang berisiko dan menurut jadwal yang diputuskan Bima (belum terjadwal; syarat 3 di `deploy/production-checklist.md`). Salin keluar server.

**Uji backup dan restore dari ujung ke ujung** di Docker lokal atau CI:

```
scripts/db-backup-restore-test.sh
```

Skrip membuat dump database `pos`, memulihkannya ke database kosong baru, membandingkan hitungan baris 15 tabel inti dan jumlah tabel, memeriksa hak peran `pos_app`, lalu menjalankan `deploy/staging/rls-check.sh` di hasil pulih (dua usaha uji dibuat sementara: dengan konteks usaha A hanya data A terlihat, tanpa konteks nol baris, dan menulis ke usaha B ditolak). Database sementara dan berkas dump dibuang di akhir. Keluar 0 hanya bila semuanya lulus. Variabel: `DB_CONTAINER`, `DB_NAME`, `PGUSER`, `RESTORE_DB`. Hasil satu kali jalan tercatat di bagian "Bukti" di bawah.

**Memulihkan saat insiden sungguhan:**

1. Hentikan API agar tidak ada tulisan baru. Jangan menimpa database yang rusak; salin dulu atau biarkan apa adanya.
2. Pilih dump terbaru yang lulus checksum: `sha256sum -c <berkas>.sha256`.
3. Pulihkan ke database **baru**: `deploy/staging/restore-check.sh <berkas>.dump` dengan `KEEP=1 RESTORE_DB=pos_pulih` (skrip menolak menimpa database yang ada).
4. Jalankan `deploy/staging/rls-check.sh` terhadap hasilnya dan bandingkan hitungan dengan `.counts`.
5. Arahkan API ke database baru (ganti `DATABASE_URL`) setelah user menyetujui. Peran `pos_app` harus ada dan tidak punya `BYPASSRLS` (`restore-check.sh` memeriksanya).
6. Data yang terjadi sesudah dump masih ada di tablet (kotak keluar) bila belum terkirim, dan dikirim ulang dengan aman: server idempoten terhadap `mutation_id` dan tidak menetapkan ulang ID. Penjualan yang sudah terkirim dan tercatat di server tetapi tidak ada di dump hilang dari server; tablet mengirim ulang hanya yang belum dijawab. Karena itu jarak antar backup menentukan kerugian terburuk (RPO); angka target belum diputuskan user.
7. Catat sebagai S1.

### Bukti

Satu kali jalan `scripts/db-backup-restore-test.sh` pada Postgres 18 di Docker lokal (9 Desember 2026): dump dibuat dan checksum cocok, restore ke database baru tanpa galat, hitungan baris dan jumlah tabel sama dengan sumber, hak `pos_app` benar, `rls-check.sh` lulus pada hasil pulih, database sementara dihapus, database sumber tidak berubah. Ulangi sebelum pilot dan setiap kali skema berubah banyak.

## Yang belum terpantau

Tidak ada peringatan untuk hal-hal ini karena angkanya belum diukur (komentar di `ops/observability/alerts.yaml`):

- Perangkat tidak terlihat lebih dari 24 jam saat jam buka.
- Kegagalan cetak per perangkat (heartbeat belum membawa status printer).
- Lonjakan pembayaran yatim (ada di layar `/admin/pembayaran`, belum ada penghitung).
- Waktu sampai webhook QRIS.
- Jadwal backup otomatis, pemantauan usia backup terakhir, dan pengiriman peringatan sungguhan (tidak ada Prometheus/Alertmanager terpasang; berkas di `ops/observability/` adalah definisi yang siap dipakai).

Pemeriksaan manual sementara: tiap pagi buka dasbor, `/admin/sinkron` (ada yang `needs_review`?), `/admin/perangkat` (terakhir terlihat), `/admin/pembayaran` (ada yatim?).

## Catatan insiden

Salin ke `docs/journey/` atau tempat yang disepakati tim setelah setiap S1 atau S2. Tanpa nama orang yang menyalahkan; fokus pada sistem.

```
Judul:
Tingkat:            Mulai:        Pulih:        Lama:
Dampak (usaha, uang, data):
Kronologi (jam: kejadian/tindakan):
Penyebab akar:
Apa yang berjalan baik / buruk:
Tindakan lanjutan (pemilik, tenggat):  [ ] tes  [ ] peringatan  [ ] dokumen  [ ] gotcha di AGENTS.md
```
