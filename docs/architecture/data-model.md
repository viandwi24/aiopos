# Model data

Skema SQL lengkap untuk MVP ada di `docs/architecture/schema.sql`. Dokumen ini menjelaskan aturan yang tidak terlihat dari skema.

## 1. Aturan umum

| Aturan | Keterangan |
|---|---|
| **ID** | UUID versi 7, **dibuat di perangkat** untuk semua data yang bisa dibuat offline (pesanan, baris, pembayaran, refund, gerakan kas, gerakan stok, pelanggan, shift). UUIDv7 berurutan menurut waktu sehingga ramah indeks. Lihat ADR-0004. |
| **Tenant** | Setiap tabel usaha punya `business_id` dan kebijakan RLS. Lihat `docs/architecture/multitenancy.md`. |
| **Uang** | `bigint` dalam rupiah bulat. Tidak ada `float` atau `numeric` untuk uang. Lihat ADR-0006. |
| **Persen** | `integer` dalam basis poin: 1.100 = 11%. |
| **Jumlah barang** | `numeric(12,3)`; di kode dihitung sebagai bilangan bulat per seribu. |
| **Waktu** | `timestamptz`, disimpan UTC. `created_at` adalah waktu di perangkat; `recorded_at` adalah waktu server menerima. Laporan memakai `created_at` atau `closed_at` dalam zona waktu usaha. |
| **Tidak ada hapus** | Pesanan, baris, pembayaran, refund, gerakan kas, gerakan stok, dan log audit tidak pernah dihapus atau diubah nilainya. Status boleh berubah sesuai mesin status di bagian 3. Data induk (produk, pelanggan, outlet) diarsipkan dengan `archived_at`. Lihat ADR-0007. |
| **Snapshot** | Baris pesanan menyalin nama produk, nama varian, harga, opsi, harga modal, dan status bebas pajak saat terjual. Pesanan menyalin tarif pajak, biaya layanan, dan aturan pembulatan. |
| **Metadata modul** | Kolom `ext jsonb` pada `orders` dan `order_lines`, dengan kunci per modul. Inti tidak membaca `ext`. Lihat `docs/architecture/module-system.md`. |

## 2. Entitas

### Identitas dan tenant
- `users`: akun global. Email atau nomor HP, hash password.
- `businesses`: tenant. Nama, jenis, zona waktu, mata uang, paket.
- `outlets`: lokasi. Kode 2–5 huruf untuk nomor struk.
- `memberships`: staf dalam usaha. Peran, hash PIN, tambahan dan pengurangan izin, cakupan outlet. `user_id` boleh kosong.
- `membership_outlets`: outlet yang boleh diakses jika keanggotaan tidak mencakup semua outlet.
- `devices`: perangkat terpasang. Outlet, peran, kode pendek (K1), hash token.
- `device_pairing_codes`: kode pasang 6 digit, sekali pakai.

### Katalog
- `categories`, `products`, `product_variants`: setiap produk punya minimal satu varian; harga dan harga modal ada di varian.
- `modifier_groups`, `modifiers`, `product_modifier_groups`: grup opsi tambahan (batas pilih min/maks, urutan), opsinya dengan tambahan harga (rupiah bulat, boleh nol), dan grup yang dipasang ke produk berurutan.
- `product_imports`: catatan setiap impor produk yang disimpan (berkas sha256, mode, jumlah dibuat/diperbarui/dilewati/salah, pelaku). Hanya ditambah, tidak diubah.

