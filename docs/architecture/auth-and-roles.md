# Login, PIN, peran, dan izin

## 1. Tiga lapis identitas

| Lapis | Siapa | Bagaimana | Dipakai untuk |
|---|---|---|---|
| **Akun** | Pemilik, manajer, staf yang memakai admin web | Nomor HP atau email + password; OTP untuk verifikasi dan pemulihan | Admin web, ringkasan HP, pemasangan perangkat |
| **Perangkat** | Tablet kasir | Token perangkat dari pemasangan | Semua panggilan API dari perangkat |
| **Staf di perangkat** | Siapa pun yang bekerja di kasir | PIN 4–6 digit | Menentukan pelaku setiap aksi di perangkat |

Staf kasir tidak pernah membutuhkan email atau password. Ini keputusan sengaja (ADR-0011) dan pembeda terhadap Kasir Pintar.

## 2. Sesi

### Admin web
- Sesi berbasis cookie `HttpOnly`, `Secure`, `SameSite=Lax`.
- Admin, kasir, dan API berada di satu situs (`viandwi24.com`) meski beda host, jadi cookie `SameSite=Lax` + `Secure` cukup; cookie `session` host-only di host API (tanpa atribut `Domain`) dan dikirim lintas host oleh browser lewat CORS dengan kredensial: API hanya mengizinkan origin persis dari `CORS_ALLOWED_ORIGINS` (tanpa `*`), dan permintaan preflight `OPTIONS` dijawab 204 sebelum autentikasi. Header yang boleh dibaca browser lintas origin (`Access-Control-Expose-Headers`): `ETag`, `X-Request-Id`, `Idempotent-Replayed`, `Retry-After`, `Content-Disposition` (nama berkas ekspor laporan).
- Berlaku paling lama 30 hari sejak masuk (`expires_at`, tidak diperpanjang) dan kedaluwarsa setelah 7 hari tanpa aktivitas (`last_seen_at`, ditulis paling sering sekali per menit). Cookie `session` berisi token acak; server hanya menyimpan hash-nya.
- Aksi sensitif (mengubah peran, menghapus usaha, mengubah pengaturan pajak, mengekspor data) meminta password ulang jika sesi lebih dari 15 menit.
- Perlindungan CSRF dengan token untuk semua permintaan yang mengubah data: cookie `csrf_token` (bisa dibaca JavaScript) disalin ke header `X-CSRF-Token`; server memeriksanya terhadap HMAC dari id sesi. Salah atau kosong: 403 `csrf_invalid`. Token perangkat tidak memakai cookie sehingga tidak perlu CSRF.
- Usaha yang dikerjakan dipilih lewat header `X-Business-Id`; server memeriksa keanggotaan aktif akun di usaha itu pada setiap permintaan. Header tidak pernah dipercaya sendirian.
- Setiap operasi di `openapi.yaml` punya aturan akses di `apps/api/internal/http/routepolicy.go` (siapa, usaha, izin, aksi sensitif); tes gagal jika ada operasi tanpa aturan, dan operasi tanpa aturan ditolak saat berjalan.

### Perangkat
- Token perangkat dikirim di header `Authorization: Bearer <token>`. Server membedakan token perangkat dari token lain lewat awalannya.
- Token tidak kedaluwarsa, tetapi bisa dicabut kapan saja dari admin.
- Perangkat punya peran (`cashier`, `customer_display`, `queue_display`, `kiosk`; PKG-02) yang dibaca server dari tabel perangkat pada setiap permintaan, bukan dari permintaan. Peran bukan peran anggota: ia mempersempit apa yang boleh dipanggil token itu. Rute tanpa daftar peran hanya untuk kasir; sinkron dipotong per peran (kios hanya menarik menu dan hanya mendorong `kiosk.order.submit`, layar tidak menarik atau mendorong apa pun). Tabel hak: `docs/specs/device-roles.md`.
- Setiap mutasi membawa `actor_id` (keanggotaan kasir aktif). Server memeriksa bahwa keanggotaan itu ada di usaha yang sama dan boleh bekerja di outlet perangkat.

### Verifikasi PIN
- PIN diverifikasi **di perangkat**, terhadap hash yang diunduh lewat sinkron, sehingga bekerja offline.
- Hash memakai argon2id dengan parameter yang disesuaikan agar verifikasi di perangkat acuan sekitar 200 ms.
- Karena PIN pendek, hash PIN rentan ditebak jika perangkat dicuri dan penyimpanannya dibongkar. Mitigasi: hash PIN tidak pernah keluar dari outlet, perangkat dicabut menghapus data lokal saat tersambung, dan aksi uang tetap terlihat di log audit. Risiko ini diterima untuk MVP dan dicatat di `docs/architecture/security.md`.

