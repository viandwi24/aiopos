# PAR · Setara atau lebih baik dari Kasir Pintar dan Qasir, siap uji di staging

Status: aktif (dibuat 2026-12-10)
Pemilik: sesi agent orkestrator, atas permintaan user ("reverse-engineer Kasir Pintar dan Qasir, bangun versi kita yang setara atau lebih baik; sederhana dan kompleks boleh, plugin lengkap; siap uji di staging secepatnya; yang belum ada direncanakan dan dibangun sampai selesai")
Spec: `docs/specs/` (satu spec dibuat atau diperbarui per tugas; daftar di bawah)
ADR terkait: `docs/decisions/0007-no-delete-transactions.md`, `docs/architecture/module-system.md`
Dasar: `docs/product/research/gap-analysis-2026-12.md` (kolom "Tugas" di sana merujuk ID `PAR-xx` di sini) dan `docs/product/research/kasirpintar-backoffice-2026-12.md`.

## Tujuan

Pemilik usaha yang memakai Kasir Pintar atau Qasir bisa pindah ke produk kita tanpa kehilangan kemampuan yang mereka pakai sehari-hari: foto produk, diskon siap pakai, multi satuan dan harga grosir, tipe pelanggan, pemasukan dan pengeluaran lain beserta laba rugi, impor dan ekspor massal, komisi staf, laporan pengunjung, ulasan toko, toko online dengan kurir, bundel, pajak ganda, dan seterusnya. Semua kemampuan baru yang bukan kebutuhan semua usaha datang sebagai modul yang mati secara bawaan dan tidak menambah satu langkah pun di alur kasir saat mati. Prinsip produk tetap: sesederhana Qasir atau Kasir Pintar untuk warung; fleksibel lewat modul. Seluruh hasil bisa diuji penguji di staging dengan data demo untuk setiap fitur baru.

## Di luar lingkup

- Penyedia nyata (kurir, QRIS, WhatsApp, Jurnal.id, pengenal teks faktur, kontrak agregator): hanya lapisan tiruan di belakang antarmuka (pola penyedia tiruan di bawah). Tarif, fee, teks hukum, dan detail API penyedia tidak ditulis dari ingatan (aturan keras 8).
- Yang tercatat "Sengaja tidak" atau "Butuh keputusan" di gap analysis bagian 6: PPOB, pinjaman, referral dan misi, saldo deposit, FIFO dan LIFO, edit dan hapus transaksi, reset data selektif, captcha unduh laporan, selfie absensi, aplikasi desktop terbungkus, warna menu backoffice.
- Uji di perangkat fisik (printer Bluetooth, tablet nyata) dan aplikasi iOS native.
- Produksi. Hanya staging (`deploy/staging`).

## Aturan kerja untuk semua tugas

Setiap tugas dikerjakan satu agent Sonnet tanpa konteks lain. Baca dulu: `AGENTS.md`, `docs/architecture/module-system.md` (bila tugas modul), `DESIGN.md` (bila ada UI), spec yang disebut tugasnya, dan skill di `.claude/skills/` yang disebut (`add-feature`, `add-endpoint`, `db-migration`, `add-mutation`, `money-change`, `review`).

1. **Irisan vertikal**: migrasi, query sqlc, domain, handler, OpenAPI, klien (`bun run gen`), UI (admin dan kasir bila perlu), tes, spec. Satu agent memiliki satu irisan.
2. **Cabang dan worktree sendiri** per tugas (`par-NN-<slug>`). Jangan mengedit berkas di luar bagian "Area milik" kecuali "Titik bersama" di bawah.
3. **Modul**: mati secara bawaan; kunci modul terdaftar di `apps/api/cmd/api/modules.go` dan berkas `modules_<nama>.go` sendiri; paket Go di `apps/api/internal/modules/<nama>` hanya mengimpor `internal/core/<domain>/api`; tabel modul berawalan nama modul, wajib `business_id` dan RLS (skill `db-migration`); data di `orders.ext` hanya di kunci modul sendiri; UI lewat slot yang sudah ada. Modul baru butuh: izin di `apps/api/internal/platform/auth/permission.go` dan `apps/web/src/lib/auth/permissions.ts`, baris harga di penagihan (`docs/specs/billing.md`), ikon di `apps/web/src/lib/platform/module-icons.ts`, entri menu di `apps/web/src/lib/shell/nav.ts` dengan `module: "<kunci>"`, pesan Indonesia di `apps/web/src/lib/messages/<nama>.ts` yang didaftarkan di `id.ts`. Bukti "tanpa langkah tambahan saat mati": tes yang menjalankan alur kasir inti dengan semua modul baru mati dan aktif (`newSalesWorld` menyalakan semua modul terdaftar).
4. **Pola penyedia tiruan** (contoh: `apps/api/internal/modules/marketplace/provider`, `onlineorders`, `broadcast`; konfigurasi di `apps/api/internal/platform/config/config.go`): antarmuka Go di `provider/`, implementasi `mock` dan `none`, variabel `<NAMA>_PROVIDER` (`mock` atau `none`), `<NAMA>_MOCK_WEBHOOK_SECRET` (minimal 16 byte; bawaan dev tetap, staging hanya jika diisi, produksi menolak `mock`), halaman admin menunjukkan label "Mode uji (tiruan)". Tiruan harus bisa dipicu oleh penguji dari layar (tombol simulasi) tanpa alat luar.
5. **Uang** (hitungan total, pajak, biaya, diskon, pembulatan, refund): skill `money-change`; hitungan hanya di `sales/money` (Go) dan `packages/contracts/src/money` (TS); tambah vektor di `packages/contracts/test-vectors/money` (vektor lama tidak diubah); lulus di Go dan TS.
6. **Tidak ada hapus** untuk pesanan, pembayaran, refund, gerakan kas dan stok, dan catatan keuangan baru: koreksi = baris baru yang merujuk baris lama (ADR-0007). Pemicu `forbid_change` dan `forbid_delete` ditambahkan di migrasi tabel baru yang menyimpan fakta uang.
7. **Sinkron**: kasir tidak memanggil `fetch`; tulisan ke outbox lewat skill `add-mutation`; entitas baru di pull diberi tipe di `packages/contracts` dan `packages/sync`. Data yang tidak perlu di perangkat tidak dikirim (contoh: harga modal).
8. **Seed demo hanya diubah oleh PAR-25**. Setiap tugas menulis bagian `## Data demo` di spec-nya yang merinci data apa yang harus ada (nama, nilai, jumlah) supaya PAR-25 bisa membuatnya; tes tugas memakai fixture sendiri.
9. **Selesai** = spec diperbarui di PR yang sama, `bun run check:changed` hijau (dan `bun run check` penuh bila menyentuh uang, sinkron, RLS, pembayaran), tes isolasi RLS memakai `pos_app` untuk setiap tabel baru, tangkapan layar atau keluaran tes dilampirkan di bagian "Bukti selesai", dan kotak centang tugas di berkas ini dicentang. Uang, sinkron, RLS, pembayaran, unggah berkas, dan titik masuk publik: tinjauan agent terpisah (skill `review`) yang tidak menulis kodenya sebelum digabung (tugas yang wajib ditandai "Tinjau").
10. **Teks pengguna Indonesia, kode dan komentar Inggris**. Konten bantuan Indonesia diperbarui di `docs/help/` oleh PAR-28, bukan oleh tugas.
11. **Ketuk-ketuk**: fitur baru di kasir tidak boleh menambah ketukan di penjualan tunai umum (produk, Bayar, Uang pas = 3). Fitur opsional hanya tampil bila datanya ada (pola `table-badge.svelte`).
13. **Pengaturan meniru pesaing** (keputusan user 10 Des 2026): bentuk pengaturan (field, pilihan, cara hitung, contoh simulasi) boleh langsung meniru yang teramati di `docs/product/research/kasirpintar-backoffice-2026-12.md` tanpa riset ulang: pajak default (%), biaya layanan (%), pembulatan (pembagi, ke atas), MDR per metode atau kartu (%), toggle struk, masa aktif QR. Angkanya diisi pemilik dan bawaannya kosong atau mati. Tarif pajak, MDR, atau biaya yang berlaku hukum tidak ditulis sebagai nilai bawaan (aturan keras 8); contoh di teks bantuan memakai angka netral seperti 10% atau Rp100.
12. Bila spec dan kode bertentangan, atau perubahan menyentuh internal lebih dari satu domain di luar yang disebut tugas, atau perlu dependensi baru: berhenti dan lapor ke orkestrator (jangan menebak). Tugas yang menyebut area lintas domain (PAR-23) sudah diizinkan untuk area yang disebut saja.

## Titik bersama dan protokol penggabungan

Berkas ini disentuh banyak tugas di gelombang yang sama. Aturannya supaya agent paralel tidak bertabrakan:

| Berkas | Aturan |
|---|---|
| `docs/architecture/openapi.yaml` | Tambah blok path dan skema **di akhir bagian tag milik tugas** (tag baru untuk modul baru). Jangan menata ulang. Setelah rebase jalankan `bun run gen`; jangan menyelesaikan konflik di berkas hasil generate |
| `packages/contracts/gen/*`, `apps/api/internal/http/gen/*`, `**/store/*`, `*.gen.ts` | Dihasilkan. Pada konflik: ambil versi main lalu `bun run gen` ulang |
| `apps/api/internal/platform/auth/permission.go`, `apps/web/src/lib/auth/permissions.ts` | Hanya menambah baris di akhir daftar |
| `apps/api/cmd/api/modules.go`, `apps/web/src/lib/shell/nav.ts`, `apps/web/src/lib/messages/id.ts`, `apps/web/src/lib/platform/module-icons.ts` | Hanya menambah satu baris atau satu blok kecil di akhir |
| `docs/PROJECT.md` (tabel asumsi), `AGENTS.md` (Gotchas) | Hanya menambah baris di akhir |
| `db/AGENTS.md` | Tambah satu butir per migrasi di akhir |
| `apps/pos/src/lib/cashier/engine.ts` dan `cart.ts` | Pemilik tunggal per gelombang (disebut di tugas). Tugas lain di gelombang yang sama tidak menyentuhnya |

Migrasi: runner menolak celah nomor (`apps/api/internal/platform/db/migrate_test.go`, kasus "gap"). Karena itu nomor di bawah dibagi sekarang dan **orkestrator menggabungkan tugas dalam satu gelombang berurutan menurut nomor migrasi**. Tugas yang ternyata tidak butuh migrasinya memberi tahu orkestrator, yang menomori ulang migrasi yang belum digabung dan sesudahnya (berkas yang belum digabung boleh diganti nomornya). Tugas yang butuh migrasi tambahan meminta nomor berikutnya ke orkestrator. Migrasi yang sudah digabung tidak pernah diubah.

Gelombang digabung setelah semua tugasnya hijau, oleh orkestrator: `bun run gen`, `bun run check` penuh, lalu deploy ke staging dan `deploy/staging/smoke.sh`. Tinjauan terpisah mengikuti kolom "Tinjau".

## Peta gelombang

Maksimal lima tugas paralel per gelombang. P1 lebih dulu.

| Gel. | Isi | Tugas | Migrasi |
|---|---|---|---|
| 0 | Staging memakai semua penyedia tiruan sekarang (tanpa kode produk) | PAR-00 | — |
| 1 | P1 inti: foto dan logo, diskon siap pakai, keuangan sederhana dan laba rugi, pelanggan impor dan laporan, produk ekspor dan aksi massal | PAR-01, 02, 03, 04, 05 | 0043 `files`, 0044 `discount_presets`, 0045 `finance`, 0046 `customer_imports` (PAR-05 tanpa migrasi) |
| 2 | P1 modul ritel (multi satuan, tipe pelanggan) dan P2 laporan, komisi, ulasan | PAR-06, 07, 08, 09, 10 | 0047 `units`, 0048 `price_types`, 0049 `staff_commission`, 0050 `receipt_reviews` (PAR-08 tanpa migrasi); 0051 `purchasing_returns` milik PAR-13 |
| 3 | P2 pendalaman modul: QR order, poin, pembelian, absensi, label dan varian | PAR-11, 12, 13, 14, 15 | 0051 `purchasing_returns` (PAR-13), 0052 `attendance_location` (PAR-14), 0053 `qr_order_advanced` (PAR-11), 0054 `loyalty_advanced` (PAR-12); PAR-15 tanpa migrasi |
| 4 | P2 besar: pajak dan biaya ganda, bundel, toko online, akun dan struk lanjutan | PAR-16, 17, 18, 19 | 0055 `storefront` dan 0056 `storefront_shipping` (PAR-18), 0057 `account_receipt_advanced` (PAR-19), 0059 `taxes_and_fees` (PAR-16), 0061 `retail_bundles` (PAR-17) |
| 5 | P3: IMEI, Jurnal.id tiruan, AI invoicing tiruan, kumpulan kecil | PAR-20, 21, 22, 23 | 0062 `imei` (PAR-20), 0058 `accounting_sync` (PAR-21), 0060 `purchasing_invoice_scans` (PAR-22), 0063 `small_batch` (PAR-23) |
| 6 | Kesiapan staging: deploy dan env, seed demo, smoke dan panduan penguji, tinjauan independen dan QA, sinkron dokumen | PAR-24, 25, 26, 27, 28 | — |

Nomor di tabel adalah berkas nyata di `db/migrations` (0043 sampai 0063, urut tanpa celah); nomor sebelum penomoran ulang yang tertulis di judul tugas di bawah bisa berbeda.

Staging dideploy setelah setiap gelombang (bukan hanya Gelombang 6), supaya penguji bisa mulai menguji P1 sementara gelombang berikutnya berjalan.

## Ringkasan area milik (anti tabrakan)

| Tugas | Area milik utama |
|---|---|
| PAR-00 | `deploy/staging/compose.yaml`, `deploy/README.md` |
| PAR-01 | `apps/api/internal/platform/storage/` (baru), `core/catalog` (kolom gambar), `core/platform` (logo, penyimpanan), `apps/web/.../admin/produk/+page.svelte`, `.../pengaturan` tab Struk, tile produk kasir (`apps/pos/src/lib/cashier/components/` produk), `packages/ui/print` (logo) |
| PAR-02 | `core/sales` (preset), apps/web/.../admin/pengaturan (baru) tab baru "Diskon", `apps/pos/src/lib/cashier/discounts.ts` dan dialog diskon |
| PAR-03 | `core/reports/finance*.go` (baru), `core/cash` hanya baca, apps/web/.../admin/keuangan/ (baru) (baru), `.../admin/laporan/laba-rugi`, `.../laporan/nilai-stok` |
| PAR-04 | `core/customers` (impor, laporan), apps/web/.../admin/pelanggan/impor (baru), `.../laporan/pelanggan` |
| PAR-05 | `core/catalog` (ekspor, aksi massal, impor stok), apps/web/.../admin/produk/massal/ (baru) (halaman baru), `.../stok/impor` |
| PAR-06 | `apps/api/internal/modules/units/` (baru), `apps/pos/src/lib/modules/units/` (baru), pemilik `cart.ts` dan `engine.ts` pada Gelombang 2 |
| PAR-07 | `apps/api/internal/modules/pricetypes/` (baru), `apps/pos/src/lib/modules/pricetypes/` (baru), `core/customers` (kolom tipe) |
| PAR-08 | `core/reports/*` (laporan baru saja), `apps/web/.../admin/laporan/*` |
| PAR-09 | `apps/api/internal/modules/commission/` (baru), `.../admin/komisi/` |
| PAR-10 | `core/receipts` (ulasan), `apps/web/src/routes/(public)/struk/[token]`, `.../admin/ulasan/` |
| PAR-11 | `modules/fnbqrorder`, `.../admin/pesan-qr`, `(public)/pesan/[token]` |
| PAR-12 | `modules/loyalty`, `.../admin/loyalti`, `apps/pos/src/lib/modules/loyalty` |
| PAR-13 | `modules/purchasing`, `.../admin/pembelian/*` |
| PAR-14 | `modules/attendance`, `.../admin/absensi/*`, `apps/pos/src/lib/modules/attendance` |
| PAR-15 | apps/web/.../admin/produk/label/ (baru) (baru), pembuat varian di sheet produk (`product-sheet` admin), `packages/ui` komponen barcode |
| PAR-16 | `core/sales/money`, `packages/contracts/src/money`, vektor uang, `core/platform` (pengaturan pajak dan biaya), pemilik `engine.ts` Gelombang 4 |
| PAR-17 | `apps/api/internal/modules/bundles/` (baru), `apps/pos/src/lib/modules/bundles/` (baru) |
| PAR-18 | `apps/api/internal/modules/storefront/` (baru), `apps/web/src/routes/(public)/toko/` (baru), `.../admin/toko-online/` (baru) |
| PAR-19 | `core/tenancy` (profil, ganti password), apps/web/.../admin/pengaturan (baru) (profil, Struk lanjutan), `apps/pos` (bunyi QRIS) |
| PAR-20 | `apps/api/internal/modules/imei/` (baru), `apps/pos/src/lib/modules/imei/` (baru) |
| PAR-21 | `modules/accounting` (sambungan), `.../admin/akuntansi/integrasi` |
| PAR-22 | `modules/purchasing` (faktur AI), `.../admin/pembelian/faktur-ai` |
| PAR-23 | Daftar kecil lintas domain; area per butir di brief |
| PAR-24 | `deploy/`, `docs/engineering/ci-cd-and-environments.md` |
| PAR-25 | `apps/api/cmd/seed/*`, `docs/qa/seed-spec.md` |
| PAR-26 | docs/demo/staging-parity-checklist.md (baru) (baru), `deploy/staging/smoke.sh`, `deploy/staging/` skrip uji |
| PAR-27 | docs/qa/review-parity.md (baru) (baru), perbaikan temuan di area asal |
| PAR-28 | `docs/help/*`, `docs/product/feature-catalog.md`, `docs/specs/README.md`, `docs/delivery/open-questions.md`, `docs/delivery/roadmap.md`, `docs/PROJECT.md` |

