# Pembayaran

## 1. Metode dan penyedia dipisah

| Konsep | Dilihat kasir? | Contoh | Tabel |
|---|---|---|---|
| **Metode** | Ya | Tunai, QRIS, Kartu (EDC), Transfer, Kasbon | `payment_methods` |
| **Penyedia** | Tidak | Gateway QRIS A, Gateway B, `manual`, `internal` | `payment_provider_accounts` |
| **Rute** | Tidak | QRIS usaha ini → Gateway A, cadangan Gateway B | `payment_routes` |

Kasir selalu melihat satu tombol "QRIS", berapa pun penyedia di belakangnya. Penyedia baru ditambah sebagai adaptor tanpa mengubah layar kasir.

Jenis metode:

| `kind` | Diproses oleh | Butuh internet | Masuk kas laci |
|---|---|---|---|
| `cash` | Kasir | Tidak | Ya |
| `qris` | Penyedia lewat API | Ya | Tidak |
| `manual` | Di luar aplikasi (EDC, transfer); kasir mencatat | Tidak | Tidak |
| `receivable` | Kasbon; dicatat sebagai piutang | Tidak | Tidak |

## 2. Antarmuka adaptor penyedia

Setiap penyedia diimplementasikan sebagai adaptor Go dengan antarmuka yang sama:

```go
type Provider interface {
    Code() string
    Capabilities() Capabilities // QRISDynamic, Refund, Cancel, StatusQuery
    CreateCharge(ctx context.Context, req ChargeRequest) (Charge, error)
    QueryStatus(ctx context.Context, providerRef string) (ChargeStatus, error)
    CancelCharge(ctx context.Context, providerRef string) error            // jika didukung
    Refund(ctx context.Context, req RefundRequest) (RefundResult, error)    // jika didukung
    ParseWebhook(r *http.Request, body []byte) (WebhookEvent, error)        // termasuk verifikasi tanda tangan
}
```

Adaptor tidak tahu apa pun tentang pesanan, shift, atau laporan. Ia hanya menerjemahkan antara model kita dan API penyedia.

## 3. Alur QRIS dinamis

```
Perangkat                Server                         Penyedia
   │ POST /payment-intents │                                │
   │──────────────────────▶│ pilih rute → adaptor           │
   │                       │ simpan intent (pending)        │
   │                       │ CreateCharge ─────────────────▶│
   │                       │◀──────────── qr_payload, ref ──│
   │◀── intent + QR ───────│                                │
   │ tampilkan QR          │                                │
   │                       │◀──────── webhook (ditandatangani)
   │                       │ simpan ke inbox, verifikasi    │
   │                       │ intent → captured              │
   │                       │ buat payment, outbox event     │
   │◀── SSE: captured ─────│                                │
   │ (cadangan: GET intent tiap 3 detik)                    │
```

### Aturan

1. **Idempotensi pembuatan.** Perangkat mengirim `Idempotency-Key` (ID intent buatan perangkat). Permintaan ulang dengan kunci yang sama mengembalikan intent yang sama, tidak membuat tagihan baru.
2. **Inbox webhook.** Setiap notifikasi disimpan dulu di `payment_webhook_inbox` dengan `unique (provider_code, provider_event_id)`, baru diproses. Notifikasi ganda otomatis diabaikan.
3. **Tanda tangan wajib valid.** Notifikasi yang gagal verifikasi disimpan dengan `signature_valid = false` untuk investigasi, tidak diproses.
4. **Nominal harus cocok.** Jika nominal di notifikasi berbeda dari intent, pembayaran dicatat dengan nominal dari penyedia dan ditandai untuk ditinjau.
5. **Pembayaran yatim.** Notifikasi untuk intent yang sudah `expired` atau `cancelled` tetap membuat pembayaran, dengan `orphan = true` dan tanpa pesanan. Admin melihatnya di layar rekonsiliasi (A-18) dan bisa menautkannya ke pesanan atau mencatat pengembalian.
6. **Status sebagai cadangan.** Job berkala menanyakan status intent `pending` yang mendekati kedaluwarsa, untuk menangkap webhook yang hilang.
7. **Server tidak menunggu.** Panggilan ke penyedia diberi batas waktu (5 detik untuk pembuatan). Jika gagal, perangkat mendapat kesalahan jelas dan kasir bisa memilih metode lain.

## 4. Pembayaran campuran

- Setiap pembayaran adalah baris `payments` sendiri dengan metode, nominal, dan `shift_id` sendiri.
- Pesanan lunas saat jumlah pembayaran `captured` ≥ total.
- Kelebihan hanya boleh dari tunai, sebagai kembalian (`change_due`).
- Pembayaran yang dicatat lalu dibatalkan sebelum pesanan lunas berstatus `voided` (izin `payment.remove_pending`).

## 5. Refund