## 3. Peran bawaan

| Peran | Untuk | PIN |
|---|---|---|
| `owner` | Pemilik usaha. Tidak bisa dihapus selama hanya ada satu. | 6 digit |
| `manager` | Mengelola outlet, produk, staf | 6 digit |
| `supervisor` | Kepala shift; menyetujui aksi sensitif di kasir | 6 digit |
| `cashier` | Bertransaksi | 4–6 digit |

## 4. Izin

Izin diperiksa di perangkat (untuk tampilan dan offline) **dan** di server (untuk keamanan). Server tidak percaya pada pemeriksaan perangkat.

| Izin | Arti | owner | manager | supervisor | cashier |
|---|---|:-:|:-:|:-:|:-:|
| `order.create` | Membuat dan membayar pesanan | ✓ | ✓ | ✓ | ✓ |
| `order.discount` | Diskon sampai batas peran | ✓ | ✓ | ✓ | batas 0% |
| `order.line.void` | Batalkan baris yang sudah disimpan atau dicetak | ✓ | ✓ | ✓ | — |
| `order.void` | Batalkan pesanan yang belum dibayar | ✓ | ✓ | ✓ | — |
| `order.refund` | Refund | ✓ | ✓ | ✓ | — |
| `payment.remove_pending` | Hapus pembayaran sebelum pesanan lunas | ✓ | ✓ | ✓ | — |
| `receivable.create` | Memberi kasbon | ✓ | ✓ | ✓ | ✓ |
| `receivable.over_limit` | Kasbon melebihi batas pelanggan | ✓ | ✓ | ✓ | — |
| `receivable.write_off` | Menghapusbukukan kasbon | ✓ | — | — | — |
| `cash.pay_in` | Kas masuk | ✓ | ✓ | ✓ | ✓ |
| `cash.pay_out` | Kas keluar | ✓ | ✓ | ✓ | — |
| `cash.drawer.open` | Buka laci tanpa transaksi | ✓ | ✓ | ✓ | — |
| `shift.open_close` | Buka dan tutup shift | ✓ | ✓ | ✓ | ✓ |
| `shift.view_expected` | Melihat kas seharusnya dan selisih | ✓ | ✓ | — | — |
| `customer.manage` | Menambah dan mengubah pelanggan | ✓ | ✓ | ✓ | ✓ |
| `catalog.manage` | Mengubah produk, harga, opsi | ✓ | ✓ | — | — |
| `stock.adjust` | Penyesuaian dan opname | ✓ | ✓ | ✓ | — |
| `stock.transfer` | Membuat, mengirim, menerima, dan membatalkan transfer stok antar outlet (paket Tumbuh, PKG-01); outlet asal untuk membuat dan mengirim, outlet tujuan untuk menerima | ✓ | ✓ | — | — |
| `recipes.manage` | Modul resep: bahan baku, resep, harga bahan (`fnb.recipes`) | ✓ | ✓ | — | — |
| `purchasing.manage` | Modul pembelian: supplier, pembelian (purchase order), terima barang, hutang supplier dan pembayarannya (`inventory.purchasing`) | ✓ | ✓ | — | — |
| `purchasing.invoice_ai` | Modul pembelian, faktur dari foto: mengunggah foto atau PDF faktur supplier, meninjau dan memetakan barisnya, lalu membuat draf pembelian darinya (`inventory.purchasing`, PAR-22). Draf tidak mengubah stok; memesan dan menerimanya tetap `purchasing.manage` | ✓ | ✓ | — | — |
| `report.view` | Laporan penjualan | ✓ | ✓ | shift sendiri | — |
| `report.view_own_shift` | Shift sendiri dan transaksinya (pengganti `report.view` untuk supervisor) | — | — | ✓ | — |
| `report.view_profit` | Laba kotor dan harga modal | ✓ | ✓ | — | — |
PAR-16 tidak menambah kode izin: laporan pajak dan biaya memakai `report.view`, pengaturan pajak dan biaya memakai `settings.manage`.
| `staff.manage` | Menambah staf, mengatur peran dan PIN | ✓ | ✓ | — | — |
| `device.manage` | Memasang dan mencabut perangkat | ✓ | ✓ | — | — |
| `settings.manage` | Pajak, struk, metode bayar, rute penyedia QRIS, impor pencairan dan catatan rekonsiliasi (PKG-03) | ✓ | — | — | — |
| `module.manage` | Menyalakan dan mematikan modul | ✓ | — | — | — |
| `billing.manage` | Langganan: paket, masa coba, faktur, pembayaran (`docs/specs/billing.md`) | ✓ | — | — | — |
| `data.export` | Ekspor seluruh data usaha | ✓ | — | — | — |
| `audit.view` | Melihat log audit | ✓ | ✓ | — | — |
| `loyalty.manage` | Modul loyalti: program poin, tingkat member, promo (termasuk impor dan ekspor berkas promo), koreksi poin (`loyalty.promo`) | ✓ | ✓ | — | — |
| `loyalty.redeem` | Modul loyalti: menukar poin pelanggan di kasir | ✓ | ✓ | ✓ | ✓ |
| `loyalty.points_bulk` | Modul loyalti: impor poin dari berkas, reset poin massal, aktif atau nonaktif member massal (PAR-12) | ✓ | ✓ | — | — |
| `tables.manage` | Mengatur area dan meja (modul Meja) | ✓ | ✓ | — | — |
| `tables.move_order` | Memilih, memindah, dan menggabung meja pada tagihan (modul Meja) | ✓ | ✓ | ✓ | ✓ |
| `kitchen.manage` | Mengatur stasiun dapur, pemetaan kategori, dan printer dapur (modul Layar dapur) | ✓ | ✓ | — | — |
| `qrorder.manage` | Mencetak dan mengganti QR meja, membuka atau menutup pemesanan lewat QR (modul Pesan lewat QR) | ✓ | ✓ | — | — |
| `qrorder.confirm` | Menerima atau menolak pesanan QR di kasir (modul Pesan lewat QR) | ✓ | ✓ | ✓ | ✓ |
| `qrorder.availability` | Menandai produk "Habis" atau tersedia lagi di menu QR (modul Pesan lewat QR) | ✓ | ✓ | ✓ | ✓ |
| `queue.call` | Memanggil pesanan di layar antrean ("siap diambil") atau menandainya diambil, bila dapur tidak yang menentukan (peran perangkat layar antrean, PKG-02) | ✓ | ✓ | ✓ | ✓ |
| `online.manage` | Modul Pesanan online: kanal, harga per kanal, komisi, sambungan penyedia (`sales.online_orders`) | ✓ | ✓ | — | — |
| `online.accept` | Modul Pesanan online: menandai pesanan dengan kanal, menerima dan menolak pesanan masuk | ✓ | ✓ | ✓ | ✓ |
| `broadcast.manage` | Modul Broadcast WhatsApp: pengaturan, kampanye, simulator (`crm.broadcast`) | ✓ | ✓ | — | — |
| `broadcast.consent` | Modul Broadcast WhatsApp: mencatat atau mencabut persetujuan promo pelanggan atas permintaannya, melihat statusnya | ✓ | ✓ | ✓ | ✓ |
| `marketplace.manage` | Modul Marketplace: menyambung toko, memetakan listing ke produk, stok cadangan, perkiraan biaya, pesanan marketplace, simulator (`sales.marketplace`) | ✓ | ✓ | — | — |
| `attendance.manage` | Modul Absensi dan jadwal: jadwal mingguan dan jadwal massal, koreksi absen, toleransi, radius dan koordinat outlet, rekap untuk penggajian (`staff.attendance`). Absen masuk dan pulang di kasir tidak butuh izin: siapa pun yang masuk dengan PIN-nya | ✓ | ✓ | — | — |
| `accounting.view` | Modul Akuntansi: melihat jurnal, buku besar, laba rugi, neraca, dan mengekspornya (`finance.accounting`). Laporan keuangan seluruh usaha: tidak untuk staf yang dibatasi ke sebagian outlet | ✓ | ✓ | — | — |
| `accounting.manage` | Modul Akuntansi: mengubah daftar akun, menulis jurnal manual atau pembaliknya, menjalankan Backfill, memasang dan memutus sambungan akuntansi eksternal, memetakan akun, mendorong dan mengulang dorongan (PAR-21, tanpa kode izin baru) (`finance.accounting`) | ✓ | — | — | — |
| `integration.manage` | Integrasi: membuat dan mencabut kunci API, mengatur webhook, melihat dan mengirim ulang pengiriman (`docs/specs/public-api.md`). Membuat kunci memberi akses baca ke data usaha, jadi hanya pemilik | ✓ | — | — | — |
| `finance.manage` | Keuangan sederhana: mencatat pemasukan dan pengeluaran lain, membatalkannya dengan entri pembalik, menambah kategori (`docs/specs/finance.md`). Membaca daftar, Laba Rugi, dan Nilai persediaan: `report.view` (angka laba dan modal: `report.view_profit`) | ✓ | ✓ | — | — |
| `training.use` | Memulai Mode latihan di kasir (data terpisah, tidak dikirim ke server; `docs/specs/training-mode.md`) | ✓ | ✓ | ✓ | ✓ |
| `discount.manage` | Diskon siap pakai: membuat, mengubah, mengurutkan, menonaktifkan, mengarsipkan (`docs/specs/sales.md` CORE-12). Memberi diskon di kasir tetap `order.discount` dengan batas pemberinya | ✓ | ✓ | — | — |
| `commission.manage` | Modul Komisi staf: grup, aturan, anggota, dan laporan komisi serta ekspornya (`staff.commission`). Laporan komisi memperlihatkan penghasilan tiap staf, jadi tidak untuk supervisor dan kasir | ✓ | ✓ | — | — |
| `review.manage` | Ulasan struk digital: menyembunyikan ulasan dari ringkasan dengan alasan (`docs/specs/receipts.md` "Ulasan"). Ulasan tidak pernah dihapus. Membaca daftar dan ringkasan: `report.view`; saklar penilaian di Pengaturan: `settings.manage` | ✓ | ✓ | — | — |
| `storefront.manage` | Toko online: pengaturan toko, katalog, tabel ongkir, halaman tautan, dan pesanan online beserta statusnya (modul Toko online) | ✓ | ✓ | — | — |
| `storefront.link` | Membuat tagihan terbuka di kasir dari pesanan online yang sudah dikonfirmasi (modul Toko online) | ✓ | ✓ | ✓ | ✓ |
| `imei.manage` | Modul IMEI dan nomor seri: menandai barang bernomor, menerima nomor (ketik, impor, pindai), melihat riwayat satu unit, dan mengoreksi status unit (`retail.imei`, PAR-20). Memilih nomor di kasir mengikuti `order.create` | ✓ | ✓ | — | — |