---

## Gelombang 0 · Staging aktif sekarang

### PAR-00 · Semua penyedia tiruan dan modul hidup di staging (S, P1)

Temuan: `deploy/staging/compose.yaml` hanya meneruskan variabel dasar ke `api`. `PAYMENT_PROVIDER`, `BILLING_*`, `ONLINE_ORDERS_*`, `BROADCAST_*`, `MARKETPLACE_*`, `WEBHOOK_SECRET` tidak diteruskan, sehingga di staging semua penyedia tiruan itu `none` dan modul Tahap 2 dan 3 tidak bisa dicoba (QRIS, penagihan, pesanan online, broadcast, marketplace, webhook keluar).

Tugas:
- [ ] Tambahkan ke environment service `api` di `deploy/staging/compose.yaml`: `OTP_MODE`, `PAYMENT_PROVIDER`, `PAYMENT_MOCK_WEBHOOK_SECRET`, `BILLING_PROVIDER`, `BILLING_MOCK_WEBHOOK_SECRET`, `BILLING_ENFORCE` (bawaan `false`), `ONLINE_ORDERS_PROVIDER`, `ONLINE_ORDERS_MOCK_WEBHOOK_SECRET`, `BROADCAST_PROVIDER`, `BROADCAST_MOCK_WEBHOOK_SECRET`, `BROADCAST_TOKEN_SECRET`, `BROADCAST_WEB_BASE_URL`, `MARKETPLACE_PROVIDER`, `MARKETPLACE_MOCK_WEBHOOK_SECRET`, `WEBHOOK_SECRET`. Semua bentuk `${NAMA:-}` (bukan `:?`, supaya deploy tidak patah bila kosong), nilai hanya di Dokploy.
- [ ] Perbarui tabel variabel di `deploy/README.md` (nama, dipakai oleh, wajib, catatan; tanpa nilai) dan bagian "Variabel lingkungan staging".
- [ ] Rahasia dibuat acak minimal 32 byte untuk `BROADCAST_TOKEN_SECRET` dan `WEBHOOK_SECRET`, berbeda satu sama lain dan dari `SESSION_SECRET` (aturan di `config.go`).
- [ ] Verifikasi: `/health` hijau setelah deploy; di admin staging nyalakan modul pesanan online dan marketplace, tombol simulasi mereka berfungsi; QRIS simulator di kasir jalan; `deploy/staging/smoke.sh` hijau.

Area milik: `deploy/staging/compose.yaml`, `deploy/README.md`. Tanpa migrasi. Catatan: nilai rahasia dipasang oleh manusia di Dokploy (agent tidak membaca `.env` dan tidak menulis rahasia).

Kriteria terima: staging dengan `COMPOSE_PROFILES=web` menjalankan QRIS tiruan dan semua modul Tahap 2 dan 3 yang bergantung penyedia tiruan; tidak ada nilai rahasia di repo; `bun run check` hijau.

---

## Gelombang 1 · P1 inti

Pemilik `engine.ts` dan `cart.ts` di gelombang ini: tidak ada (PAR-01 dan PAR-02 hanya menyentuh komponen tampilan dan `discounts.ts`).

### PAR-01 · Foto produk, logo usaha, penyimpanan (M, P1) · jenis core · Tinjau

Spec: perbarui `docs/specs/catalog.md` (bagian Foto produk), `docs/specs/receipts.md` (logo), `docs/specs/platform.md` (penyimpanan dan kuota). Migrasi **0043**.

Tujuan: pemilik mengunggah foto per produk dan logo usaha; foto tampil di tile kasir dan admin; logo tampil di struk cetak, struk digital, dan toko online nanti; halaman pemakaian penyimpanan menunjukkan terpakai dari kuota. Foto selalu opsional: produk tanpa foto tampil seperti sekarang.

Langkah:
- [x] Migrasi 0043: `files` (id UUIDv7 dari klien, `business_id`, `kind` `product_image|logo`, `storage_key`, `content_type`, `bytes`, `width`, `height`, `sha256`, `created_by`, `created_at`, tanpa hapus; diarsipkan lewat `archived_at`), kolom `product_variants.image_file_id` atau `products.image_file_id` (pilih di produk), `business_settings.logo_file_id`, `business_settings.storage_quota_bytes` (bawaan 524288000, asumsi Q20). RLS dan tes isolasi.
- [x] `apps/api/internal/platform/storage/`: antarmuka `Store` (`Put`, `Open`, `Delete`-internal-saja), driver `local` (volume) dan `s3`, `none`. Variabel `STORAGE_DRIVER` (`local|s3|none`), `STORAGE_LOCAL_DIR`, `STORAGE_MAX_BYTES` (bawaan 2 MB per berkas), `S3_*` bila `s3` (nama dari `.env.example`). Kunci berkas acak, di bawah awalan `business_id`; tidak pernah dari nama berkas pengguna.
- [x] Domain: `POST /v1/files` (multipart; izin `catalog.manage` untuk foto produk, `settings.manage` untuk logo). Terima hanya JPEG, PNG, WebP (cek byte awal, bukan ekstensi); tolak SVG dan lainnya; batas ukuran; ubah ukuran sisi server ke dua versi (thumbnail 256 px, penuh maksimal 1024 px) dan buang EXIF; kuota dicek (409 `storage_quota_exceeded`). `GET /v1/files/{id}` dan versi thumbnail dilayani dengan `Cache-Control` privat dan `Content-Disposition` aman; `GET /v1/storage/usage` (terpakai, kuota, jumlah berkas).
- [x] Sinkron: produk membawa `image_url` kecil (thumbnail) dan versi penuh bila diminta; perangkat menyimpan thumbnail di Cache API (bukan IndexedDB inti) dan tetap berfungsi tanpa gambar saat offline. Kasir tidak memanggil `fetch` untuk transaksi; gambar tile adalah aset baca-saja lewat `<img>` bertoken perangkat atau URL bertanda tangan berumur pendek.
- [x] Logo: `business_settings.logo_file_id`; `packages/ui/print` mencetak logo (bitmap ESC/POS 1-bit ditiru dari thumbnail logo di sisi perangkat) bila `receipt_show_logo`; struk digital (`GET /v1/public/receipts/{token}`) membawa URL logo publik bertoken.
- [x] Admin: sheet produk punya unggah foto (seret atau pilih, pratinjau, ganti, lepas); tab Struk punya unggah logo; halaman `/admin/pengaturan/data` menampilkan bagian "Penyimpanan" (terpakai dan kuota, tanpa tombol beli).
- [x] Kasir: tile produk menampilkan thumbnail bila ada; tidak menambah ketukan.
- [x] Tes: unggah berkas bukan gambar ditolak; SVG ditolak; berkas di atas batas ditolak; kuota; isolasi RLS (usaha lain tidak bisa membaca kunci); produk tanpa foto tetap jalan; offline tanpa gambar.

Kriteria terima: unggah foto produk lalu muncul di tile kasir setelah sinkron; logo tampil di struk digital dan pratinjau cetak; tidak bisa mengunggah berkas non-gambar atau lebih dari batas; usaha B tidak bisa membuka berkas usaha A; pemakaian penyimpanan tampil benar; `bun run check` hijau.

Data demo: 6 produk berfoto (gambar kecil sintetis bawaan repo), logo "Kopi Senja Demo".

### PAR-02 · Diskon siap pakai (master diskon) (M, P1) · jenis core

Spec: perbarui `docs/specs/sales.md` CORE-12 (bagian Diskon siap pakai). Migrasi **0044**.

Tujuan: pemilik membuat daftar diskon bernama (mis. "Member 10%", "Potongan Rp5.000") dan kasir memilihnya satu ketukan di dialog diskon. Hasilnya tetap diskon biasa (persen atau nominal) pada baris atau pesanan; tidak mengubah hitungan uang. Batas per peran dan persetujuan supervisor tetap berlaku.

Langkah:
- [x] Migrasi 0044: `discount_presets` (id UUIDv7, `business_id`, `name`, `kind` `percent|amount`, `value_bp` atau `amount`, `scope` `order|line|both`, `enabled`, `sort`, `archived_at`), RLS. Tidak ada hapus (diarsipkan).
- [x] Domain `core/sales` atau `core/catalog` (pilih yang sudah punya penulisan pengaturan; satu domain saja): CRUD preset, izin `discount.manage` (pemilik, manajer), audit `discount.preset_created|updated|archived`, `change_log` entitas `discount_preset`.
- [x] Sinkron: preset sampai ke perangkat (entitas `discount_preset`, hanya yang `enabled`).
- [x] Kasir (`apps/pos/src/lib/cashier/discounts.ts` dan dialog diskon): daftar preset di atas ketikan manual; memilih preset mengisi jenis dan nilai, alasan otomatis `preset:<nama>`; batas peran dan PIN supervisor berjalan seperti diskon manual. Bila belum ada preset, dialog identik dengan sekarang.
- [x] Admin: tab "Diskon" di `/admin/pengaturan` (tambah, ubah, urutkan, nonaktifkan, arsipkan).
- [x] Server memvalidasi hanya sebagai diskon biasa (CORE-12); alasan `preset:` tidak memberi kewenangan baru.
- [x] Tes: preset persen dan nominal pada baris dan pesanan; batas peran; pilih preset tanpa preset aktif = tidak ada perubahan UI; vektor uang tidak berubah.

Kriteria terima: kasir memilih "Member 10%" dalam dua ketukan dari dialog diskon; diskon di atas batas peran tetap meminta PIN supervisor; laporan diskon menunjukkan alasan `preset:Member 10%`; tidak ada vektor uang baru yang gagal.

Data demo: 4 preset (2 persen, 2 nominal) di usaha demo.

### PAR-03 · Keuangan sederhana, Laba Rugi, nilai persediaan (M, P1) · jenis core · Tinjau

Spec: baru docs/specs/finance.md (baru) (domain keuangan sederhana; masukkan ke `docs/specs/README.md`), perbarui `docs/specs/reports.md`. Migrasi **0045**.

Tujuan: pemilik mencatat pemasukan dan pengeluaran lain di luar shift (sewa, listrik, gaji, beli bahan tanpa PO) per kategori, dan melihat Laba Rugi sederhana (penjualan bersih, HPP, laba kotor, pengeluaran lain, pemasukan lain, laba bersih) serta nilai persediaan (stok x modal). Tidak butuh modul akuntansi; bila `finance.accounting` aktif, catatan ini ikut jurnal sebagai entri manual (di luar tugas ini: cukup kejadian `finance.entry_recorded` yang bisa dilanggani).

Langkah:
- [x] Migrasi 0045: `finance_categories` (id, `business_id`, `name`, `kind` `income|expense`, `archived_at`; bawaan: Sewa, Listrik dan air, Gaji, Bahan dan belanja, Transport, Lain-lain, Pemasukan lain), `finance_entries` (id, `business_id`, `outlet_id` boleh null, `kind`, `category_id`, `amount` bigint > 0, `occurred_on` date, `note`, `created_by`, `voids_entry_id` boleh null, `created_at`; pemicu `forbid_change` dan `forbid_delete`; koreksi = entri pembalik dengan `voids_entry_id`). RLS.
- [x] Domain `core/reports/finance*.go` (atau `core/cash` bila lebih dekat; satu domain, `finance` api): `GET/POST /v1/finance/entries`, `POST /v1/finance/entries/{id}/void` (baris pembalik dengan alasan), `GET/POST /v1/finance/categories`. Izin `finance.manage` (pemilik, manajer), baca `report.view`. Audit setiap catat dan batal. Ekspor xlsx dan csv.
- [x] Laporan: `GET /v1/reports/profit-loss?from&to&outlet_id` = `net_sales` - HPP (dari `cost_snapshot`; `lines_without_cost` ditampilkan) = laba kotor; dikurangi pengeluaran lain; ditambah pemasukan lain; laba bersih. Memakai kueri ringkasan penjualan yang sama (filter harus tetap sama dengan `SalesTotals`). `GET /v1/reports/stock-value?outlet_id` = per varian dilacak: `on_hand` x `cost` (varian tanpa modal ditandai), total.
- [x] Admin: halaman `/admin/keuangan` (daftar, catat cepat: jumlah, kategori, tanggal, catatan), `/admin/laporan/laba-rugi`, `/admin/laporan/nilai-stok`; tambahkan ke daftar laporan dan menu "Laporan" (bukan butir menu baru bila bisa digabung di Laporan; tidak menambah butir menu admin saat semua modul mati melebihi 12 + 1).
- [x] Tes: angka laba rugi cocok dengan ringkasan penjualan dan laporan per produk untuk rentang yang sama (fixture tetap); pembatalan entri menghasilkan net nol; tak ada hapus; RLS; cakupan outlet; angka laba disembunyikan tanpa `report.view_profit`.

Kriteria terima: laba bersih = laba kotor - pengeluaran lain + pemasukan lain; entri tidak bisa dihapus atau diubah, hanya dibalik; nilai persediaan sama dengan jumlah saldo x modal; semua cocok di fixture uji.

Data demo: 12 entri bulan berjalan (sewa, listrik, gaji, beberapa pemasukan lain), satu entri dibalik.

### PAR-04 · Pelanggan: impor, ekspor, laporan (M, P1) · jenis core

Spec: perbarui `docs/specs/customers.md`. Migrasi **0046**.

Tujuan: pindahan dari Kasir Pintar membawa data pelanggan lewat Excel; pemilik melihat laporan per pelanggan.

Langkah:
- [x] Migrasi 0046: `customer_imports` (log impor seperti `product_imports`: id, `business_id`, `filename`, `created`, `updated`, `skipped`, `errors`, `created_by`, `created_at`), RLS.
- [x] `POST /v1/customers/imports` (multipart, `mode`, `dry_run`, `on_existing`), `GET /v1/customers/imports/template?format=xlsx|csv`; kolom: nama, nomor HP, catatan, batas kasbon. Nomor HP dinormalkan seperti `customer.upsert` (0812, +62, 62); nomor ganda di berkas ditolak pada baris kedua; nomor yang sudah ada = lewati atau perbarui; batas 5.000 baris, 2 MB; laporan kesalahan per baris. Izin `customer.manage`. Layar mengingatkan persetujuan nomor HP (CORE-30 aturan 4).
- [x] `GET /v1/customers/export?format=xlsx|csv` (izin `customer.manage`; tanpa hash atau data internal).
- [x] Laporan `GET /v1/reports/customers?from&to&outlet_id&sort`: per pelanggan jumlah transaksi, total belanja, rata-rata, terakhir datang, sisa kasbon; ekspor melalui `GET /v1/reports/customers/export`. Mengikuti aturan rentang dan cakupan outlet laporan lain; pesanan batal tidak dihitung, refund dikurangkan pada hari refund.
- [x] Admin: tombol Impor dan Ekspor di `/admin/pelanggan`, halaman `/admin/pelanggan/impor` (unggah, pratinjau kesalahan, konfirmasi), laporan di `/admin/laporan/pelanggan`.
- [x] Tes: impor 1.000 baris < 30 detik; impor ulang tidak ganda; nomor tak valid ditolak dengan nomor baris dan kolom; angka laporan = jumlah dari `GET /v1/orders?customer_id`.

