# Keamanan dan data pribadi

Target: setara OWASP ASVS level 2 untuk API dan admin web. Dokumen ini bukan nasihat hukum; bagian 5 wajib ditinjau konsultan hukum sebelum peluncuran umum.

## 1. Aset yang dilindungi

| Aset | Mengapa penting |
|---|---|
| Data transaksi dan kas usaha | Inti nilai produk; manipulasi berarti kecurangan |
| Data pelanggan (nama, nomor HP) | Data pribadi |
| Kredensial akun dan PIN staf | Membuka akses ke uang |
| Token perangkat | Bisa membuat transaksi atas nama outlet |
| Kredensial penyedia pembayaran | Bisa membuat atau membatalkan tagihan |
| Isolasi antar usaha | Kebocoran satu usaha ke usaha lain merusak kepercayaan seluruh platform |

## 2. Ancaman utama dan kontrolnya

| Ancaman | Kontrol |
|---|---|
| Usaha A melihat data usaha B | RLS dengan `FORCE`, kunci asing komposit, konteks dari token bukan dari badan permintaan, tes isolasi wajib per tabel (`docs/architecture/multitenancy.md`) |
| Kasir menghapus transaksi untuk menutupi kecurangan | Tidak ada hapus; batal dan refund wajib alasan dan persetujuan; pemicu DB menolak perubahan tabel yang hanya bertambah; log audit |
| Kasir memakai PIN orang lain | PIN diperiksa terhadap orang yang dipilih dari daftar (bukan dicari dari PIN); ganti kasir cepat; kunci otomatis; laporan per kasir memperlihatkan pola janggal |
| Tablet dicuri | Perangkat dicabut dari admin; token tidak berlaku; data lokal dihapus saat tersambung; hash PIN hanya untuk outlet itu |
| Webhook palsu menandai QRIS lunas | Verifikasi tanda tangan; cocokkan nominal dan `provider_ref`; inbox dengan kunci unik |
| Tebak kode pasang | Kode 6 digit, 10 menit, sekali pakai, batas percobaan per IP |
| Tebak struk digital | Token acak 128 bit, bukan ID; tidak memuat nomor HP pelanggan |
| Pengambilalihan akun pemilik | Batas login, OTP untuk pemulihan, notifikasi login dari perangkat baru, sesi bisa dicabut |
| Injeksi SQL | Query lewat `sqlc` dengan parameter; tidak ada SQL dari teks bebas |
| XSS di admin | Svelte meng-escape keluaran; Content-Security-Policy ketat; tidak ada `{@html}` tanpa sanitasi |
| Dependensi berbahaya | Pemindaian dependensi di CI; versi dikunci; pembaruan rutin |
| Kebocoran rahasia di repositori | Pemindaian rahasia di CI; rahasia hanya di secret manager |

## 3. Kriptografi dan rahasia

| Hal | Pilihan |
|---|---|
| Password akun | argon2id, parameter ditinjau tiap tahun |
| PIN staf | argon2id dengan salt per staf; parameter lebih ringan agar verifikasi di perangkat acuan sekitar 200 ms |
| Token perangkat dan sesi | 256 bit acak; server hanya menyimpan hash SHA-256 |
| Kode pasang | 6 digit acak; disimpan sebagai hash |
| Transport | TLS 1.2 ke atas; HSTS di domain web |
| Data di DB | Enkripsi disk dari penyedia database terkelola |
| Rahasia aplikasi dan penyedia | Secret manager; dirotasi; tidak pernah di log, tidak pernah di repositori |

### Risiko yang diterima

**Hash PIN pemilik dan PIN keluar kios.** Hash PIN pemilik ikut turun ke semua tablet usaha (pemilik bekerja di semua outlet), dan hash PIN keluar kios ada di meta tablet kios beserta buku percobaan salah di klien. Argon2id atas 6 digit hanya 1.000.000 kandidat, jadi siapa pun yang membongkar penyimpanan tablet (devtools, ADB) bisa memecahkannya luring atau menghapus penahan percobaan. Diterima di MVP dengan alasan yang sama dengan paragraf berikut; mitigasi bila ingin lebih keras: kunci kios secara Android (screen pinning), matikan devtools pada build kios, dan biaya argon2 lebih tinggi untuk peran di atas supervisor.

