# Backup dan uji restore Postgres (staging)

Skrip di folder ini membuat backup logis database `pos` dan membuktikan bahwa backup itu bisa dipulihkan. Mengerjakan syarat 3 di [production-checklist](../production-checklist.md). Tidak ada yang dijadwalkan dan tidak ada yang berjalan otomatis: semuanya dijalankan orang, dan di staging dijalankan Keith.

| Skrip | Fungsi |
|---|---|
| `db-counts.sh` | Mencetak jumlah baris 15 tabel inti dan jumlah tabel di schema `public`. Hanya membaca |
| `backup.sh` | Mencatat hitungan, `pg_dump` format custom, lalu checksum sha256. Database tidak diubah |
| `restore-check.sh` | Memeriksa checksum, memulihkan dump ke database **kosong baru**, menghitung ulang, membandingkan, lalu menghapus database sementara |

Ketiganya POSIX `sh` dan hanya memakai variabel libpq (`PGHOST`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`). Kata sandi tidak pernah menjadi argumen, tidak ditulis ke berkas, dan tidak tercetak.

## Cara pakai

```
PGHOST=... PGUSER=... PGPASSWORD=... PGDATABASE=pos deploy/staging/backup.sh backups
PGHOST=... PGUSER=... PGPASSWORD=... deploy/staging/restore-check.sh backups/pos-<waktu>.dump
```

Hasil backup: `pos-<waktu>.dump`, `.dump.sha256`, `.counts` (izin `0600`). `restore-check.sh` keluar 0 hanya bila checksum cocok, `pg_restore` tanpa galat, dan semua hitungan sama dengan `.counts`. Variabel: `BACKUP_DIR` (folder keluaran), `RESTORE_DB` (nama database sementara, default `pos_restore_check`), `KEEP=1` (jangan hapus database sementara).

Aturan keselamatan di skrip: `restore-check.sh` menolak bila `RESTORE_DB` sama dengan database sumber atau sudah ada, jadi tidak pernah menimpa data. Peran yang dipakai harus bisa membuat database dan melewati RLS (superuser atau `BYPASSRLS`). Peran `pos` di kontainer `db` staging adalah superuser (`POSTGRES_USER`). Dengan peran biasa, `FORCE ROW LEVEL SECURITY` membuat hitungan 0 dan `pg_dump` gagal; jangan memakai peran aplikasi.

## Di staging (dijalankan Keith)

Stack staging tidak membuka port Postgres, jadi skrip dijalankan di dalam kontainer `db` (image `postgres:18` sudah memuat `pg_dump`, `pg_restore`, `psql`). Ganti `<db>` dengan nama kontainer `db` dari Dokploy.

```
tar -C deploy/staging -cf - backup.sh db-counts.sh restore-check.sh | docker exec -i <db> tar -xf - -C /tmp
docker exec -e PGUSER=pos -e PGDATABASE=pos <db> sh /tmp/backup.sh /tmp/backups
docker exec -e PGUSER=pos <db> sh /tmp/restore-check.sh /tmp/backups/<berkas>.dump
docker cp <db>:/tmp/backups ./backups-staging
```

Di dalam kontainer, `psql` lewat soket lokal dan tidak butuh kata sandi, jadi `PGPASSWORD` tidak perlu diisi. Salin hasilnya keluar dari kontainer (langkah terakhir) dan simpan di lokasi terpisah dari server database, karena `/tmp` kontainer hilang saat kontainer dibuat ulang. Setelah selesai, hapus `/tmp/backups` dan skrip di kontainer. Jangan menaruh backup di repo: berisi data pelanggan.

Catat hasilnya di issue (tanggal, ukuran berkas, lama, "LULUS" atau selisihnya). Jangan menempel isi dump atau hitungan yang memuat data pribadi; jumlah baris saja boleh.

## Yang sudah dibuktikan

Dibuktikan **lokal**, tanpa Docker (server kerja tidak punya Docker): Postgres 18.7 dari `bun run db:local`, migrasi 0001-0006 lewat API, data dari seeder, klien `pg_dump`/`pg_restore`/`psql` 18.7. Hasil:

- backup 179.492 byte; restore ke database kosong lulus; 46 tabel, 181 hak tabel `pos_app`, dan semua hitungan inti sama (3 usaha, 4 outlet, 3 pengguna, 11 keanggotaan, 8 kategori, 26 produk, 26 varian, 40 change_log);
- database sementara terhapus sesudah uji;
- uji negatif: dump rusak membuat skrip gagal (keluar 1) dan database sementara tetap dihapus; checksum salah gagal sebelum restore; hitungan berbeda gagal dengan selisih tercetak; `RESTORE_DB` sama dengan sumber ditolak;
- **server Postgres baru** (cluster kedua, port berbeda): restore gagal dengan `role "pos_app" does not exist`, lalu lulus setelah peran dibuat (lihat "Server baru" di bawah).

**Belum dibuktikan:** menjalankannya di kontainer `db` staging lewat `docker exec` (butuh akses Keith) dan restore besar (data lokal kecil). Orders, payments, dan shifts masih 0 di data uji; hitungan tabel itu baru bermakna setelah ada penjualan.

### Latihan kedua: migrasi 0001-0010, satu penjualan tunai, dan login sesudah restore (main a703556)

Lokal lagi (Postgres 18.7 dari `bun run db:local`, bukan DB staging, tanpa Dokploy atau server). Langkah:

1. `bun run db:local reset`, lalu `start`. API (`MIGRATE_ON_START=true`) memasang migrasi: **10** terpasang.
2. Isi data demo dengan `cmd/seed apply` (kata sandi dan PIN sekali pakai, tidak ditulis di sini).
3. Login admin lewat `POST /v1/auth/login` di sumber: sandi benar 204, sandi salah 401.
4. Pasang satu perangkat dan kirim satu penjualan tunai (baris penjualan pertama di data uji):
   - Pemilik membuat kode pasang (`POST /v1/devices/pairing-codes`, header `X-CSRF-Token` dan `X-Business-Id`), lalu `POST /v1/devices/pair` menghasilkan perangkat **K1** dan token (token tidak ditulis di sini).
   - `POST /v1/sync/push` dengan token perangkat (`Authorization: Bearer`) membawa dua mutasi: `shift.open` (kas awal Rp100.000) dan `order.complete` bernomor `<kode outlet>-K1-0001`: dua baris Rp18.000 + Rp20.000, pajak 11% (Rp4.180), total **Rp42.180**, tunai Rp50.000, kembalian Rp7.820. Jawaban: kedua mutasi `applied`. Kirim ulang isi yang sama: keduanya `duplicate`, tanpa baris baru.
   - Di DB: 1 order (subtotal 38.000, pajak 4.180, total 42.180, terikat ke shift), 2 baris order, 1 pembayaran tunai 42.180.
   - Catatan: nomor struk wajib berawalan `<kode outlet>-<kode perangkat>-`. Nomor lain tetap diterima, tetapi penjualan ditandai `needs_review` (`number_foreign`). Varian harus milik usaha outlet itu, kalau tidak ditolak `unknown_variant`.
5. `deploy/staging/backup.sh`: dump 190.313 byte, checksum dibuat.
6. `restore-check.sh`: checksum OK, restore ke database kosong sementara, **LULUS**, semua hitungan sama; database sementara terhapus.
7. Pulihkan lagi ke database kosong yang dipertahankan (`RESTORE_DB=pos_pulih KEEP=1`), jalankan API di atasnya, lalu login: akun pemilik sandi benar **204**, sandi salah **401**, akun manajer **204**. Migrasi di DB pulih tetap 10 (API tidak memasang ulang apa pun). Database `pos_pulih` dihapus sesudahnya.

Hitungan sama antara sumber dan hasil restore (jumlah baris saja, `diff` kosong): 3 usaha, 4 outlet, 3 pengguna, 11 keanggotaan, 1 perangkat, 8 kategori, 26 produk, 26 varian, **1 order, 2 baris order, 1 pembayaran, 1 shift**, 2 sync_receipts, 40 change_log, 2 audit_log, 48 tabel publik, 189 hak tabel `pos_app`. Semua 11 keanggotaan membawa hash PIN (hash ikut pulih).

**Masih belum dibuktikan:** nilai uang di hasil restore (yang dicocokkan jumlah baris, bukan isi); token perangkat K1 dan login PIN kasir di perangkat sesudah restore; penjualan dalam jumlah besar atau shift yang sudah ditutup; dan restore di kontainer staging (menunggu Keith).

## Batas

- Ini backup logis (`pg_dump`): memulihkan ke titik waktu backup, bukan ke detik tertentu. Pemulihan ke titik waktu (arsip WAL) dan jadwal tetap perlu keputusan RPO/RTO dari user (production-checklist, syarat 3).
- Backup belum dienkripsi oleh skrip. Sebelum produksi, simpan di tempat terenkripsi atau enkripsi berkasnya; kunci tidak disimpan bersama backup.
- Dump memakai `--no-owner`: tabel dimiliki peran yang memulihkan. Hak tabel tetap ikut (sengaja, tanpa `--no-privileges`), jadi `restore-check.sh` juga membandingkan jumlah hak `pos_app`.

## Server baru

`pg_dump` tidak membawa peran, dan peran `pos_app` (peran API, dibuat migrasi 0003) hidup di tingkat server. Memulihkan ke server baru yang belum punya peran itu gagal di `GRANT ... TO pos_app`. Buat peran dulu, lalu pulihkan:

```
psql -d postgres -c "create role pos_app nologin nosuperuser nocreatedb nocreaterole noinherit nobypassrls"
```

Pemilik tabel setelah restore adalah peran yang memulihkan; API memakai peran itu untuk koneksi dan `SET ROLE pos_app` (lihat komentar di `db/migrations/0003_platform.sql`), jadi pulihkan dengan peran yang sama dengan `POSTGRES_USER` aplikasi (di staging `pos`).