Kriteria terima: file contoh Kasir Pintar (nama dan HP) bisa diimpor; laporan pelanggan cocok dengan riwayat; impor tidak mengubah kasbon yang ada.

Data demo: 60 pelanggan (10 dengan kasbon), berkas contoh impor di `docs/demo/`.

### PAR-05 · Produk: ekspor Excel, impor edit massal, aksi massal, impor stok (M, P1) · jenis core

Spec: perbarui `docs/specs/catalog.md` (CORE-10 lanjutan), `docs/specs/stock.md`. Tanpa migrasi bila memungkinkan (jika perlu, minta nomor ke orkestrator; nomor tersisa mengikuti urutan gelombang).

Tujuan: pemilik mengekspor semua produk ke Excel, mengeditnya, dan mengimpornya kembali untuk memperbarui nama, harga, modal, kategori, barcode, stok minimal, dan status aktif; memilih banyak produk lalu mengarsipkan, memulihkan, memindah kategori, atau mengubah harga dan stok minimal sekaligus; mengimpor penyesuaian stok dari Excel.

Langkah:
- [x] `GET /v1/products/export?format=xlsx|csv&include_archived` (kolom sama dengan templat impor plus `id`, `status`); izin `catalog.manage`; modal hanya untuk `report.view_profit` atau `catalog.manage`.
- [x] Perluas impor: kolom `id` atau `sku` mengidentifikasi baris; mode `on_existing: update_all` memperbarui nama, kategori, harga, modal, barcode, `min_stok`, `aktif`; tetap tanpa hapus; baris tanpa perubahan `skip`. Perubahan harga tercatat di audit (peristiwa audit perubahan harga seperti jalur biasa).
- [x] `POST /v1/products/bulk` `{ids, action: archive|restore|set_category|price_adjust|set_min_stock, payload}` (maksimal 500 id; satu transaksi; `If-Match` tidak dipakai, hasil per id); `price_adjust` = ubah persen atau nominal, pembulatan rupiah bulat, tidak negatif; audit per aksi.
- [x] `POST /v1/stock/imports` (kolom: sku atau barcode, jumlah fisik atau selisih, catatan): membuat satu penyesuaian (gerakan alasan `adjustment`) per varian di `outlet_id`; `dry_run`; laporan kesalahan per baris.
- [x] Admin: halaman baru `/admin/produk/massal` (tabel dengan pilih banyak, bilah aksi, tombol Ekspor dan Impor edit) dan `/admin/stok/impor`. **Jangan mengubah `/admin/produk/+page.svelte`** (milik PAR-01 di gelombang ini); tambahkan tautan ke halaman baru lewat halaman Produk hanya setelah PAR-01 digabung (orkestrator menyambung).
- [x] Tes: ekspor lalu impor ulang tanpa edit = nol perubahan; edit harga lewat Excel = pembaruan dan entri audit; aksi massal 500 id < 5 detik; impor stok membuat gerakan yang benar.

Kriteria terima: siklus ekspor-edit-impor tidak membuat produk ganda; aksi massal tidak menghapus apa pun; semua aksi tercatat di audit; impor stok menghasilkan gerakan dengan rujukan impor.

Data demo: berkas contoh ekspor yang diedit di `docs/demo/`.

---

## Gelombang 2 · P1 modul ritel dan P2 laporan, komisi, ulasan

Pemilik `cart.ts` dan `engine.ts` di gelombang ini: **PAR-06**. PAR-07 menyentuhnya hanya lewat titik sambung kecil yang disepakati (di bawah) dan digabung sesudah PAR-06.

### PAR-06 · Modul `retail.units`: multi satuan, konversi, harga grosir (L, P1) · Tinjau

Spec: baru docs/specs/modules/retail-units.md (baru). Migrasi **0047**. Kunci modul `retail.units`, nama "Satuan dan grosir", mati bawaan.

Tujuan: satu barang bisa dijual dalam beberapa satuan (pcs, lusin, dus, kg, ons, gram) dengan faktor konversi ke satuan dasar dan harga per satuan, plus harga bertingkat berdasar jumlah (grosir: beli 12 harga lebih rendah). Stok selalu dalam satuan dasar. Bila modul mati atau produk tidak punya satuan tambahan, kasir identik dengan sekarang.

Aturan inti (tuliskan di spec, tanpa tebakan):
1. Setiap varian punya satuan dasar (teks, mis. "pcs"). Satuan tambahan: nama, `factor` ke satuan dasar (bilangan bulat > 0, atau desimal tiga angka untuk berat: kg, ons, gram, liter, ml bawaan daftar), `price` per satuan (rupiah bulat), barcode opsional.
2. Baris pesanan menyimpan `unit_name`, `unit_factor`, `qty` (dalam satuan itu) di `order_lines.ext["retail.units"]`; harga satuan baris = harga satuan yang dipilih. Pengurangan stok = `qty x factor` di satuan dasar. Modul tidak mengubah hitungan `sales/money` (harga satuan adalah masukan); tidak ada vektor uang baru. Vektor konversi stok baru di packages/contracts/test-vectors/stock-units (baru) (Go dan TS).
3. Harga bertingkat: daftar `(min_qty, price)` per satuan; harga dipilih dari jumlah di baris (qty dalam satuan itu). Tanpa tingkat = harga satuan biasa. Server memverifikasi bahwa harga baris sama dengan harga yang diizinkan oleh satuan atau tingkat (atau diskon biasa), selain itu ditandai `price_unverified` untuk ditinjau (pola `discount_unapproved` di `loyalty-promo.md`).
4. Refund memulihkan stok dalam satuan dasar proporsional; batal sama.
5. Pembelian dan resep tidak berubah di v1 (tetap satuan stok); dicatat sebagai batas.

Langkah:
- [x] Migrasi 0047: `units_variant_units` (id, `business_id`, `variant_id`, `name`, `factor` numeric(12,3), `price`, `barcode`, `sort`, `archived_at`), `units_price_tiers` (id, `business_id`, `unit_id` atau varian dasar, `min_qty` numeric(12,3), `price`), RLS dan tes isolasi.
- [x] Paket `apps/api/internal/modules/units/` + `cmd/api/modules_units.go`: CRUD admin (`catalog.manage`), kejadian untuk gerakan stok satuan dasar, validasi `ext` (skema JSON sederhana), verifikasi harga di `order.complete` lewat pelanggan/validasi modul (tanpa kait sinkron baru; bila perlu kait, minta tinjauan CTO).
- [x] Sinkron: entitas `variant_units` ikut produk; kasir menghitung lokal (offline).
- [x] Kasir: `apps/pos/src/lib/modules/units/`: bila produk punya satuan tambahan, mengetuk produk membuka pilihan satuan satu ketukan (satuan dasar terpilih bawaan, ketukan kedua mengonfirmasi hanya jika ada lebih dari satu satuan aktif; produk tanpa satuan tambahan = tidak ada perubahan). Slot baru `cashier.product_unit_picker` didaftarkan lewat PR kecil di inti yang disebut di tugas ini dan ditinjau CTO. PAR-06 memiliki `cart.ts` dan `engine.ts`: tambahkan titik sambung `resolveLinePrice(line, ctx)` dan `lineStockQty(line)` yang dipakai juga PAR-07.
- [x] Admin: bagian "Satuan" di sheet produk (ditampilkan hanya bila modul aktif; **tambahkan lewat slot `admin.settings`/panel modul, bukan mengubah `produk/+page.svelte`**), halaman `/admin/satuan` (daftar produk bersatuan, tingkat harga).
- [x] Impor produk: kolom opsional `satuan dasar`, `satuan N`, `faktor N`, `harga satuan N` hanya dibaca bila modul aktif; sel kosong tidak mengubah; ekspor memuatnya.
- [x] Tes: konversi stok (1 dus = 12 pcs terjual 2 = -24), refund proporsional, harga bertingkat di tepi `min_qty`, kasir inti dengan modul aktif dan mati (`newSalesWorld`), RLS, offline.

Kriteria terima: menjual 2 dus (faktor 12) mengurangi stok 24 pcs dan struk menampilkan "2 dus"; qty 12 pcs memakai harga grosir; modul mati = kasir tidak berubah satu ketukan pun; tidak ada vektor uang yang gagal.

Data demo: 5 barang bersatuan (mie instan pcs/dus, beras kg/karung, minyak L, dll.), dua dengan tingkat harga grosir.

Bukti selesai (PAR-06): `TestUnits*` 7 tes integrasi hijau (stok 2 dus = -24 pcs, refund, harga ditandai, RLS, modul mati), konversi lulus vektor `stock-units` di Go dan TS, `apps/pos/src/lib/modules/units/units.test.ts` 5 tes (modul mati tidak berubah satu ketukan pun, tepi `min_qty`, gabung baris, barcode satuan, harga tipe + satuan tambahan), `bun scripts/check.ts docs` hijau. Susulan (migrasi 0068): kolom satuan di impor dan ekspor produk, bagian "Satuan" di sheet produk, dan harga satuan per outlet; tes `TestUnitsImport*`, `TestUnitsColumnsAreIgnoredWithoutTheModuleHook`, `TestUnitsOutletPrice*` hijau.

### PAR-07 · Modul `retail.price_types`: tipe pelanggan dan harga per tipe (M, P1) · Tinjau

Spec: baru docs/specs/modules/retail-price-types.md (baru). Migrasi **0048**. Kunci `retail.price_types`, nama "Tipe pelanggan dan harga", mati bawaan. Bergantung pada titik sambung `resolveLinePrice` dari PAR-06 (digabung sesudahnya; kerjakan paralel, rebase sebelum penggabungan).

Tujuan: pemilik membuat tipe pelanggan (Umum, Reseller, Grosir, Member) dan menetapkan harga per tipe pada produk; pelanggan punya satu tipe; saat pelanggan dipilih di keranjang, harga baris mengikuti tipenya. Tanpa pelanggan atau tanpa harga tipe = harga biasa.

Aturan: v1 berlaku untuk satuan dasar saja (harga per tipe per satuan tambahan = batas v1); harga tipe menggantikan harga varian, bukan diskon; perubahan tipe pelanggan setelah baris dibuat tidak mengubah baris; harga outlet (PKG-01) menang atas harga tipe? Putusan: **harga tipe menang bila ada, lalu harga outlet, lalu harga varian**; catat di spec dan di `docs/PROJECT.md` sebagai asumsi.

Langkah:
- [x] Migrasi 0048: `pricetypes_types` (id, `business_id`, `name`, `sort`, `archived_at`), `pricetypes_variant_prices` (`business_id`, `type_id`, `variant_id`, `price`), `customers.type_id` (nullable, tipe pelanggan; kolom milik inti tetapi hanya dibaca modul; catat di spec), RLS.
- [x] Paket `apps/api/internal/modules/pricetypes/`: CRUD tipe dan harga (`catalog.manage`), penetapan tipe di pelanggan (`customer.manage`), verifikasi harga di server (pola `price_unverified` seperti PAR-06), `ext["retail.price_types"]` di pesanan menyimpan `type_id` dan nama tipe.
- [x] Sinkron: tipe dan harga tipe ke perangkat; `type_id` pelanggan ikut entitas `customer` (perluas `DeviceCustomer` secara kompatibel ke belakang).
- [x] Kasir `apps/pos/src/lib/modules/pricetypes/`: saat pelanggan dipilih, baris keranjang dihitung ulang lewat `resolveLinePrice`; chip tipe tampil di header keranjang (slot `cashier.order_header`); tidak ada langkah tambahan.
- [x] Admin: `/admin/pelanggan` kolom tipe (lewat slot), halaman `/admin/tipe-harga` (tipe, matriks harga per produk dengan impor Excel kolom `harga:<tipe>`).
- [x] Impor pelanggan (PAR-04) membaca kolom `tipe` bila modul aktif: tambahkan hook pada impor lewat antarmuka kecil di `customers/api` (jangan ubah internal PAR-04; koordinasi: PAR-04 sudah digabung di Gelombang 1).
- [x] Tes: harga tipe di keranjang, ganti pelanggan = hitung ulang, tanpa pelanggan = harga biasa, urutan prioritas harga, modul mati tidak mengubah apa pun, RLS.

Kriteria terima: pelanggan "Reseller" mendapat harga reseller di keranjang; mengganti ke "Umum" mengembalikan harga; baris yang sudah dibayar tidak berubah; server menandai harga yang tidak sesuai tipe.

Data demo: 3 tipe, harga tipe untuk 10 produk, 6 pelanggan bertipe.

### PAR-08 · Laporan tambahan: kategori, refund dan batal, pengunjung, poin, promosi (M, P2) · jenis core

Spec: perbarui `docs/specs/reports.md`. Migrasi **0049**: tidak dipakai (kueri per jam hanya membaca baris yang sudah disaring `orders_closed`; nomor dikembalikan ke orkestrator).

Langkah:
- [x] `GET /v1/reports/sales-by-category` (jumlah, nilai, diskon, bersih per kategori; jumlah total = laporan per produk).
- [x] `GET /v1/reports/refunds-voids` (daftar refund dan batal: pesanan, item, nilai, pelaku, penyetuju, alasan; ringkasan per alasan dan per pelaku).
- [x] `GET /v1/reports/visitors?group=hour|weekday|day|month` (pesanan lunas per jam lokal, hari dalam minggu, hari, atau bulan; zona waktu usaha; rata-rata nilai).
- [x] Laporan poin dan promosi untuk usaha `loyalty.promo`: `GET /v1/reports/loyalty-points` dan `/promo-usage`; hanya aktif bila modul menyala (409 `module_not_active` bila mati; baca lewat `loyalty/api`, jangan mengimpor internal modul).
- [x] Ekspor xlsx dan csv untuk semuanya (aturan ekspor yang ada), admin: tab baru di `/admin/laporan` (Kategori, Refund dan batal, Pengunjung) tanpa menambah butir menu.
- [x] Tes: angka kategori cocok dengan laporan per produk; refund dihitung pada hari refund; jam lokal benar untuk WIB, WITA, WIT.

Kriteria terima: jumlah per kategori sama dengan total per produk; laporan pengunjung menyebut jam tersibuk; semua dapat diekspor.

Data demo: pesanan tersebar di jam dan hari berbeda (PAR-25).

Bukti selesai: `go test -tags=integration ./cmd/api -run TestExtra` hijau (rekonsiliasi dengan ringkasan, per produk, kasir; refund pada hari refund; jam, hari, tanggal untuk WIB, WITA, WIT; poin dan promo; 409 modul mati; ekspor xlsx dan csv). `go test ./internal/http ./internal/core/reports ./internal/modules/loyalty` hijau. `apps/web`: `bun run check` hijau (396 tes). Tab poin dan promo di admin belum dibuat (hanya API dan ekspor); butir tab sesuai rencana (Kategori, Refund dan batal, Pengunjung) selesai.

### PAR-09 · Modul staff-commission: komisi staf (M, P2)

Spec: baru docs/specs/modules/staff-commission.md (baru). Migrasi **0049** (dinomori ulang oleh orkestrator). Kunci modul staff-commission (titik di antara staff dan commission), nama "Komisi staf".

Tujuan: pemilik menetapkan komisi per staf atau grup (persen dari penjualan bersih, atau per produk atau kategori), dan melihat laporan komisi per periode.

Aturan: komisi dihitung dari penjualan bersih baris yang dikerjakan staf (kasir yang menutup pesanan, atau staf yang ditandai di baris untuk jasa; v1: kasir penutup), pada hari penjualan; refund mengurangi pada hari refund (seperti laporan inti); hasil adalah laporan, bukan pembayaran; uang tidak disentuh (tidak masuk shift atau jurnal). Basis hitung: tabel `commission_ledger` ditulis oleh pelanggan kejadian `order.paid` dan `refund.created` (idempoten, pola `dailytally`).

Langkah:
- [x] Migrasi 0049: `commission_groups` (nama, `rate_bp` default), `commission_rules` (`group_id`, `scope` `all|category|product`, `target_id`, `rate_bp`), `commission_members` (`membership_id`, `group_id`, `valid_from`, `valid_to`), `commission_ledger` (id, `business_id`, `membership_id`, `order_id`, `refund_id` boleh null, `base_amount`, `rate_bp`, `amount` boleh negatif untuk refund, `occurred_at`), pemicu tanpa ubah dan hapus pada ledger, RLS.
- [x] Paket `apps/api/internal/modules/commission/`: CRUD admin (izin `commission.manage`), pelanggan kejadian, `GET /v1/commission/report?from&to&membership_id` dan ekspor. Pembulatan komisi: setengah ke atas per baris, rupiah bulat (catat di spec).
- [x] Admin `/admin/komisi` (grup, aturan, anggota, laporan dengan ekspor); kasir tidak berubah.
- [x] Tes: komisi persen, aturan per kategori mengalahkan aturan umum, refund mengurangi, kejadian ganda tidak menghitung dua kali, modul mati tidak menulis ledger, RLS.

