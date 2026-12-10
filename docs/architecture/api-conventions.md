# Aturan API

Kontrak MVP ada di `docs/architecture/openapi.yaml`. Kontrak adalah sumber kebenaran: tipe TypeScript dihasilkan darinya, dan tes kontrak di CI memastikan server sesuai kontrak.

## 1. Dasar

| Aturan | Nilai |
|---|---|
| Gaya | REST, JSON, HTTPS saja |
| Awalan versi | `/v1` |
| Nama kolom JSON | `snake_case` |
| ID | UUID string |
| Uang | Bilangan bulat rupiah: `"total": 79920` |
| Persen | Basis poin: `"tax_rate_bp": 1100` |
| Jumlah barang | String desimal agar tidak kehilangan presisi: `"qty": "1.250"` |
| Waktu | RFC 3339 UTC: `"2026-12-06T03:31:07Z"` |
| Tanggal laporan | `YYYY-MM-DD` dalam zona waktu usaha |
| Bahasa pesan | Indonesia, dari server; kode kesalahan selalu bahasa Inggris |

## 2. Konteks usaha

- **Admin web**: usaha aktif dikirim di header `X-Business-Id`. Server memeriksa bahwa akun punya keanggotaan aktif di usaha itu.
- **Perangkat**: usaha dan outlet diambil dari token perangkat. Header `X-Business-Id` dari perangkat diabaikan.
- ID usaha **tidak pernah** diambil dari badan permintaan.

## 3. Kesalahan

Format Problem Details (RFC 9457), `Content-Type: application/problem+json`:

```json
{
  "type": "https://docs.[domain]/errors/discount_over_limit",
  "title": "Diskon melebihi batas",
  "status": 422,
  "code": "discount_over_limit",
  "detail": "Diskon 25% melebihi batas 10% untuk peran kasir.",
  "errors": [{ "field": "discount.value", "code": "max", "message": "Maksimal 1000" }]
}
```

| Status | Kapan |
|---|---|
| 400 | Format permintaan salah |
| 401 | Tidak terautentikasi |
| 403 | Terautentikasi, tetapi tidak berizin |
| 404 | Tidak ditemukan **atau** milik usaha lain (jangan bedakan keduanya) |
| 409 | Bentrok status, misalnya membayar pesanan yang sudah lunas |
| 412 | `If-Match` tidak cocok |
| 422 | Aturan bisnis dilanggar |
| 426 | Versi aplikasi perangkat terlalu lama |
| 429 | Batas permintaan |
| 503 | Penyedia luar (misalnya QRIS) tidak tersedia; `Retry-After` diisi |

Kode auth yang dipakai aplikasi: 401 `invalid_credentials`, `session_invalid`, `device_token_invalid`, `device_revoked` (perangkat dicabut; hanya `POST /sync/push` yang masih diterima, untuk ditinjau); 403 `account_not_verified`, `account_disabled`, `reauth_required` (minta password ulang lewat `POST /auth/reauth`), `csrf_invalid`, `wrong_credential_kind`, `not_a_member`, `forbidden`; 409 `account_exists`; 422 `otp_invalid`; 429 batas percobaan (header `Retry-After`).

Kode struk digital (`GET /public/receipts/{token}`): 404 `receipt_not_found` (tidak dikenal, belum tersinkron, atau belum lunas: sengaja satu kode), 404 `receipt_expired`; 429 `rate_limited`.

Kode modul: 404 `module_unknown`; 409 `module_dependency_missing`, `module_has_dependents`; 422 `ext_invalid` (isi `ext` ditolak; rincian per bidang di `errors[]`).

`code` adalah kontrak: aplikasi bergantung padanya, jadi kode tidak boleh diubah atau dipakai ulang untuk arti lain.

## 4. Idempotensi

- Setiap `POST` yang membuat sesuatu menerima header `Idempotency-Key` (UUID). Untuk data yang ID-nya dibuat klien, kuncinya sama dengan ID itu.
- Server menyimpan hasil per kunci selama 24 jam. Permintaan ulang dengan kunci dan badan sama mengembalikan hasil yang sama. Kunci sama dengan badan berbeda menghasilkan 422 `idempotency_key_reused`.
- Sinkron push memakai `mutation_id` sebagai kunci idempotensi per mutasi (`docs/architecture/offline-sync.md`).

## 5. Konkurensi

- Data induk yang diubah admin (produk, pengaturan) memakai `ETag` dan `If-Match`. Perubahan berdasarkan versi lama ditolak dengan 412.
- Pesanan dari perangkat tidak memakai `If-Match`; aturannya di `docs/architecture/offline-sync.md` bagian 5.

## 6. Daftar dan halaman

- Halaman memakai kursor: `?limit=50&cursor=…`. Jawaban berisi `next_cursor` atau `null`.
- Batas `limit` maksimum 200.
- Penyaringan dengan parameter eksplisit (`?status=open&outlet_id=…`), bukan bahasa query bebas.

## 7. Versi dan kompatibilitas

- Perubahan yang tidak memutus (kolom baru opsional, endpoint baru) tidak menaikkan versi.
- Perubahan yang memutus membutuhkan `/v2` untuk endpoint itu, dengan masa transisi minimal 90 hari.
- Perangkat mengirim `X-App-Version`. Server mendukung minimal tiga versi minor terakhir aplikasi. Versi di bawah itu mendapat 426 dengan tautan pembaruan, **kecuali** untuk `/v1/sync/push`, yang selalu diterima agar data tertunda tidak terjebak di perangkat lama.

## 8. Batas permintaan

| Klien | Batas |
|---|---|
| Admin web per akun | 300 per menit |
| Perangkat (di luar sinkron) | 60 per menit |
| Sinkron push per perangkat | 30 permintaan per menit, 200 mutasi per permintaan |
| Endpoint publik struk digital | 60 per menit per IP |

## 9. Endpoint publik

Hanya dua jenis endpoint tanpa autentikasi:

1. `GET /v1/public/receipts/{token}`: struk digital. Token acak 128 bit, bukan ID pesanan.
2. `POST /v1/webhooks/payments/{provider}`: notifikasi penyedia; keamanan dari verifikasi tanda tangan.

## 10. Penamaan endpoint

- Kata benda jamak untuk koleksi: `/v1/products`, `/v1/orders`.
- Aksi yang bukan CRUD memakai sub-sumber kata kerja: `POST /v1/orders/{id}/void`, `POST /v1/shifts/{id}/close`.
- Tidak ada `DELETE` untuk transaksi, pembayaran, refund, gerakan kas, atau gerakan stok.

## 11. API publik untuk pihak ketiga

- Awalan `/v1/public-api/...`, kredensial kunci API (`Authorization: Bearer pak_...`), scope per kunci, hanya baca di v1. Kunci memetakan ke satu usaha di server; `X-Business-Id` tidak dipakai. Rincian: `docs/specs/public-api.md`.
- Bukan endpoint tanpa autentikasi: bagian 9 tetap berlaku untuk dua jenis endpoint tanpa autentikasi. Batas laju per kunci (bawaan 120 per menit) menjawab 429 dengan `Retry-After`.
- Kode: 401 `api_key_invalid` (tidak dikenal atau dicabut), 403 `insufficient_scope`, 403 `wrong_credential_kind`, 429 `rate_limited`.
- Webhook keluar ditandatangani HMAC-SHA256 (`X-POS-Signature`), jendela anti-ulang 5 menit; panduan penerima di `docs/integrations/public-api.md`.