Kunci API pihak ketiga tidak punya peran. Ia membawa daftar scope yang hanya membaca, dan hanya berlaku di `/v1/public-api/*` (`docs/specs/public-api.md`). Scope bukan izin anggota; tidak ada kolom peran di sini.

| Scope kunci API | Membuka |
|---|---|
| `catalog.read` | Produk, varian, kategori (tanpa harga pokok) |
| `orders.read` | Transaksi tanpa nama staf dan harga pokok |
| `customers.read` | Pelanggan, dan nama pelanggan pada transaksi |
| `stock.read` | Saldo stok per varian dan outlet |
| `reports.read` | Penjualan harian tanpa laba kotor |

- Pemilik bisa menambah atau mengurangi izin per staf (`permissions_add`, `permissions_remove`). Izin `owner` tidak bisa dikurangi.
- Batas diskon per staf disimpan di `memberships.discount_limit_bp`.
- Sel supervisor "shift sendiri" di baris `report.view` adalah izin tersendiri bernama report.view_own_shift: shift yang ia buka atau tutup dan transaksinya (`GET /v1/shifts`, `GET /v1/orders`), tanpa angka kas seharusnya.
- Manajer tidak bisa memberi izin yang tidak ia miliki, dan tidak bisa mengubah pemilik. Batas diskon juga: staf baru (`POST /v1/staff`) atau yang diubah tidak boleh diberi `discount_limit_bp` di atas batas pemberi (403 `cannot_grant`), kecuali oleh pemilik.
- Izin efektif (bawaan peran + `permissions_add` − `permissions_remove`) dikirim per usaha di `GET /v1/auth/session` (`businesses[].permissions`). Web memakainya hanya untuk menampilkan atau menyembunyikan tombol; server tetap memeriksa setiap panggilan.

