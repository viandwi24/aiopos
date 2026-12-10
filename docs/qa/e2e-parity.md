# Uji alur menyeluruh paritas (PAR-27)

Dijalankan terhadap API lokal sungguhan dengan data seed (`docs/qa/seed-spec.md` bagian 10): login sebagai pemilik Rani, setiap halaman baru dibuka di Kopi Senja Demo dan Toko Grosir Demo. Tiap halaman diperiksa: status 200, tanpa galat konsol atau galat 5xx, tanpa teks `undefined`/`NaN`/`[object Object]`, judul h1 ada, dan data seed tampak bila spek menyebutnya. Tangkapan layar ada di folder scratch sesi (tidak dikomit).

Menjalankan: setel `PARITY_E2E=1`, `PARITY_LOGIN`, `PARITY_PASSWORD`, `PARITY_RECEIPT_TOKEN` (tautan struk untuk pesanan lunas Kopi Senja Demo; buat baris `receipt_links` dengan hash SHA-256 token), jalankan API dan web (`bun run build && PORT=4174 bun run start`), lalu `bunx playwright test e2e/parity.spec.ts --workers=1` di `apps/web`. Spek dilewati tanpa `PARITY_E2E`.

| Halaman | Hasil | Catatan |
|---|---|---|
| /admin (Kopi Senja Demo) | lolos | data seed tampak |
| /admin (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/absensi (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/absensi (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/absensi/jadwal (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/absensi/jadwal (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/absensi/rekap (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/absensi/rekap (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/akuntansi/integrasi (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/akuntansi/integrasi (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/komisi (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/komisi (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/komisi/anggota (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/komisi/anggota (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/komisi/grup (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/komisi/grup (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/langganan (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/langganan (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/laporan (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/laporan (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/laporan/biaya (Kopi Senja Demo (modul mati)) | lolos | data seed tampak |
| /admin/laporan/biaya (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/laporan/kategori (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/laporan/kategori (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/laporan/pajak (Kopi Senja Demo (modul mati)) | lolos | data seed tampak |
| /admin/laporan/pajak (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/laporan/pengunjung (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/laporan/pengunjung (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/laporan/poin (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/laporan/poin (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/laporan/promo (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/laporan/promo (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/laporan/refund-batal (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/laporan/refund-batal (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/loyalti (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/loyalti (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/nomor-seri (Kopi Senja Demo (modul mati)) | lolos | data seed tampak |
| /admin/nomor-seri (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/paket (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/paket (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/pembelian/faktur-ai (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/pembelian/faktur-ai (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/pembelian/hutang (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/pembelian/hutang (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/pembelian/laporan (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/pembelian/laporan (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/pembelian/retur (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/pembelian/retur (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/pembelian/supplier (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/pembelian/supplier (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/pengaturan (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/pengaturan (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/pesan-qr (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/pesan-qr (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/produk (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/produk (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/produk/label (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/produk/label (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/profil (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/profil (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/satuan (Kopi Senja Demo (modul mati)) | lolos | data seed tampak |
| /admin/satuan (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/tipe-harga (Kopi Senja Demo (modul mati)) | lolos | data seed tampak |
| /admin/tipe-harga (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/toko-online (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/toko-online (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /admin/ulasan (Kopi Senja Demo) | lolos | data seed tampak |
| /admin/ulasan (Toko Grosir Demo (modul mati)) | lolos | data seed tampak |
| /owner (Kopi Senja Demo) | lolos | data seed tampak |
| /owner (Toko Grosir Demo) | lolos | data seed tampak |
| /admin/pelanggan/[id] (Kopi Senja Demo) | lolos | data seed tampak |
| /toko/kopi-kenangan-demo (+ /tautan) (publik) | lolos | data seed tampak |
| /struk/[token] (publik) | lolos | data seed tampak |
| /pesan/[token] (publik) | lolos | data seed tampak |
| /pesanan-toko/[token] (token tidak dikenal) (publik) | lolos | data seed tampak |
| /admin/stok/transfer/[id] | dilewati | seed belum punya transfer stok; halaman diuji unit saja |

Catatan umum: halaman fitur yang modulnya mati di usaha itu (ditandai "modul mati") menampilkan keadaan modul mati; API menjawab 409 `module_not_active` dan peramban mencatatnya di konsol, itu tidak dihitung galat.

## Bug ditemukan dan diperbaiki

1. API tidak mau menyala: `jobs: storefront.anonymize added after Start`. Pendaftaran job toko online dipindah ke sebelum `Jobs.Start` (`apps/api/cmd/api/main.go`).
2. `GET /v1/reports/taxes` dan `/fees` menjawab 500 (NULL ke kolom bukan-NULL: tarif pajak tanpa `rate_bp` pada pesanan lama). `coalesce(min(rate_bp), 0)` di `queries/reports/charges.sql`, sqlc dijalankan ulang.
3. Seed: refund menyimpan pajak dan biaya tanpa nama (layanan asli memberi nama seperti pesanannya); laporan pajak dan biaya gagal membaca. `cmd/seed/parity_history.go` kini memberi nama.
4. Seed: token QR meja 48 karakter heksa, padahal rute publik hanya menerima 22 karakter base64url, jadi QR demo selalu 404. `randomToken` di `cmd/seed/parity_kopi.go` kini membuat 22 karakter.
5. `/admin/absensi/jadwal`: `state_unsafe_mutation` (sel dibuat saat render), grid jadwal kosong. Semua sel dibuat di `fillCells`, `cell()` tidak lagi mengubah state.

## Sisa (tidak diperbaiki)

- Laporan pajak: kolom "Dasar" tampil Rp0 untuk pesanan seed karena seed tidak menyimpan `base` pada pajak; seharusnya "-" bila tidak diketahui (periksa tampilan) atau seed mengisi `base`.
- Detail pelanggan memanggil `/broadcast/customers/{id}/consent` walau modul broadcast mati (409 di konsol); halaman tetap jalan.
- Seed belum membuat transfer stok, jadi `/admin/stok/transfer/[id]` tidak terjangkau.
- `apps/api/api` (biner Go) terlacak di git; jangan menjalankan `go build ./cmd/api` tanpa `-o`.

## Putaran 2026-12-10 (gelombang terakhir, sebelum uji staging klien)

Dijalankan di HEAD e5daec5 terhadap API dan web lokal sungguhan (web: `bun run build && PORT=4174 bun run start`). Database lokal baru (`pos_e2e`, migrasi sampai 0070 lewat `MIGRATE_ON_START`), seed `seed reset` dengan `STORAGE_DRIVER=local`, semua `*_PROVIDER=mock`. Tautan struk dibuat langsung di tabel `receipt_links` (token 22 karakter base64url; token lain ditolak 404). API harus menyala dengan `CORS_ALLOWED_ORIGINS=http://localhost:4174`, kalau tidak setiap halaman gagal dengan galat CORS. Tangkapan layar ada di folder scratch sesi (`shots-final`, tidak dikomit).

`parity.spec.ts` kini punya hook `act` pada `visit` dan blok "last batch". Hasil: 91 lolos, 0 gagal. `atur-cepat.spec.ts`: 8 lolos. Halaman dan bagian baru yang diperiksa:

| Bagian | Hasil |
|---|---|
| Pengaturan > Pembayaran, "Tarif MDR" | lolos |
| Pengaturan > Pajak & layanan, "Dikenakan pada" | lolos |
| Laporan, tab "Biaya MDR" (+ /admin/laporan/mdr) | lolos |
| Komisi: tab Pembayaran, target bertingkat di grup | lolos |
| Nomor Seri: tabel selisih dan dialog impor | lolos |
| Lembar produk: bagian "Satuan", kotak "Kena biaya tambahan bertanda" | lolos |
| Toko online > Pengaturan: titik peta | lolos |
| Toko publik: foto produk dan "Buka di peta" | lolos |
| /admin/stok/transfer/[id] (transfer ada di Toko Grosir Demo, bukan Kopi) | lolos |
| Integrasi akuntansi: status "Tersambung" | lolos |
| Atur cepat dijalankan ulang di Kopi Senja Demo: modul, produk, kategori tidak berkurang | lolos |

### Bug diperbaiki

1. Panduan atur cepat mengirim `items_total` di kejadian analitik `setup_applied`; server menolak 422 (kolom tidak diizinkan). Dibuang dari kejadian itu di `apps/web/src/lib/onboarding/setup/state.svelte.ts` (tetap dikirim ke `/onboarding/complete`).
2. Seed: toko online Kopi tidak punya titik peta, jadi "Buka di peta" tidak pernah tampil. `cmd/seed/parity_kopi.go` kini mengisi lintang dan bujur contoh (Bandung).
3. Spek: `transfer stok detail` memakai usaha yang salah (seed menaruh transfer di Toko Grosir Demo) dan selalu dilewati; kini dijalankan.

### Sisa

- Database lokal lama (`pos`) punya migrasi 0064 yang tercatat dengan isi lama (checksum beda setelah penomoran ulang) sehingga API menolak menyala; pakai database baru atau buat ulang. Tidak ada kode yang salah.
- Halaman publik toko menampilkan nama varian berulang ("Es Kopi Susu · Es Kopi Susu") untuk produk bervarian tunggal; kosmetik.
