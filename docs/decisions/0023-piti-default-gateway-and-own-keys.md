# ADR-0023: Piti sebagai gateway bawaan; modul "Piti milik sendiri" untuk kunci usaha

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-11 |
| Pengambil keputusan | Pemilik produk |

## Konteks
Q3 (penyedia QRIS) belum terjawab. Piti (Piti by Layerbeat, `docs/research/piti-gateway.md`) adalah gateway milik Layerbeat dengan API pembayaran (QRIS, VA, kartu), webhook bertanda tangan, dan fitur Multi-Merchant: satu kunci platform bertindak atas nama sub-merchant lewat header `Piti-Merchant`, dengan saldo dan pencairan terpisah per sub-merchant. Semua kompetitor yang diteliti (Qasir, Kasir Pintar, Moka, majoo, Pawoon) memakai model terpusat: pemilik mengaktifkan pembayaran di dalam aplikasi, tidak memasukkan kunci gateway (`docs/research/pos-payments-competitors.md`). Sebagian usaha yang lebih besar sudah punya akun Piti sendiri dan ingin memakainya.

## Keputusan
1. **Bawaan: Piti terpusat (`piti`).** Setiap usaha yang mengaktifkan pembayaran digital didaftarkan sebagai sub-merchant di bawah akun platform kami lewat API `/v1/merchants`. Kunci platform ada di lingkungan server (`PITI_API_KEY`, `PITI_WEBHOOK_SECRET`), tidak di database. `payment_provider_accounts.merchant_ref` menyimpan id `mch_...`. Uang mengalir dari Piti ke rekening usaha; kami tidak menahan uang (payments.md bagian 8 tetap berlaku).
2. **Modul `piti_own` ("Piti milik sendiri").** Usaha memasukkan kunci API dan rahasia webhook akun Piti mereka sendiri. Kodenya adaptor yang sama, hanya sumber kredensialnya berbeda. Satu usaha memakai salah satu, tidak keduanya, untuk metode yang sama; rute (`payment_routes`) yang menentukan.
3. **Kredensial milik usaha disimpan terenkripsi di database.** Ini mengubah payments.md bagian 8 ("rahasia tidak di database") untuk kasus ini saja: AES-256-GCM dengan kunci induk dari lingkungan (`PAYMENT_CREDENTIALS_KEY`, dengan id kunci untuk rotasi), nilai tidak pernah dikembalikan ke klien (hanya 4 karakter terakhir), tidak pernah dicatat di log. Kunci platform tetap hanya di lingkungan.
4. **Webhook dipilih dari alamat, bukan isi.** Platform: `POST /v1/webhooks/payments/piti` (setelah tanda tangan sah, usaha dicari dari tagihan yang dirujuk, dan "data.business_id" di isi wajib ada dan sama dengan `merchant_ref` usaha itu; tagihan yang belum tercatat dicari lewat "data.reference"). Milik sendiri: `POST /v1/webhooks/payments/piti/{account_id}`, diverifikasi dengan rahasia akun itu.
5. **Antarmuka adaptor diperluas bertahap, tetap satu antarmuka untuk semua penyedia.** Tahap ini: QRIS dinamis, cek status, refund, tarik pencairan. VA dan tautan bayar menyusul sebagai jenis metode baru tanpa mengubah adaptor lain. Piti tidak punya pembatalan tagihan, jadi `Cancel` = false dan cadangan hanya untuk gagal pasti (payments.md bagian 6).
6. **Batas 100 sub-merchant** (docs Piti) tidak memblokir. Server mencatat log peringatan saat jumlah sub-merchant mendekati batas (90%) dan galat yang jelas bila Piti menolak.

## Alternatif yang dipertimbangkan
- **Hanya kunci milik usaha.** Pemilik warung harus membuat akun gateway dan mengurus kunci API; tidak ada kompetitor yang begitu.
- **Hanya terpusat.** Usaha yang sudah punya akun Piti harus pindah akun dan kehilangan riwayat saldonya.
- **Kredensial usaha di secret manager eksternal.** Lebih aman tetapi belum ada secret manager di staging; `credentials_ref` tetap disediakan agar bisa pindah nanti tanpa mengubah antarmuka.

## Konsekuensi
- Penyedia lain (gateway kedua, by modul) cukup menambah adaptor dan kode registry; layar kasir tidak berubah.
- Kunci induk `PAYMENT_CREDENTIALS_KEY` menjadi rahasia baru yang wajib di staging dan produksi; kehilangan kunci berarti usaha harus memasukkan ulang kunci Piti mereka.
- Pertanyaan ke tim Piti (izin PJP, biaya QRIS dan VA, biaya pencairan, SLA verifikasi, batas sub-merchant) dicatat di `docs/delivery/open-questions.md`.
- Kuota 100 sub-merchant bisa dihabiskan satu pihak jahat dengan banyak bisnis. Mitigasi (tinjauan CORE-38): mendaftar butuh pengguna dengan email atau telepon terverifikasi, paling banyak 3 sub-merchant per akun pengguna, 5 percobaan per jam, dan setiap pendaftaran diaudit; log peringatan 90 dari 100 tetap. Persetujuan manual platform atau paket berbayar belum diputuskan dan tetap pertanyaan terbuka bila kuota mendekati habis.
