# Spec: Struk

| | |
|---|---|
| Kode | packages/ui/print, apps/pos, endpoint publik di apps/api |
| Fitur | CORE-21, CORE-22 |
| Rujukan | `docs/architecture/devices-and-printing.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Pelanggan selalu mendapat bukti, dengan atau tanpa printer.

## Invarian

1. Gagal cetak tidak membatalkan transaksi.
2. Struk digital memakai token acak, bukan ID pesanan, dan tidak menampilkan nomor HP pelanggan.

## Gotcha

_Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

- Server hanya menyimpan hash SHA-256 token struk. Token asli hanya ada di perangkat kasir; admin tidak bisa membuat ulang tautan lama.

## Fitur

### CORE-21 · Struk cetak

**Aturan bisnis**
1. Printer termal 58 mm dan 80 mm, lewat Bluetooth, USB, atau jaringan. Dukungan per platform ada di `docs/architecture/devices-and-printing.md`.
2. Isi struk: nama usaha dan outlet, alamat, nomor struk, tanggal dan jam, kasir, baris pesanan dengan opsi (dan isi paket "isi: 2× Kopi, 1× Roti" di bawah baris paket bila modul Paket menyala, `retail-bundles.md` aturan 10), subtotal, diskon, biaya layanan, pajak, pembulatan, total, pembayaran, kembalian, catatan kaki.
3. Pengaturan struk di MVP dibatasi lima: logo, alamat, nama kasir, catatan kaki, dan kode QR struk digital. Disimpan di `business_settings` (`receipt_show_logo`, `receipt_show_address`, `receipt_show_cashier`, `receipt_footer` maks. 200 karakter, `receipt_show_qr`), diubah lewat `PATCH /v1/settings` (tab "Struk" di `/admin/pengaturan`), dan sampai ke tablet lewat entitas sinkron `settings`. Unggah gambar logo belum ada di MVP: "logo" dicetak sebagai tanda nama usaha sampai unggah logo dibangun (asumsi, `docs/PROJECT.md`). Lebar kertas 58/80 mm adalah pengaturan printer di tablet; pratinjau admin hanya bisa menggantinya untuk dilihat.
4. Cetak otomatis setelah bayar bisa dinyalakan atau dimatikan.
5. Gagal cetak tidak membatalkan transaksi. Pekerjaan cetak masuk antrean dan bisa diulang.

**Kriteria terima**
- [ ] Pratinjau struk di pengaturan berubah langsung saat pengaturan diubah.
- [ ] Printer yang mati saat bayar menghasilkan pesan "Struk belum tercetak" dengan tombol Ulangi, dan transaksinya tetap tersimpan.
- [ ] Bayar tunai mengirim perintah buka laci ke printer mock tepat sekali; bayar non-tunai tidak mengirim.
- [ ] Byte ESC/POS diuji dengan snapshot; antrean cetak bisa diulang tanpa mengulang transaksi.

### CORE-22 · Struk digital lewat WhatsApp

**Aturan bisnis**
1. Setiap pesanan lunas punya tautan struk digital yang hanya bisa dibaca, dengan token acak yang tidak bisa ditebak. Kebijakan retensi: tautan berlaku 12 bulan sejak pesanan lunas, lalu halaman menampilkan pesan "Struk sudah kedaluwarsa".
2. Tombol "Kirim ke WhatsApp" membuka WhatsApp di perangkat dengan nomor pelanggan dan teks berisi tautan. Pengiriman dilakukan kasir lewat WhatsApp miliknya, bukan lewat API berbayar (Q4).
3. Nomor pelanggan yang diketik disimpan hanya jika kasir memilih "Simpan sebagai pelanggan".
4. Halaman struk digital tidak menampilkan nomor HP pelanggan.

**Alur token (keputusan 9 Des 2026, bisa diubah)**
1. Saat pesanan lunas, perangkat membuat token 16 byte acak (`crypto.getRandomValues`), ditulis sebagai 22 karakter base64url (`newReceiptToken` di `packages/contracts/src/receipt-link.ts`). Token bukan ID pesanan dan tidak bisa diturunkan dari data pesanan.
2. Perangkat menyimpan token bersama pesanan dan mengirim mutasi `receipt.link` `{order_id, token}` setelah mutasi yang melunasi pesanan (`order.complete` atau `order.add_payment`). Server menyimpan hash SHA-256-nya di `receipt_links` (`db/migrations/0022_receipt_links.sql`); satu pesanan boleh punya lebih dari satu token, satu token hanya untuk satu pesanan (`token_taken`).
3. Tautan: `{PUBLIC_WEB_URL}/struk/{token}` (halaman P-01 di `apps/web`, `receiptUrl`). Kasir membuat tautan tanpa internet; sebelum `receipt.link` tersinkron halaman menampilkan "Struk belum bisa dibuka" dan tombol Coba lagi.
4. `GET /v1/public/receipts/{token}` tanpa login: mencari hash lewat kebijakan baca-saja `receipt_token_lookup` (tanpa tahu usaha), lalu membaca pesanan di transaksi usaha itu. Jawaban: 404 `receipt_not_found` (token tidak dikenal, salah satu karakter, belum tersinkron, atau pesanan belum lunas, sengaja tidak dibedakan), 404 `receipt_expired` (lewat 12 bulan sejak `closed_at`), 429 `rate_limited` (60 per menit per IP). Selalu `X-Robots-Tag: noindex`, `Cache-Control: no-store`; halaman web juga `<meta name="robots" content="noindex">`.
5. Isi halaman mengikuti pengaturan struk (alamat dan nama kasir bisa disembunyikan) dan tidak memuat data pelanggan apa pun. Pesanan yang lalu direfund (sebagian atau penuh) tetap terbuka dengan tanda status. Tagihan yang dibatalkan (void) tidak pernah lunas (void hanya untuk tagihan terbuka, lihat `sales.md`), jadi `receipt.link` untuknya ditolak `order_not_paid` dan tautannya tidak pernah dibuka (404 `receipt_not_found`). Status yang bisa punya struk: `paid`, `partially_refunded`, `refunded`; induk `split` tidak, tiap anak split yang lunas adalah pesanan sendiri.
6. Halaman P-01 dirender di browser pembeli (`ssr = false`, keputusan 9 Des 2026): HP pembeli sendiri yang memanggil `GET /v1/public/receipts/{token}`, sehingga batas 60 per menit per IP berlaku per pembeli, bukan satu kuota bersama dari IP server web. Panggilan tanpa cookie (`credentials: omit`) dan tanpa Referer; API mengizinkan origin web lewat `CORS_ALLOWED_ORIGINS` (origin web harus ada di daftar itu). Dokumen HTML-nya tetap dikirim dengan `X-Robots-Tag: noindex, nofollow`, `Cache-Control: no-store`, `Referrer-Policy: no-referrer` (`apps/web/src/hooks.server.ts`), dan halaman memuat `<meta name="robots" content="noindex">` serta `<meta name="referrer" content="no-referrer">`. Keadaan halaman: memuat, struk, belum bisa dibuka (404), kedaluwarsa, terlalu sering (429), dan gagal dimuat (jaringan).

**Tautan WhatsApp (Q4)**
- Format: `https://wa.me/{nomor}?text={teks}` dengan `{teks}` di-encode `encodeURIComponent`. Nomor hanya angka dengan kode negara: `08…` atau `8…` menjadi `628…`, `+62…` menjadi `62…`; nomor yang setelah itu bukan 9 sampai 15 angka diabaikan dan tautan menjadi `https://wa.me/?text={teks}` (WhatsApp meminta kasir memilih kontak). Fungsi: `waPhone`, `whatsappShareUrl`.
- Teks (bukan teks hukum, bisa diubah): `Terima kasih sudah berbelanja di {nama usaha}. Struk {nomor struk}: {tautan}` (`receiptShareText`).
- Dibuka di perangkat (`window.open` atau intent Android); tidak ada panggilan API berbayar.