Kriteria terima: laporan komisi per staf per periode cocok dengan penjualan bersih x persen untuk fixture; refund muncul sebagai baris negatif pada hari refund.

Data demo: 2 grup komisi, 3 staf, pesanan untuk setiap staf.

Bukti selesai: spec `docs/specs/modules/staff-commission.md` (pembulatan setengah ke atas per baris, aturan 11 dan 12). Migrasi 0049 (4 tabel, RLS, buku tanpa ubah dan hapus). Izin `commission.manage` terdaftar di `auth-and-roles.md`, `permission.go`, `permissions.ts`. `cd apps/api && DATABASE_URL=... go test -tags=integration -run TestCommission ./cmd/api/` hijau (persen, produk > kategori > semua > bawaan, persen 0, refund negatif pada hari refund dengan persen penjualan, kejadian ganda, pembulatan 15 dan -8, staf di luar grup, grup diarsipkan, modul mati tidak menulis dan tidak dihitung ulang, RLS dan cakupan outlet, validasi admin, ekspor); `go test ./internal/modules/commission` (pembulatan, prioritas aturan, pembagian pajak dalam harga); `go test -tags=integration ./internal/platform/... ./internal/http` hijau (termasuk isolasi RLS tabel baru sebagai `pos_app`). Web: `/admin/komisi` (Laporan, Grup dan aturan, Anggota), `bun test` lib/commission hijau, biome bersih. Belum diuji di peramban. Perlu tinjauan agent terpisah (uang, RLS).

### PAR-10 · Penilaian toko dan kritik saran dari struk digital (M, P2) · jenis core

Spec: perbarui `docs/specs/receipts.md` (CORE-22 lanjutan "Ulasan"). Migrasi **0050**.

Tujuan: pembeli yang membuka struk digital bisa memberi bintang 1 sampai 5 dan kritik saran; pemilik melihat rata-rata dan daftar ulasan.

Aturan: satu ulasan per struk (token); tanpa nomor HP atau nama pembeli (anonim; kolom nama opsional "Nama panggilan"); batas panjang 500 karakter; batas laju per IP seperti struk digital (60 per menit) dan 5 ulasan per jam per IP; token struk kedaluwarsa = tidak bisa menilai; ulasan tidak dihapus oleh pemilik, hanya disembunyikan dari ringkasan (`hidden_at`, dengan alasan, di audit); tidak ada data pribadi di ulasan. Fitur menyala lewat pengaturan usaha `receipt_reviews_enabled` (bawaan mati, satu saklar di tab Struk).

Langkah:
- [x] Migrasi 0050: `receipt_reviews` (id, `business_id`, `order_id`, `rating` 1..5, `comment`, `nickname`, `created_at`, `hidden_at`, `hidden_reason`), unik per pesanan, RLS (baca publik lewat jalur token seperti `receipt_token_lookup`, tanpa tahu usaha), `business_settings.receipt_reviews_enabled`.
- [x] Endpoint publik `POST /v1/public/receipts/{token}/review` (tanpa login, CORS seperti struk) dan jawaban struk membawa `review` (sudah dinilai atau belum, bila fitur menyala); admin `GET /v1/reviews` (izin `report.view`), `POST /v1/reviews/{id}/hide`.
- [x] Halaman struk `(public)/struk/[token]` menambah blok "Nilai toko ini" hanya bila fitur menyala; setelah mengirim tampil terima kasih.
- [x] Admin: `/admin/ulasan` (rata-rata, sebaran bintang, daftar, saring bintang), kartu di beranda admin bila ada ulasan baru; pengaturan di tab Struk.
- [x] Tes: tak bisa menilai dua kali, token salah 404, kedaluwarsa, laju, RLS, struk tanpa fitur = halaman identik dengan sekarang.

Kriteria terima: pembeli menilai dari tautan struk; pemilik melihat ulasan dan rata-rata; fitur mati = halaman struk tidak berubah.

Data demo: 25 ulasan sintetis dengan sebaran bintang.

Bukti selesai: spec `docs/specs/receipts.md` bagian "Ulasan dari struk digital". Keputusan: menyembunyikan ulasan memakai izin baru `review.manage` (pemilik dan manajer; terdaftar di `docs/architecture/auth-and-roles.md`), bukan `report.view`; saklar memakai `settings.manage` lewat `PUT /v1/reviews/settings` (tersimpan langsung, bukan lewat `PATCH /v1/settings`, supaya tidak menyentuh domain platform). Tes: `apps/api/cmd/api/receipt_reviews_integration_test.go` (5 tes di atas Postgres sebagai `pos_app`), `apps/api/internal/http/receipts_handlers_test.go` (batas 5 per jam), `apps/web/src/lib/reviews/api.test.ts`. Tinjauan agent terpisah masih diperlukan (titik masuk publik).

---

## Gelombang 3 · P2 pendalaman modul

### PAR-11 · QR Order lanjutan (M, P2) · modul `fnb.qr_order` · Tinjau (titik masuk publik dan pembayaran)

Spec: perbarui `docs/specs/modules/fnb-qr-order.md`. Migrasi **0053**.

Langkah:
- [x] Masa aktif QR: pengaturan `token_ttl_hours` (tanpa batas, 3, 6, 12, 24); token yang lewat masa aktifnya dijawab "QR kedaluwarsa" dan meja memakai token baru otomatis saat tagihan meja baru dibuat atau lewat tombol "Ganti QR" yang ada.
- [x] Bayar sekarang: pilihan di pengaturan modul `pay_mode` `later|now`; `now` membuat tagihan QRIS lewat penyedia pembayaran yang ada (tiruan di staging) untuk pesanan QR; halaman pelanggan menampilkan kode QRIS dan status; pesanan baru masuk ke kasir sebagai sudah dibayar bila lunas (pola `payment_intents`, tanpa jalur uang baru; pembayaran yatim tetap berlaku). Bila penyedia `none`, pilihan `now` tidak tersedia.
- [x] Ketersediaan menu: item `available` per produk untuk QR (saklar "Habis" cepat di admin) dan opsi "menu QR hanya kategori terpilih".
- [x] Notifikasi: pesanan QR baru memicu bunyi dan lencana di kasir (slot `cashier.bill_list`), tanpa mengubah alur.
- [x] Tes: TTL, bayar sekarang dengan webhook tiruan, produk habis ditolak, batas laju, RLS, modul mati tidak berubah.

Kriteria terima: QR yang kedaluwarsa tidak bisa memesan; pelanggan membayar QRIS tiruan dari halaman dan kasir menerima pesanan lunas; item habis tidak muncul di halaman.

Data demo: meja dengan QR, satu QR kedaluwarsa, satu produk habis.

Bukti selesai (PAR-11): migrasi 0053; spec `docs/specs/modules/fnb-qr-order.md` (aturan 15-19, bagian Data demo). `go test -tags=integration -run TestQr ./cmd/api/` hijau (masa aktif, token baru saat tagihan baru, habis dan kategori, bayar sekarang sampai tagihan lunas dengan webhook tiruan, tagihan kedaluwarsa, simulasi 404 saat mati); isolasi RLS tabel baru lewat tes isolasi seluruh tabel. `apps/pos`: `prepaid.test.ts`, `qr-order.test.ts`, `units.test.ts`, `pricetypes.test.ts` hijau. `apps/web`: `view.test.ts`. Perubahan kecil di luar area: `core/payments` (`GuestCharges`), `core/sales/api/lines.go` (`QuoteOrder`), izin `qrorder.availability`. Catatan: total bayar sekarang memakai pengaturan pajak saat kirim (hubungan dengan PAR-16); pesanan lunas sampai ke kasir saat ada yang membaca status. Tinjauan agent terpisah masih diperlukan (titik masuk publik, pembayaran).

### PAR-12 · Loyalti lanjutan: poin per barang, tukar jadi barang, impor dan reset poin (M, P2) · modul `loyalty.promo`

Spec: perbarui `docs/specs/modules/loyalty-promo.md`. Migrasi **0054** (nomor bergeser; 0053 milik tugas lain). Izin baru `loyalty.points_bulk`; tanpa mutasi baru.

Langkah:
- [x] Aturan poin per produk atau kategori (`loyalty_point_rules`: cakupan, poin per satuan atau per kelipatan rupiah); bila tak ada aturan = perilaku sekarang. Ditulis di pelanggan kejadian `order.paid` yang sudah ada (jangan mengubah urutan jaminan idempoten); refund menarik proporsional.
- [x] Hadiah barang: katalog hadiah (`loyalty_rewards`: varian dan biaya poin); menukar poin menjadi baris gratis (harga 0, alasan `modul:hadiah:<id>`) lewat diskon baris 100% (tetap diskon biasa; `discount_unapproved` bila tak lolos verifikasi); stok berkurang seperti penjualan.
- [x] Impor dan set poin dari Excel (`POST /v1/loyalty/points/import`, baris koreksi `adjust` dengan alasan; tidak menimpa, menambah baris), reset massal = baris koreksi menolkan saldo (alasan wajib), aktif atau nonaktif massal per pelanggan.
- [x] Kasir: panel `cashier.payment_panel` menampilkan hadiah yang bisa ditukar bila saldo cukup; tidak ada langkah bila tidak ada hadiah.
- [x] Tes: poin per kategori, hadiah barang mengurangi stok dan poin, impor mengoreksi saldo, reset tidak menghapus riwayat, urutan kejadian.

Kriteria terima: kategori "Kopi" memberi 2 poin per gelas; hadiah "Kopi gratis" ditukar 50 poin; impor poin menghasilkan baris koreksi dengan alasan.

Data demo: aturan per kategori, 3 hadiah, pelanggan dengan saldo beragam.

Bukti selesai (PAR-12): `go test ./internal/modules/loyalty` (tes aturan poin, batas luapan); `go test -tags=integration ./cmd/api -run 'TestLoyalty|TestModuleDiscounts'` hijau (poin per kategori dan produk, hadiah barang mengambil poin dan lolos verifikasi, refund mengembalikan poin hadiah, impor mengoreksi saldo dengan alasan, impor ulang tidak mengubah, reset tidak menghapus riwayat, member nonaktif, isolasi RLS `loyalty_point_rules` dan `loyalty_rewards` sebagai `pos_app`); `bun test` pos dan web hijau; tab laporan Poin dan Promo di `/admin/laporan`.

### PAR-13 · Pembelian lanjutan: retur ke supplier, HPP rata-rata, impor dan ekspor supplier, laporan (M, P2) · modul `inventory.purchasing`

Spec: perbarui `docs/specs/modules/inventory-purchasing.md`. Migrasi **0051**.

Langkah:
- [x] Retur ke supplier: dokumen `purchase_returns` (draf, kirim; gerakan stok `purchase_return` negatif di outlet; potong hutang supplier atau nota kredit `supplier_credits` yang bisa dipakai membayar tagihan berikutnya); tanpa hapus; audit.
- [x] Metode HPP rata-rata bergerak: pengaturan `cost_method` `last|average` di modul (bawaan `last`); rata-rata dihitung saat terima barang (`average_cost` di `purchasing_variant_costs`, pembulatan rupiah setengah ke atas); `variants.cost` diperbarui oleh modul sesuai metode; `cost_snapshot` baris pesanan memakai modal terkini seperti sekarang. Perubahan metode tidak menulis ulang riwayat. (FIFO dan LIFO tidak dibangun, Q19.)
- [x] Impor dan ekspor supplier (xlsx, csv).
- [x] Laporan pembelian per periode dan supplier (`GET /v1/purchasing/report`, ekspor).
- [x] Tes: retur mengurangi stok dan hutang, rata-rata bergerak untuk tiga penerimaan harga berbeda (vektor di spec), metode `last` tidak berubah, RLS.

Kriteria terima: retur 5 unit menurunkan stok 5 dan hutang sesuai harga; rata-rata modal benar untuk contoh di spec; laporan pembelian cocok dengan daftar pembelian.

Data demo: 2 retur, penerimaan dengan harga berbeda per varian, 5 supplier.

Bukti selesai (PAR-13): spec `docs/specs/modules/inventory-purchasing.md` (retur, HPP rata-rata dengan vektor tiga penerimaan, impor dan ekspor supplier, laporan, "Data demo"); `docs/architecture/events.md` (`purchase_return.sent`). Migrasi 0051 (6 tabel dengan RLS, alasan gerakan stok `purchase_return`, cara bayar `credit`). Keputusan: metode rata-rata selalu memperbarui `variants.cost` (kotak "Perbarui harga pokok" disembunyikan), dasar rata-rata adalah `variants.cost` dengan stok di tangan; pembayaran lewat nota kredit bukan kas dan tidak diterbitkan ke akuntansi; jurnal akuntansi retur belum ada (batas, di spec). Migrasi berikutnya yang menulis ulang daftar alasan stok atau cara bayar harus mempertahankan `purchase_return` dan `credit`. Tes: `DATABASE_URL=... go test -tags=integration -run TestPurchasing ./cmd/api/` hijau (retur menurunkan stok dan hutang, nota kredit dan sisa, rata-rata tiga penerimaan, `last` tidak berubah, impor dan ekspor supplier, laporan cocok dengan daftar, cakupan outlet dan isolasi RLS); `go test ./internal/modules/purchasing` (vektor rata-rata). Web: `/admin/pembelian/retur`, `/admin/pembelian/laporan`, impor/ekspor dan pengaturan metode di halaman Supplier, "Pakai nota kredit" di Hutang; `svelte-check` dan biome bersih. Belum diuji di peramban. Perlu tinjauan agent terpisah (uang, stok, RLS).

### PAR-14 · Absensi lanjutan: radius lokasi, lembur, jadwal massal (M, P2) · modul `staff.attendance`

Spec: perbarui `docs/specs/modules/staff-attendance.md`. Migrasi **0052**. Selfie tidak dibangun (Q21).

Langkah:
- [x] Koordinat outlet (disimpan di tabel modul `staff_attendance_locations`, bukan `outlets`, supaya modul tidak mengubah tabel inti; diatur di tab Rekap admin Absensi) dan radius `attendance_radius_m` 20 sampai 300; tablet membaca lokasi perangkat bila izin diberikan dan mengirim hanya `distance_m` yang dihitungnya sendiri (koordinat staf tidak pernah dikirim, jadi tidak masuk log mutasi); server menandai `outside_radius` (tidak menolak; pemilik meninjau); tanpa koordinat outlet atau tanpa izin lokasi = tidak diperiksa dan label "lokasi tidak diperiksa". Lokasi tidak disimpan di luar nilai jarak dan flag (hanya `distance_m`, bukan koordinat mentah staf) demi privasi; catat di spec.
- [x] Lembur: jam di atas jadwal harian dihitung `overtime_minutes` di rekap; hari libur nasional dan cuti belum (batas).
- [x] Jadwal massal: terapkan satu pola jadwal ke banyak staf sekaligus (`POST /v1/staff-attendance/schedules/bulk`).
- [x] Rekap dan ekspor menambah kolom `distance_m`, `outside_radius`, `overtime_minutes`.
- [x] Tes: radius tepat di batas, tanpa lokasi, lembur lintas tengah malam (aturan di spec), jadwal massal idempoten, RLS.

Kriteria terima: absen di luar radius ditandai; rekap menunjukkan lembur; jadwal massal ke 10 staf dalam satu langkah.

Data demo: koordinat outlet demo, absen di dalam dan di luar radius, lembur.

Bukti selesai (PAR-14): spec `docs/specs/modules/staff-attendance.md` (aturan 11 sampai 13, bagian "Retensi dan privasi lokasi", "Data demo"). Migrasi 0052 (kolom `attendance_radius_m`, tabel `staff_attendance_locations` dengan RLS dan pemicu `change_log`, kolom `distance_m` dan `outside_radius` pada baris absen yang tetap hanya-tambah). Keputusan: koordinat outlet di tabel modul (bukan `outlets.latitude`), jadi PAR-19 membuat kolom `outlets.latitude/longitude` sendiri bila perlu; tablet yang mengukur jarak (bukan server) karena payload mutasi tersimpan di log sinkron; tidak ada izin atau jenis mutasi baru (`attendance.manage` dan `staff.attendance.clock` dipakai ulang, payload diperluas, tercatat di `offline-sync.md`). Tes: `go test ./internal/modules/attendance` (lembur termasuk lintas tengah malam), `go test -tags=integration -run TestAttendance ./cmd/api` (radius tepat 100 m di dalam dan 101 m di luar, tanpa lokasi, koordinat dihapus, lembur di rekap, jadwal massal 10 staf idempoten dan cakupan outlet, isolasi RLS tabel baru sebagai `pos_app`), `bun test` di `apps/pos/src/lib/modules/attendance` (jarak haversine, payload hanya `distance_m`).

