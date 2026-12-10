# Spec: Usaha dan outlet

| | |
|---|---|
| Kode | `apps/api/internal/core/tenancy` |
| Fitur | CORE-01, CORE-02, CORE-03 |
| Rujukan | `docs/architecture/multitenancy.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Usaha adalah tenant. Semua data lain milik satu usaha.

## Invarian

1. Setiap query usaha berjalan di `tenant.Tx`; ID usaha tidak pernah dari badan permintaan.
2. Outlet tidak pernah dihapus, hanya diarsipkan.

## Kontrak (server)

| Operasi | Hak | Hasil |
|---|---|---|
| `POST /v1/businesses` `{id, name, business_type, timezone?, outlet?:{id?, name?, code?}}` | sesi akun (setelah OTP), tanpa `X-Business-Id`, `Idempotency-Key` wajib | 201 `BusinessSummary` + `preset`, `timezone`, `outlet`. Satu transaksi: usaha (`created_by` = pemanggil), `business_settings` (preset dari jenis usaha dan bawaan kasir mengikuti preset, lihat CORE-02), outlet pertama (bila `outlet` tidak dikirim atau kolomnya kosong, server mengisinya: id UUIDv7 dari server, nama = nama usaha dipotong 80 huruf atau "Outlet utama", kode diturunkan dari nama: inisial kata, atau huruf pertama dan konsonan berikutnya, cadangan `UTM`; klien lama yang mengirim ketiganya dilayani seperti dulu), keanggotaan `owner` (semua outlet), audit `business.created`, event `business.created`. Kirim ulang dengan kunci yang sama menjawab 201 yang sama |
| `GET /v1/businesses` | sesi akun | 200 `{items}`: hanya usaha tempat akun menjadi anggota aktif. Berpindah usaha tetap di klien lewat `X-Business-Id` |
| `PUT /v1/settings/preset` `{preset}` | `settings.manage` (pemilik) | 200 `{preset}`. Hanya mengubah `business_settings.preset`; menulis `change_log` entitas `settings`, audit perubahan preset, event `settings.changed`. Preset yang sama tidak menulis apa pun |
| `PATCH /v1/settings/business` `{name?, timezone?}` | `settings.manage` (pemilik), sensitif (password ulang setelah 15 menit) | 200 `BusinessSummary`. Hanya kolom yang dikirim; zona waktu IANA. Perubahan, audit `business.updated` (nilai lama dan baru), `change_log` entitas `settings`, event `settings.changed` dalam satu transaksi; tanpa perubahan tidak menulis apa pun. Zona waktu baru juga menggeser batas hari laporan lama |
| `GET /v1/outlets?include_archived=` | `device.manage`, cakupan outlet | 200 `{items}`: `Outlet` dengan `address`, `phone`, `archived_at`. Bawaan hanya yang aktif |
| `POST /v1/outlets` `{id, name, code, address?, phone?}` | `settings.manage`, `Idempotency-Key` | 201 `Outlet`. Paket gratis: satu outlet aktif |
| `PATCH /v1/outlets/{id}` `{name?, address?, phone?}` | `settings.manage` | 200 `Outlet`. Teks kosong menghapus alamat atau telepon. Kode tidak bisa diubah (nomor struk offline). Audit `outlet.updated`, `change_log` `settings` (kepala struk tablet). Outlet diarsipkan: 409 `outlet_archived` |
| `POST /v1/outlets/{id}/archive` | `settings.manage`, sensitif | 200 `Outlet` dengan `archived_at`. Satu transaksi: outlet diarsipkan, semua perangkat aktifnya dicabut (audit pencabutan perangkat dengan `reason: outlet_archived`), audit `outlet.archived`. Outlet aktif terakhir: 409 `outlet_last_active`. Ulang: 200 tanpa menulis |
| `POST /v1/outlets/{id}/restore` | `settings.manage` | 200 `Outlet`. Tunduk pada batas paket (409 `plan_outlet_limit`); perangkat yang dicabut tetap dicabut. Ulang: 200 tanpa menulis |
| `POST /v1/devices/enroll` `{outlet_id, platform, name, app_version?}` | `device.manage`, `X-Business-Id` | 201 seperti pasang (token sekali). Hanya bila outlet belum punya perangkat aktif |

Kode galat: `business_exists` (409: id usaha sudah ada; jawabannya tidak membuka isi usaha itu), `business_limit` (422), `outlet_code_taken` (409), `outlet_exists` (409), `plan_outlet_limit` (409), `enroll_not_first` (409), `outlet_archived` (409), `outlet_last_active` (409). Outlet usaha lain atau tak dikenal: 404. Kode outlet salah atau zona waktu tak dikenal: 422 `validation_failed` dengan nama kolom (`outlet.code`, `timezone`).

**Bawaan kasir per preset (CORE-02).** Diisi saat usaha dibuat saja, dari `api.PresetDefaultsFor`: `fnb` memakai `order_types_enabled=true` dan `require_shift=true`; `retail`, `service`, `other` memakai keduanya `false` (asumsi di `docs/PROJECT.md`). `PUT /v1/settings/preset` tetap hanya mengubah kunci preset: tidak menimpa pilihan pemilik di Pengaturan.

**Preset** disimpan sebagai kunci (`fnb`, `retail`, `service`, `other`), bukan label; layar yang menerjemahkan. Tablet menerimanya pada entitas `settings` (`preset`, tambahan, tanpa migrasi). Usaha baru memakai preset yang namanya sama dengan jenis usahanya.

**Zona waktu** divalidasi dengan basis data IANA; biner membawa `time/tzdata` supaya nama zona dikenal di image minimal (menambah sekitar 400 KB pada biner API, 12,05 MB menjadi 12,46 MB).

**Batas (asumsi, perlu konfirmasi pengguna; ada di tabel asumsi `docs/PROJECT.md`).** Keduanya diatur di satu tempat (`internal/platform/config`):
- `MAX_BUSINESSES_PER_ACCOUNT`: 10 (1 sampai 1000). Melewatinya: 422 `business_limit`. Dijaga dengan kunci per akun supaya permintaan serentak tidak melampaui batas.
- `FREE_PLAN_MAX_OUTLETS`: 1 (1 sampai 100). Outlet berikutnya pada paket gratis: 409 `plan_outlet_limit`.

**K1 tanpa kode (US-013).** `POST /v1/devices/enroll` memasang tablet pemilik sebagai perangkat kasir pertama: nomor K, laci kas, dan audit pasang perangkat (`self_enrolled`) sama seperti pasang dengan kode. Jawabannya membawa token yang tampil sekali dan bertanda `Cache-Control: no-store`, sehingga tidak disimpan oleh penyimpan idempotensi. Risiko yang diterima: bila jawaban hilang di jalan (sinyal putus), perangkat sudah terbentuk tetapi tablet tidak punya token, dan percobaan kedua ditolak 409 `enroll_not_first`. Jalan keluar: pemilik mencabut perangkat itu di daftar perangkat, lalu memasang tablet dengan kode 6 digit seperti biasa.

**Urutan OTP.** Sesi akun hanya ada setelah kode OTP benar, jadi usaha tidak bisa dibuat sebelum nomor HP diverifikasi (dijamin oleh konstruksi dan dicoba tanpa sesi: 401). Pengirim OTP adalah antarmuka (`auth.OTPSender`); belum ada penyedia sungguhan. Pada staging dengan kode tetap, log tidak memuat kodenya.

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

## Fitur

### CORE-01 · Daftar dan buat usaha

**Tujuan.** Pemilik bisa mulai tanpa bantuan sales.

**Aturan bisnis**
1. Pendaftaran memakai nomor HP atau email, ditambah password. Nomor HP diverifikasi dengan OTP sebelum usaha pertama dibuat.
2. Satu akun boleh memiliki banyak usaha. Pembuat usaha otomatis menjadi pemilik dengan peran `owner`.
3. Membuat usaha meminta dua hal saja: nama usaha dan jenis usaha (CORE-02). Outlet pertama dibuat otomatis (nama = nama usaha, kode dibuat sistem); nama dan alamatnya diubah nanti di Pengaturan, tab Outlet. Kolom lain diisi nanti.
4. Zona waktu ditebak dari peramban dan tampil sebagai tautan kecil "Ubah". Pilihan di form dibatasi zona Indonesia: WIB (`Asia/Jakarta`), WITA (`Asia/Makassar`), WIT (`Asia/Jayapura`); server tetap menerima nama IANA yang valid.

**Kriteria terima**
- [ ] Mendaftar hanya dengan nama usaha dan jenis usaha membuat satu outlet otomatis dan menjawab 201 yang sama saat dikirim ulang (`TestReducedSignUpAndPresetDefaults`).
- [ ] Pengguna baru bisa sampai ke layar kasir dengan katalog kosong dalam satu alur tanpa keluar aplikasi.
- [ ] Nomor HP yang sudah terdaftar menampilkan pilihan "Masuk" alih-alih membuat akun ganda.
- [ ] Pemilik dengan dua usaha bisa berpindah usaha dari menu akun, dan data kedua usaha tidak pernah tercampur di layar mana pun.
- [ ] Setelah usaha dibuat, tablet pendaftar otomatis terpasang sebagai perangkat kasir pertama (K1) tanpa kode 6 digit (US-013).

### CORE-02 · Preset jenis usaha

**Tujuan.** Layar kasir langsung cocok dengan jenis usahanya.

**Aturan bisnis**
1. Pilihan: Kafe dan restoran, Toko retail, Jasa dan salon, Lainnya.
2. Preset hanya mengubah nilai awal: urutan tombol kasir, label tagihan terbuka ("Meja" atau "Nama pelanggan"), apakah pemindai barcode ditonjolkan, dan dua bawaan kasir yang disalin ke pengaturan saat usaha dibuat: pemilih tipe pesanan (`order_types_enabled`) dan kewajiban buka shift (`require_shift`). Kafe dan restoran: keduanya nyala. Toko retail, jasa dan salon, lainnya: keduanya mati, jadi penjualan pertama tidak melewati layar "Buka kasir dulu". Pemilik mengubahnya di Pengaturan, tab Kasir.
3. Di MVP preset tidak menyalakan modul berbayar. Di Tahap 2, preset menyarankan modul dengan masa coba.
4. Preset bisa diganti kapan saja tanpa kehilangan data.

**Kriteria terima**
- [ ] Memilih "Toko retail" menaruh kolom cari dan pindai barcode di atas grid produk.
- [ ] Memilih "Kafe dan restoran" memberi label "Meja" pada tagihan terbuka.
- [ ] Mengganti preset tidak mengubah produk, transaksi, atau pengaturan pajak.
- [ ] Usaha baru jenis retail, jasa, atau lainnya tidak punya pemilih tipe pesanan dan tidak wajib buka shift; jenis kafe dan restoran punya keduanya (`TestReducedSignUpAndPresetDefaults`).

### CORE-03 · Outlet

**Tujuan.** Setiap transaksi tahu di mana ia terjadi, sejak hari pertama.

**Aturan bisnis**
1. Setiap usaha punya minimal satu outlet. Outlet punya nama, alamat, nomor telepon, dan kode 2–5 huruf yang dipakai di nomor struk.
2. Paket gratis dibatasi satu outlet. Model data tetap mendukung banyak outlet.
3. Outlet tidak bisa dihapus jika sudah punya transaksi; hanya diarsipkan.
4. Usaha selalu punya minimal satu outlet aktif: outlet aktif terakhir tidak bisa diarsipkan. Outlet yang diarsipkan bisa dipulihkan dalam batas paket. (Asumsi, `docs/PROJECT.md`: arsip tidak ditolak karena shift terbuka; kode outlet tidak bisa diubah.)

**Kriteria terima**
- [ ] Kode outlet unik dalam satu usaha dan muncul di nomor struk.
- [ ] Mengarsipkan outlet melepas semua perangkatnya, dan perangkat itu tidak bisa bertransaksi lagi.

### PKG-01 · Multi-outlet (paket Tumbuh)

**Tujuan.** Pemilik dengan lebih dari satu cabang mengatur harga, memindahkan stok, dan membandingkan cabangnya, tanpa usaha satu outlet melihat tambahan apa pun.

Yang sudah ada sebelum PKG-01 (diperiksa di kode, bukan dibangun ulang): banyak outlet dalam satu usaha (CORE-03, `POST /v1/outlets`), stok per outlet (`stock_balances`, gerakan per outlet), cakupan outlet staf (`memberships.all_outlets` dan `membership_outlets`, `auth.OutletScope`), dan filter `outlet_id` di semua laporan. Yang dibangun PKG-01, masing-masing di spek domainnya:
1. **Harga per outlet** (`docs/specs/catalog.md` "Harga per outlet"): penimpaan harga varian per outlet; perangkat hanya menerima harga outletnya.
2. **Transfer stok antar outlet** (`docs/specs/stock.md` "Transfer stok antar outlet"): dokumen draf, kirim, terima (boleh sebagian), batal; gerakan `transfer_out` dan `transfer_in` di buku stok.
3. **Laporan gabungan dan perbandingan outlet** (`docs/specs/reports.md` "Beberapa outlet"): `GET /v1/reports/outlet-comparison` dan `by_outlet` di ringkasan pemilik.

**Aturan bisnis**
1. Fitur ini milik paket Tumbuh (`docs/product/pricing-and-packaging.md`). Penjaganya adalah batas outlet paket (`409 plan_outlet_limit`, bagian "Paket gratis: satu outlet aktif"): tanpa outlet kedua tidak ada yang bisa ditransfer dan tidak ada harga yang berbeda. Cek fitur khusus (`multi_outlet`) belum ada di `core/billing`; titik pasangnya ditandai `TODO(billing)` di `catalog/outlet_prices.go` dan `stock/transfers.go`. Tidak ada logika paket baru yang ditulis di sini.
2. Usaha satu outlet tidak melihat apa pun yang baru: tidak ada menu transfer, tidak ada kolom harga outlet, tidak ada tab perbandingan, tidak ada `by_outlet`. Tampilan admin memeriksa jumlah outlet aktif.
3. Cakupan outlet staf berlaku di semua yang baru (lihat spek masing-masing). Izin baru: `stock.transfer` (pemilik, manajer); harga per outlet memakai `catalog.manage`.
4. Tidak ada mutasi perangkat baru dan tidak ada perubahan hitungan uang: harga per outlet hanyalah harga satuan yang dikirim tablet (`docs/architecture/offline-sync.md`).

**Kriteria terima**
- [x] Harga per outlet hanya sampai ke perangkat outlet itu; outlet lain tidak tersentuh (`apps/api/cmd/api/multi_outlet_integration_test.go`).
- [x] Setiap transfer menyeimbangkan buku stok: yang keluar dari asal sama dengan yang masuk ke tujuan ditambah yang hilang di jalan.
- [x] Jumlah semua baris perbandingan outlet sama dengan laporan gabungan untuk rentang yang sama.

## Akun, profil, dan profil toko (PAR-19)

**Akun yang sudah masuk** (`accountOnly` di tabel rute; tanpa usaha terpilih):
- `POST /v1/auth/password/change` `{current_password, new_password}`: password lama wajib (salah: 422 pada `current_password`, dihitung di batas laju login per akun, 429); password baru minimal 8 karakter dan beda dari yang lama (`same_as_current`); semua sesi lain dicabut, sesi ini tetap dan dianggap baru memasukkan password; jawaban `{revoked}`. Audit `auth.password_changed` ke setiap usaha akun itu; log tidak memuat password.
- `GET/PATCH /v1/auth/profile`: nama (audit `auth.profile_updated`) dan kontak yang sudah diverifikasi.
- `POST /v1/auth/contact/request` lalu `/verify` `{kind: phone|email, value, code}`: kontak baru dibuktikan dengan kode OTP (tujuan `change_contact`) yang dikirim ke kontak baru; wajib password baru dimasukkan (403 `reauth_required`); kontak lama berlaku sampai kode benar; kontak yang dipakai akun lain: 409 `contact_taken`. Audit `auth.contact_changed` hanya berisi jenis kontaknya.
- `POST /v1/auth/sessions/revoke-others`: keluar dari semua perangkat lain; audit `auth.sessions_revoked`. Tablet kasir yang sudah dipasang memakai token perangkat dan tidak terpengaruh.

Halaman admin `/admin/profil` (nama pengguna di kiri bawah menautkannya) memakai semua rute ini.

**Profil toko** (tab Usaha di Pengaturan): telepon dan alamat outlet lewat `PATCH /v1/outlets/{id}` yang sudah ada, ditulis ke `change_log` sehingga kepala struk tablet ikut; logo dari PAR-01; jenis usaha memakai preset yang ada. Koordinat outlet tidak diduplikasi di sini: PAR-14 menyimpannya di tabel modul absensi.

## Data demo (PAR-19, untuk PAR-25)

Pemilik demo punya nama, nomor HP terverifikasi, dan email terverifikasi; dua sesi aktif (satu bisa dicabut dari `/admin/profil`). Outlet demo kafe: telepon dan alamat terisi.