### Aksi log audit yang mirip kode izin

Nama aksi berikut tampak seperti kode izin tetapi hanya nama entri log audit (CORE-35), bukan izin:

| Aksi | Arti |
|---|---|
| `customer.phone_taken` | Pelanggan menerima nomor HP dari pelanggan lain (`POST /v1/customers/{id}/phone/take`, izin `customer.manage`); data hanya `from_customer_id`, tanpa nomor |
| `customer.address_set` | Alamat pelanggan diubah (`PUT /v1/customers/{id}/address`, izin `customer.manage`); tanpa isi alamat |
| `customer.member_card_issued` | Kartu member QR dibuat atau diganti (`POST /v1/customers/{id}/member-card`, izin `customer.manage`, PAR-23); data `replaced`, tanpa token |
| `auth.password_changed` | Ganti password saat masuk; data kosong (tanpa password), satu catatan per usaha akun |
| `auth.contact_changed` | Nomor HP atau email akun diganti lewat OTP; data hanya `method` (`phone` atau `email`) |
| `auth.sessions_revoked` | Keluar dari semua perangkat lain |
| `auth.profile_updated` | Nama akun diubah |
| `customer.phone_given` | Nomor HP pelanggan dipindahkan ke pelanggan lain; data hanya `to_customer_id` |
| `stock.transfer_created` | Transfer stok antar outlet dibuat sebagai draf (`POST /v1/stock/transfers`, izin `stock.transfer`); data `number`, `from_outlet_id`, `to_outlet_id`, `lines` |
| `stock.transfer_updated` | Baris atau catatan transfer draf diganti; data `number`, `lines` |
| `stock.transfer_sent` | Transfer dikirim: gerakan `transfer_out` ditulis di outlet asal; data `number`, `from_outlet_id`, `to_outlet_id`, `lines` |
| `stock.transfer_received` | Satu penerimaan transfer: gerakan `transfer_in` ditulis di outlet tujuan; data `number`, `receipt_id`, `lines`, `closed_short`, `complete` |
| `stock.transfer_cancelled` | Transfer draf dibatalkan; data `number` |
| `stock.transfer_direct` | Transfer dikirim dan diterima sekaligus (`POST /v1/stock/transfers/{id}/send-receive`, izin `stock.transfer`, kedua outlet dalam cakupan, PAR-23); data `number`, `from_outlet_id`, `to_outlet_id`, `lines`; ditulis setelah entri `stock.transfer_sent` dan `stock.transfer_received` transfer itu |
| `catalog.outlet_price_set` | Harga varian di satu outlet ditetapkan (`PUT /v1/products/{id}/variants/{id}/outlet-prices/{outlet_id}`, izin `catalog.manage`); data `outlet_id`, `price` |
| `catalog.outlet_price_cleared` | Penimpaan harga di satu outlet dihapus; data `outlet_id` |
| `stock.balance_mismatch` | Pemeriksaan harian (ADR-0008) menemukan `stock_balances` yang tidak sama dengan jumlah gerakan; tanpa pelaku |
| `payment.orphan_linked` | Pembayaran QRIS yatim ditautkan ke pesanan (`POST /v1/payments/orphans/{intent_id}/link`, izin `settings.manage`, US-064); data `order_id`, `payment_id`, `amount`, `reason`, `note` |
| `payment.orphan_refunded_outside` | Pembayaran QRIS yatim ditandai sudah dikembalikan di luar aplikasi (US-064); data `amount`, `reason`, `note` |
| `payment.route_changed` | Rute penyedia QRIS satu metode diubah (`PUT /v1/payments/routes/{method_code}`, izin `settings.manage`, PKG-03); data `method_code`, `primary`, `fallback`, `fallback_on`; juga ditulis saat kunci Piti milik sendiri dihapus dan rutenya direset (`reason` `keys_removed`) |
| `payment.piti_merchant_created` | Usaha didaftarkan sebagai sub-merchant Piti (`POST /v1/payments/piti/merchant`, `settings.manage`, CORE-38); data `merchant_ref`, `kind` |
| `payment.piti_merchant_updated` | Data verifikasi, dokumen, atau rekening pencairan sub-merchant diubah; data hanya nama kolom atau jenis dokumen, tanpa isinya |
| `payment.piti_merchant_submitted` | Verifikasi sub-merchant dikirim ke Piti untuk ditinjau |
| `payment.piti_agreement_requested` | Tautan tanda tangan perjanjian diminta; data tanpa email |
| `payment.piti_keys_saved` | Kunci Piti milik sendiri disimpan (`PUT /v1/payments/piti/own/keys`); data `mode`, `api_key_last4` |
| `payment.piti_keys_removed` | Kunci Piti milik sendiri dihapus (`DELETE /v1/payments/piti/own`) |
| `payment.provider_refund_attention` | Refund ke penyedia untuk bagian QRIS sebuah refund tidak bisa diselesaikan server (ditolak, gagal, atau menunggu terlalu lama) dan perlu pemilik (CORE-38); data `refund_id`, `intent_id`, `provider`, `amount`, `reason` |
| `payment.provider_refund_retry` | Pemilik mengulang refund ke penyedia yang perlu perhatian (`POST /v1/payments/provider-refunds/{id}/retry`, `settings.manage`, CORE-38); data `refund_id`, `new_attempt`, `new_refund_id` |
| `payment.piti_merchant_status_changed` | Status sub-merchant Piti berubah di sisi Piti (disetujui, ditolak, perjanjian ditandatangani, live, ditangguhkan), terbaca lewat notifikasi atau penyegaran berkala; data status baru dan sebelumnya |
| `payment.piti_payout_account_changed` | Rekening pencairan sub-merchant diganti (`PUT /v1/payments/piti/merchant/payout-account`, butuh kata sandi yang baru dimasukkan); data `bank` dan `account_last4`, tanpa nomor lengkap |
| `payment.settlement_imported` | Data pencairan penyedia diimpor atau ditarik (`POST /v1/payments/settlements/import` dan `.../pull`, izin `settings.manage`); data `provider_code`, `source`, `inserted`, `duplicates`, `conflicts` |
| `payment.reconciliation_noted` | Catatan penyelesaian selisih rekonsiliasi (`POST /v1/payments/reconciliation/notes`, izin `settings.manage`); data `provider_code`, `provider_ref`, `status` |