**Kriteria terima**
- [ ] Tautan struk tetap bisa dibuka sampai 12 bulan sejak pesanan lunas, lalu menampilkan pesan kedaluwarsa. Diuji dengan struk seed bertanggal lama (sehari sebelum dan sesudah batas 12 bulan), bukan menunggu waktu.
- [ ] Tautan yang dibuat saat offline baru bisa dibuka setelah pesanan tersinkron, dan halaman menampilkan pesan yang jelas sebelum itu.

## Logo di struk (PAR-01)

Logo usaha (`business_settings.logo_file_id`, berkas jenis `logo`) tampil bila pengaturan `receipt_show_logo` menyala dan usaha punya logo; tanpa logo, struk sama seperti sebelumnya (kepala berisi nama usaha).
- **Cetak:** perangkat menerima `receipt.logo_file_id` lewat sinkron pengaturan, mengambil thumbnail 256 px sekali (Cache API), dan mengubahnya menjadi bitmap 1 bit di sisi perangkat (`packages/ui/print/logo.ts`: piksel transparan menjadi putih, sisanya dengan ambang kecerahan; lebar paling besar 192 titik pada kertas 58 mm dan 288 titik pada 80 mm, tinggi 160 titik) lalu dicetak dengan `GS v 0` di atas nama usaha. Bila gambar tidak bisa diambil atau didekode, struk dicetak tanpa logo.
- **Struk digital:** `GET /v1/public/receipts/{token}` membawa `logo_url` (`/v1/public/receipts/{token}/logo`) bila logo ada dan `show_logo` menyala. Rute logo memakai token struk sebagai satu-satunya kredensial, dengan pembatas laju, kedaluwarsa, dan jawaban 404 yang sama seperti halamannya, dan melayani thumbnail logo usaha pemilik struk dengan `Cache-Control: no-store`.
- **Pratinjau admin:** tab Struk menampilkan logo yang diunggah menggantikan tanda inisial.