### Penjualan
- `orders`: pesanan. Status, total-total, tarif yang disalin, cap transaksi.
- `order_lines`: baris. Snapshot, jumlah, diskon, alokasi diskon pesanan, pajak per baris.
- `order_discounts`: diskon dengan pelaku, penyetuju, dan alasan.
- `payments`: satu penerimaan uang dengan satu metode, untuk pesanan atau untuk pelunasan kasbon.
- `payment_intents`: tagihan QRIS ke penyedia. Sejak 0026: `captured_amount` (nominal menurut penyedia), `closed_at`, `late_capture`, `updated_at`, pemicu `payment_intents_guard` (tidak bisa dihapus, fakta tetap, status hanya maju, `payment_id` diisi sekali) dan kebijakan hanya-baca `payment_intent_provider_lookup` untuk webhook.
- `payment_orphan_resolutions` (0026): penyelesaian pembayaran yatim oleh pemilik (`linked` dengan pesanan dan pembayaran baru, atau `refunded_outside` dengan catatan); satu per intent, hanya-tambah (US-064).
- `refunds`, `refund_lines`, `refund_payments`: pengembalian dan ke metode mana uangnya keluar.
- `receivables`: kasbon per pesanan, dengan jatuh tempo; id = id pembayaran kasbon di pesanan itu. Pelunasan adalah `payments` dengan `receivable_id`; `paid_amount` = jumlahnya, paling banyak `amount`. Sejak 0020: `over_limit`, `written_off_amount`, `written_off_at`, `updated_at`, dan pemicu `receivables_guard` (tidak bisa dihapus; fakta kasbon tidak berubah, `paid_amount` hanya naik, status keluar dari `open` sekali).
- `receipt_links`: token struk digital per pesanan lunas (hanya hash SHA-256), dibuat perangkat lewat mutasi `receipt.link`; hanya-tambah, dicari tanpa usaha lewat kebijakan `receipt_token_lookup` (CORE-22).

### Kas
- `cash_drawers`: laci, terikat ke satu perangkat.
- `shifts`: buka dan tutup laci.
- `cash_movements`: kas masuk, kas keluar, buka laci tanpa transaksi.

### Stok
- `stock_movements`: setiap perubahan stok. Sejak 0021: `ref_line_id` (baris sumber; unik per alasan, jadi satu baris sumber satu gerakan) dan `adjust_reason`. Sejak 0024: alasan `opname_late_sync` (membatalkan gerakan penjualan/batal/refund yang tersinkron setelah opname yang sudah menghitungnya selesai; `ref_line_id` = gerakan itu; `docs/specs/stock.md`).
- `stock_balances`: jumlah saat ini per outlet dan varian, dipelihara server dari gerakan.
- `stock_counts`, `stock_count_lines`: opname (sejak 0021: `note`, `closed_by`, satu draft per outlet, tidak bisa dihapus).

### Pelanggan
- `customers`: nama, nomor HP (angka berawalan 0, unik per usaha), catatan, batas kasbon. Sejak 0020: `field_at` (waktu perubahan tiap kolom, untuk aturan bentrok per kolom), `phone_conflict` (nomor dari kasir yang bentrok, menunggu admin), `updated_at`; tidak bisa dihapus (diarsipkan).
- `customer_imports`: catatan setiap impor pelanggan yang disimpan (berkas sha256, mode, `on_existing`, jumlah dibuat/diperbarui/dilewati/salah, pelaku). Hanya ditambah, tidak diubah (0046).

### Pengaturan, modul, pembayaran
- `business_settings`, `payment_methods`, `discount_presets`, `payment_routes`, `payment_provider_accounts`, `business_modules`, `business_setup` (progres panduan atur cepat, CORE-37).

### Platform
- `audit_log`, `outbox_events`, `change_log`, `sync_receipts`, `sync_held_mutations` (mutasi perangkat yang dicabut, menunggu keputusan pemilik; migrasi 0007).
- `data_exports` (ekspor seluruh data CORE-36: status, zip, jumlah baris, kedaluwarsa; migrasi 0019) dan `support_access_grants` (izin akses dukungan sementara US-152, hanya baca, hanya bisa dicabut sekali; migrasi 0019).
- `approvals` (persetujuan supervisor yang diterima server, satu baris per persetujuan, hanya bertambah; migrasi 0014) dan `membership_rights_history` (keadaan hak anggota setiap kali berubah, ditulis pemicu, hanya bertambah; migrasi 0014). Lihat `docs/specs/staff.md` CORE-07. Migrasi 0017: isi ulang riwayat untuk anggota yang belum punya baris (backfill 0014 tidak melihat apa pun bila pemilik tabel bukan superuser), pemicu `membership_outlets` juga menyala pada update, dan `order_discounts (business_id, approval_id)` menjadi kunci asing ke `approvals` (divalidasi bila tidak ada baris yatim; bila ada, tetap NOT VALID dan migrasi memberi peringatan).

## 3. Mesin status

### Pesanan

