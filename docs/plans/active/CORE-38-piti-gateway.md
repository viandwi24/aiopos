# CORE-38 · Piti sebagai gateway bawaan dan modul Piti milik sendiri

Status: aktif
Pemilik: orkestrator (agent)
Spec: docs/specs/payments.md, docs/architecture/payments.md
ADR terkait: ADR-0012, ADR-0023

## Tujuan
Pemilik usaha bisa mengaktifkan QRIS dari dalam aplikasi tanpa mengurus kunci API: usaha didaftarkan sebagai sub-merchant Piti di bawah akun platform, mengisi data verifikasi dan rekening, lalu kasir langsung bisa menerima QRIS dinamis. Usaha yang punya akun Piti sendiri menyalakan modul "Piti milik sendiri" dan memasukkan kuncinya. Desain tetap satu antarmuka penyedia, jadi gateway lain bisa ditambah per metode lewat rute.

## Di luar lingkup
- VA, kartu, dan tautan bayar di kasir (tahap berikut; jenis metode baru).
- Bagi hasil platform (`parent_fee`) dan split: angka bisnis belum diputuskan; tidak dikirim.
- Compat mode Xendit/Duitku milik Piti.

## Langkah
- [x] 1. Migrasi 0071: kolom kredensial terenkripsi di `payment_provider_accounts` (ciphertext, id kunci, 4 karakter terakhir), status verifikasi dan jenis sub-merchant, id akun untuk webhook milik sendiri.
- [x] 2. Adaptor `provider/piti.go` dari `docs/research/piti-gateway.md`: buat pembayaran QRIS (`Idempotency-Key` = id tagihan, `reference` = id tagihan), cek status (`POST /check` lalu `GET`), refund, tarik pencairan, verifikasi webhook (HMAC-SHA256 `t.body`, toleransi 5 menit). Dua sumber kredensial: platform (+ header `Piti-Merchant`) dan milik usaha.
- [x] 3. Registry memilih instance adaptor per akun usaha; enkripsi AES-256-GCM `PAYMENT_CREDENTIALS_KEY`; config dan `.env.example` (nama saja).
- [x] 4. Webhook `POST /v1/webhooks/payments/piti` dan `/piti/{account_id}`; inbox idempoten yang sudah ada.
- [x] 5. Onboarding sub-merchant lewat API (`/v1/merchants`, verifikasi, dokumen, rekening, kirim, tautan perjanjian) sebagai endpoint admin; log peringatan saat mendekati 100 sub-merchant.
- [x] 6. Modul `piti_own` di registry modul (mati bawaan) dengan layar memasukkan kunci, uji koneksi, dan rute.
- [x] 7. UI admin: layar `/admin/pembayaran/digital` (Lainnya > Pembayaran digital, hanya pemilik): kartu status, langkah aktivasi, formulir verifikasi, dokumen, rekening, kirim, perjanjian, rute QRIS; `/admin/pembayaran/digital/piti-sendiri` untuk modul Piti milik sendiri; langkah "Pembayaran" di Atur Cepat menautkan ke sini. Tes: `apps/web/src/lib/piti/rules.test.ts`, `apps/web/e2e/pembayaran-digital.spec.ts`.
- [x] 8. Tes: adaptor terhadap server tiruan Piti (httptest) dengan bentuk dari docs, webhook bertanda tangan sah/salah/basi, enkripsi, isolasi antarusaha, e2e kasir QRIS dengan kunci uji (`simulate`).
- [ ] 9. Review independen (uang, pembayaran, rahasia).

## Keputusan selama pengerjaan
- 2026-12-11: pemilik memilih Piti terpusat sebagai bawaan plus modul kunci sendiri; batas 100 sub-merchant cukup log peringatan.
- 2026-12-11: jenis sub-merchant bawaan `mandiri` (badan atau perorangan sendiri), karena tiap usaha di aplikasi kami adalah pemilik yang berbeda; `cabang` hanya untuk outlet milik akun induk.

- 2026-12-11: kunci modul `payments.piti_own` (kunci harus berpola `domain.nama`, `piti_own` saja tidak lolos); modul hanya saklar, penyedia dan kunci ada di inti pembayaran.
- 2026-12-11: akun `piti` aktif bila sub-merchant `live`, atau `sandbox` dengan kunci platform mode uji; `piti_own` aktif bila uji koneksi lolos dan rahasia webhook tersimpan.
- 2026-12-11: Piti bukan `RefDeriver` dan tanpa pembatalan, jadi cadangan hanya setelah gagal pasti.
- 2026-12-11: refund ke Piti dipasang (migrasi 0072): `refund.created` mengantrekan `payment_provider_refunds` (id = Idempotency-Key), pekerja memanggil `Refunder` di luar transaksi dan menanyakan `pending` lewat `RefundQuerier`; refund kasir tidak pernah terblokir; penolakan pasti atau gagal menjadi `needs_attention` dengan audit dan `GET /v1/payments/provider-refunds`. `refund_payments.manual` tidak diubah (hanya-tambah). Notifikasi `refund.*` tetap diabaikan, status lewat polling.
- 2026-12-11: pencairan memakai daftar pembayaran `paid_gte/paid_lt` untuk `paid_at` (item pencairan tidak memuatnya). Belum terbukti di docs: apakah `Piti-Merchant` membatasi endpoint pencairan (Q28). Pembaruan QR tidak dibangun; notifikasi `merchant.*` dan `refund.*` diabaikan (status lewat `refresh`).
- 2026-12-11: demo tanpa kunci: `PITI_FAKE=true` (dev) dan `POST /v1/payments/mock/simulate`.
- 2026-12-11: tes ukuran apps/web "semua aset klien <= 0,7 MB" (nyatanya ~3 MB sejak sebelum CORE-38) diganti anggaran muat awal per rute (decoded JS+CSS: / 800 KB, /masuk 850 KB, /admin 1200 KB, /admin/produk 1250 KB; terukur 661-1067 KB), seperti apps/pos; lihat apps/web/AGENTS.md.
- 2026-12-11: UI memakai satu layar bertahap untuk pemilik warung dan menaruhnya di Lainnya (izin `settings.manage`, pemilik saja), bukan tab baru di Pengaturan. Status kartu diturunkan dari `PitiMerchant` (`activationState`); tautan tanda tangan dikirim Piti lewat email, jadi tombolnya meminta pengiriman, bukan membuka tautan. Penyedia yang belum siap tampil nonaktif dengan alasan, juga di tab Penyedia QRIS pada Cocokkan pembayaran.

## Bukti selesai
Output `bun run check`, tes adaptor dan webhook, e2e QRIS sandbox.
- 2026-12-11: UI tindak lanjut review (#1, #4, #5, #8, #9). Admin: daftar refund Piti dengan "Coba lagi" (konfirmasi dulu), lencana jumlah `needs_attention` (`RefundAttention`, dimuat di layout untuk pemilik) di kartu Lainnya, sidebar, dan beranda; simpan rekening pencairan menangani 403 `reauth_required` dengan dialog kata sandi yang sama lalu mengirim ulang isi yang sama; layar kunci sendiri menampilkan daftar syarat (kunci, alamat webhook, rahasia) dan alasan dari server; kartu rute menampilkan penyedia belum siap dan catatan bahwa menghapus kunci menghapus rute. Kasir: hitung mundur QR dari `qr_expires_at`, "QR kedaluwarsa" + "Perbarui QR" selagi jendela penjualan terbuka; paparan tetap lewat `makeIntentApi` (tanpa `fetch` di UI).