### PAR-15 · Label, barcode, pembuat varian dua dimensi (M, P2) · jenis core

Spec: perbarui `docs/specs/catalog.md` (Barcode dan label, Pembuat varian). Tanpa migrasi bila memungkinkan.

Langkah:
- [x] Pembuatan barcode di klien admin: Code 128, EAN-13 (dengan angka periksa), EAN-8, QR; fungsi murni di `packages/ui` (tanpa dependensi baru bila bisa; jika perlu, minta persetujuan sebelum menambah paket) dengan tes terhadap contoh bertanda.
- [x] `/admin/produk/label`: pilih produk (atau varian), jumlah salinan, ukuran kertas label (templat bawaan 58 mm, 33x15 mm, A4 3x8), kolom isi (nama, harga, barcode); cetak lewat dialog cetak peramban (CSS cetak); ekspor gambar barcode (PNG) per varian. Barcode kosong: tombol "Buatkan barcode internal" (kode EAN-13 internal berawalan 2, unik per usaha, memakai pengecekan SKU unik).
- [x] Pembuat varian: di sheet produk admin, "Buat dari dua atribut" (mis. Warna: Merah, Biru x Ukuran: S, M, L) menghasilkan varian bernama "Merah / S" dengan harga dan modal bawaan dari input; hanya antarmuka (varian tetap model CORE-08). **Sheet produk admin diubah oleh PAR-15 di gelombang ini (PAR-01 sudah digabung).**
- [x] Tes: angka periksa EAN-13, panjang Code 128, kombinasi atribut maksimal 100 varian, SKU unik.

Kriteria terima: label tercetak dengan barcode yang bisa dipindai kamera kasir (`camera.ts`); dua atribut 3x3 membuat 9 varian dalam satu langkah.

Data demo: 10 produk berbarcode, 1 produk bervarian 3x3.

---

## Gelombang 4 · P2 besar

Pemilik `engine.ts` dan `cart.ts` di gelombang ini: **PAR-16** (uang). PAR-17 menyentuhnya hanya lewat titik sambung dari PAR-06.

### PAR-16 · Pajak ganda, biaya tambahan, laporan pajak dan biaya (L, P2) · jenis core (uang) · Tinjau

Spec: perbarui `docs/specs/sales.md` CORE-13, `docs/specs/reports.md`, `docs/architecture/data-model.md` bagian 4 (urutan hitungan). Migrasi **0059**. Skill `money-change` wajib.

Tujuan: usaha dengan beberapa pajak (mis. PPN 11% dan PB1 10%) atau biaya tambahan bernama (kemasan Rp1.000, biaya admin 2%) bisa mengaturnya; default tetap satu tarif pajak dan satu biaya layanan sehingga usaha biasa tidak melihat perubahan.

Aturan (tulis lengkap di spec dengan contoh angka; tidak boleh ditebak):
1. Daftar pajak bernama (`tax_rates`: nama, `rate_bp`, `compound` benar atau salah, `applies_to` `all|product_flag`), daftar biaya (`fees`: nama, `kind` `percent|amount`, `value`, `taxable`, `order_types`). Pajak tunggal `tax_rate_bp` yang sekarang diperlakukan sebagai satu pajak bernama "Pajak" (migrasi data; perilaku identik).
2. Urutan: harga baris, diskon, biaya layanan, biaya tambahan, pajak (tiap pajak dihitung dari dasar yang sama kecuali `compound`), pembulatan. Rincian di `data-model.md` bagian 4 dan di spec; pembulatan rupiah per langkah mengikuti aturan yang ada.
3. Pesanan menyalin tarif saat dibuat (aturan 6 CORE-13). Struk menampilkan setiap pajak dan biaya sebagai baris.
4. Tarif pajak adalah tanggung jawab pemilik; tidak ada nilai bawaan selain mati (Q9, aturan keras 8).

Langkah:
- [x] Migrasi 0059 (disederhanakan: daftar pajak dan biaya disimpan jsonb di `business_settings`, rincian per pesanan di `orders.charges` dan `refunds.charges`, tanpa tabel baru; satu pajak lama tetap `tax_rate_bp` dengan nama bawaan "Pajak").
- [x] Vektor uang baru di `packages/contracts/test-vectors/money` (dua pajak, majemuk, biaya persen dan tetap, biaya kena pajak, pembulatan, bebas pajak, mode harga sudah termasuk pajak). Implementasi Go `sales/money` dan TS `packages/contracts/src/money` lulus semuanya. Tinjauan terpisah wajib.
- [x] Server memvalidasi total pesanan terhadap hitungan sendiri seperti sekarang; `GET /v1/settings` dan `PATCH` memperluas pengaturan (kompatibel).
- [x] Admin: tab Uang di `/admin/pengaturan`: bagian "Pajak" dan "Biaya tambahan" dengan tambah baris; satu pajak = tampilan sekarang.
- [x] Kasir: tidak ada langkah baru; struk dan ringkasan bayar menampilkan baris tambahan; pemilik `engine.ts` gelombang ini.
- [x] Laporan: `GET /v1/reports/taxes` (per pajak: dasar dan jumlah, bersih refund pada hari refund) dan `/fees` (per biaya); ekspor.
- [x] Tes: seluruh vektor lama tetap hijau tanpa diubah; vektor baru hijau di Go dan TS; pesanan lama tidak berubah; refund proporsional atas pajak dan biaya ganda.

Kriteria terima: usaha dengan satu pajak menghitung identik dengan sebelumnya (semua vektor lama lulus); usaha dengan PPN dan PB1 menghasilkan total sesuai contoh di spec di perangkat dan server; refund mengembalikan pajak dan biaya proporsional.

Data demo: usaha demo kedua dengan dua pajak dan satu biaya kemasan.

Bukti selesai (PAR-16): migrasi 0059; spec `docs/specs/sales.md` CORE-13 (aturan 7-12, contoh angka, Data demo), `docs/specs/reports.md`, `docs/architecture/data-model.md` bagian 4.2, README vektor (V20-V23), `docs/specs/modules/fnb-qr-order.md`. Vektor baru V20-V23 lulus di Go (`go test ./internal/core/sales/money/`) dan TS (`bun test` di `packages/contracts`); semua vektor lama tidak diubah dan tetap lulus. Go integrasi (`apps/api/cmd/api/taxes_fees_integration_test.go`, Postgres sebagai `pos_app`): dua pajak dan satu biaya dari penjualan sampai refund proporsional, laporan pajak dan biaya, struk digital, pengaturan bolak-balik dan sinkron ke tablet, dan tagihan bayar-sekarang QR memakai angka yang dikutip walau pengaturan berubah. `apps/pos`: `pricing.test.ts`, `refund.test.ts` (dua pajak dan biaya). `apps/web`: tab Uang (bagian Pajak tambahan dan Biaya tambahan), laporan Pajak dan Biaya. Perubahan kecil di luar area: `core/receipts` (baris pajak dan biaya), `modules/accounting` (biaya tambahan sebagai pendapatan), `modules/fnbqrorder` dan `core/sales/api/lines.go` (blok tarif), `packages/ui/print` (baris pajak dan biaya). Susulan (migrasi 0068): `applies_to product_flag` dibuat. Tanda `fee_flag` di produk dan salinannya di baris pesanan, vektor V28 sampai V30 (Go dan TS sama), `TestFeeForFlaggedProductsOnlyFromSaleToRefund`, tes POS `pricing.test.ts` dan `refund.test.ts`, pilihan "Dikenakan pada" di Pengaturan > Uang dan kotak tanda di sheet produk. Catatan: split per item ditolak bila ada biaya tetap. Tinjauan agent terpisah masih diperlukan (uang).

### PAR-17 · Modul `retail.bundles`: paket (bundel) (M, P2) · Tinjau (stok)

Spec: baru docs/specs/modules/retail-bundles.md (baru). Migrasi **0061** (nomor bergeser dari 0057). Kunci `retail.bundles`, nama "Paket".

Tujuan: satu produk jual "Paket Hemat" terdiri dari beberapa varian dengan jumlah tertentu; harga paket sendiri; stok komponen berkurang saat dijual.

Aturan: paket adalah produk bertanda `bundle` (kolom di tabel modul, bukan di inti); baris pesanan paket satu baris dengan `ext["retail.bundles"] = {components: [{variant_id, qty}]}` (salinan saat jual); stok komponen dikurangi lewat pelanggan kejadian `order.paid` (gerakan alasan `bundle`), dikembalikan saat refund proporsional; stok paket sendiri tidak dilacak; modal paket = jumlah modal komponen (snapshot); laporan per produk menampilkan paket sebagai baris sendiri (komponen tidak digandakan, catat di spec).

Langkah:
- [x] Migrasi 0061: `bundles_products` (tanda paket), `bundles_items` (`business_id`, `product_id`, `component_variant_id`, `qty`), `bundles_order_lines` (salinan isi saat jual, hanya-tambah), alasan stok `bundle_sale` dan `bundle_return`, RLS.
- [x] Paket `apps/api/internal/modules/bundles/` (CRUD `catalog.manage`, pelanggan stok), sinkron entitas `bundle`. Kasir **tidak** diubah (paket dijual sebagai produk biasa; `engine.ts` dan `cart.ts` milik PAR-16). Tampilan sisa komponen terendah dan isi paket di kasir/struk belum ada: butuh entitas stok lokal dan kait di engine, lihat "Batas v1" di spec.
- [x] Admin `/admin/paket` (buat paket dari komponen, harga, pratinjau modal).
- [x] Tes: stok komponen turun sesuai jumlah, refund memulihkan, modal snapshot, modul mati tidak berubah, RLS, offline.

Kriteria terima: menjual 1 "Paket Hemat" (2 kopi + 1 roti) mengurangi 2 dan 1 stok; refund penuh memulihkannya; struk menampilkan nama paket dan komponen.

Data demo: 3 paket.

Bukti selesai (PAR-17): migrasi 0061; spec `docs/specs/modules/retail-bundles.md`. Keputusan: tidak memakai `ext["retail.bundles"]` di baris pesanan (kasir tidak diubah); salinan isi diambil server saat `order.paid` diproses ke `bundles_order_lines` (hanya-tambah, id baris salinan = kunci gerakan stok per isi); modul tanpa mutasi dan tanpa kode izin baru (`catalog.manage`); produk paket wajib `track_stock` mati. `cd apps/api && DATABASE_URL=... go test -tags=integration ./cmd/api -run TestBundles` hijau (2 paket terjual mengurangi 4 kopi dan 2 teh, kejadian terkirim ulang tidak menggandakan, modal isi disalin, ubah paket tidak mengubah penjualan lama, refund 1 dari 2 paket memulihkan setengahnya, refund tanpa restock tidak memulihkan, saldo = jumlah gerakan, salinan tidak bisa diubah, aturan admin, entitas sinkron, RLS sebagai `pos_app`, modul mati tidak mengurangi stok); `go test ./internal/modules/bundles` (manifest, jumlah isi, sisa paket); tes isolasi seluruh tabel lulus untuk tiga tabel baru. Web: `bun run check` hijau (458 tes), `/admin/paket`. Belum diuji di peramban. Perlu tinjauan agent terpisah (stok).

### PAR-18 · Modul `sales.storefront`: toko online, E-Katalog, kurir tiruan, halaman tautan (L, P2) · Tinjau (titik masuk publik, pembayaran)

Spec: baru docs/specs/modules/sales-storefront.md (baru). Migrasi **0055** (katalog online, pesanan, alamat pembeli) dan **0056** (pengiriman, ongkir). Kunci `sales.storefront`, nama "Toko online", mati bawaan. Keputusan Q17 (membalik PRD 5.2) dicatat; arahan user 10 Des 2026 sebagai dasar.

Tujuan: pemilik punya halaman toko publik (`/toko/<slug>`) dengan katalog produk pilihan, keranjang, checkout pembeli tanpa akun, pembayaran (QRIS lewat penyedia yang ada, transfer manual dengan konfirmasi, atau bayar di tempat), pengiriman (kurir tiruan dengan ongkir, kurir mandiri dengan tabel ongkir per kota, ambil sendiri, COD), dan daftar pesanan online di admin dengan status. Pesanan yang dikonfirmasi menjadi tagihan terbuka di kasir (pola `sales.online_orders`), sehingga stok, laporan, dan struk memakai jalur inti.

Aturan (tulis di spec): status `awaiting_payment → confirmed → processing → shipped → delivered → completed` plus `cancelled` dan `returned`; tidak ada hapus; pembayaran memakai `payment_intents` yang ada (tiruan di staging) atau metode manual yang dikonfirmasi pemilik dengan bukti (tanpa menyimpan nomor kartu); alamat pembeli adalah data pribadi: disimpan minimal, tidak dikirim ke perangkat kasir, dihapus-samarkan setelah selesai + 90 hari (asumsi, `docs/PROJECT.md`); batas laju dan CAPTCHA tidak dipakai (gunakan batas laju per IP dan token keranjang acak); semua nilai uang dihitung server dari katalog dengan `sales/money` (pembeli tidak mengirim harga); ongkir adalah baris biaya pesanan tersendiri (bukan penjualan barang); penyedia kurir lewat antarmuka `shipping.Provider` dengan `mock` dan `none` (`SHIPPING_PROVIDER`, `SHIPPING_MOCK_WEBHOOK_SECRET`); tarif kurir nyata dan daftar layanan kurir tidak ditulis dari ingatan: tiruan mengembalikan tarif contoh berlabel "contoh". Stok: produk habis tidak bisa dipesan; reservasi stok tidak dibangun di v1 (dicatat).

Langkah:
- [x] Migrasi 0055 dan 0056 (tabel berawalan `storefront_`, RLS, pemicu tanpa hapus untuk pesanan dan pembayaran).
- [x] Paket `apps/api/internal/modules/storefront/` + `provider/` (kurir), `cmd/api/modules_storefront.go`, konfigurasi env di `config.go` mengikuti pola penyedia tiruan.
- [x] API publik `GET /v1/public/store/{slug}` (profil, katalog), `POST /v1/public/store/{slug}/quote` (hitung total dan ongkir), `POST /v1/public/store/{slug}/orders`, `GET /v1/public/store-orders/{token}` (lacak); admin: pesanan, status, resi tiruan, pengaturan toko (slug, jam buka, metode kirim, tabel ongkir, rekening transfer sebagai teks), halaman tautan (daftar tautan: toko, media sosial, menu kustom; tanpa pencatatan IP, hanya hitung klik).
- [x] Web publik `apps/web/src/routes/(public)/toko/[slug]/` (katalog, keranjang, checkout, lacak); admin `apps/web/src/routes/(admin)/admin/toko-online/` (+ pesanan, pengaturan, tautan).
- [x] Kasir: pesanan terkonfirmasi tiba di daftar tagihan (slot `cashier.bill_list`) dan memakai alur bayar inti.
- [x] Tes: hitungan server menolak harga klien, pesanan produk habis ditolak, alur bayar QRIS tiruan, COD dan ambil sendiri tanpa kurir, status tidak mundur, isolasi RLS antar toko, rate limit, data pribadi tidak muncul di log, modul mati = rute publik 404.

Kriteria terima: pembeli memesan dari halaman publik, membayar QRIS tiruan, memilih kurir tiruan; pemilik melihat pesanan, mengonfirmasi, memasukkan resi, dan menyelesaikan; kasir bisa membayar/menutup tagihan online; stok dan laporan inti ikut; modul mati menghilangkan semua rute publik dan menu.

Data demo: toko demo ber-slug, 12 produk tayang, 6 pesanan di setiap status, tabel ongkir 3 kota.

Bukti selesai: `go test -tags=integration -run Storefront ./cmd/api/` hijau (5 tes: QRIS tiruan sampai tagihan tertaut dan anonimisasi, penolakan harga dan stok, isolasi dan modul mati, HTTP publik dengan batas laju dan tanpa data pribadi di log, halaman tautan); `provider/mock_test.go` hijau; `bun test` modul kasir (110 lulus) dan `svelte-check` apps/web dan apps/pos tanpa galat dari berkas modul ini. Tes tenant dan syncsim gagal sekarang karena tabel PAR-22 (`purchasing_invoice_scans_sha256_check`), bukan tabel storefront. Terbuka: reservasi stok, foto produk, ongkir di luar tagihan QRIS (lihat spec). Perlu tinjauan terpisah (titik masuk publik, pembayaran).