```
            simpan                bayar lunas
 draft ───────────────▶ open ─────────────────▶ paid ──refund sebagian──▶ partially_refunded
   │                     │                        │                              │
   │ bayar lunas         │ batal                  │ refund penuh                 │ refund sisa
   └─────────────▶ paid  ▼                        ▼                              ▼
                       voided                  refunded ◀───────────────────────┘
```

- `draft` hanya ada di perangkat: keranjang yang belum disimpan atau dibayar. Tidak disinkronkan.
- `open` adalah tagihan terbuka; disinkronkan dan terlihat oleh perangkat lain di outlet.
- `paid` berarti jumlah pembayaran `captured` ≥ total. Kasbon dihitung sebagai pembayaran dengan metode `receivable`.
- Pesanan `paid` tidak bisa kembali ke `open` atau `voided`.
- `open` → `split` (CORE-15, split per item, migrasi 0015): induk berhenti di `split`; anaknya tagihan `open` baru dengan `parent_order_id` yang dibayar sendiri. Induk `split` tidak dihitung laporan dan tidak bisa dibayar, dibatalkan, atau diubah lagi.

### Pembayaran

| Status | Arti |
|---|---|
| `captured` | Uang diterima. Satu-satunya status yang dihitung di laporan. |
| `voided` | Dicatat lalu dihapus dari daftar sebelum pesanan lunas (F4). Tetap tersimpan. |

### Tagihan QRIS (`payment_intents`)

`pending` → `captured` | `expired` | `cancelled` | `failed`; intent yang sudah ditutup masih bisa menjadi `captured` (`late_capture = true`). Webhook tidak membuat baris `payments`: pesanannya mungkin belum ada di server. Baris `payments` (dengan `intent_id`, `provider_code`) dibuat saat penjualan QRIS dari perangkat memakai intent itu (`payment_id` diisi; indeks unik di kedua arah), atau saat pemilik menautkan pembayaran yatim ke pesanan. Uang yang tak pernah dipakai tidak pernah menjadi baris `payments`; ia tetap di intent sampai diselesaikan (`payment_orphan_resolutions`), sehingga kolom `payments.orphan` belum dipakai.

`payment_intents.order_id` sengaja **tidak** memakai kunci asing: pesanan mungkin belum tersinkron saat intent dibuat.

### Shift

`open` → `closed`. Indeks unik parsial menjamin satu shift `open` per laci.

### Kasbon

`open` → `paid` | `written_off`. `paid` terjadi otomatis saat jumlah pelunasan mencapai nilai kasbon.

## 4. Perhitungan uang

Perhitungan ini diimplementasikan **dua kali**, di Go (`apps/api/internal/core/sales/money`) dan di TypeScript (`packages/contracts/money`), lalu diuji dengan **vektor uji yang sama** di `packages/contracts/test-vectors/money/*.json`. Setiap perubahan aturan harus menambah vektor uji baru.

### 4.1 Fungsi pembulatan

Semua nilai tidak negatif. `rhu(a, b, c)` = pembulatan setengah ke atas dari `a × b / c` dengan aritmetika bilangan bulat 64-bit:

```
rhu(a, b, c) = (a * b + c / 2) / c     // pembagian bulat
```

Batas aman: `a × b` < 9,2 × 10^18. Nilai pesanan maksimum yang diterima adalah Rp10^12.

### 4.2 Urutan langkah

Masukan: baris (harga varian, total opsi, jumlah dalam per seribu, diskon baris, bebas pajak), diskon pesanan, tarif biaya layanan, apakah biaya layanan berlaku untuk tipe pesanan ini, tarif pajak, mode termasuk pajak, apakah pajak mencakup biaya layanan, aturan pembulatan.

1. **Bruto baris** `g = rhu(harga_varian + total_opsi, jumlah_milli, 1000)`
2. **Diskon baris** `d` = persen: `rhu(g, bp, 10000)`; nominal: `min(nominal, g)`. Baris setelah diskon baris: `n = g − d`.
3. **Subtotal** `S = Σ n`.
4. **Diskon pesanan** `D` = persen: `rhu(S, bp, 10000)`; nominal: `min(nominal, S)`. Bagikan `D` ke baris secara proporsional terhadap `n` dengan **metode sisa terbesar**, sehingga jumlah alokasi tepat `D`. Jika sisa pembagian sama besar, kelebihan Rp1 diberikan ke baris yang urutannya lebih awal. **Neto baris** `a = n − alokasi`; nilai inilah yang disimpan di `order_lines.net`.
5. **Dasar** `B = S − D`.
6. **Biaya layanan** `L = berlaku ? rhu(B, bp_layanan, 10000) : 0`.
7. **Pajak**. Dasar kena pajak `P = Σ a` (baris tidak bebas pajak) `+ (pajak_mencakup_layanan ? L : 0)`.
   - Mode belum termasuk pajak: `T = rhu(P, bp_pajak, 10000)`; total sebelum pembulatan `X = B + L + T`.
   - Mode sudah termasuk pajak: `T = P − rhu(P, 10000, 10000 + bp_pajak)`; `X = B + L`.