1. Refund mencatat uang keluar per metode di `refund_payments`.
2. Bawaan: dibagi ke metode asal sebanding nominalnya. Kasir boleh mengarahkan seluruhnya ke tunai.
3. Untuk QRIS: jika adaptor punya kapabilitas `Refund`, server memanggil penyedia dan mencatat `manual = false`. Jika tidak, refund dicatat sebagai pengembalian manual dan layar kasir menyatakannya. **Di MVP diasumsikan manual** sampai penyedia QRIS dipilih (Q3).
4. Refund tunai mengurangi kas seharusnya di shift yang terbuka saat refund dilakukan.

## 6. Rute dan cadangan (PKG-03, Tahap 3)

Tabel `payment_routes` menyimpan rute per usaha dan metode QRIS: baris prioritas 1 = penyedia utama, prioritas 2 = cadangan (opsional), `fallback_on` = kapan cadangan boleh dipakai. Tanpa baris, usaha memakai penyedia bawaan server (`PAYMENT_PROVIDER`), jadi perilaku MVP tidak berubah. Rute per outlet belum dibuat (kolom `outlet_id` tetap kosong).

Daftar penyedia (registry) ada di server: tiap penyedia yang dikonfigurasi didaftarkan dengan kodenya, dan satu antarmuka sama dipakai untuk semuanya. Penyedia kedua yang ada saat ini adalah `mock2` (tiruan dengan header, rahasia, dan bentuk notifikasi sendiri, hanya untuk membuktikan abstraksi). Notifikasi masuk lewat `POST /v1/webhooks/payments/{provider}`; penyedia dipilih dari alamatnya, bukan dari isi.

### Aturan cadangan (mencegah tagihan ganda)

Kasir hanya pernah melihat satu kode QR. Karena itu satu-satunya cara uang pelanggan bisa masuk dua kali adalah dua tagihan yang sama-sama bisa dibayar. Aturannya:

1. **Cadangan hanya saat pembuatan.** Server mencoba penyedia utama; hanya jika pembuatan tagihan gagal, ia mencoba cadangan, sekali, dalam permintaan yang sama. Setelah penyedia mana pun menjawab dengan sukses, tagihan itu terkunci pada penyedia tersebut dan tidak pernah dipindah.
2. **Gagal pasti** (penyedia menolak, belum dikonfigurasi, tidak terjangkau sebelum permintaan terkirim): cadangan boleh langsung dipakai.
3. **Hasil tidak pasti** (batas waktu 5 detik habis, sambungan putus setelah terkirim): penyedia utama mungkin sudah membuat tagihan yang tidak kita lihat. Cadangan hanya boleh dipakai bila `fallback_on = failure_or_timeout` **dan** adaptor memenuhi kontrak di bawah (rujukan turunan, pembatalan, dan tombstone) **dan** pembatalan itu dijawab berhasil. Bila salah satu tidak terpenuhi, tidak ada cadangan: tagihan `failed`, kasir mendapat 503 dan memilih metode lain. Bawaan `fallback_on = failure` berarti hasil tidak pasti tidak pernah memicu cadangan. Tagihan yang ditutup `failed` setelah hasil tidak pasti menyimpan rujukan turunannya (bila adaptor bisa menurunkannya), supaya notifikasi terlambat dari penyedia itu menemukan tagihannya dan menjadi pembayaran yatim (`late_capture`) alih-alih tampil sebagai "tidak ada di POS".

**Kontrak adaptor untuk cadangan setelah timeout.** Pembatalan yang berhasil hanya bukti bila permintaan create yang masih berjalan tidak bisa menghidupkan tagihan sesudahnya. Karena itu adaptor yang mau dipakai dengan `failure_or_timeout` harus: (a) menurunkan rujukan dari id tagihan kita (`RefDeriver`); (b) berkapabilitas `Cancel`; (c) berkapabilitas `CancelTombstone`, yaitu `CancelCharge(ref)` atas rujukan yang belum ada atau masih dibuat meninggalkan tombstone sehingga create berikutnya dengan rujukan itu ditolak; (d) mengembalikan `nil` dari `CancelCharge` hanya bila tagihan pasti tiada atau sudah bertombstone. Jawaban "tidak ditemukan" atau galat apa pun dianggap tidak pasti dan melarang cadangan. Penyedia yang tidak bisa menjanjikan (c) tidak boleh diberi `CancelTombstone`; server menolak menyimpan rute `failure_or_timeout` untuk penyedia utama yang tidak memenuhinya dan, bila rute lama tetap ada, tidak memakai cadangan. `mock` dan `mock2` mencatat tombstone di memori proses (cukup untuk sandbox yang tidak memegang uang).
4. **Satu tagihan, satu id.** Perangkat tetap memegang id tagihan yang sama; yang berubah hanya `provider_code` (selama `provider_ref` belum ada). Perpindahan dan setiap percobaan dicatat di `payment_intent_attempts` (hanya-tambah). Kiriman ulang dengan id yang sama melanjutkan dari penyedia terakhir yang dicoba dan tidak pernah kembali ke utama setelah pindah. Menyimpan charge hanya berhasil bila tagihan masih milik penyedia yang membuat charge itu dan belum punya charge (`SetIntentCharge` memeriksa `provider_code`, dan trigger melarang mengubah `provider_code` bersama `provider_ref` dalam satu pernyataan). Permintaan kirim ulang yang kalah balapan dengan perpindahan menerima charge yang menjadi sisa: dicatat sebagai percobaan `failed` dan dibatalkan (upaya terbaik), tidak pernah disimpan. Nomor urut percobaan diberikan di bawah kunci baris tagihan.
5. **Uang yang tetap masuk di penyedia pertama** (pembatalan tidak berhasil, kode QR bocor lewat jalur lain) tidak bisa dicocokkan ke tagihan yang sudah pindah. Notifikasinya dijawab 503 dan menunggu di inbox, dan pencairannya muncul sebagai **tidak ada di POS** di rekonsiliasi (bagian 7), tempat pemilik menanganinya. Risiko ini kecil tetapi nyata; itu alasan bawaan `failure` lebih aman.
6. **Waktu.** Pembuatan tagihan memakan paling lama dua kali 5 detik. Layar kasir tetap menampilkan "menunggu" dan bisa dibatalkan.
7. Penyedia cadangan harus terdaftar, berkapabilitas QRIS dinamis, dan berbeda dari penyedia utama; usaha tidak bisa menyimpan rute yang melanggarnya.