## Ulasan dari struk digital (PAR-10)

Pembeli yang membuka struk digital bisa memberi 1 sampai 5 bintang, kritik dan saran, dan nama panggilan opsional. Pemilik melihat rata-rata, sebaran bintang, dan daftar ulasan. Migrasi `db/migrations/0050_receipt_reviews.sql`.

**Aturan bisnis**
1. Fitur menyala lewat `business_settings.receipt_reviews_enabled` (bawaan **mati**). Saklar ada di tab Struk pengaturan dan di halaman Ulasan; tersimpan langsung lewat `PUT /v1/reviews/settings` (izin `settings.manage`, dicatat di audit `receipt_review.setting`). Saat mati, jawaban `GET /v1/public/receipts/{token}` tidak punya field `review` dan halaman struk sama persis seperti sebelumnya; `POST` dijawab 404 `reviews_disabled`.
2. Satu ulasan per **pesanan** (`unique (business_id, order_id)`), bukan per token: pesanan yang punya dua token tetap hanya bisa dinilai sekali. Percobaan kedua: 409 `review_exists`; halaman menampilkan terima kasih.
3. Titik masuk publik tanpa login: token struk adalah satu-satunya kredensial dan terikat ke satu pesanan. Token tidak dikenal, salah ketik, belum tersinkron, atau pesanan belum lunas: 404 `receipt_not_found`. Lewat 12 bulan sejak lunas: 404 `receipt_expired` (tidak bisa menilai). Struk yang sudah direfund tetap bisa dinilai selama belum kedaluwarsa.
4. Batas laju per IP: 60 permintaan per menit (bersama halaman struk dan logo) dan **5 ulasan per jam**. Setiap percobaan dihitung, jadi menebak token lewat jalur ini tidak lebih cepat daripada lewat halaman struk. Jawaban 429 `rate_limited` dengan `Retry-After`. Header `X-Robots-Tag: noindex, nofollow` dan `Cache-Control: no-store`.
5. Isian: `rating` 1 sampai 5 (wajib), `comment` paling banyak 500 karakter, `nickname` paling banyak 40 karakter (keduanya opsional). Teks dipangkas, karakter kontrol dan karakter tak terlihat dibuang; di luar batas atau rating di luar 1 sampai 5: 422 `review_invalid`. Database memeriksa angka yang sama.
6. **Anonim**: tidak ada nomor HP, nama pembeli, IP, atau data perangkat yang dibaca atau disimpan di ulasan; halaman mengingatkan "Jangan menulis nomor HP atau data pribadi lain". Pemilik melihat nomor struk (supaya bisa menelusuri pesanannya), tanggal, bintang, nama panggilan, dan teks.
7. Ulasan tidak pernah dihapus atau diubah (pemicu `receipt_reviews_guard`). Pemilik atau manajer (`review.manage`) hanya bisa **menyembunyikan** dengan alasan 3 sampai 200 karakter (`hidden_at`, `hidden_reason`, `hidden_by`, audit `receipt_review.hidden`): tidak dihitung di rata-rata dan daftar bawaan, tampil bila memilih "Tampilkan yang disembunyikan". Menyembunyikan tidak membuka kesempatan menilai lagi.
8. Membaca daftar dan ringkasan: `report.view`. Ringkasan (jumlah, rata-rata dua desimal, sebaran per bintang, jumlah 7 hari terakhir) hanya menghitung ulasan yang tidak disembunyikan. Rata-rata adalah angka tampilan, bukan uang.

**Endpoint**
- `POST /v1/public/receipts/{token}/review` `{rating, comment?, nickname?}` , 201 `{submitted: true}`; tanpa login, CORS seperti struk.
- `GET /v1/public/receipts/{token}` membawa `review: {submitted}` hanya bila fitur menyala.
- `GET /v1/reviews?rating=&include_hidden=&limit=&offset=` (`report.view`), `POST /v1/reviews/{id}/hide` `{reason}` (`review.manage`), `PUT /v1/reviews/settings` `{enabled}` (`settings.manage`).