**Hash PIN di perangkat.** PIN 4–6 digit punya ruang kecil, sehingga hash-nya bisa ditebak oleh penyerang yang membongkar penyimpanan perangkat. Ini diterima di MVP karena: penyerang harus memegang perangkat dan membongkar penyimpanannya; PIN hanya berlaku di outlet itu; setiap aksi tetap tercatat dan terlihat pemilik. Ditinjau ulang sebelum Tahap 3.

**Token perangkat di browser.** Di iPad dan laptop, token disimpan di IndexedDB yang tidak terenkripsi khusus. Mitigasi: perangkat browser bisa dicabut; ditampilkan peringatan untuk tidak memakai komputer bersama.

## 4. Log dan audit

- Log aplikasi tidak boleh memuat: password, PIN, token, kode OTP, kode pasang, nomor HP lengkap, atau isi webhook mentah yang memuat data pribadi. Nomor HP disamarkan: `0812****7890`.
- Log audit usaha (CORE-35) disimpan selama usaha aktif; tidak bisa diubah (pemicu DB).
- Akses tim dukungan ke data usaha dicatat di log audit usaha itu (`docs/architecture/multitenancy.md` bagian 4).

## 5. Data pribadi

Rujukan hukum yang relevan antara lain Undang-Undang Nomor 27 Tahun 2022 tentang Pelindungan Data Pribadi. Pembagian peran (pengendali dan prosesor data) antara kami dan pemilik usaha, serta kewajiban yang mengikutinya, **harus ditetapkan oleh konsultan hukum**.

Pemetaan awal:

| Data | Milik siapa | Untuk apa | Disimpan berapa lama (usulan) |
|---|---|---|---|
| Nama, nomor HP, email pemilik | Akun kami | Masuk, verifikasi, tagihan | Selama akun aktif |
| Nama staf, PIN (hash) | Usaha | Mencatat pelaku transaksi | Selama keanggotaan ada; hash PIN dihapus saat dinonaktifkan |
| Nama, nomor HP pelanggan | Usaha | Kasbon, struk digital | Selama usaha menyimpannya; bisa dihapus usaha |
| Transaksi | Usaha | Operasional, laporan | Selama usaha aktif; ketentuan retensi pajak perlu dipastikan |

Prinsip yang diterapkan sejak MVP:

1. **Minimisasi.** Nomor HP pelanggan opsional. Nomor yang diketik untuk mengirim struk tidak disimpan kecuali kasir memilih menyimpannya.
2. **Persetujuan.** Layar tambah pelanggan menampilkan pengingat bahwa pelanggan perlu setuju datanya disimpan. Modul broadcast WhatsApp (Tahap 3) hanya mengirim ke pelanggan yang tercatat setuju.
3. **Akses dan hapus.** Pemilik bisa mengekspor dan menghapus data pelanggan. Menghapus pelanggan menyamarkan nama dan nomornya di transaksi lama, tanpa menghapus transaksinya.
4. **Lokasi data.** Usulan: server dan database di wilayah Indonesia (Q11). Lokasi pemrosesan dan ketentuan transfer data perlu dipastikan dengan konsultan hukum.
5. **Kebocoran.** Prosedur penanganan insiden, termasuk pemberitahuan kepada usaha yang terdampak, ditulis sebelum peluncuran umum.

## 6. Rencana pengujian keamanan

| Kapan | Apa |
|---|---|
| Setiap PR | Pemindaian dependensi dan rahasia; tes isolasi tenant; linter keamanan Go |
| Setiap rilis | Tinjauan perubahan pada autentikasi, izin, dan pembayaran oleh dua orang |
| Sebelum pilot | Tinjauan keamanan internal menyeluruh terhadap daftar di bagian 2 |
| Sebelum peluncuran umum | Uji penetrasi oleh pihak ketiga |