### PAR-19 · Akun, profil toko, struk lanjutan, bunyi QRIS (M, P2) · jenis core

Spec: perbarui `docs/specs/tenancy.md`, `docs/specs/receipts.md`, `docs/specs/payments.md`. Migrasi **0057**.

Langkah:
- [x] Ganti password saat sudah masuk: `POST /v1/auth/password/change` (password lama wajib, sesi lain dicabut, audit; batas laju) dan halaman `/admin/profil` (nama, HP, email dengan verifikasi, ganti password, keluar dari semua perangkat).
- [x] Profil toko: telepon, alamat, koordinat tidak diduplikasi (PAR-14 menyimpannya di tabel modul absensi), bidang usaha (preset sudah ada) di tab Usaha; logo dari PAR-01.
- [x] Struk lanjutan (panel "Lanjutan" tertutup di tab Struk, bawaan mati kecuali dinyatakan): total kuantitas, sembunyikan persen pajak, tampilkan alamat pelanggan, kolom tanda tangan untuk kasbon, poin akhir pelanggan (bila `loyalty.promo` aktif lewat `receipt.extra_lines`), nomor urut dan awalan struk. Kolom `business_settings.receipt_*` baru di 0057. `packages/ui/print` diperbarui dengan tes snapshot ESC/POS.
- [x] Bunyi pembayaran QRIS masuk di kasir (pengaturan perangkat `qris_sound`, bawaan hidup; bunyi pendek lokal, tanpa berkas besar).
- [x] Tes: ganti password mencabut sesi lain, password lama salah, snapshot ESC/POS untuk setiap opsi, struk digital mengikuti opsi.

Kriteria terima: pemilik bisa mengganti password; opsi struk lanjutan tercermin di cetak dan struk digital; kasir berbunyi saat QRIS tiruan lunas; panel Lanjutan tertutup bawaannya (pengaturan struk tetap lima saklar di muka).

Data demo: usaha demo dengan beberapa opsi struk lanjutan hidup.

Bukti selesai (PAR-19): migrasi 0057 (`business_settings.receipt_show_total_qty`, `receipt_hide_tax_percent`, `receipt_show_customer_address`, `receipt_show_debt_signature`, `receipt_show_points`, `receipt_show_sequence`, `receipt_number_prefix`; `customers.address`; tujuan OTP `change_contact`). API: `POST /v1/auth/password/change`, `GET/PATCH /v1/auth/profile`, `POST /v1/auth/contact/request` dan `/verify`, `POST /v1/auth/sessions/revoke-others`, `PUT /v1/customers/{id}/address`; audit `auth.password_changed`, `auth.contact_changed`, `auth.sessions_revoked`, `auth.profile_updated` (tanpa sandi atau kontak mentah). Keputusan: awalan hanya tampilan (`orders.number` tidak berubah); alamat pelanggan, poin, dan tanda tangan hanya di kertas (struk digital tanpa data pelanggan); persen pajak tampil bawaan, opsi menyembunyikan; poin lewat `receipt.extra_lines` ("Sisa poin"); tidak ada izin atau mutasi sinkron baru. Tes: `bun test print` (snapshot ESC/POS tiap opsi), `bun test` di apps/pos dan apps/web, `go test -tags=integration ./internal/platform/auth` (ganti password mencabut sesi lain, password lama salah), `go test -tags=integration -run 'TestAdvancedReceipt|TestDigitalReceiptFollows|TestCustomerAddress|TestSignedInAccount' ./cmd/api`. Spec: `tenancy.md`, `receipts.md`, `payments.md` (masing-masing "Data demo").

---

## Gelombang 5 · P3 dan sisa

### PAR-20 · Modul `retail.imei`: nomor seri dan IMEI (M, P3) · Tinjau (stok)

Spec: baru docs/specs/modules/retail-imei.md. Migrasi **0062** (nomor bergeser dari 0061). Kunci `retail.imei`, nama "IMEI dan nomor seri".

Aturan: varian bertanda `serialized` menyimpan unit per nomor (`imei_units`: nomor unik per usaha, status `in_stock|sold|returned`, outlet, rujukan penerimaan dan penjualan); penjualan wajib memilih atau memindai nomor tersedia (jumlah = jumlah nomor); refund mengembalikan status `returned` (dan boleh kembali `in_stock` per pilihan); stok varian = jumlah unit `in_stock`; tidak ada hapus (status berubah lewat riwayat `imei_events`). Penerimaan nomor: lewat impor, ketik, atau pemindaian kamera (`camera.ts`) di admin. Kasir: slot `cashier.line_actions` meminta nomor hanya untuk varian bernomor.

Langkah: [x] migrasi dan RLS; [x] modul Go + validasi di `order.complete` (nomor harus ada dan tersedia, ditolak `imei_unavailable`, ditandai bila bentrok offline); [x] sinkron daftar nomor tersedia per outlet; [x] kasir dan admin; [x] tes dua kasir offline menjual nomor yang sama (yang kedua ditandai perlu ditinjau).

Kriteria terima: satu nomor tidak bisa terjual dua kali; riwayat per nomor menunjukkan terima, jual, refund; modul mati tidak mengubah kasir.

Data demo: 12 unit bernomor untuk 3 varian.

### PAR-21 · Sambungan akuntansi eksternal (Jurnal.id) di balik penyedia tiruan (M, P3) · modul `finance.accounting`

Spec: perbarui `docs/specs/modules/finance-accounting.md` (Sambungan eksternal). Migrasi **0058** (nomor bergeser dari 0062). Variabel `ACCOUNTING_SYNC_PROVIDER` (`mock|none`), `ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET`.

Tujuan: pemilik memasangkan akun penyedia akuntansi (tiruan), memetakan akun, dan mendorong jurnal harian ke sana; status dorong dan kegagalan terlihat. Detail API Jurnal.id tidak ditulis dari ingatan: antarmuka `accountingsync.Provider` generik (`PushEntries`, `TestConnection`), tiruan menyimpan dorongan di tabel dan menyediakan tombol simulasi gagal dan sukses.

Langkah: [x] migrasi 0058 (`accounting_sync_connections`, `accounting_sync_pushes`, `accounting_sync_account_map`, kunci tersegel dengan `ACCOUNTING_SYNC_SECRET`; tidak dicatat di log), RLS; [x] pekerja dorong dengan idempoten per entri jurnal (`unique(business_id, entry_id)`); [x] admin `/admin/akuntansi/integrasi` (label "Mode uji (tiruan)", tombol simulasi gagal dan sukses, pemetaan, riwayat, ulangi); [x] tes idempoten dan gagal-ulang, rahasia tidak bocor di jawaban API, log, atau baris dorong; [x] jurnal retur ke supplier (`purchase_return.sent`, sisa dari PAR-13) beserta Susulkan; [x] env di `deploy/staging/compose.yaml` dan `deploy/README.md`.

Kriteria terima: jurnal harian terdorong sekali ke penyedia tiruan; kegagalan simulasi muncul di layar dan bisa diulang; tidak ada rahasia di log.

Data demo: satu koneksi tiruan dengan riwayat dorong.

### PAR-22 · AI Invoicing di balik penyedia tiruan (M, P3) · modul `inventory.purchasing`

Spec: perbarui `docs/specs/modules/inventory-purchasing.md` (Faktur dari foto). Migrasi **0060** (nomor bergeser dari rencana awal 0063). Variabel `INVOICE_AI_PROVIDER` (`mock|none`). Bergantung pada PAR-01 (unggah berkas) dan PAR-13.

Tujuan: unggah foto atau PDF faktur supplier; penyedia pengenal teks (tiruan) mengembalikan draf baris (nama, jumlah, harga); pemilik meninjau dan memetakan ke varian, lalu menjadi draf pesanan pembelian (tidak otomatis menerima barang). Tiruan mengembalikan hasil contoh tetap dari nama berkas; penyedia nyata dan biayanya = keputusan (Q27).

Langkah: [x] migrasi (`purchasing_invoice_scans`: file, status, hasil JSON, pemetaan), RLS; [x] antarmuka `invoiceai.Provider`; [x] admin `/admin/pembelian/faktur-ai` (unggah, tinjau baris, petakan varian, buat draf PO); [x] tes: berkas bukan gambar/PDF ditolak, hasil tidak langsung menulis stok, RLS.

Kriteria terima: unggah faktur contoh menghasilkan draf PO yang bisa disunting; tidak ada stok berubah sebelum penerimaan manual.

Data demo: dua faktur contoh.

### PAR-23 · Kumpulan kecil P3 lintas domain (M, P3)

Izin lintas domain dari orkestrator hanya untuk butir di bawah. Migrasi **0063** (satu berkas untuk butir yang butuh kolom).

Butir (masing-masing S; kerjakan berurutan; satu PR boleh, tes per butir):
- [x] **Tampilan "sebelum piutang dibayar"** (D2): opsi laporan `basis=cash|accrual` di ringkasan penjualan dan beranda pemilik (kas = hanya pembayaran selain kasbon pada hari bayar ditambah pelunasan; akrual = seperti sekarang). Area: `core/reports`.
- [x] **Kartu member QR** (S8): QR berisi token acak pelanggan (bukan nomor HP) yang bisa dipindai kasir untuk memilih pelanggan; halaman cetak kartu di admin. Area: `core/customers`, `apps/pos` kamera. Token disimpan hash, bisa diganti.
- [x] **Impor dan ekspor promosi** (M2): xlsx dan csv untuk promo `loyalty.promo`. Area: `modules/loyalty`.
- [x] **Transfer stok langsung** (C6): opsi "kirim dan terima otomatis" untuk transfer antar outlet milik pemilik yang sama (dua gerakan dalam satu transaksi, tetap dokumen TRF dan audit). Area: `core/stock/transfers.go`.
- [x] (dibangun 10 Des 2026, migrasi 0069; bukti di bawah) **Tabel MDR manual** (G8) dan laporan biaya MDR: pemilik mengisi persentase per jenis kartu (tanpa nilai bawaan, Q: tarif dari bank); laporan memperkirakan MDR dari pembayaran metode kartu (`GET /v1/reports/mdr`). Area: `core/payments` (pengaturan metode), `core/reports`.
- [x] **Struktur bundel langganan** (B4): tabel `billing_bundles` (durasi bulan, persen diskon) dan perhitungan di penagihan; angka kosong sampai Q8, UI admin menyembunyikannya bila tak ada bundel. Area: `core/billing`.
- [ ] **Jadwal massal** sudah di PAR-14; **reset poin** sudah di PAR-12 (bukan di sini).

Kriteria terima: masing-masing butir punya tes dan baris di spec domainnya; tidak ada nilai tarif atau diskon bawaan; `bun run check` hijau.

Data demo: pelanggan dengan QR member, satu transfer langsung, tabel MDR contoh berlabel "contoh" (MDR: PAR-16).

**Bukti selesai (PAR-23)**: `go test ./...` hijau; integrasi `par23_basis`, `par23_member_card`, `par23_promo_file`, `par23_direct_transfer`, `par23_bundles` lulus sebagai `pos_app`; `internal/platform/tenant` (isolasi RLS, `billing_bundles` dikecualikan sebagai tabel global tanpa tulis) lulus; `bun test` `member-card.test.ts` 4 lulus; svelte-check web dan pos 0 galat; biome bersih. Bundel: struktur dan hitungan saja, faktur multi-bulan menunggu Q8.

---

## Gelombang 6 · Kesiapan staging

Semua gelombang sebelumnya sudah digabung dan dideploy bertahap; gelombang ini menutup celahnya. Lima tugas paralel, area terpisah.

### PAR-24 · Deploy staging dan daftar variabel lingkungan (S, P1)

Area: `deploy/staging/compose.yaml`, `deploy/README.md`, `docs/engineering/ci-cd-and-environments.md`, `deploy/production-checklist.md` (catatan saja).
- [x] Tambahkan variabel baru dari gelombang 1 sampai 5 (di bawah) ke compose bentuk `${NAMA:-}` dan tabel di `deploy/README.md`.
- [x] Volume `uploads` untuk `STORAGE_DRIVER=local` bila belum ada; pastikan `api` distroless bisa menulis (pemilik direktori) dan data persisten antar deploy.
- [x] `COMPOSE_PROFILES=web` dan urutan: deploy, migrasi otomatis (`MIGRATE_ON_START`), seed (`web,seed`), kembalikan ke `web`; `CORS_ALLOWED_ORIGINS` memuat origin web publik (termasuk halaman toko dan struk).
- [x] Langkah rollback dan pemeriksaan `deploy/staging/rls-check.sh` setelah migrasi 0043 sampai 0063.
- [x] Kriteria: staging dari nol (database kosong) naik dengan satu putaran deploy; `/health` hijau; `rls-check.sh` hijau untuk semua tabel baru.

Variabel yang harus terdaftar (nama saja; nilai di Dokploy atau Vault):

| Nama | Untuk | Catatan |
|---|---|---|
| `OTP_MODE`, `OTP_FIXED_CODE` | api | kode OTP tetap untuk penguji (sudah ada) |
| `PAYMENT_PROVIDER`, `PAYMENT_MOCK_WEBHOOK_SECRET` | api | `mock` di staging, minimal 16 byte |
| `BILLING_PROVIDER`, `BILLING_MOCK_WEBHOOK_SECRET`, `BILLING_ENFORCE` | api | `mock`; `BILLING_ENFORCE=false` agar penguji tidak terkunci masa coba |
| `ONLINE_ORDERS_PROVIDER`, `ONLINE_ORDERS_MOCK_WEBHOOK_SECRET` | api | `mock` |
| `BROADCAST_PROVIDER`, `BROADCAST_MOCK_WEBHOOK_SECRET`, `BROADCAST_TOKEN_SECRET`, `BROADCAST_WEB_BASE_URL` | api | `mock`; rahasia token 32+ byte, beda dari `SESSION_SECRET` |
| `MARKETPLACE_PROVIDER`, `MARKETPLACE_MOCK_WEBHOOK_SECRET` | api | `mock` |
| `WEBHOOK_SECRET` | api | 32+ byte, kunci webhook keluar |
| `SHIPPING_PROVIDER`, `SHIPPING_MOCK_WEBHOOK_SECRET` | api | baru (PAR-18), `mock` |
| `ACCOUNTING_SYNC_PROVIDER`, `ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET` | api | baru (PAR-21), `mock` |
| `INVOICE_AI_PROVIDER` | api | baru (PAR-22), `mock` |
| `STORAGE_DRIVER`, `STORAGE_LOCAL_DIR`, `STORAGE_MAX_BYTES` | api | baru (PAR-01), `local` di staging; `S3_*` hanya bila `s3` |
| `PUBLIC_WEB_URL` | pos, api | tautan struk, halaman toko, QR order (sudah ada untuk pos) |
| `SEED_*` | seed | sandi akun dan PIN seed (sudah ada, lihat `apps/api/cmd/seed/README.md`) |

### PAR-25 · Seed demo untuk setiap fitur baru (M, P1)

Area: `apps/api/cmd/seed/*`, `docs/qa/seed-spec.md`. Satu-satunya tugas yang mengubah seed.
- [ ] Baca bagian `## Data demo` setiap spec yang dibuat PAR-00 sampai PAR-23 dan buat semuanya lewat service domain (bukan SQL langsung; agar masuk `change_log` dan terkirim ke perangkat), idempoten dan id turunan dari nama seperti seed yang ada.
- [x] (bukti: `apps/api/cmd/seed/parity_kopi.go`, `parity_grosir.go`, `docs/qa/seed-spec.md`; sambungan akuntansi dan faktur AI belum diisi, lihat Sisa pekerjaan) Usaha "Kopi Senja Demo" (F&B) mendapat: foto dan logo, preset diskon, keuangan, pelanggan, komisi, ulasan, QR order lanjutan, poin lanjutan, pembelian lanjutan, absensi dengan koordinat, label, bundel, toko online. Usaha baru **"Toko Grosir Demo"** (retail) mendapat: multi satuan dan grosir, tipe pelanggan dan harga tipe, IMEI, pajak ganda, impor pelanggan, laporan. Seluruh modul yang relevan dinyalakan di usaha demonya (aktif, bukan coba).
- [x] (bukti: `apps/api/cmd/seed/parity_history.go`) Riwayat pesanan 60 hari (penjualan, refund, batal, kasbon, pembayaran campuran, QRIS tiruan) supaya semua laporan punya isi; jam sibuk bervariasi.
- [ ] `go run ./cmd/seed reset` lalu `apply` kembali ke keadaan yang sama; `wipe` bersih; seed menolak `APP_ENV=production` seperti sekarang.
- [ ] Kriteria: setelah `apply`, setiap butir di daftar uji PAR-26 bisa dijalankan tanpa menyiapkan data; tes seed hijau.