8. **Pembulatan** ke satuan `u` dengan mode ke bawah, ke atas, atau terdekat (setengah ke atas). `R = bulat(X) − X`, boleh negatif.
9. **Total** `= X + R`.

Pajak dialokasikan ke baris kena pajak (dan biaya layanan) dengan metode sisa terbesar untuk laporan per produk.

**Pajak ganda dan biaya tambahan (PAR-16, V20 sampai V23).** Hanya berlaku bila masukan punya daftar `taxes` atau `fees`; tanpa keduanya langkah 6 sampai 9 di atas tidak berubah sedikit pun. Langkah baru di antara 6 dan 7:
- 6b. **Biaya tambahan** `F_i`, dalam urutan daftar, untuk biaya yang berlaku pada tipe pesanan (`FeeApplies`: daftar tipe kosong = semua pesanan): persen `rhu(B, bp, 10000)`, tetap `nilai`; 0 bila pesanan tanpa baris aktif. `F = Σ F_i`. Dasar kena pajak `P` bertambah `F_i` untuk biaya `taxable`.
- 7. **Pajak** `T_j`, dalam urutan daftar. Belum termasuk pajak: `T_j = rhu(P_j, bp_j, 10000)` dengan `P_j = P`, atau `P + Σ T sebelumnya` untuk pajak `compound`; `X = B + L + F + Σ T_j`. Sudah termasuk pajak (`compound` tidak berlaku): `T = P − rhu(P, 10000, 10000 + Σ bp_j)`, dibagi ke tiap pajak menurut tarif dengan `Allocate` (sisa terbesar, seri ke yang lebih awal); `X = B + L + F` (biaya ditambahkan di atas harga).
- Biaya `after_rounding` (V27, ongkir toko online): tidak ikut dasar pajak (menimpa `taxable`) dan tidak ikut pembulatan: `X` dihitung tanpa biaya itu, dibulatkan, lalu `total = X dibulatkan + Σ F_i after_rounding`. `rounding` hanya selisih pembulatan `X`; `fee_total` tetap memuat semua biaya, sehingga `total = B + L + F + Σ T + rounding` tetap berlaku.
- Biaya khusus barang bertanda (`applies_to` `product_flag`, V28 sampai V30): hanya baris yang `fee_flag`-nya benar (salinan tanda produk saat terjual) yang dihitung. Persen = `rhu(Σ neto baris bertanda, bp, 10000)`; tetap = nilainya sekali per pesanan, 0 bila tidak ada baris bertanda aktif. Refund biaya semacam ini proporsional terhadap nilai baris bertanda yang direfund saja (barang tak bertanda mengembalikan biaya 0), dengan aturan kumulatif dan sisa yang sama; refund penuh tetap mengembalikan biaya tepat. Pesanan toko online dan QR tidak punya tanda per baris, jadi biaya jenis ini 0 di sana.
- Hasil menambah `fee_total`, `fee_lines`, `tax_lines`, `tax_bases` (hanya ada bila masukannya punya daftar).
- Refund (4.3): tiap biaya dan tiap pajak mengikuti aturan kumulatif pajak tunggal, masing-masing terhadap `Σ a` dan nilai baris yang direfund; total refund = nilai baris + layanan + biaya + pajak + pembulatan. Refund penuh = total pesanan.

### 4.3 Refund sebagian

