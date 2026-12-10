# seed: data demo dan akun uji

Mengisi database dev atau staging dengan data demo (issue #44), mengikuti `docs/qa/seed-spec.md` (Laras). Menolak jalan bila `APP_ENV=production`.

## Pakai

```
export DATABASE_URL=...            # peran pemilik tabel, sama dengan yang dipakai migrasi
export APP_ENV=staging             # dev (default) atau staging
export SEED_ACCOUNT_PASSWORD=...   # nilai SEED_* lain: lihat tabel di bawah
bun run --cwd apps/api seed        # buat yang belum ada; aman dijalankan ulang
bun run --cwd apps/api seed:reset  # hapus data seed, lalu buat lagi (kembali ke keadaan awal)
go run ./cmd/seed wipe             # hanya hapus
```

Di staging, image API distroless (tanpa shell), jadi seed jalan sebagai layanan satu-kali `seed` di `deploy/staging/compose.yaml` (profile `seed`, memakai biner `/seed` dari image yang sama). Perintah hanya mencetak jumlah baris, tidak pernah nilai rahasia. Cara menjalankan (Keith, di Dokploy):

1. Pastikan nilai `SEED_*` ada di environment app (rahasia, tidak di repo). `APP_ENV` sudah `staging` di compose.
2. Set `COMPOSE_PROFILES=web,seed` (opsional `SEED_COMMAND=reset` atau `wipe`; default `apply`), lalu deploy.
3. Baca log layanan `seed`: harus berakhir dengan jumlah baris dan kode keluar 0. Layanan tidak restart sendiri (`restart: "no"`) dan baru jalan setelah api sehat (migrasi selesai).
4. Kembalikan `COMPOSE_PROFILES=web` (dan hapus `SEED_COMMAND`), lalu deploy lagi supaya kontainer seed tidak ikut hidup.

## Variabel (nilai hanya di lingkungan, tidak di repo)

| Variabel | Wajib | Aturan |
|---|---|---|
| `SEED_ACCOUNT_PASSWORD` | ya | kata sandi akun Rani, Budi, Tono (8 sampai 256 karakter) |
| `SEED_PIN_OWNER`, `SEED_PIN_MANAGER`, `SEED_PIN_SUPERVISOR` | ya | tepat 6 angka |
| `SEED_PIN_CASHIER`, `SEED_PIN_CASHIER2` | ya | 4 sampai 6 angka |
| `SEED_PIN_CASHIER_INACTIVE` | tidak | PIN kasir nonaktif (A-H5); kosong: orangnya tidak dibuat |
| `SEED_DEVICE_TOKEN` | tidak | token tablet demo (`pdv_...`, minimal 40 karakter); kosong: tidak ada perangkat |
| `OTP_FIXED_CODE` | staging | dibaca server API, bukan seeder (kode OTP mock) |

Semua PIN harus berbeda. Kesalahan menyebut nama variabel dan aturannya, tidak nilainya.

## Isi

| Bisnis | Jenis | Isi |
|---|---|---|
| A, Kopi Senja Demo | F&B, paket grow | 2 outlet (satu diarsipkan), Rani (pemilik), Budi (manajer), Sari (supervisor), Dewi dan Eko (kasir), Fitri (kasir nonaktif), 5 kategori, 20 produk (P1 sampai P11 dari spek, P12 sampai P20 tambahan), 3 grup opsi (ukuran, gula, topping), 3 pelanggan, stok awal, 5 metode bayar, tablet demo bila `SEED_DEVICE_TOKEN` diisi |
| B, Toko Uji Dua | F&B, free | 1 outlet, Rani (pemilik juga), Bayu, Sinta, Gita, Hana, 2 kategori, 5 produk |
| D, Toko Grosir Demo | retail, grow | usaha kaya retail (satuan, tipe harga, IMEI, pajak ganda), pemilik Rani; lihat `docs/qa/seed-spec.md` bagian 10 |
| C, Warung Tetangga | lainnya, free | pemilik Tono, data `ZZ-Bocor` untuk uji isolasi antarbisnis |

Akun: `rani.qa@pos-test.invalid`, `budi.qa@pos-test.invalid`, `tono.qa@pos-test.invalid` (terverifikasi, tanpa OTP saat seed). Id selalu sama di setiap jalan (UUID turunan dari nama), jadi seed berulang tidak membuat duplikat.

## Data paritas (PAR-25)

Usaha A dan D mendapat modul aktif, foto dan logo (PNG buatan kode, lewat layanan berkas), dan data demo setiap fitur paritas serta riwayat pesanan 60 hari; usaha B tetap sederhana tanpa modul. Daftar fitur, usaha, dan yang dilihat: `docs/qa/seed-spec.md` bagian 10. Tambahan variabel (bukan rahasia): `STORAGE_DRIVER=local` dan `STORAGE_LOCAL_DIR` supaya foto dan logo dibuat; tanpa itu dilewati. Tarif contoh berlabel "contoh". Perangkat `K9` adalah milik riwayat dan sudah dicabut.

## Perilaku

- **Jalan ulang**: hanya menambah yang hilang. Nilai yang sudah diubah QA tidak ditimpa. Produk dibuat lewat service katalog (`core/catalog`), jadi masuk `change_log` dan terkirim ke perangkat; bila jalan ulang menambah tautan opsi atau stok awal, produk terkait dicatat ulang di `change_log` agar perangkat menariknya. Tanpa perubahan, tidak ada baris baru.
- **Reset**: butuh pemilik tabel. Beberapa tabel menolak hapus lewat trigger (audit, pesanan, pembayaran, stok, kas). Dalam satu transaksi reset mematikan trigger itu, menghapus HANYA bisnis A, B, C dan tiga akun seed, lalu menyalakannya lagi; gagal di tengah berarti semua batal. Bisnis lain di database yang sama tidak tersentuh.
- **Setelah reset** token perangkat dan kursor sinkronisasi hilang: pasangkan ulang tablet (atau isi lagi `SEED_DEVICE_TOKEN`).

## Belum ada

- Akun admin sistem (menunggu #76).
- Riwayat pesanan dan pembayaran (O1 sampai O8b): menunggu `core/sales` (#24, #25).
- Grup opsi belum punya entitas sinkronisasi, jadi belum sampai ke perangkat.

## Uji

```
go test ./cmd/seed/...                         # aturan env dan konsistensi rencana
go test -tags integration ./cmd/seed/...       # butuh DATABASE_URL: dua kali jalan, reset, token, isolasi
```