### PAR-26 · Smoke dan panduan penguji (M, P1)

Area: docs/demo/staging-parity-checklist.md (baru) (baru), `deploy/staging/smoke.sh` (perluas), `docs/demo/kasir-staging.md` (perbarui akun dan alamat bila berubah).
- [x] (bukti: `deploy/staging/smoke.sh`, commit fd54bea) Perluas `smoke.sh` (tetap baca-saja): rute `/v1` baru menjawab 401 tanpa token, `/v1/public/store/<slug-demo>` menjawab 200 (data publik demo), `/v1/public/receipts/<token-tak-ada>` 404, aset web baru ada.
- [x] (bukti: `docs/demo/staging-parity-checklist.md`, 439 baris) Tulis `staging-parity-checklist.md` untuk penguji non-teknis (Indonesia): per fitur satu bagian dengan akun (nama saja, kata sandi di Vault), langkah klik, hasil yang diharapkan, dan kotak lulus atau gagal. Wajib mencakup minimal:
  1. Tamu: daftar, OTP tetap, buat usaha dengan dua isian, produk pertama, penjualan pertama (< 10 menit).
  2. Foto produk dan logo muncul di tile kasir, struk, dan struk digital; berkas bukan gambar ditolak.
  3. Diskon siap pakai di kasir; batas peran dan PIN supervisor.
  4. Keuangan: catat pengeluaran, balik satu entri, Laba Rugi dan Nilai persediaan cocok dengan angka seed.
  5. Impor pelanggan dari berkas contoh; laporan pelanggan.
  6. Ekspor produk, ubah harga di Excel, impor kembali; aksi massal arsip.
  7. Multi satuan: jual dus dan pcs, stok turun benar, harga grosir.
  8. Tipe pelanggan: pilih pelanggan reseller dan harga berubah.
  9. Pajak ganda dan biaya kemasan di usaha kedua; struk menampilkan semua baris; refund.
  10. Komisi staf, laporan pengunjung, ulasan toko dari struk digital.
  11. QR order: kedaluwarsa, bayar sekarang (QRIS tiruan), item habis.
  12. Poin per kategori dan tukar hadiah; pembelian retur dan HPP rata-rata; absensi di luar radius.
  13. Label dan barcode dipindai kamera; pembuat varian 3x3.
  14. Bundel; IMEI tidak bisa terjual dua kali.
  15. Toko online: pesan dari halaman publik, bayar tiruan, kurir tiruan, kasir menyelesaikan.
  16. Akun: ganti password; opsi struk lanjutan; bunyi QRIS.
  17. Offline: matikan jaringan, jual tunai, nyalakan, sinkron; modul baru tidak merusak alur kasir inti (semua modul aktif dan mati).
  18. Modul mati: kasir dan menu admin identik dengan sebelum modul (12 butir menu admin saat semua modul mati).
  19. Keluar masuk usaha lain tidak melihat data usaha demo.
- [ ] Setiap butir ditulis bisa dikerjakan dengan data seed; butir yang membutuhkan perangkat fisik ditandai (printer Bluetooth, iPad).
- [ ] Kriteria: seorang penguji non-teknis menyelesaikan daftar dalam satu hari tanpa bantuan; temuan dicatat sebagai isu dengan nomor butir.

### PAR-27 · Tinjauan independen dan uji alur menyeluruh (M, P1)

Agent yang **tidak menulis** kode gelombang 1 sampai 5. Area: docs/qa/review-parity.md (baru) (baru) dan perbaikan temuan di area asal setelah laporan (perbaikan oleh agent penulis, bukan peninjau).
- [ ] Skill `review` pada seluruh diff: uang (PAR-16, PAR-02, PAR-17, PAR-06), sinkron (PAR-06, 07, 17, 20), RLS (setiap tabel baru dengan `pos_app`), unggahan dan titik masuk publik (PAR-01, 10, 11, 18), pembayaran (PAR-11, 18).
- [ ] Tinjauan UX terhadap prinsip "sesederhana Qasir dan Kasir Pintar" seperti `docs/qa/review-ux-flow.md`: hitung ketukan penjualan tunai umum dengan semua modul mati dan aktif (harus tetap 3), jumlah butir menu admin saat semua modul mati (12), jumlah isian pendaftaran (2 setelah perbaikan P1-2 review UX; bila belum dikerjakan, laporkan).
- [ ] Jalankan `bun run check` penuh, tes integrasi, dan `deploy/staging/rls-check.sh` di staging; jalankan daftar PAR-26 sebagian (butir 1, 7, 9, 15, 17) lewat peramban atau skrip dan lampirkan bukti.
- [ ] Setiap temuan: blocker, major, minor dengan berkas dan baris; blocker dan major diperbaiki sebelum staging diserahkan ke penguji.
- [ ] Kriteria: nol blocker; major punya perbaikan atau keputusan tertulis; laporan di docs/qa/review-parity.md (baru).

### PAR-28 · Sinkronisasi dokumen dan keputusan (S, P1)

Area: `docs/help/*`, `docs/product/feature-catalog.md`, `docs/specs/README.md`, `docs/delivery/open-questions.md`, `docs/delivery/roadmap.md`, `docs/PROJECT.md`, `docs/product/pricing-and-packaging.md` (hanya catatan modul baru tanpa harga), `docs/plans/README.md` bila perlu.
- [x] (bukti: `docs/product/feature-catalog.md` MOD-12 sampai MOD-17 dan bagian 3 Paritas PAR-01 sampai PAR-23) `feature-catalog.md`: tambahkan MOD-12 sampai seterusnya (`retail.units`, `retail.price_types`, `retail.bundles`, `retail.imei`, staff-commission, `sales.storefront`) dan fitur inti baru (nomor CORE berikutnya: foto dan logo, diskon siap pakai, keuangan sederhana, impor pelanggan, ekspor produk massal, ulasan, pajak ganda) dengan rujukan spec dan kompetitor.
- [x] (bukti: baris `finance.md` di `docs/specs/README.md`; spec modul dirujuk dari feature-catalog) `docs/specs/README.md`: daftar spec baru (finance, modul baru).
- [x] (bukti: `docs/delivery/open-questions.md`, kolom Status Q17 sampai Q27) `open-questions.md`: pindahkan Q17 sampai Q27 dari gap analysis bagian 6 dengan rekomendasi, pemilik, dan batas.
- [x] (bukti: `docs/PROJECT.md` baris keputusan 2026-12-10 dan bagian "Paritas Kasir Pintar di staging") `PROJECT.md`: asumsi baru (kuota 500 MB, prioritas harga tipe, retensi alamat toko online 90 hari, radius, TTL QR) dan keputusan "membalik PRD 5.2" (Q17, Q18) sebagai keputusan sementara berdasarkan arahan user.
- [x] (bukti: `docs/help/admin.md` A-22, `docs/help/kasir.md` K-22, A-Atur cepat diperbarui) `docs/help/admin.md` dan `kasir.md`: bagian baru untuk fitur baru, Indonesia, singkat, dengan "modul ini mati sampai Anda nyalakan".
- [x] (bukti: tonggak MP di `docs/delivery/roadmap.md`) `roadmap.md`: tonggak "Setara Kasir Pintar di staging".
- [ ] Pindahkan berkas ini ke `docs/plans/done/` bila semua kotak tercentang.
- [ ] Kriteria: `scripts/check-docs.ts` hijau (`bun run check`); setiap spec baru punya bagian Tujuan, Invarian, Gotcha, Fitur.

---

## Ringkasan beban dan urutan

| Gel. | Tugas | Ukuran | Prioritas | Perlu tinjau terpisah |
|---|---|---|---|---|
| 0 | PAR-00 | S | P1 | — |
| 1 | PAR-01 | M | P1 | ya (unggahan) |
| 1 | PAR-02 | M | P1 | — |
| 1 | PAR-03 | M | P1 | ya (laporan uang) |
| 1 | PAR-04 | M | P1 | — |
| 1 | PAR-05 | M | P1 | — |
| 2 | PAR-06 | L | P1 | ya (stok, sinkron) |
| 2 | PAR-07 | M | P1 | ya (harga) |
| 2 | PAR-08 | M | P2 | — |
| 2 | PAR-09 | M | P2 | — |
| 2 | PAR-10 | M | P2 | ya (titik masuk publik) |
| 3 | PAR-11 | M | P2 | ya (publik, bayar) |
| 3 | PAR-12 | M | P2 | — |
| 3 | PAR-13 | M | P2 | — |
| 3 | PAR-14 | M | P2 | — |
| 3 | PAR-15 | M | P2 | — |
| 4 | PAR-16 | L | P2 | ya (uang) |
| 4 | PAR-17 | M | P2 | ya (stok) |
| 4 | PAR-18 | L | P2 | ya (publik, bayar) |
| 4 | PAR-19 | M | P2 | — |
| 5 | PAR-20 | M | P3 | ya (stok) |
| 5 | PAR-21 | M | P3 | — |
| 5 | PAR-22 | M | P3 | — |
| 5 | PAR-23 | M | P3 | — |
| 6 | PAR-24 sampai PAR-28 | S sampai M | P1 | PAR-27 sendiri tinjauan |

## Sisa pekerjaan

Diperbarui 10 Des 2026 oleh PAR-28. Rencana ini tetap di `docs/plans/active/` karena belum semua digabung dan diverifikasi di staging. Skor paritas dan rincian per kemampuan: `docs/product/research/gap-analysis-2026-12.md` (93 dari 101 kemampuan dalam lingkup sudah ada atau dibangun).

Kotak yang sengaja masih kosong di atas: impor produk dengan kolom satuan (PAR-06), serta sisa PAR-25 sampai PAR-28 (lihat daftar di bawah).

Butir yang ditunda, per area:

| Area | Butir | Sumber |
|---|---|---|
| Uang dan toko online | Selesai (0065): salinan tarif per pesanan toko tersimpan dan dipakai tagihan kasir; ongkir ditambahkan setelah pembulatan (biaya `after_rounding`, V27), jadi total tagihan selalu sama dengan total pesanan | `docs/specs/modules/sales-storefront.md` |
| Toko online | Selesai (0065): cadangan stok, foto produk di halaman publik, titik peta toko (G2). Tersisa: kurir nyata (Q24, tetap tiruan) | sama |
| Paket | Penjualan offline yang tiba terlambat setelah paket diubah memakai isi saat itu (tanpa riwayat versi isi) | `docs/specs/modules/retail-bundles.md` |
| IMEI | Laporan selisih antara stok inti dan jumlah unit bernomor; kasir belum bisa memilih nomor yang kembali saat refund (butuh nomor di muatan `refund.create`, layar refund, dan kejadian `refund.created`); impor berkas; transfer antar outlet | `docs/specs/modules/retail-imei.md` |
| Akuntansi | Dorongan dua arah (membaca balik dari penyedia; sengaja belum, butuh rujukan API nyata). Status "mengirim", ulang otomatis dengan jeda, dan pulih dari macet selesai (0067) | `docs/specs/modules/finance-accounting.md` |
| Label | Code 128 harus diuji dengan pemindai nyata (kebenaran saat ini hanya dari tabel pola dan angka periksa) | PAR-15 bukti |
| Uang | Selesai (0069): tabel MDR manual dengan tanggal berlaku (kosong bawaan) dan laporan MDR per metode dan hari. Tersisa: ekspor dan ringkasan ponsel pemilik untuk MDR | `docs/specs/payments.md` |
| Komisi | Selesai (0069): staf per baris (jasa) lewat mutasi `staff.commission.lines`, target bertingkat bulanan (bonus), pencatatan pembayaran dan tampilan sudah dibayar atau belum. Tersisa: staf tanpa PIN belum bisa dipilih di kasir; satu baris satu staf | `docs/specs/modules/staff-commission.md` |
| Admin | Manajer punya `discount.manage` tetapi Pengaturan hanya untuk pemilik | bukti PAR-02 |
| Pengaturan | `.env.example` belum memuat `STORAGE_*`, `S3_*`; WebP ditolak sampai ada dependensi gambar | bukti PAR-01 |
| Verifikasi | Hampir semua halaman admin baru belum diuji di peramban; tinjauan agent terpisah masih diperlukan untuk PAR-03, 09, 11, 13, 16, 17, 18 (lihat `docs/qa/review-parity-wave1.md`, `review-parity-wave2-5.md`, `review-par16-money.md`, `review-par17-bundles.md`, `review-par20-imei.md`); PAR-27 (nol blocker, laporan akhir) dan sisa PAR-25 sampai PAR-28 belum tercentang; staging belum dideploy ulang dengan 0043 sampai 0063 | PAR-24 sampai PAR-27 |
| Bahan dokumen | `docs/help/admin.md`, `kasir.md`, `PROJECT.md`, `roadmap.md`: bagian fitur baru, asumsi baru, tonggak "Setara Kasir Pintar di staging" belum ditulis | PAR-28 sisa |
| Kemampuan Kasir Pintar belum dibangun | B4 angka bundel langganan (Q8), P9 satuan di impor, I1 QRIS nyata (Q3), I6 POS iOS; yang butuh keputusan: B2, B5, B7, B9, G15, I7; sengaja tidak: B8, B10, S10, S11, X6, T2, L15, L21, C8, G10, G17, I4 | gap analysis bagian 3 dan 6 |

## Keputusan selama pengerjaan

- 2026-12-10: Rencana dibuat dari gap analysis. Migrasi dinomori ulang oleh orkestrator bila tugas tidak membutuhkan nomornya (runner menolak celah). Arahan user 10 Des 2026 dipakai sebagai dasar sementara untuk membalik penundaan PRD 5.2 (toko online, multi satuan, IMEI); pendiri mengonfirmasi lewat Q17 dan Q18.
- 2026-12-10: Penyedia nyata (kurir, QRIS, WhatsApp, Jurnal.id, pengenal teks) hanya di balik pola penyedia tiruan; tarif dan API tidak ditulis dari ingatan.
- 2026-12-10: Sengaja tidak dibangun: edit atau hapus transaksi, reset data selektif, FIFO dan LIFO, captcha unduh, PPOB, pinjaman, referral dan misi, saldo deposit, selfie absensi, warna menu backoffice, aplikasi desktop terbungkus (lihat gap analysis bagian 3 dan 6).
- 2026-12-10: Anggaran ukuran kasir 0,75 MB diukur pada muatan awal (JS dan CSS, byte terurai) layar pasang dan `/kasir`, bukan seluruh berkas build; cache awal pekerja layanan dilaporkan terpisah dan tidak dianggarkan (keputusan pendiri). Batas tetap 0,75 MB. Definisi: `apps/pos/AGENTS.md`, uji `apps/pos/e2e/shell.spec.ts`.
- 2026-12-10: Anggaran muatan awal `/kasir` tetap 0,75 MB (keputusan pendiri); `/kasir` turun dari 923.810 B ke 736.212 B (byte terurai) tanpa mengubah perilaku, teks, jumlah ketukan, atau Bayar dan Shift yang tetap dimuat di awal. Yang dipindah: toast (sonner) dimuat saat toast pertama, ikon Phosphor hanya bobot yang dipakai, CSS Tailwind tanpa komponen admin, prefetch dialog menunggu 3 detik, menu kasir, dialog void dan isian teks dimuat saat dipakai, teks pasang dan peran tidak lagi ikut `messages`. Rincian dan kandidat berikutnya: `apps/pos/AGENTS.md` bagian anggaran.

## Bukti selesai

Tautan PR per tugas, keluaran `bun run check`, tangkapan layar, dan hasil `deploy/staging/smoke.sh` per gelombang dicatat di sini oleh orkestrator.

