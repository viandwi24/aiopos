# Syarat sebelum produksi

Daftar ini harus lunas sebelum produksi dinyalakan. Produksi hanya dideploy setelah user setuju, lewat Arka. Dokumen ini hanya mencatat syarat; tidak ada yang diubah di Dokploy, Traefik, Cloudflare, atau server oleh PR ini. Konteks staging: [README](README.md).

Setiap butir punya pemilik yang menjalankan dan bukti yang dicatat (tanggal, hasil, tanpa rahasia). Status awal semuanya **belum**.

| # | Syarat | Pemilik | Status |
|---|---|---|---|
| 1 | Origin hanya lewat tunnel | Keith (akses Traefik/Cloudflare) | belum |
| 2 | Hitungan percobaan per klien terbukti dari dua jaringan | Laras, dengan Keith | belum (gap diketahui) |
| 3 | Backup Postgres dan uji restore | Bima, dengan Keith | belum |
| 4 | Rahasia hanya di environment | Bima | sebagian |
| 5 | CI runner | Keith (akses admin Gitea) | belum |
| 6 | Penyedia OTP nyata | Arka | keputusan user (kemungkinan layanan berbayar) |

## 1. Origin hanya lewat tunnel

Alasan: batas 5 kode pasang salah per 10 menit per alamat klien (`POST /v1/devices/pair`) bergantung pada rantai proxy yang benar. Di staging Traefik juga terbuka di LAN (port 80), jadi orang dalam LAN bisa memanggil origin langsung dan memalsukan `X-Forwarded-For` atau `CF-Connecting-IP`, lalu menghindari batas. Lihat "Alamat klien dan batas percobaan pasang" di README.

Lakukan salah satu (lebih baik keduanya):

- Tutup port 80 Traefik dari LAN sehingga satu-satunya jalan masuk adalah tunnel cloudflared.
- Atur `forwardedHeaders.trustedIPs` Traefik hanya ke alamat cloudflared, supaya Traefik tidak memercayai `X-Forwarded-For` dari sumber lain.

Bukti yang dicatat: dari mesin di LAN, panggilan langsung ke origin dengan `Host` produksi gagal tersambung (atau ditolak), dan `X-Forwarded-For` palsu lewat host publik tidak mengubah hitungan.

Baru setelah butir ini lunas, `CLIENT_IP_HEADER=CF-Connecting-IP` boleh dipertimbangkan. Sampai itu, tetap pakai `TRUSTED_PROXY_HOPS` sesuai jumlah proxy nyata (staging: 2).

## 2. Hitungan per klien dari dua jaringan

Gap diketahui: di staging uji ini tidak bisa dilakukan. Semua agen keluar lewat satu IP, server tidak punya IPv6, dan log API tidak mencatat alamat klien. Yang sudah terbukti di staging (commit 7f8d642): 5 kode salah dari satu IP mendapat 422, percobaan ke-6 mendapat 429 dengan `retry-after`; `X-Forwarded-For` palsu tidak menghindari batas; `CF-Connecting-IP` palsu ditolak Cloudflare (403). Yang belum terbukti: klien di jaringan lain punya hitungan sendiri.

Uji sebelum produksi (kode salah saja, jangan memakai kode pasang asli):

1. Dari jaringan A, kirim 6 kode salah ke `POST /v1/devices/pair`; harapan 5 kali 422 lalu 429.
2. Dari jaringan B (IP publik berbeda, mis. data seluler), kirim 1 kode salah; harapan 422, bukan 429.
3. Ulangi dengan alamat IPv6 bila produksi mendukungnya: dua alamat dalam blok /64 yang sama berbagi hitungan, blok berbeda terpisah.
4. Bila langkah 2 mendapat 429, hitungan dibagi seluruh klien (alamat tepi proxy terbaca sebagai klien): betulkan `TRUSTED_PROXY_HOPS` sebelum produksi.

Disarankan juga API mencatat alamat klien yang dipakai batas (tanpa data pribadi lain) supaya uji ini bisa diperiksa lewat log.

## 3. Backup dan uji restore Postgres

Backup yang belum pernah dipulihkan belum bisa dianggap ada.

- Jadwal backup penuh (mis. harian) dan arsip log transaksi bila butuh pemulihan ke titik waktu; simpan di lokasi terpisah dari server database.
- Retensi tertulis (berapa lama, berapa salinan) dan enkripsi backup. Kunci enkripsi tidak disimpan bersama backup.
- Uji restore ke database kosong, dicatat: tanggal, ukuran, lama, hasil pemeriksaan (jumlah baris tabel utama, `/readyz` hijau, migrasi terakhir terbaca). Ulangi setelah perubahan skema besar dan berkala.
- Target pemulihan (RPO dan RTO) disepakati dengan user; angka di sini baru ditulis setelah disetujui.

## 4. Rahasia hanya di environment

- Tidak ada rahasia di repo, issue, log, atau channel. Nilai hidup hanya di Dokploy atau Vault; repo hanya memuat nama variabel.
- Produksi memakai nilai sendiri, bukan nilai staging: kata sandi database, `OTP_FIXED_CODE` tidak ada di produksi (OTP nyata), kunci penandatangan, dan `SEED_*` tidak ada.
- Layanan `seed` tidak dinyalakan di produksi, dan seeder menolak `APP_ENV=production`. `COMPOSE_PROFILES` produksi tidak memuat `seed`.
- Pemindaian gitleaks tetap lulus di CI, dan rahasia yang pernah bocor dianggap hangus lalu diganti.

## 5. CI runner

Saat ini tidak ada runner, jadi `ci / check` tertunda selamanya dan penulis PR menjalankan `bun run ci` secara lokal. Sebelum produksi:

- Pasang runner (di mesin yang disetujui Keith), lalu pastikan `ci / check` berjalan di setiap PR.
- Jadikan `ci / check` syarat merge di proteksi branch `main`.
- Setelah runner ada, isi juga celah yang kini hanya diuji manual: build image (`docker build`) dan `docker compose config` untuk stack staging dan produksi, yang belum pernah dijalankan karena tidak ada Docker di server kerja.

## 6. Penyedia OTP nyata

Saat ini OTP hanya mock: mode `log` (kode ditulis ke log server, bawaan dev) dan `fixed` (kode tetap dari `OTP_FIXED_CODE`, dipakai staging). Karena itu API sengaja menolak start dengan `APP_ENV=production` (`apps/api/internal/platform/config/config.go:192`, pesan: "production needs a real OTP provider"). Lima butir lain boleh lunas semua, produksi tetap tidak akan menyala sampai butir ini selesai.

Yang dibutuhkan:

- Keputusan user tentang penyedia pengiriman OTP; kemungkinan berupa layanan berbayar. Dokumen ini tidak memilih atau menyebut penyedia apa pun.
- Setelah dipilih: implementasi `OTPSender` (titik sambung ada di `internal/platform/auth`), kunci API disimpan hanya di environment (lihat butir 4), lalu penolakan `EnvProduction` di `config.go` dicabut dalam PR tersendiri dengan tes.

Pemilik: Arka. Bukti yang dicatat: tanggal keputusan user dan PR yang mengaktifkan pengirim nyata; produksi menyala dengan `APP_ENV=production` tanpa mock.

## Penutup

Setelah semua butir lunas, Arka mencatat tanggalnya di issue rilis dan meminta persetujuan user untuk deploy produksi.