## 5. Persetujuan supervisor (CORE-07)

1. Kasir memicu aksi yang butuh izin yang tidak ia miliki.
2. Perangkat menampilkan lapisan PIN. Siapa pun yang memasukkan PIN dan memiliki izin itu menjadi penyetuju.
3. Perangkat membuat **token persetujuan** lokal: `{action, target_id, approver_id, expires_in: 60 detik}`. Token hanya berlaku untuk satu aksi; kedaluwarsa 60 detik dijaga perangkat.
4. Mutasi membawa `actor_id` (kasir) dan catatan persetujuan di amplop: `approvals: [{id, permission, approver_id, approved_at, target_id}]` (bentuk lama: `approved_by`). Bentuk lengkap dan kode: `docs/specs/staff.md` CORE-07 "Kontrak persetujuan".
5. Server memeriksa bahwa penyetuju memiliki izin itu sekarang, atau **pada waktu `approved_at`** (riwayat hak `membership_rights_history`, migrasi 0014). Jika izinnya sudah dicabut setelah itu, mutasi tetap diterima dengan `needs_review` `approver_changed`. Setiap persetujuan yang diterima tercatat di tabel `approvals` dan audit `approval.granted`; id yang sama tidak bisa dipakai untuk aksi lain.

## 6. Pemulihan akun