### PAR-01 (foto produk, logo, penyimpanan)
- Migrasi 0043 `files` (RLS, `files_guard` tanpa hapus, pemicu jenis dan arsip), `products.image_file_id`, `business_settings.logo_file_id` dan `storage_quota_bytes`. `apps/api/internal/platform/storage` (driver `local`, `s3` SigV4 stdlib, `none`; proses gambar stdlib), `core/platform` (`files.go`, `api/files.go`), rute `POST /v1/files`, `GET /v1/files/{id}` dan `/thumb`, `GET /v1/storage/usage`, `PUT /v1/settings/logo`, `GET /v1/public/receipts/{token}/logo`; `image_file_id` pada produk dan sinkron, `receipt.logo_file_id` pada sinkron pengaturan.
- WebP ditolak (butuh dependensi baru); `golang.org/x/image` tidak ada di `go.mod`. Perubahan di luar area: `Dockerfile` api (direktori berkas milik nonroot), `.gitignore` (`.data/`), `dbtest/rowgen.go` (override `files`), `server.go` (batas badan khusus `POST /v1/files`), `main.go`, `config.go`, `compose.yaml` dan `deploy/README.md`. `.env.example` tidak disentuh (aturan: tidak membaca berkas env); variabel `STORAGE_*` dan `S3_*` perlu ditambahkan di sana oleh orang lain.
- `cd apps/api && DATABASE_URL=... go test -tags=integration -run 'TestFilesOverHTTP|TestReceiptCarries' ./cmd/api/` hijau (bukan gambar, SVG, WebP, kosong, melebihi batas, izin per jenis, ubah ukuran dan buang EXIF, pembaca admin dan perangkat, usaha lain 404 dan tidak bisa memasang, sinkron, ganti dan lepas, logo, kuota, pemakaian); `go test ./internal/platform/storage ./internal/http` hijau (kunci, path traversal, orientasi EXIF, bom piksel, tanda tangan S3 terhadap server tiruan, logo struk digital); `go test -tags=integration ./internal/...` hijau termasuk isolasi RLS `files` sebagai `pos_app`.
- TS: `bun test` web (`files/rules.test.ts`), pos (`api/images.test.ts`: cache, offline, token), `packages/ui` (`print/logo.test.ts`); `svelte-check` web dan pos bersih. Belum diuji di peramban. Perlu tinjauan agent terpisah (unggah berkas, RLS, titik masuk publik).

### PAR-05 (produk: ekspor, impor edit, aksi massal, impor stok)
- Tanpa migrasi. `core/catalog` (`export.go`, `bulk.go`, `imports_edit.go`, impor `update_all`), `core/stock/imports.go`, query baru `queries/catalog/imports.sql` dan `queries/stock/imports.sql`, rute `GET /v1/products/export`, `POST /v1/products/bulk`, `POST /v1/stock/imports`, `GET /v1/stock/imports/template`. Audit `product.price_changed`, `product.bulk_<aksi>`, `product.import_applied`, `stocks.imported` (nama bukan berawalan izin supaya pemeriksa dokumen tidak mengira kode izin).
- `cd apps/api && DATABASE_URL=... go test -tags=integration -run 'TestProductExportEditImportBulkAndStockImport|TestProductEditImportNameCategoryStatus' ./cmd/api/` hijau (ekspor lalu impor ulang nol perubahan, edit harga + audit, 500 id < 5 detik, tidak ada yang terhapus, impor stok membuat gerakan `stock_import`); tes unit pembulatan dan parser.
- Web: `/admin/produk/massal`, `/admin/stok/impor`, `bun test` lib/imports hijau. Belum diuji di peramban.

### PAR-04 (impor, ekspor, laporan pelanggan)
- Migrasi 0046 `customer_imports`; tidak ada tabel lain. Tes isolasi RLS: dibuat otomatis dari katalog (`dbtest`) dan ditambah pemeriksaan eksplisit sebagai `pos_app` di `TestCustomerImport`.
- `cd apps/api && DATABASE_URL=... go test -tags=integration -run 'TestCustomerImport|TestCustomerExport|TestCustomerReport' ./cmd/api/` hijau; impor 1.000 baris sekitar 0,7 detik, impor ulang 0 pelanggan baru. `go test ./internal/platform/sheetfile ./internal/core/customers ./internal/core/reports` hijau. Web: `svelte-check` dan `bun test` hijau untuk berkas PAR-04 (satu galat `laporan/nilai-stok` milik PAR-03 pada saat pengujian).
- Perlu tinjauan agent terpisah (unggah berkas, RLS, data pribadi).

### PAR-03 (keuangan sederhana, Laba Rugi, nilai persediaan)
- Migrasi 0045 `finance_categories` dan `finance_entries` (RLS, `forbid_change` pada catatan, kategori bawaan lewat pemicu dan isi ulang). Tes isolasi: dibuat otomatis dari katalog (`internal/platform/tenant` hijau) dan eksplisit sebagai `pos_app` di `TestFinanceOutletScopeAndIsolation`.
- `cd apps/api && DATABASE_URL=... go test -tags=integration -run TestFinance ./cmd/api/` hijau (7 tes: kategori bawaan, Laba Rugi cocok dengan ringkasan dan laporan per produk, catatan tidak bisa diubah atau dihapus, pembalik net nol dan tidak bisa diulang, validasi, cakupan outlet, nilai persediaan, ekspor dan paging). `go vet ./...`, `go test ./...`, `go test -tags=integration` untuk `internal/http`, `internal/platform/...`, `cmd/api` hijau. Web: `svelte-check` (0 galat) dan `bun test` (382 lulus) hijau.
- Belum diuji di peramban: API dev yang sedang berjalan masih build lama (migrasi 0042), jadi halaman `/admin/keuangan`, `/admin/laporan/laba-rugi`, `/admin/laporan/nilai-stok` baru lolos pemeriksaan tipe dan tes unit. Tangkapan layar menunggu deploy staging.
- `bun run check:changed` berhenti di `check:repo` karena kode audit milik tugas lain yang belum ada di `auth-and-roles.md` (sudah diperbaiki untuk PAR-05); bagian PAR-03 tidak ikut galat.
- Perlu tinjauan agent terpisah (laporan uang, RLS).

### PAR-02 (diskon siap pakai)
- Migrasi 0044 `discount_presets` (RLS, pemicu tolak hapus). Domain `core/sales` (`presets.go`, `api/presets.go`, `queries/sales/presets.sql`), izin baru `discount.manage` (pemilik, manajer), `/v1/discount-presets`, entitas sinkron `discount_preset`, tab "Diskon" di `/admin/pengaturan`, dialog diskon kasir. Tidak ada kode hitung uang yang berubah, jadi tidak ada vektor uang baru.
- Go: `cd apps/api && DATABASE_URL=... go test -tags=integration -run TestPAR02 ./cmd/api/` hijau (izin, validasi, nama kembar, sinkron upsert dan archive, urutan, arsip tanpa hapus, audit, isolasi `pos_app`); `go test -tags=integration ./internal/...` hijau. Tes isolasi RLS tabel baru dibuat otomatis dari katalog (`dbtest`).
- TS: `bun test` di `apps/pos` (diskon, apply, engine: preset memakai batas kasir dan PIN supervisor, total sama dengan diskon ketikan), `apps/web` (`discount-presets/rules.test.ts`), `packages/sync`; `svelte-check` pos dan web bersih.
- Catatan: halaman Pengaturan hanya untuk pemilik, jadi manajer (yang punya `discount.manage` lewat API) belum punya jalan masuk di UI admin. Belum diuji di peramban.

### PAR-07

- Tes: Go `cmd/api/price_types_integration_test.go` (admin, impor, sinkron, penanda, RLS sebagai pos_app, kasir inti dengan semua modul aktif) dan `modules/pricetypes/pricetypes_test.go` hijau; bun test `apps/pos/src/lib/modules/pricetypes` 8 lulus. Penyimpangan: tipe pelanggan di `pricetypes_customer_types` (bukan `customers.type_id`); penanda penjualan di `pricetypes_order_tags` lewat mutasi `retail.price_types.tag` (bukan `orders.ext`); impor tipe pelanggan di endpoint modul sendiri; kolom tipe di `/admin/pelanggan` diganti tab Pelanggan di `/admin/tipe-harga`; kait kasir memakai `registerPriceHook` yang sudah ada (tanpa mengubah `engine.ts`/`cart.ts`).

### PAR-15 (label, barcode, pembuat varian)
- Tanpa migrasi dan tanpa endpoint baru. `packages/ui/barcode` (Code 128, EAN-13, EAN-8, QR lewat `print/qr.ts` yang sudah ada; tanpa dependensi baru), `apps/web/src/lib/labels/`, halaman `/admin/produk/label` (templat 58 mm, 33x15 mm, A4 3x8; cetak lewat bingkai tersembunyi; PNG per varian; "Buatkan barcode internal" EAN-13 berawalan 2), `catalog/variant-generator.{ts,svelte}` di sheet produk (hanya saat ubah produk).
- Tes: `cd packages/ui && bun run check` hijau (209 lulus, 21 di antaranya barcode); `cd apps/web && bun run check` hijau (439 lulus, `svelte-check` 0 galat). `bun run check:changed` berhenti di `@pos/api` karena `gofmt` berkas milik tugas lain (`attendance_location_integration_test.go`, `purchasing/receive.go`).
- Belum diuji di peramban dan belum dipindai kamera nyata: kebenaran pola dibuktikan lewat angka periksa contoh bertanda, tabel Code 128 (106 pola unik, 6 elemen berjumlah 11, batang berjumlah genap), dan modul EAN terhadap pola L, G, R.

### PAR-22 (AI Invoicing di balik penyedia tiruan)
- Migrasi 0060 `purchasing_invoice_scans` (RLS, pemicu guard: tanpa hapus, hasil bacaan dan berkas tetap, `converted` dan `discarded` akhir). Berkas lewat penyimpanan PAR-01 (`platform/storage`, kuota dan batas piksel yang sama; PDF batas sendiri 5 MB, disimpan apa adanya, tidak pernah dibuka atau dirender di server, dikirim balik hanya sebagai unduhan). Paket `modules/purchasing/invoiceai` (`Provider`, `Mock` deterministik dari SHA-256 berkas dan nama supplier dan barang usaha, `None`), `INVOICE_AI_PROVIDER` (dev bawaan `mock`, produksi menolak `mock`), rute `/v1/purchasing/invoice-scans...` (config, daftar, unggah, baca, simpan tinjauan, file, thumb, order, discard), izin baru `purchasing.invoice_ai`, halaman `/admin/pembelian/faktur-ai` dengan label "Mode uji (tiruan)".
- Di luar area: `internal/http/files_handlers.go` (batas badan untuk rute unggah faktur), `config.go`, `cmd/api/main.go` (`filesSvc`, `invoicePurchasing`), `routepolicy.go`, `permission.go`, `permissions.ts`, `auth-and-roles.md`, `dbtest/rowgen.go`, `openapi.yaml`, `deploy/staging/compose.yaml`, `deploy/README.md`, `db/AGENTS.md`.
- `cd apps/api && DATABASE_URL=postgres://pos:pos@127.0.0.1:5432/pos go test -tags=integration -run TestInvoiceScan ./cmd/api/` hijau (alur penuh: unggah, tebakan pemetaan, tinjau, buat draf PO tanpa mengubah stok, kirim ulang idempoten; SVG, HTML, WebP, kosong, PDF terlambat, di atas batas ukuran, bom piksel ditolak; provider `none`, penyimpanan mati, modul mati, kuota; pembaca mati dan tak terbaca; isolasi antar usaha sebagai `pos_app`); `go test -tags=integration ./internal/platform/tenant/` hijau (isolasi RLS `purchasing_invoice_scans`); `go test ./internal/modules/purchasing/... ./internal/http/ ./internal/platform/config/` hijau.
- Web: `bun test src/lib/purchasing/invoice.test.ts` hijau, `svelte-check` bersih. Belum diuji di peramban. Perlu tinjauan agent terpisah (unggah berkas, RLS).

### PAR-20 (IMEI dan nomor seri)
- Migrasi 0062 `imei_variants`, `imei_units`, `imei_events`, `imei_order_lines` (RLS; peristiwa dan fakta penjualan append-only lewat `forbid_change`; nomor unik per usaha; `sold` iff ada acuan pesanan dan baris). Modul Go `apps/api/internal/modules/imei`, 7 endpoint `/v1/imei/*`, izin `imei.manage`, mutasi `retail.imei.lines`, entitas sinkron `imei_variant` dan `imei_unit` (unit per outlet perangkat; yang terjual hilang dari perangkat). Kasir lewat slot `cashier.line_actions` dan `registerSaleHook`, tanpa menyentuh `engine.ts` atau `cart.ts`. Admin `/admin/nomor-seri` (terima ketik, tempel, kamera).
- Go: `cd apps/api && DATABASE_URL=postgres://pos:pos@127.0.0.1:5432/pos go test -tags=integration -run TestImei ./cmd/api/` hijau (aturan penerimaan: Luhn, duplikat, kirim ulang; satu nomor terjual sekali; dua kasir menjual nomor yang sama: yang kedua `imei_unavailable` dan unit tetap pada penjualan pertama; `imei_missing`; refund membebaskan nomor dan menjualnya lagi dengan riwayat 4 baris; koreksi `return` dan `restock`; pemicu append-only; pembaca sinkron per outlet; RLS sebagai `pos_app`). `go test -tags=integration ./internal/platform/tenant/` hijau (tes isolasi dibangkitkan, tanpa override rowgen).
- TS: `apps/pos` `bun run check` hijau (695 lulus, 5 di antaranya modul imei, termasuk "modul mati: kasir tidak berubah" dan "satu ketukan"), `apps/web` `bun run check` hijau (461 lulus).
- Penyimpangan: server tidak dapat menolak `order.complete` karena nomor tidak tersedia (penjualan sudah terjadi di tablet); bentrok ditandai `imei_unavailable` di "Perlu ditinjau" dan unit tetap pada penjualan pertama. Tombol Bayar tidak diblokir bila nomor kurang (butuh kait validasi di `engine.ts`, milik PAR-16): server menandai `imei_missing`. Belum diuji di peramban atau dengan kamera nyata.
- Perlu tinjauan agent terpisah (stok, sinkron, RLS).

### PAR-17 dan PAR-20 lanjutan (versi isi paket, selisih, impor, pindah outlet IMEI)
- Migrasi 0066: `bundles_versions` dan `bundles_version_items` (hanya-tambah lewat `forbid_change`, RLS, diisi untuk paket lama); `imei_events.from_outlet_id/transfer_id` dan peristiwa `transferred`. Stok isi memakai versi yang berlaku pada `orders.created_at`; `settlePending` dihapus. IMEI: `GET /imei/gap`, `POST /imei/imports` (pratinjau lalu simpan) dan `GET /imei/imports/template`, `POST /imei/transfers` (unit pindah dan stok inti ikut lewat `stock/api.TransferService`). Admin `/admin/nomor-seri`: impor berkas, tabel selisih, pindah outlet.
- Go: `DATABASE_URL=postgres://pos:pos@127.0.0.1:5432/pos go test -count=1 -tags=integration -run 'TestBundles|TestImei' ./cmd/api/` hijau (termasuk `TestBundlesLateOfflineSaleAfterAnEditUsesTheVersionOfItsTime`, `TestBundlesRemovalIsAVersionToo`, `TestImeiGapReport...`, `TestImeiFileImportPreviewThenCommit`, `TestImeiTransferMovesUnitsWithCoreStock`); `go test -tags=integration ./internal/platform/tenant/` hijau (isolasi dua tabel baru tanpa override rowgen).

**Bukti selesai (MDR dan komisi lanjutan, migrasi 0069)**: `cd apps/api && DATABASE_URL=postgres://pos:pos@127.0.0.1:5432/pos go test -count=1 -tags=integration -run 'Mdr|MDR|Commission' ./cmd/api/` hijau (tabel MDR kosong bawaan, tolak tunai dan persen di luar rentang, tarif lama dipakai hari lampau, pembulatan 13,75 menjadi 14 dengan biaya tetap, hari tanpa tarif dihitung kotor, baris terbaru pada tanggal sama menang, tidak bisa diubah atau dihapus, isolasi usaha; target bertingkat, bonus, pembayaran sebagian dan lunas, koreksi negatif tidak boleh melebihi pembayaran, pembayaran tidak bisa diubah; staf per baris sebelum dan sesudah penjualan dihitung, refund menarik dari pemegang baru, ditolak saat modul mati). `go test ./internal/core/reports ./internal/modules/commission` (pembulatan MDR, bonus dan status bayar). `go test -tags=integration ./internal/platform/tenant/` hijau (isolasi `pos_app` untuk empat tabel baru). Web: `bun run check` hijau; POS: `bun run check` hijau (`modules/commission/commission.test.ts`). Pemeriksaan e2e kasir "decimal weighed goods": tombol "Simpan" ada dua (Simpan tagihan di panel pesanan dan Simpan di dialog jumlah); bukan galat UI dan bukan akibat perubahan terbaru (tombol Simpan tagihan sudah ada sejak commit 387e48d); selektor dipersempit ke dialog.
