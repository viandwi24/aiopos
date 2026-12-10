# API publik dan webhook

Panduan untuk pengembang yang menyambungkan toko online, gudang, atau aplikasi lain ke satu usaha. Aturan lengkap dan alasannya ada di `docs/specs/public-api.md`; bentuk tiap jawaban ada di `docs/architecture/openapi.yaml` (tag `public-api`).

API publik **hanya membaca**. Tidak ada cara menulis transaksi, stok, atau harga lewat kunci API.

## 1. Kunci API

Pemilik usaha membuat kunci di admin: **Pengaturan > Integrasi > Kunci API**.

- Teks kunci berbentuk `pak_` diikuti 43 karakter. Teks lengkap **hanya tampil sekali**, saat dibuat. Server hanya menyimpan hash-nya; jika hilang, cabut dan buat kunci baru.
- Satu kunci selalu terikat ke satu usaha dan mencakup semua outlet usaha itu. Usaha tidak pernah dikirim di URL atau badan permintaan.
- Simpan kunci di server Anda (variabel lingkungan atau penyimpanan rahasia). Jangan menaruhnya di aplikasi seluler atau halaman web publik.
- Pemilik bisa mencabut kunci kapan saja; kunci langsung ditolak.

### Mengirim kunci

```
GET /v1/public-api/orders?limit=50
Authorization: Bearer pak_AbCd1234...
```

Kunci hanya berlaku untuk `/v1/public-api/*`. Di endpoint lain, kunci ditolak dengan 403 `wrong_credential_kind`; sebaliknya sesi admin atau token tablet ditolak di `/v1/public-api/*` dengan kode yang sama.

### Scope

Setiap kunci punya daftar scope (semuanya hanya baca). Pilih sesedikit mungkin.

| Scope | Membuka |
|---|---|
| `catalog.read` | Produk, varian, kategori (tanpa harga pokok) |
| `orders.read` | Daftar dan detail transaksi (tanpa nama staf, tanpa harga pokok). Nama dan ID pelanggan di transaksi hanya muncul bila kunci juga punya `customers.read` |
| `customers.read` | Pelanggan (nama, nomor HP, catatan, kasbon tersisa). Ini data pribadi: beri scope ini hanya jika perlu |
| `stock.read` | Saldo stok per varian dan outlet |
| `reports.read` | Ringkasan penjualan harian (tanpa laba kotor) |

### Batas permintaan

Tiap kunci punya batas per menit (bawaan 120, bisa 10 sampai 1.200). Setiap jawaban membawa:

```
X-RateLimit-Limit: 120
X-RateLimit-Remaining: 117
```

Lewat batas: 429 `rate_limited` dengan header `Retry-After` (detik). Tunggu selama itu, jangan mengulang terus. Alamat yang mengirim lebih dari 30 kunci tak dikenal dalam semenit juga dijawab 429 sampai jendelanya lewat.

## 2. Endpoint

| Endpoint | Scope | Isi |
|---|---|---|
| `GET /v1/public-api/products` | `catalog.read` | Produk dengan varian. Parameter: `category_id`, `q`, `include_archived`, `limit`, `cursor` |
| `GET /v1/public-api/orders` | `orders.read` | Transaksi, terbaru dulu. Parameter: `status`, `from`, `to`, `outlet_id`, `limit`, `cursor` |
| `GET /v1/public-api/orders/{order_id}` | `orders.read` | Satu transaksi dengan baris, pembayaran, dan refund |
| `GET /v1/public-api/customers` | `customers.read` | Pelanggan. Parameter: `q`, `limit`, `cursor` |
| `GET /v1/public-api/stock/levels` | `stock.read` | Saldo stok. Parameter: `outlet_id`, `variant_id`, `low_only`, `limit`, `cursor` |
| `GET /v1/public-api/reports/daily-sales` | `reports.read` | Penjualan per hari. Parameter wajib: `from`, `to` (`YYYY-MM-DD`, paling banyak 93 hari) |

Aturan umum:

- Uang adalah bilangan bulat rupiah. Waktu memakai RFC 3339 (UTC).
- Tanggal laporan harian mengikuti zona waktu usaha.
- Transaksi dari outlet atau usaha lain tidak pernah muncul; ID usaha lain dijawab 404.

### Halaman dengan kursor

Daftar dibaca halaman demi halaman:

```
GET /v1/public-api/orders?limit=100
{ "items": [ ... ], "next_cursor": "eyJ..." }

GET /v1/public-api/orders?limit=100&cursor=eyJ...
{ "items": [ ... ], "next_cursor": null }
```

`limit` bawaan 50, maksimum 200. Kursor adalah teks buram: simpan dan kirim kembali apa adanya. `next_cursor` bernilai `null` pada halaman terakhir. Kursor rusak dijawab 400 `cursor_invalid`.

### Kesalahan

Semua kesalahan berbentuk problem+json (RFC 9457) dengan kolom `code`:

| Status | `code` | Arti |
|---|---|---|
| 400 | `validation_failed`, `cursor_invalid` | Parameter salah |
| 401 | `api_key_invalid` | Kunci tidak dikenal atau sudah dicabut (sengaja satu kode) |
| 403 | `insufficient_scope` | Kunci tidak punya scope endpoint ini |
| 403 | `wrong_credential_kind` | Yang dikirim bukan kunci API, atau kunci dipakai di endpoint lain |
| 404 | `not_found` | Data tidak ada di usaha ini |
| 429 | `rate_limited` | Lewat batas; lihat `Retry-After` |

## 3. Webhook

Webhook mengirim kabar ke alamat Anda saat ada kejadian, sehingga Anda tidak perlu menanyakan terus-menerus. Pemilik mengaturnya di **Pengaturan > Integrasi > Webhook**: alamat, catatan, dan jenis kejadian.

| Kejadian | Saat |
|---|---|
| `order.paid` | Transaksi lunas |
| `order.voided` | Transaksi dibatalkan |
| `refund.created` | Refund dibuat |
| `stock.low` | Stok turun ke batas minimum |
| `receivable.created` | Kasbon baru |
| `shift.closed` | Shift ditutup |

### Syarat alamat penerima

- Harus `https`. (Hanya di lingkungan pengembangan, `http` ke localhost diizinkan.)
- Harus terbuka dari internet. Alamat jaringan pribadi, loopback, link-local, alamat metadata cloud, dan rentang IPv6 yang menerjemahkan ke IPv4 (NAT64, 6to4, Teredo) ditolak, dicek setelah nama alamat diterjemahkan ke IP, juga saat tiap pengiriman.
- Pengalihan (redirect) tidak diikuti. Jawab langsung dengan 2xx.
- Jawab dalam 10 detik. Isi jawaban tidak dibaca dan tidak disimpan.

### Bentuk permintaan

`POST` dengan `Content-Type: application/json`:

```json
{
  "id": "0198f3a2-...",
  "type": "order.paid",
  "version": 1,
  "business_id": "0198f3a1-...",
  "outlet_id": "0198f3a1-...",
  "occurred_at": "2026-12-09T03:31:07Z",
  "data": { "order_id": "0198f3a2-...", "total": 79920 }
}
```

`id` sama untuk semua percobaan kejadian yang sama. Pakai `id` untuk membuang duplikat: webhook dijamin **minimal sekali**, jadi kejadian yang sama bisa datang lebih dari sekali.

| Header | Isi |
|---|---|
| `X-POS-Event` | Jenis kejadian |
| `X-POS-Delivery` | ID pengiriman (tetap sama pada percobaan ulang) |
| `X-POS-Timestamp` | Detik Unix saat percobaan ini ditandatangani |
| `X-POS-Signature` | `v1=` diikuti heksadesimal HMAC-SHA256 |
| `User-Agent` | `POS-Webhooks/1` |

### Memeriksa tanda tangan

Rahasia endpoint berbentuk `whsec_...` dan tampil sekali saat endpoint dibuat atau rahasianya diganti. Tanda tangan adalah:

```
HMAC-SHA256(rahasia, X-POS-Timestamp + "." + badan mentah)
```

Langkah penerima:

1. Baca **badan mentah** sebelum di-parse sebagai JSON. Menyusun ulang JSON mengubah tanda tangan.
2. Tolak bila `X-POS-Timestamp` berbeda lebih dari **5 menit** dari jam Anda (jendela anti-ulang). Tanda tangan dihitung ulang tiap percobaan, jadi percobaan ulang selalu segar. Jam server Anda harus akurat (NTP).
3. Hitung ulang tanda tangan, bandingkan dengan **waktu konstan**.
4. Jawab 2xx hanya jika semuanya cocok.

Contoh Node (Bun atau Node):

```js
import { createHmac, timingSafeEqual } from "node:crypto";

const SECRET = process.env.POS_WEBHOOK_SECRET; // whsec_...
const WINDOW_SECONDS = 300;

export function verify(rawBody, headers, nowSeconds = Math.floor(Date.now() / 1000)) {
  const ts = Number(headers["x-pos-timestamp"]);
  if (!Number.isInteger(ts) || Math.abs(nowSeconds - ts) > WINDOW_SECONDS) return false;
  const want = "v1=" + createHmac("sha256", SECRET).update(`${ts}.${rawBody}`).digest("hex");
  const got = String(headers["x-pos-signature"] ?? "");
  return want.length === got.length && timingSafeEqual(Buffer.from(want), Buffer.from(got));
}
```

Contoh Python:

```python
import hashlib, hmac, os, time

SECRET = os.environ["POS_WEBHOOK_SECRET"].encode()
WINDOW_SECONDS = 300

def verify(raw_body: bytes, timestamp: str, signature: str, now: float | None = None) -> bool:
    try:
        ts = int(timestamp)
    except ValueError:
        return False
    if abs((now or time.time()) - ts) > WINDOW_SECONDS:
        return False
    want = "v1=" + hmac.new(SECRET, f"{ts}.".encode() + raw_body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(want, signature)
```

Contoh curl untuk mencoba tanda tangan secara manual:

```sh
TS=$(date +%s)
BODY='{"id":"x","type":"ping","version":1,"data":{"message":"ping"}}'
SIG="v1=$(printf '%s.%s' "$TS" "$BODY" | openssl dgst -sha256 -hmac "$POS_WEBHOOK_SECRET" -hex | sed 's/^.* //')"
```

### Percobaan ulang dan pemutusan

- Berhasil berarti status 2xx dalam 10 detik. Selain itu dianggap gagal.
- Pengiriman yang gagal dicoba lagi dengan jeda berlipat dua: 30 detik, 1, 2, 4, 8, 16, 32 menit. Setelah **percobaan ke-8** pengiriman berstatus `dead` dan tidak dicoba lagi.
- Pemilik melihat riwayat tiap pengiriman di admin (status, jumlah percobaan, hasil terakhir) dan bisa menekan **Kirim ulang**.
- Endpoint yang gagal **20 kali berturut-turut** dimatikan otomatis dan dicatat di log audit. Pemilik menyalakannya lagi dari admin setelah masalahnya beres; pengiriman yang tertunda ikut tertahan selama endpoint mati.
- **Uji kirim** di admin mengirim kejadian `ping` ke satu endpoint saat itu juga. Uji kirim yang gagal tidak dicoba ulang.

### Menjaga keamanan penerima

- Selalu periksa tanda tangan dan jendela waktu sebelum memproses.
- Buang duplikat berdasarkan `id`.
- Jawab cepat (2xx), lalu proses di belakang layar.
- Ganti rahasia jika bocor: **Ganti rahasia** di admin membuat rahasia baru dan yang lama langsung berhenti berlaku.

## 4. Yang belum ada

- Tidak ada scope tulis.
- Kejadian customer.created belum ada.
- Batas permintaan dihitung per kunci di tiap instance server, bukan terpusat.
