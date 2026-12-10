# Spec: Audit dan ekspor

| | |
|---|---|
| Kode | `apps/api/internal/platform` |
| Fitur | CORE-35, CORE-36, pengaturan usaha (#152), akses dukungan sementara (US-152) |
| Rujukan | `docs/architecture/security.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Pemilik bisa menelusuri aksi sensitif dan memiliki datanya sendiri.

## Invarian

1. Log audit tidak bisa diubah atau dihapus.
2. Ekspor seluruh data selalu tersedia di semua paket.
3. Setiap penulisan `business_settings` menulis satu baris `change_log` (entitas `settings`, id = id usaha, outlet kosong, `upsert`) di transaksi yang sama, lewat `RecordSettingsChange` di `core/platform`; penulis baru (mis. preset #19) memanggil fungsi itu, tidak menulis `change_log` sendiri.

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

## Fitur

### CORE-35 · Log audit

**Aturan bisnis**
1. Aksi sensitif dicatat: masuk dan keluar admin, perubahan izin dan PIN, perubahan harga, batal, refund, diskon dengan persetujuan, buka laci, kas keluar, perubahan pengaturan usaha termasuk pajak (nilai lama dan baru), pemasangan dan pencabutan perangkat.
2. Log audit tidak bisa diubah atau dihapus dari aplikasi.
3. Pemilik dan manajer (`audit.view`) bisa melihat dan menyaring log audit di admin berdasarkan jenis aksi dan pelaku. Peran lain tidak.

**Kriteria terima**
- [ ] Setiap aksi pada aturan 1 muncul di log dengan pelaku, penyetuju (jika ada), dan waktu (T35.1).
- [ ] Tidak ada tombol atau panggilan API untuk mengubah atau menghapus entri; panggilan langsung ditolak server (T35.2).
- [ ] Pemilik dan manajer bisa melihat dan menyaring log; kasir dan supervisor tidak (T35.3).
- [ ] Entri tidak memuat PIN atau password (T35.4).

**Penampil (US-150).** `GET /v1/audit-log` (izin `audit.view`), layar admin `/admin/audit` (A-16). Terbaru dulu, halaman dengan kursor (id entri). Saringan: rentang hari lokal usaha (bawaan 30 hari terakhir), aksi (nama aksi dibaca dalam bahasa Indonesia; aksi yang belum dikenal layar tampil sebagai kodenya), pelaku (anggota sebagai pelaku atau penyetuju), jenis sasaran, dan outlet. Outlet entri = `outlet_id` di data entri, lalu outlet sasarannya, lalu outlet perangkatnya; tanpa itu entri berlaku untuk seluruh usaha. Akun yang dibatasi outlet hanya melihat entri outletnya (`outlet_id` lain 403 `outlet_out_of_scope`). Rentang terbalik 422. Tidak ada operasi ubah atau hapus; tabel `audit_log` menolaknya lewat pemicu.

**Masuk dan keluar admin (aturan 1).** Masuk terjadi sebelum usaha dipilih, jadi setiap masuk berhasil (`POST /v1/auth/login`, juga masuk lewat kode `POST /v1/auth/otp/verify`) dan setiap keluar (`POST /v1/auth/logout`) menulis satu entri `auth.login` / `auth.logout` di log audit **setiap** usaha tempat akun itu anggota aktif: pelaku = keanggotaan di usaha itu, sasaran = akun (`user`), data hanya `method` (`password` atau `otp`). Tidak pernah ada password, kode, token, id sesi, nomor HP, atau email di entri. Masuk yang gagal tidak dicatat di log audit (dihitung di batas login). Penulisan audit tidak menggagalkan masuk atau keluar: kegagalannya ditulis ke log server (`core/platform` `SignIns`).

### CORE-36 · Ekspor data

**Aturan bisnis**
1. Pemilik bisa mengekspor seluruh data usahanya (produk, pelanggan, transaksi, stok) dalam .csv yang dikemas zip.
2. Ekspor diproses di belakang; pemilik diberi tahu saat siap.
3. Hanya pemilik (`data.export`) yang bisa mengekspor. Ekspor adalah aksi sensitif: sesi admin lebih dari 15 menit meminta password ulang.

**Kriteria terima**
- [ ] Ekspor diproses di belakang dan pemilik diberi tahu saat siap (T36.1).
- [ ] Zip berisi .csv produk, pelanggan, transaksi, dan stok; jumlah baris cocok dengan layar (T36.2).
- [ ] Ekspor hanya berisi data usaha itu dan tidak memuat hash PIN atau password (T36.3).
- [ ] Manajer dan kasir ditolak oleh server (T36.4).
- [ ] Sesi admin lebih dari 15 menit meminta password ulang sebelum ekspor (T36.5).

**Tujuan.** Pemilik memiliki datanya sendiri dan tidak terkunci di platform kami.

**Cara kerja (US-151).** `POST /v1/exports` (izin `data.export`, sensitif) mencatat ekspor `pending` dan entri audit `export.requested`, lalu proses API membuat zip di belakang (tabel `data_exports`, migrasi 0019). Isi zip: `produk.csv`, `kategori.csv`, `pelanggan.csv`, `transaksi.csv`, `transaksi_item.csv`, `pembayaran.csv`, `refund.csv`, `stok.csv`, `pergerakan_stok.csv` (UTF-8 dengan BOM, waktu di zona usaha, teks berawalan rumus diberi `'`). Kolom dipilih satu per satu, jadi hash PIN, hash password, token perangkat, dan payload QR tidak pernah ikut. Satu ekspor berjalan per usaha (409 `export_in_progress`); yang tertinggal `pending` lebih dari 15 menit dianggap gagal. Layar `/admin/pengaturan/data` (A-17) menanyakan `GET /v1/exports/{id}` sampai siap lalu memberi tahu pemilik. `GET /v1/exports/{id}/download` mengirim zip selama 7 hari (setelah itu 409 `export_expired`) dan mencatat `export.downloaded`. Nilai-nilai ini asumsi di `docs/PROJECT.md`.

### US-152 · Akses dukungan sementara

**Tujuan.** Tim dukungan bisa membantu tanpa akses permanen, dan pemilik melihat setiap aksesnya (`docs/architecture/multitenancy.md` bagian 4).

**Aturan bisnis**
1. Hanya pemilik (`settings.manage`, sensitif) yang memberi izin, untuk 1 sampai 72 jam (batas server, bisa diatur; database menolak lebih dari 7 hari), dengan catatan opsional (nomor tiket).
2. Izin hanya baca, berakhir sendiri pada `expires_at`, dan bisa dicabut lebih awal. Satu izin aktif per usaha (409 `support_access_active`). Izin tidak dihapus dan tidak bisa diperpanjang; pemicu DB hanya mengizinkan pencabutan sekali.
3. Memberi, mencabut, dan setiap pemakaian dicatat di log audit usaha (`support_access.granted`, `support_access.revoked`, `support_access.used`).
4. Alat dukungan (admin platform, #76, belum dibangun) wajib memanggil `SupportAccess.Use` di `core/platform/api` sebelum membaca data usaha. `Use` menolak (`support_access_not_granted`) jika tidak ada izin aktif, dan menulis entri audit dengan siapa dan apa yang dibuka. Pembacaan memakai peran DB hanya baca terpisah (dibuat bersama #76).

**Kriteria terima**
- [x] Pemilik memberi dan mencabut izin dari `/admin/pengaturan/data`; manajer dan kasir ditolak server.
- [x] Izin yang lewat waktunya tidak lagi dianggap aktif tanpa pekerjaan terjadwal.
- [x] Izin usaha A tidak membuka usaha B; setiap pemakaian muncul di log audit.

### US-153 · Mengganti preset jenis usaha

`PUT /v1/settings/preset` (CORE-02, `docs/specs/tenancy.md`) dan tab "Jenis usaha" di `/admin/pengaturan` sudah ada; penggantian tercatat di log audit dan sampai ke tablet lewat entitas `settings`.

### Pengaturan usaha (issue #152)

`GET /v1/settings` dan `PATCH /v1/settings`, izin `settings.manage` (hanya pemilik). Tablet tidak memanggilnya: tablet menerima `settings` lewat sinkron (`docs/architecture/offline-sync.md`).

**Aturan bisnis**
1. `GET` mengembalikan semua pengaturan usaha, termasuk `cash_variance_note_threshold` yang hanya dipakai server pada tutup kas buta, dan `preset` (hanya dibaca; diganti lewat `PUT /v1/settings/preset`, `PATCH` mengabaikannya). Nama usaha dan zona waktu diubah lewat `PATCH /v1/settings/business` (`docs/specs/tenancy.md`).
2. `PATCH` mengubah hanya kolom yang dikirim. Nilai divalidasi dengan batas yang sama dengan batasan database: `tax_rate_bp` dan `service_charge_bp` 0 sampai 10000, `rounding_mode` salah satu `none`, `down`, `up`, `nearest`, `rounding_unit` salah satu 1, 100, 500, 1000, `auto_lock_minutes` 1 sampai 240, `service_order_types` hanya `dine_in`, `takeaway`, `delivery`, `cash_variance_note_threshold` tidak negatif, `receipt_footer` paling banyak 200 karakter. Satu nilai salah menolak seluruh permintaan (422 `validation_failed`, kolomnya disebut) dan tidak ada yang tertulis.
3. Perubahan, satu baris `change_log` (entitas `settings`, id = id usaha, outlet kosong, `upsert`), dan satu catatan audit dengan nilai lama dan baru setiap kolom yang berubah ditulis dalam satu transaksi. Permintaan yang tidak mengubah apa pun tidak menulis ketiganya.
4. Tablet menerima keadaan terbaru lewat `GET /v1/sync/pull` pada tarikan berikutnya, sekali. Yang diterima tablet hanya `DeviceSettings`; `cash_variance_note_threshold` tidak ikut.

**Kriteria terima**
- [ ] Mengubah `tax_rate_bp` lewat API lalu menarik dari kursor sebelumnya membawa `settings` dengan tarif baru, tepat satu kali.
- [ ] Nilai di luar batas ditolak 422 dan tidak menulis `change_log` maupun audit, juga untuk kolom sah yang dikirim bersamanya.
- [ ] `cash_variance_note_threshold` tidak muncul di data yang diterima tablet.
- [ ] Manajer dan peran lain ditolak 403; usaha lain tidak tersentuh.

## Penyimpanan berkas (PAR-01)

Foto produk dan logo usaha disimpan sebagai berkas, di belakang antarmuka `Store` (`apps/api/internal/platform/storage`). Migrasi 0043.

**Konfigurasi.** `STORAGE_DRIVER` = `local` (direktori `STORAGE_LOCAL_DIR`, volume Docker di staging; default di dev: `.data/storage`, tidak masuk git), `s3` (bucket kompatibel S3 lewat `S3_ENDPOINT`, `S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY`; tanda tangan SigV4 ditulis dengan pustaka standar, belum dicoba pada bucket sungguhan) atau `none` (unggahan mati, 503 `storage_disabled`; default di luar dev). `STORAGE_MAX_BYTES`: batas per berkas, default 2 MB.

**Aturan.**
1. Kunci berkas acak, `<id usaha>/<32 heks>` dan `.t` untuk thumbnail; tidak pernah dari nama berkas pengguna. Setiap driver menolak kunci yang bentuknya lain (tidak ada path traversal).
2. Hanya JPEG dan PNG, dikenali dari byte awal (bukan ekstensi atau tipe kiriman). SVG, HTML, PDF dan lainnya ditolak 422 `validation_failed` (kolom `file`). WebP dikenali tetapi ditolak dengan pesan khusus: mendekode WebP butuh dependensi baru (`golang.org/x/image` tidak ada di `go.mod`).
3. Server mendekode lalu menulis ulang gambar: EXIF dan metadata lain hilang, orientasi EXIF diterapkan ke piksel, sisi terpanjang versi penuh maksimal 1024 px dan thumbnail 256 px, gambar kecil tidak diperbesar. PNG tetap PNG (transparansi logo terjaga), JPEG tetap JPEG. Gambar di atas 12 juta piksel ditolak (422 `too_many_pixels`). Pemrosesan gambar dibatasi 3 sekaligus di seluruh server; unggahan yang menunggu slot lebih dari 3 detik dijawab 503 `service_unavailable` ("Server sedang memproses banyak gambar...").
4. Kuota per usaha `business_settings.storage_quota_bytes` (default 500 MB, asumsi Q20). Terpakai = versi penuh + thumbnail dari SEMUA baris `files`, termasuk yang diarsipkan, karena byte-nya tetap di penyimpanan sampai ada pembersihan yang benar-benar menghapusnya (mengganti foto berulang kali tetap menaikkan pemakaian). Jumlah berkas hanya menghitung yang belum diarsipkan. Unggahan yang melewati kuota: 409 `storage_quota_exceeded`. Unggahan satu usaha diserialkan (kunci baris pengaturan) supaya dua unggahan tidak sama-sama lolos.
5. `files` tidak pernah dihapus atau diubah kecuali `archived_at` (pemicu `files_guard`). Foto yang diganti atau dilepas dan logo yang diganti diarsipkan oleh pemicu basis data dan berhenti dilayani (tetap dihitung ke kuota); byte-nya tetap di penyimpanan sampai ada pembersihan terjadwal (belum dibuat). Berkas yang diunggah tetapi tidak pernah dipasang tetap dihitung.
6. Berkas hanya dilayani ke usaha pemiliknya (RLS): id usaha lain 404. `id` unggahan yang bentrok dengan berkas mana pun (termasuk usaha lain) tidak dijawab 409, supaya tidak membocorkan keberadaannya: server memakai id baru dan klien memakai id pada jawaban. Byte ditulis ke penyimpanan sebelum transaksi (kunci baris pengaturan tidak ditahan selama S3 lambat); bila kuota atau insert gagal, byte dihapus. Balasan: `Cache-Control: private, max-age=31536000, immutable` (isi tidak pernah berubah), `Content-Disposition: inline` dengan nama tetap, `X-Content-Type-Options: nosniff`.
7. Izin unggah mengikuti jenis: `catalog.manage` untuk `product_image`, `settings.manage` untuk `logo` (diperiksa handler). Membaca: anggota usaha dan kasir (token perangkat).

**API.** `POST /v1/files` (multipart `file`, `kind`, `id` opsional UUIDv7 dari klien; berkas belum dipasang), `GET /v1/files/{id}` dan `/thumb`, `GET /v1/storage/usage` (terpakai, kuota, jumlah berkas, batas unggah; `settings.manage`), `PUT /v1/settings/logo` (`file_id` atau null; `settings.manage`; menulis `change_log` entitas `settings` dan audit pembaruan pengaturan dengan `logo_file_id` lama dan baru). Foto produk dipasang lewat `PATCH /v1/products/{id}` kolom `image_file_id` (null melepas).

**Sinkron.** Produk membawa `image_file_id` dan pengaturan struk membawa `receipt.logo_file_id`. Perangkat mengambil thumbnail satu kali dengan token perangkat (`GET /v1/files/{id}/thumb`, aset baca-saja, bukan transaksi) dan menyimpannya di Cache API `pos-product-images-v1`, bukan di IndexedDB inti. Tanpa jaringan dan tanpa salinan, tile tampil seperti sebelum ada foto.

**Admin.** Sheet produk (pilih atau seret foto, pratinjau, ganti, lepas; foto baru dipasang saat produk disimpan), tab Struk di Pengaturan (logo, dipasang langsung), blok "Penyimpanan" di `/admin/pengaturan/data` (terpakai dari kuota, tanpa tombol beli).

## Data demo
- 6 produk berfoto (gambar kecil sintetis bawaan repo, mis. blok warna JPEG 600x600) dan logo "Kopi Senja Demo" (PNG 300x300) di usaha demo; diunggah lewat layanan yang sama atau disisipkan ke `files` dengan `sha256` 64 heks dan kunci yang ada di penyimpanan staging. Di staging `STORAGE_DRIVER=local` dengan volume `files`.
