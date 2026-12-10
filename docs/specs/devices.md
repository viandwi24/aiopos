# Spec: Perangkat

| | |
|---|---|
| Kode | `apps/api/internal/core/devices` |
| Fitur | CORE-04 |
| Rujukan | `docs/architecture/devices-and-printing.md` · `docs/architecture/auth-and-roles.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Tablet kasir dipasangkan sekali dan dipakai siapa saja dengan PIN.

## Invarian

1. Token perangkat hanya disimpan sebagai hash; dikirim sekali saat pemasangan.
2. Perangkat yang dicabut tetap boleh menyelesaikan sinkron data tertunda.

3. Kode pasang disimpan sebagai hash berkunci, tidak pernah mentah, dan tidak masuk log audit.
4. Pasang perangkat memakai satu transaksi: kode ditandai terpakai, kode pendek diberikan, perangkat dan laci kas dibuat. Gagal di tengah tidak menghabiskan kode.

## Kontrak (server)

| Operasi | Hak | Hasil |
|---|---|---|
| `POST /v1/devices/pairing-codes` `{outlet_id, role?}` | `device.manage`, outlet harus boleh diakses | 201 `{code, expires_at}`; outlet tak dikenal atau di luar akses: 404 |
| `POST /v1/devices/pair` `{code, platform, name, app_version?}` | publik, dibatasi per IP | 201 token perangkat (sekali), `device_code` (K1...), `outlet_code` (mis. KMG; tablet membangun nomor struk offline darinya), `cash_drawer_id` |
| `POST /v1/devices/enroll` `{outlet_id, platform, name, app_version?}` | `device.manage` + `X-Business-Id` (sesi pemilik) | 201 sama dengan pasang. Hanya bila outlet belum punya perangkat aktif, selain itu 409 `enroll_not_first`. Audit pasang perangkat memuat `self_enrolled`. Lihat `tenancy.md` (K1 tanpa kode dan risiko jawaban hilang). Sebelum memanggil ini, tablet pemilik yang belum punya PIN mengatur PIN 6 digit lewat `PATCH /v1/staff/{id}` dengan sesi yang sama (id anggota diambil dari `member_id` di `GET /v1/auth/session`), supaya pemilik bisa langsung masuk di layar PIN. Urutannya PIN dulu, baru pasang, agar pasang yang gagal tidak membuang token perangkat yang hanya tampil sekali |
| `GET /v1/devices?outlet_id=` | `device.manage` | 200 `{items, idle_after_days}`: kode, nama, outlet, `last_seen_at`, `last_push_at`, `last_pull_at`, `idle`, `replaced_by_device_id`, `pending_mutations`, `status` |
| `POST /v1/devices/{id}/revoke` | `device.manage` | 204; ulang tetap 204 tanpa mengubah catatan; id asing: 404 |

**Perangkat diam dan pasang ulang (#128).** Tablet iPad yang tidak dibuka bisa kehilangan data lokalnya (WebKit menghapusnya setelah 7 hari), jadi admin perlu tahu mana yang sepi.
- Server menulis `last_push_at` pada push (termasuk `device.heartbeat`) dan `last_pull_at` pada pull atau bootstrap dari perangkat aktif, paling sering sekali per menit. Perangkat dicabut tidak menyentuhnya.
- `idle` benar untuk perangkat aktif yang sinkron terakhirnya (yang terbaru antara push, pull, dan `paired_at`) lebih tua dari `idle_after_days`. Asumsi 3 hari, env `DEVICE_IDLE_DAYS` (1 sampai 365), **perlu konfirmasi**.
- `replaced_by_device_id` terisi pada perangkat aktif bila ada perangkat aktif yang lebih baru di outlet yang sama dengan nama, peran, dan platform yang sama (tanpa beda huruf besar/kecil): kemungkinan dipasang ulang, data lokal yang lama mungkin hilang. Itu tebakan dari nama, jadi layar menulis "mungkin". Notifikasinya hilang setelah perangkat lama dicabut. Saat pasang itu terjadi, server menulis audit `device.reinstall_suspected` pada perangkat baru (id, kode, dan `pending_mutations` terakhir dari perangkat lama).

Kode galat pasang: `pairing_code_invalid`, `pairing_code_expired`, `pairing_code_used`, `device_limit` (422, maks 999 perangkat per outlet), 429 setelah 5 salah per 10 menit per IP. Percobaan yang berhasil tidak mengembalikan hitungan.
IPv6 dihitung per blok /64 (satu pelanggan memegang 2^64 alamat). Alamat IP diambil dari header `CLIENT_IP_HEADER` bila diisi dan berisi IP (hanya bila origin tertutup; staging mengosongkannya karena Traefik terbuka di LAN dan memakai `TRUSTED_PROXY_HOPS=2`), selain itu dari `X-Forwarded-For` sebanyak `TRUSTED_PROXY_HOPS` dari kanan, selain itu dari alamat TCP. `CLIENT_IP_HEADER` hanya aman bila API tidak bisa dijangkau tanpa lewat proxy itu. Salah setel: terlalu tinggi bisa dipalsukan, terlalu rendah membuat semua klien berbagi satu hitungan.

## Peran perangkat (PKG-02)

`POST /v1/devices/pairing-codes` menerima `role` (`cashier` bawaan, `customer_display`, `queue_display`, `kiosk`); peran lain ditolak 422. Kode membawa peran ke perangkat yang memakainya, dan `POST /v1/devices/pair` mengembalikan `role`. Hanya perangkat `cashier` yang mendapat laci kas (`cash_drawer_id` kosong untuk peran lain) dan dihitung ke batas perangkat paket. Peran tidak bisa diubah; ganti peran berarti pasang ulang. Token perangkat membatasi apa yang boleh dipanggil menurut peran: rute yang tidak mendaftarkan peran tertutup untuk selain kasir (403 `device_role_not_allowed`), dan `core/sync` memotong jenis mutasi dan entitas per peran (`role_not_allowed`). Tabel hak, layar masing-masing peran, dan alurnya: `docs/specs/device-roles.md`.

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

## Fitur

### CORE-04 · Pasang perangkat

**Tujuan.** Tablet kasir disiapkan sekali oleh pemilik, lalu dipakai siapa saja dengan PIN.

**Aturan bisnis**
1. Pemilik atau manajer membuat kode pasang 6 digit di admin. Kode berlaku 10 menit dan hanya sekali pakai.
2. Di perangkat baru, pengguna memasukkan kode. Perangkat terikat ke satu outlet dan satu peran. Bawaan `cashier`; peran lain (`customer_display`, `queue_display`, `kiosk`) dipilih saat membuat kode dan dijelaskan di bagian "Peran perangkat" di bawah dan di `docs/specs/device-roles.md` (PKG-02).
3. Setiap perangkat diberi kode pendek (K1, K2, …) unik per outlet. Kode ini dipakai di nomor struk.
4. Pemilik bisa mencabut perangkat dari admin. Perangkat yang dicabut menyelesaikan sinkron data yang tertunda, lalu terkunci.
5. Perangkat yang sudah terpasang tidak meminta login pemilik lagi; hanya PIN staf.

**Kriteria terima**
- [ ] Kode yang kedaluwarsa atau sudah dipakai ditolak dengan pesan yang menyebut alasannya.
- [ ] Perangkat yang dicabut tidak bisa membuat transaksi baru, tetapi transaksi yang belum tersinkron tetap terkirim.
- [ ] Daftar perangkat di admin menunjukkan waktu terakhir terlihat dan jumlah data yang belum tersinkron.
- [ ] Kode 6 digit berlaku 10 menit dan hanya sekali pakai; 5 percobaan gagal per 10 menit dari alamat IP yang sama ditolak 429 (`docs/architecture/auth-and-roles.md` bagian 7), karena permintaan pasang tidak menunjuk kode tertentu. (Asumsi, bisa dikonfigurasi; dikonfirmasi user nanti.)
- [x] Setelah perangkat dicabut, push dari perangkat itu diterima untuk ditinjau pemilik (`needs_review`, kode `device_revoked`, belum diterapkan). Semua request lain ditolak 401 `device_revoked`, tanpa menunggu token habis. Implementasi: #72.
- [x] Pemilik melihat yang ditahan (`GET /v1/devices/{id}/held-mutations`, berhalaman: `limit` bawaan 100, maksimal 500, dan `cursor` = `next_cursor` halaman sebelumnya; jumlahnya ada di `held_mutations` pada daftar perangkat), lalu menerimanya (`accept`: diterapkan lewat jalur push biasa, satu kali walau diulang) atau menolaknya (`reject`: `rejected` + `rejected_by_owner`, tidak bisa diterapkan lagi; kirim ulang dari perangkat tetap `rejected`). "Cabut + tolak data" = `POST /v1/devices/{id}/revoke` dengan `{"reject_held": true}`. Setiap keputusan masuk `audit_log` (aksi device.held.accept dan device.held.reject).
- [x] Push dari perangkat yang dicabut tidak mengubah `last_seen_at`, tidak menerapkan apa pun, dan tidak bisa dipakai untuk menyentuh data usaha lain.