- Lupa password: OTP ke nomor HP atau tautan ke email. Memakai kode yang sama seperti verifikasi kontak (6 digit, berlaku 10 menit, 5 tebakan salah lalu kode hangus, sekali pakai). Setelah password diganti, semua sesi akun dicabut.
- Pengiriman OTP lewat antarmuka `OTPSender`. Pada fase ini hanya ada penyedia tiruan: kode ditulis ke log server (dev) atau selalu `OTP_FIXED_CODE` (staging). Staging wajib mengisi `OTP_FIXED_CODE` sendiri di environment (bukan di repo) dan menolak start tanpa itu; default `123456` hanya untuk dev/tes. Produksi menolak start sampai ada penyedia sungguhan.
- Lupa PIN: manajer atau pemilik mengatur ulang dari admin. PIN baru sampai ke perangkat lewat sinkron.
- Pemilik kehilangan akses ke nomor HP dan email: proses manual lewat dukungan dengan verifikasi identitas. Prosedurnya ditulis sebelum peluncuran umum.

## 7. Batas percobaan

| Aksi | Batas |
|---|---|
| Login admin | 5 gagal per 15 menit per akun, lalu jeda bertambah |
| OTP | 3 permintaan per 10 menit per nomor |
| PIN di perangkat | 5 gagal berturut-turut per staf per perangkat, kunci 5 menit |
| Kode pasang | 5 gagal per 10 menit per alamat IP |

Penghitung disimpan di tabel `auth_attempts` dengan subjek yang di-HMAC (nomor atau email tidak tersimpan jelas). Pemeriksaan dan pencatatan terpisah, sehingga permintaan yang sangat serentak bisa lolos beberapa kali di atas batas; ini diterima karena jeda bertambah untuk percobaan berikutnya. Aturan kode pasang sudah ada, alurnya menyusul bersama pemasangan perangkat.