**Tampilan**: blok "Nilai toko ini" di bawah struk (bintang besar yang bisa diketuk, kritik dan saran, nama panggilan, Kirim ulasan), setelah terkirim "Terima kasih atas ulasan Anda"; halaman `/admin/ulasan` (menu Lainnya, "Ulasan pembeli": saklar, rata-rata, sebaran, saring bintang, daftar, Sembunyikan); kartu "ulasan baru dalam 7 hari" di beranda admin hanya bila fitur menyala dan ada ulasan baru.

**Kriteria terima**
- [x] Pembeli menilai dari tautan struk; pemilik melihat ulasan dan rata-rata.
- [x] Fitur mati: halaman struk dan jawaban API tidak berubah.
- [x] Tak bisa menilai dua kali (juga lewat token lain milik pesanan yang sama), token salah 404, kedaluwarsa 404, batas laju 5 per jam, RLS antar usaha, hapus dan ubah ditolak database.

## Data demo (PAR-10, untuk PAR-25)

Di usaha demo kafe: `receipt_reviews_enabled = true`. 25 ulasan sintetis pada 25 pesanan lunas berbeda (satu ulasan per pesanan) dengan sebaran bintang 5:10, 4:7, 3:4, 2:2, 1:2 (rata-rata 4,00); tanggal tersebar 30 hari terakhir dengan 4 di antaranya dalam 7 hari terakhir; sekitar 15 punya teks pendek berbahasa Indonesia ("Kopinya enak", "Antre agak lama"), 10 punya nama panggilan (Budi, Sari), tanpa nomor HP. Dua ulasan 1 bintang disembunyikan dengan alasan "Ulasan palsu" supaya filter "Tampilkan yang disembunyikan" bisa diuji. Usaha demo toko: fitur mati (bawaan).


## Struk lanjutan (PAR-19)

Panel "Lanjutan" di tab Struk (Pengaturan), tertutup bawaannya; semua opsi mati sampai pemilik menyalakannya, sehingga struk lama tidak berubah. Disalin dari pengaturan struk Kasir Pintar (`docs/product/research/kasirpintar-backoffice-2026-12.md`). Kolom `business_settings.receipt_*` (migrasi 0057), diubah lewat `PATCH /v1/settings` (`settings.manage`), tiba di tablet pada entitas `settings` (`receipt.show_total_qty`, `hide_tax_percent`, `show_customer_address`, `show_debt_signature`, `show_points`, `show_sequence`, `number_prefix`).

| Opsi | Kolom | Cetak | Struk digital |
|---|---|---|---|
| Total kuantitas | `receipt_show_total_qty` | baris "Total qty" di atas subtotal (jumlah semua baris, desimal bila ada) | ya |
| Sembunyikan persen pajak | `receipt_hide_tax_percent` | "Pajak" tanpa "(11%)"; bawaan persen tampil | ya |
| Alamat pelanggan | `receipt_show_customer_address` | alamat (`customers.address`, maks 300 karakter) di bawah nama pelanggan, dibungkus dan menjorok | tidak (struk digital tanpa data pelanggan) |
| Kolom tanda tangan kasbon | `receipt_show_debt_signature` | kotak tanda tangan hanya pada pesanan yang dibayar kasbon | tidak |
| Poin akhir pelanggan | `receipt_show_points` | baris "Sisa poin" lewat `receipt.extra_lines`; hanya bila modul Poin dan Promo aktif dan pesanan punya pelanggan; saldo setelah poin ditukar, tidak termasuk poin yang diperoleh pesanan ini | tidak |
| Nomor urut | `receipt_show_sequence` | baris "No. urut" = segmen angka terakhir nomor struk | ya |
| Awalan nomor struk | `receipt_number_prefix` (`^[A-Za-z0-9-]{0,10}$`) | hanya tampilan di depan nomor; `orders.number` tidak berubah | ya (`number_prefix`) |

Alamat pelanggan diisi admin lewat `PUT /v1/customers/{id}/address` (`customer.manage`, audit `customer.address_set` tanpa isi alamat) dan ikut sinkron ke tablet; bukan bagian mutasi pelanggan kasir. Cetak ulang dari riwayat memakai pilihan yang sama. `GET /v1/public/receipts/{token}` membawa `number_prefix`, `sequence`, `total_qty`, `tax_percent`. Pratinjau di tab Struk dan pencetak ESC/POS (`packages/ui/print`) memakai data yang sama; tes snapshot per opsi ada di `packages/ui/print/receipt.test.ts`.

## Data demo (PAR-19, untuk PAR-25)

Usaha demo kafe: `receipt_show_total_qty`, `receipt_show_sequence`, dan `receipt_show_points` menyala, `receipt_number_prefix = 'KMG-'`; tiga pelanggan berpoin dengan `address` terisi dan satu pesanan kasbon (untuk kolom tanda tangan). Usaha demo toko: semua opsi lanjutan mati (bawaan).
