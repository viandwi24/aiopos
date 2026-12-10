# Multitenancy

## 1. Model

```
Akun (user) ──< Keanggotaan (membership) >── Usaha (business) ──< Outlet ──< Perangkat
                                                   │
                                                   └──< semua data lain (produk, pesanan, ...)
```

- **Usaha adalah tenant.** Setiap tabel data usaha punya kolom `business_id`.
- **Akun bersifat global.** Satu akun bisa menjadi pemilik di usaha A dan kasir di usaha B lewat dua keanggotaan.
- **Staf tanpa akun** adalah keanggotaan dengan `user_id` kosong. Mereka hanya bisa masuk lewat PIN di perangkat yang sudah dipasangkan.
- **Outlet** membatasi cakupan data operasional (shift, perangkat, stok). Keanggotaan bisa dibatasi ke outlet tertentu.

## 2. Strategi penyimpanan: satu skema, kolom tenant, RLS

Semua usaha berbagi tabel yang sama. Isolasi dijaga di tiga lapis:

1. **Kode**: setiap query lewat repositori yang menerima `business_id` dari konteks permintaan, tidak pernah dari badan permintaan.
2. **Database (RLS)**: setiap tabel usaha punya kebijakan `business_id = current_setting('app.business_id', true)::uuid`. Peran DB aplikasi tidak punya `BYPASSRLS`, dan tabel memakai `FORCE ROW LEVEL SECURITY` sehingga pemilik tabel pun terkena kebijakan.
3. **Kunci asing komposit**: relasi antar tabel usaha memakai `(business_id, id)`, sehingga baris anak tidak bisa merujuk induk dari usaha lain meskipun ada bug.

### Mengatur konteks per transaksi

```go
tx, _ := pool.Begin(ctx)
_, _ = tx.Exec(ctx, "select set_config('app.business_id', $1, true)", businessID)
// semua query di tx ini hanya melihat data usaha tersebut
```

Parameter ketiga `true` membuat nilai hanya berlaku dalam transaksi itu, sehingga aman dengan connection pool. Semua akses DB usaha **wajib** lewat pembungkus `tenant.Tx(ctx, businessID, fn)`; linter menolak pemakaian pool langsung di paket domain.

Jika `app.business_id` tidak diset, `current_setting(..., true)` mengembalikan NULL dan kebijakan tidak meloloskan baris apa pun. Kegagalan bersifat aman: tidak ada data, bukan semua data.

## 3. Tabel di luar tenant