- Nilai baris yang direfund: `rhu(a, jumlah_refund_milli, jumlah_milli)`. Refund terakhir untuk sebuah baris mengambil sisa yang belum direfund, agar tidak ada selisih Rp1 yang tertinggal.
- Pajak dan biaya layanan direfund proporsional terhadap nilai baris yang direfund, dengan aturan sisa yang sama.
- Pembulatan pesanan `R` dibagi ke baris proporsional terhadap `a` (net) dengan metode sisa terbesar, seri ke baris yang lebih awal, seperti diskon pesanan (`R` negatif: besarnya yang dibagi, tandanya dikembalikan). Setiap refund mengembalikan bagian pembulatan baris yang direfund (ADR 0021), sehingga refund sebagian tidak pernah melebihi sisa yang dibayar.
- Semua dihitung kumulatif (`Refund` / `refundOrder`, vektor V11, V12, V15 sampai V17): nilai baris setelah refund ini = `a` bila seluruh jumlah baris sudah direfund, selain itu `rhu(a, jumlah_kumulatif_milli, jumlah_milli)`; nilai refund = itu dikurangi yang sudah direfund. Biaya layanan setelah refund = `rhu(L, Σ nilai baris yang sudah direfund, Σ a)`; pajak = `rhu(T, nilai baris kena pajak yang sudah direfund, Σ a kena pajak)` (semua baris bila tidak ada yang kena pajak), `T` penuh pada refund terakhir; masing-masing dikurangi yang sudah direfund. Pajak refund dibagi ke baris dengan metode sisa terbesar. Total refund = nilai baris + biaya layanan + pajak (hanya bila harga belum termasuk pajak) + pembulatan. Pembulatan setelah refund untuk sebuah baris = bagiannya `r` bila seluruh jumlah sudah direfund, selain itu `rhu(|r|, jumlah_kumulatif_milli, jumlah_milli)` dengan tanda `r`; dihitung dari jumlah yang sudah direfund, tanpa simpanan tambahan. Bila Σ `a` = 0, pembulatan dikembalikan pada refund terakhir. Refund penuh selalu sama dengan total pesanan. Ongkir `after_rounding` dan biaya lain kembali proporsional nilai baris yang direfund (biaya bertanda: nilai baris bertanda); pajak biaya kena pajak mengikuti porsi pajak baris. Vektor V31.
- Pembagian bawaan ke pembayaran (`SplitRefund` / `splitRefund`): proporsional terhadap jumlah tiap pembayaran, sisa terbesar, seri ke pembayaran yang lebih awal. Rincian `lines_amount`, `service_charge`, `tax`, `rounding` disimpan di `refunds` (migrasi 0016).

### 4.4 Batas diskon dan pembayaran campuran

- **Ukuran diskon** dalam basis poin (`DiscountBP` / `discountBp`): persen memakai nilainya sendiri; nominal (dipotong ke dasarnya) = `ceil(nominal × 10000 / dasar)`, 0 bila nominalnya 0. Dasar diskon baris = bruto baris `g`; dasar diskon pesanan = subtotal `S`.
- **Dalam batas** (`DiscountWithinLimit` / `discountWithinLimit`) jika ukuran ≤ `discount_limit_bp` pemberi. Persen dibandingkan langsung supaya pembulatan rupiah `rhu` tidak membuat 20% melewati batas 20%. Di atas batas memerlukan penyetuju dengan batas ≥ ukuran (CORE-12, CORE-07).
- **Biaya layanan berlaku** (`ServiceApplies` / `serviceApplies`) hanya untuk pesanan bertipe yang ada di `service_order_types`; pesanan tanpa tipe tidak dikenai.
- **Pembayaran campuran** (`Settle` / `settlePayments`): pembayaran diterapkan berurutan. Sisa `due = max(total − dibayar, 0)`. Tunai: `amount = min(diterima, due)`, `kembalian = diterima − amount`. Non-tunai: `amount = dimasukkan`, tanpa kembalian. Hasil: `paid = Σ amount`, `remaining = max(total − paid, 0)`, `excess = max(paid − total, 0)` (hanya mungkin dari non-tunai, dan tidak boleh diizinkan), `change_total = Σ kembalian`.

### 4.6 Split bill