## 7. Rekonsiliasi dan pencairan (PKG-03)

- Setiap pembayaran penyedia menyimpan `provider_ref` di `payment_intents` (dan `payments.reference`). Data pencairan dari penyedia diimpor menjadi `payment_settlement_lines` (satu baris per transaksi: kotor, biaya, bersih, tanggal cair), dikelompokkan dalam `payment_settlement_batches`. **Biaya selalu angka dari data penyedia**; server tidak pernah menghitung atau mengisi biaya sendiri, dan menolak baris yang bersih-nya tidak sama dengan kotor dikurangi biaya.
- Dua jalur impor, keduanya lewat satu jalur kode: unggah berkas CSV pencairan (format kami, bagian di spek), atau tarik lewat API penyedia bila adaptor punya `FetchSettlement` (mock dan mock2 punya; penyedia nyata menunggu Q3). Impor idempoten per (penyedia, `provider_ref`): baris yang sama tidak masuk dua kali; baris yang rujukannya sudah ada tetapi angkanya beda tidak menimpa dan dilaporkan sebagai konflik.
- Pencocokan dihitung saat dibaca (tampilan `payment_reconciliation`), per (`provider_code`, `provider_ref`), antara tagihan `captured` dan baris pencairan: `matched`, `amount_mismatch` (kotor beda dengan nominal yang diterima POS), `missing_in_pos` (ada di pencairan, tidak ada di POS), `missing_in_provider` (ada di POS, tidak ada di pencairan padahal waktunya sudah tercakup impor), dan `unsettled` (belum tercakup impor mana pun: belum cair, bukan selisih).
- Selisih tidak pernah mengubah pembayaran (hanya-tambah, ADR-0007). Penyelesaiannya satu baris catatan di `payment_reconciliation_notes` (hanya-tambah) dengan tautan opsional ke tagihan, pembayaran, atau pesanan. Pembayaran yatim (US-064) tetap jalur untuk uang yang diterima tetapi tidak terpakai penjualan.
- Laporan pencairan: per tanggal cair, jumlah transaksi, kotor, biaya, bersih yang diterima, nominal POS untuk transaksi yang sama (seharusnya), dan selisihnya, ditambah total "belum cair". Rekonsiliasi dan laporan pencairan bisa diekspor ke Excel dan CSV.
- Dana mengalir langsung dari penyedia ke rekening usaha; fitur ini hanya mencocokkan catatan, tidak menyentuh uang.

## 8. Yang tidak kami lakukan

- Menyimpan nomor kartu, CVV, atau data kartu apa pun. Pembayaran kartu diproses di mesin EDC terpisah dan hanya dicatat. Ini menjaga sistem kami di luar lingkup sertifikasi data kartu.
- Menyimpan rahasia API penyedia di database. Kolom `credentials_ref` hanya menyimpan rujukan ke secret manager.
- Menahan uang pelanggan. Dana mengalir dari penyedia langsung ke rekening usaha sesuai kontrak usaha dengan penyedia. Model kontrak ini perlu dipastikan saat memilih penyedia (Q3).

## 9. Kriteria memilih penyedia QRIS (Q3)

| Kriteria | Wajib |
|---|---|
| API QRIS dinamis dengan nominal tetap | Ya |
| Webhook bertanda tangan dan endpoint cek status | Ya |
| Lingkungan sandbox | Ya |
| Onboarding merchant usaha mikro yang ringan (submerchant di bawah platform) | Ya |
| Biaya per transaksi (MDR) yang jelas | Ya |
| API refund | Diinginkan |
| Laporan pencairan yang bisa diunduh lewat API | Diinginkan |
| Pembatalan tagihan lewat API | Diinginkan |

Patokan dari riset: Qasir mencantumkan QRIS tanpa biaya sampai Rp100.000 dan 0,7% di atasnya; Kasir Pintar memakai Winpay dengan MDR 0,7%. Ketentuan MDR QRIS bisa berubah; periksa ketentuan terbaru saat memilih penyedia.