| Tabel | Alasan | Cara akses |
|---|---|---|
| `users`, `sessions`, `otp_challenges`, `auth_attempts` | Identitas dan sesi global | Hanya modul auth; tanpa RLS (dikecualikan di tes isolasi dengan alasan tertulis) |
| `businesses`, `memberships`, `devices` | Dicari sebelum usaha diketahui: usaha milik akun saat login, perangkat dari token | RLS tetap `FORCE`. Selain kebijakan `tenant_isolation`, ada kebijakan **hanya-baca** (`FOR SELECT`) per bukti: `member_self_lookup` dan `business_member_lookup` (`app.user_id`), `device_token_lookup` (`app.device_token_hash`). Dipasang lewat `tenant.LookupTx`; tidak ada jalan menulis. Daftar kebijakan ini dijaga tes isolasi |
| `receipt_links` | Struk digital dibuka tanpa login: usaha belum diketahui | RLS `FORCE` dan `tenant_isolation` seperti tabel usaha lain, ditambah kebijakan **hanya-baca** `receipt_token_lookup` (`app.receipt_token_hash`, dipasang `tenant.LookupTx`) yang hanya memperlihatkan satu baris dengan hash token itu. Pesanan sendiri dibaca sesudahnya di transaksi usaha (`ReadTx`). Tabel hanya-tambah (trigger `forbid_change`) |
| `payment_intents` (webhook) | Notifikasi penyedia tiba tanpa usaha | RLS `FORCE` dan `tenant_isolation` biasa, ditambah kebijakan **hanya-baca** `payment_intent_provider_lookup` (`app.payment_provider` + `app.payment_provider_ref`, dipasang `tenant.LookupTx` setelah tanda tangan diverifikasi) yang memperlihatkan satu intent. Usaha diambil dari intent itu, tidak pernah dari isi notifikasi; perubahan dijalankan di `Tx` usaha itu (0026) |
| `device_pairing_codes` | Dicari dengan kode sebelum perangkat tahu usahanya | Hanya modul auth (`FindPairingCode`), lewat `GlobalTx`: tabel ini menyimpan hash berkunci (HMAC dengan `SESSION_SECRET`), tanpa RLS, dan hanya dibaca dengan `where code_hash = $1`. Pembuatan dan pemakaian kode (menandai `used_at`) dilakukan modul `core/devices` di transaksi usaha |
| `payment_webhook_inbox` | Notifikasi masuk sebelum usaha diketahui | Hanya modul pembayaran; usaha ditentukan dari intent |
| `businesses` (job lintas usaha) | Job latar yang memeriksa setiap usaha (cek saldo stok harian, ADR-0008) perlu tahu usaha mana yang ada | Migrasi 0025, tanpa peran baru (pemilik non-superuser di produksi tidak bisa membuat atau memberi peran). Kebijakan `business_scan` berlaku `FOR SELECT TO` pemilik tabel saja (bukan `pos_app`, bukan PUBLIC) dan hanya selama `app.scan_businesses` = `on`. Fungsi `scan_business_ids()` milik pemilik yang sama, `SECURITY DEFINER`, `search_path` tetap, menyalakan setelan itu hanya selama fungsi berjalan (`set_config`, dikembalikan sebelum fungsi selesai) dan mengembalikan id usaha yang belum dihapus, tanpa kolom lain. `pos_app` hanya boleh `EXECUTE` fungsi itu (PUBLIC dicabut); memasang setelan sendiri tidak membuka apa pun karena kebijakannya bukan untuk `pos_app`. Dipanggil di `tenant.ScanBusinessesTx` (baca-saja, tanpa usaha); pemeriksaan tiap usaha lalu berjalan di `Tx` usaha itu. Tes `TestEveryTableIsProtectedOrExempt` memastikan `business_scan` hanya untuk pemilik tabel, `TestBusinessScanGivesIdsOnly` memastikan `pos_app` tidak melihat baris usaha meski memasang setelan |

Kebijakan pencarian dipilih daripada fungsi `SECURITY DEFINER` untuk auth karena hanya bisa membaca dan tetap tunduk pada RLS. Fungsi `SECURITY DEFINER` (webhook) tetap ditinjau dua orang dan punya tes khusus.

## 4. Akses admin platform

Tim dukungan kadang perlu melihat data usaha. Aturannya:

1. Pemilik usaha memberi izin akses dukungan dengan jangka waktu dari admin (seperti fitur Akses Bantuan Kasir Pintar).
2. Akses memakai peran DB terpisah, dicatat di log audit usaha itu, dan terlihat oleh pemilik.
3. Tidak ada akses tulis dari alat dukungan di MVP.

