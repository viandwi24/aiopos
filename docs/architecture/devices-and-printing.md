# Perangkat dan pencetakan

## 1. Peran perangkat

Satu aplikasi, banyak peran. Perangkat dipasangkan ke satu outlet dengan satu peran (CORE-04).

| Peran | Fungsi | Tahap |
|---|---|---|
| `cashier` | Layar transaksi; memegang laci dan shift | MVP |
| `customer_display` | Layar kedua menghadap pembeli: keranjang, total, QRIS. Mengikuti kasir yang terakhir menerbitkan di outletnya lewat relai SSE (`docs/specs/device-roles.md`); pasangan ke satu kasir menyusul. | 3 |
| `kiosk` | Pesan sendiri; pesanan masuk kotak masuk kasir, bayar di kasir (QRIS di kios menyusul) | 3 |
| `kitchen_display` | Tiket per stasiun | 2 (modul) |
| `queue_display` | Nomor "sedang disiapkan" dan "siap diambil" (dari tiket dapur atau panggilan kasir) | 3 |

## 2. Dukungan platform — penting

Keputusan di deck investor menyebut "kasir di perangkat apa pun". Untuk **transaksi**, itu benar sejak MVP. Untuk **perangkat keras**, ada batasan nyata dari browser:

| Kemampuan | Android (aplikasi) | Chrome di laptop | Safari di iPad |
|---|---|---|---|
| Transaksi, laporan, offline | Ya | Ya (tergantung spike C13) | Ya (tergantung spike C13) |
| Printer Bluetooth | Ya, lewat plugin | Mungkin, lewat Web Bluetooth; diuji di spike C12 | **Tidak** |
| Printer USB | Ya, lewat plugin | Mungkin, lewat WebUSB; diuji di spike C12 | **Tidak** |
| Printer jaringan (LAN) | Ya, lewat plugin (TCP 9100) | Tidak langsung dari browser | Tidak langsung dari browser |
| Laci kas (lewat printer) | Ya | Mengikuti printer | Tidak |
| Struk lewat WhatsApp | Ya | Ya | Ya |
| Kamera untuk barcode | Ya | Ya | Ya |
| Layar kedua | Tahap 3 | Tidak | Tidak |

**Konsekuensi untuk MVP:**

- Platform utama adalah **tablet Android**. Semua fitur perangkat keras diuji di sana.
- iPad dan laptop didukung untuk kasir dengan **struk digital**. Untuk struk cetak, solusinya adalah **jembatan cetak**: perangkat Android di outlet yang sama menerima pekerjaan cetak lewat server dan mencetaknya. Ini dirancang di Tahap 3, atau lebih awal jika pilot membutuhkannya.
- Klaim "perangkat apa pun" di materi investor perlu dibaca sebagai "transaksi di perangkat apa pun; perangkat keras penuh di Android". Lihat R4 di `docs/delivery/risk-register.md`.

## 3. Pemasangan

1. Admin membuat kode 6 digit (10 menit, sekali pakai). Server menyimpan hash kode di `device_pairing_codes`.
2. Perangkat mengirim kode ke `POST /v1/devices/pair` bersama info platform.
3. Server membuat `devices`, memberi kode pendek (K1, K2, …), membuat laci kas jika peran `cashier`, lalu mengembalikan **token perangkat** sekali saja. Server hanya menyimpan hash token.
4. Token disimpan di penyimpanan aman platform (Android Keystore lewat plugin; di browser, IndexedDB dengan risiko yang dicatat di `docs/architecture/security.md`).
5. Perangkat mengunduh snapshot awal (`/v1/sync/bootstrap`).

Kasus khusus F1: pemilik yang baru membuat usaha di tablet langsung memasangkan tablet itu tanpa kode, karena ia sudah masuk sebagai pemilik.

## 4. Pencetakan

### 4.1 Model

```
Struk (model data) ──▶ Templat ──▶ Perintah ESC/POS (byte) ──▶ Antrean cetak ──▶ Driver koneksi
                                                              (lokal, tahan restart)   Bluetooth / USB / LAN
```

- Templat dibuat dari data pesanan lokal, tidak dari server, agar bisa mencetak offline.
- Perintah ESC/POS dibuat di TypeScript (`packages/ui/print`) dan dikirim sebagai byte ke plugin native. Satu generator untuk semua koneksi.
- Lebar 58 mm (32 karakter, huruf A) dan 80 mm (48 karakter).
- Kode QR struk digital dicetak dengan perintah QR printer jika didukung, atau sebagai gambar raster jika tidak.
- Logo dicetak sebagai gambar raster hitam putih, diproses sekali saat pengaturan disimpan.

### 4.2 Antrean cetak

- Setiap pekerjaan cetak disimpan lokal dengan status `queued`, `printing`, `done`, `failed`.
- Gagal cetak tidak memengaruhi transaksi (CORE-21 aturan 5).
- Pekerjaan gagal bisa diulang dari layar berhasil atau dari riwayat.
- Cetak ulang dari riwayat ditandai "SALINAN".

### 4.3 Laci kas

Laci kas umumnya tersambung ke port RJ11 di printer dan dibuka dengan perintah pulsa ESC/POS (`ESC p`). Perangkat mengirim perintah itu:

- Setelah pembayaran tunai.
- Saat refund tunai.
- Saat "buka laci" dengan izin `cash.drawer.open` (tercatat sebagai `cash_movements` jenis `no_sale_open`).

### 4.4 Rute printer (Tahap 2)

Untuk outlet dengan lebih dari satu printer:

| Jenis pekerjaan | Ke printer |
|---|---|
| Struk pelanggan | Printer kasir |
| Tiket dapur | Printer per kategori produk (makanan ke dapur, minuman ke bar), seperti fitur struk dapur Kasir Pintar |
| Label | Printer label |

Bawaan: satu printer mencetak semuanya. Pengaturan rute baru muncul jika printer kedua ditambahkan (prinsip UX 2).

## 5. Pemindai barcode

- Kamera perangkat: pustaka pembaca barcode di web, dioptimalkan untuk EAN-13 dan Code 128.
- Pemindai eksternal USB atau Bluetooth bekerja sebagai keyboard. Kasir mendeteksi masukan cepat yang diakhiri Enter saat fokus tidak berada di kolom teks.

## 6. Spike C12 (Sprint 0)

**Pertanyaan:** bisakah aplikasi Capacitor mencetak struk dan membuka laci dengan andal di perangkat acuan?

**Uji:**
1. Tiga printer termal 58 mm Bluetooth dari merek berbeda yang umum di pasaran Indonesia, satu printer 80 mm LAN, satu printer USB.
2. Cetak 200 struk berturut-turut; ukur keberhasilan dan waktu.
3. Matikan printer di tengah antrean, nyalakan lagi; pastikan antrean berlanjut.
4. Buka laci lewat printer.
5. Ulangi di Chrome laptop dengan Web Bluetooth dan WebUSB.

**Lulus jika:** ≥ 99% struk tercetak tanpa campur tangan di Android, dan pemulihan setelah printer mati berjalan otomatis.

**Hasil** ditulis sebagai ADR baru yang menggantikan atau menguatkan ADR-0009.