- **Bagi rata** (`SplitEqual` / `splitEqual`): setiap bagian `floor(total / n)`, sisa ke bagian terakhir (CORE-15 aturan 4). Bayar per bagian dengan `order.add_payment`.
- **Per item** (`SplitItems` / `splitItems`, diperiksa dulu dengan `CheckSplit` / `checkSplit`): setiap anak dihitung penuh dengan langkah 4.2 dan tarif induk dari baris yang dipindahkan (baris boleh dipecah dalam jumlah utuh). Selisih `total induk − Σ total anak` (dari layanan, pajak, dan pembulatan per anak) dibagi ke semua anak dengan `Allocate` berbobot total anak (sisa terbesar, seri ke anak yang lebih awal; bobot sama rata bila semua anak Rp0; selisih negatif dibagi besarnya lalu diberi tanda) dan menjadi `rounding_adjust` tiap anak (ditambahkan ke `R`). Bagian tidak pernah melebihi total anak, jadi tidak ada anak negatif dan jumlah total anak selalu sama persis dengan total induk (ADR-0022). Diskon tidak bisa di-split per item (`has_discounts`).
- `rounding_adjust` disimpan di `orders` dan dipakai lagi setiap kali anak dihitung ulang. Vektor V13, V14, V18, V19.

### 4.5 Vektor uji contoh

Vektor lengkap dalam format JSON ada di `packages/contracts/test-vectors/money/` (V1–V19; V8–V10 juga menguji `settlement` dan `discount_checks`). Tiga di antaranya:

**V1. Pajak belum termasuk, tanpa diskon**
2× Rp22.000, 1× Rp28.000, pajak 11%.
`S = 72.000`, `D = 0`, `T = rhu(72.000, 1.100, 10.000) = 7.920`, **total Rp79.920**.

**V2. Diskon pesanan, biaya layanan, pajak mencakup layanan, pembulatan terdekat Rp100**
Baris sama dengan V1. Diskon pesanan 10%, layanan 5%, pajak 11%.
- `S = 72.000`, `D = 7.200`, alokasi 4.400 dan 2.800
- `B = 64.800`, `L = 3.240`
- `P = 64.800 + 3.240 = 68.040`, `T = rhu(68.040, 1.100, 10.000) = 7.484`
- `X = 64.800 + 3.240 + 7.484 = 75.524`, `R = −24`, **total Rp75.500**

**V3. Pajak sudah termasuk**
1× Rp22.200, pajak 11% termasuk.
`P = 22.200`, `rhu(22.200, 10.000, 11.100) = 20.000`, `T = 2.200`, **total Rp22.200**.

## 5. Nomor struk

Format: `{kode outlet}-{kode perangkat}-{YYMMDD}-{urut 4 digit}`, contoh `KMG-K1-261206-0042`.

- Dibuat di perangkat, sehingga unik tanpa koordinasi meski offline.
- Tanggal mengikuti zona waktu usaha.
- Urutan per perangkat per hari disimpan di penyimpanan lokal. Jika data lokal hilang dan perangkat dipasang ulang, perangkat mendapat kode baru (K3), sehingga tidak ada bentrok.
- Unik per usaha di database (`unique (business_id, number)`).
- Split per item memberi nomor baru untuk setiap pesanan anak.

## 6. Cap transaksi

Kolom yang diisi otomatis pada `orders`, `payments`, `refunds`, `cash_movements`, dan `stock_movements`:

| Kolom | Sumber |
|---|---|
| `business_id` | Token perangkat |
| `outlet_id` | Token perangkat |
| `device_id` | Token perangkat |
| `shift_id` | Shift terbuka di laci perangkat saat itu; boleh kosong jika kewajiban shift dimatikan |
| `created_by` | Keanggotaan kasir aktif |
| `approved_by` | Keanggotaan yang memberi PIN supervisor, jika ada |
| `channel` | Peran perangkat: `pos`, `kiosk`, `qr`, `online` |

Pembayaran mencatat `shift_id` sendiri, terpisah dari pesanannya. Pesanan yang dibuka di shift pagi dan dibayar di shift siang masuk ke kas shift siang.

## 7. Yang disiapkan untuk tahap berikutnya

| Kebutuhan | Persiapan di MVP |
|---|---|
| Multi-outlet | `outlet_id` di semua tabel operasional; `memberships.all_outlets` |
| Harga per outlet | Ditambahkan sebagai tabel `variant_outlet_prices`; harga varian tetap jadi bawaan |
| Modul | Kolom `ext`, tabel `business_modules`, outbox kejadian |
| Kanal lain | Kolom `channel` |
| Gateway kedua | `payment_routes`, `provider_code` di pembayaran |