Sudah dibangun (US-152, migrasi 0019): pemilik memberi izin di `/admin/pengaturan/data` (tabel `support_access_grants`, 1 sampai 72 jam, satu izin aktif). Alat dukungan (#76) wajib memanggil `SupportAccess.Use` sebelum membaca; tanpa izin aktif panggilan ditolak, dan setiap pemakaian tercatat `support_access.used` di log audit usaha. Peran DB hanya baca dibuat bersama #76.

## 5. Batas per usaha

| Batas | Paket gratis | Alasan |
|---|---|---|
| Outlet | 1 | Paket |
| Pengguna aktif | 2 | Paket |
| Perangkat kasir per outlet | 2 | Paket |
| Produk | 10.000 | Ukuran unduhan awal perangkat |
| Permintaan API per perangkat | 60 per menit (di luar sinkron) | Melindungi server |
| Ukuran batch sinkron | 200 mutasi per permintaan | Waktu transaksi DB |

## 6. Indeks

Setiap indeks pada tabel usaha diawali `business_id`. Query laporan diberi indeks `(business_id, outlet_id, closed_at)` dan sejenisnya. Tes CI memeriksa bahwa setiap indeks baru pada tabel usaha mengikuti aturan ini.

## 7. Tes wajib

1. Untuk setiap tabel usaha, tes membuat data di usaha A, mengatur konteks ke usaha B, lalu memastikan `select`, `update`, dan `delete` tidak menyentuh data A, dan `insert` dengan `business_id` A ditolak.
2. Tes CI gagal jika ada tabel dengan kolom `business_id` yang tidak punya kebijakan RLS.
3. Tes kunci asing komposit: baris anak dengan `business_id` berbeda dari induk ditolak.

Ketiganya sudah berjalan di `apps/api/internal/platform/tenant` (tag `integration`, bagian dari `bun run check`). Tes memuat katalog Postgres, bukan daftar tulisan tangan: tabel baru otomatis ikut diuji, dan gagal jika tidak punya RLS serta tidak tercantum di daftar `exempt` beserta alasannya.

## 8. Menghapus usaha

Pemilik bisa meminta penghapusan usaha. Usaha ditandai `deleted_at`, tidak bisa diakses, dan data dihapus permanen setelah 30 hari, kecuali data yang wajib disimpan lebih lama menurut hukum (perlu tinjauan hukum; lihat `docs/architecture/security.md` bagian 5). Pemilik diberi kesempatan mengekspor data sebelumnya (CORE-36).

## 9. Hasil uji draf skema

Versi target: **PostgreSQL 18**. Draf skema sudah diterapkan dan diuji pada PostgreSQL 16 (6 Desember 2026), versi yang tersedia saat itu; uji ulang di versi 18 wajib dilakukan di Sprint 0. Hasil uji di versi 16: seluruh skema terpasang tanpa kesalahan, dan uji RLS dengan peran non-superuser menunjukkan tidak ada baris yang terlihat tanpa konteks usaha, pembaruan lintas usaha tidak berpengaruh, sisipan untuk usaha lain ditolak, dan konteks tidak bocor setelah transaksi selesai. Uji tambahan: shift terbuka kedua untuk laci yang sama ditolak, penghapusan gerakan kas ditolak pemicu, dan laci kas usaha B yang merujuk outlet usaha A ditolak kunci asing komposit.

### Uji ulang di PostgreSQL 18 (8 Desember 2026)

Dijalankan di PostgreSQL 18.7 dengan peran API `pos_app` (bukan superuser, tanpa BYPASSRLS, bukan pemilik tabel). Semua lolos; skema terpasang tanpa kesalahan lewat migrasi 0001 sampai 0003.

| Pernyataan uji di PG 16 | Tes di PG 18 |
|---|---|
| tidak ada baris terlihat tanpa konteks usaha | `TestIsolationEveryTable` (langkah 4, 37 tabel), `TestWithoutBusinessNothingIsVisible` |
| pembaruan dan penghapusan lintas usaha tidak berpengaruh | `TestIsolationEveryTable` (langkah 2 dan 3) |
| sisipan untuk usaha lain ditolak | `TestIsolationEveryTable` (langkah 3, SQLSTATE 42501) |
| konteks tidak bocor setelah transaksi selesai | `TestContextDoesNotLeakToNextTransaction` (satu koneksi, setelah commit dan rollback), `TestPanicRollsBackAndReleasesConnection` |
| shift terbuka kedua untuk laci yang sama ditolak | `TestPG18Retest`, indeks `shifts_one_open_per_drawer` |
| penghapusan gerakan kas ditolak pemicu | `TestPG18Retest`: `audit_log`, `stock_movements`, `cash_movements`, `refunds` menolak ubah dan hapus; `orders`, `order_lines`, `payments` menolak hapus |
| laci kas usaha B yang merujuk outlet usaha A ditolak kunci asing komposit | `TestPG18Retest`, `TestTenantTablesUseCompositeForeignKeys` (semua kunci asing antar tabel usaha) |

Catatan dari uji ulang: pemilik tabel superuser melewati RLS, jadi API tidak boleh berjalan sebagai pemilik. Pool memakai `SET ROLE pos_app` di setiap koneksi (`internal/platform/db`), dan tes memastikan `current_user = pos_app`.
