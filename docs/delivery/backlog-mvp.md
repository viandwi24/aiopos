# Backlog MVP

Cerita pengguna berurutan menurut sprint. Ukuran adalah perkiraan relatif: **S** (≤ 2 hari), **M** (3–5 hari), **L** (> 5 hari; dipecah sebelum masuk sprint). Kriteria terima mengikuti ID fitur di `docs/product/feature-catalog.md`; tidak diulang di sini.

Format: *Sebagai [peran], saya ingin [kemampuan], agar [manfaat].*

## E0 · Fondasi (Sprint 0)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-001 | Sebagai engineer, saya ingin `bun run dev` menyalakan seluruh sistem lokal, agar orang baru produktif di hari pertama | M | — |
| US-002 | Sebagai engineer, saya ingin CI menjalankan lint, tes, dan aturan impor di setiap PR, agar kesalahan tertangkap sebelum digabung | M | — |
| US-003 | Sebagai engineer, saya ingin semua akses DB usaha lewat `tenant.Tx` dan tes isolasi otomatis per tabel, agar data antar usaha tidak bocor | M | — |
| US-004 | Sebagai engineer, saya ingin perhitungan uang di Go dan TS lulus vektor uji yang sama, agar struk dan laporan selalu cocok | M | CORE-13 |
| US-005 | Sebagai engineer, saya ingin deploy otomatis ke staging dari `main`, agar QA selalu menguji versi terbaru | M | — |
| US-006 | Spike C12: perangkat keras | L | CORE-21 |
| US-007 | Spike C13: offline dan sinkron | L | CORE-33 |

## E1 · Akun dan usaha (Sprint 1)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-010 | Sebagai calon pemilik, saya ingin mendaftar dengan nomor HP dan OTP, agar bisa mulai tanpa sales | M | CORE-01 |
| US-011 | Sebagai pemilik, saya ingin membuat usaha dengan nama, jenis, dan outlet pertama, agar langsung bisa berjualan | M | CORE-01, 02, 03 |
| US-012 | Sebagai pemilik dengan dua usaha, saya ingin berpindah usaha, agar mengelola keduanya dari satu akun | S | CORE-01 |
| US-013 | Sebagai pemilik, saya ingin tablet tempat saya mendaftar langsung menjadi kasir K1, agar tidak perlu kode pasang | S | CORE-04 |

## E2 · Katalog (Sprint 1, 4, 6)

| ID | Cerita | Ukuran | Fitur | Sprint |
|---|---|---|---|---|
| US-020 | Sebagai pemilik, saya ingin menambah produk hanya dengan nama dan harga, agar cepat mengisi katalog | M | CORE-08 | 1 |
| US-021 | Sebagai pemilik, saya ingin kategori dan urutan produk, agar kasir cepat menemukan produk | S | CORE-08 | 1 |
| US-022 | Sebagai pemilik, saya ingin varian dengan harga sendiri, agar ukuran Regular dan Large tercatat benar | M | CORE-08 | 1 |
| US-023 | Sebagai pemilik, saya ingin grup opsi tambahan wajib dan opsional, agar level gula dan topping tercatat | M | CORE-09 | 4 |
| US-024 | Sebagai pemilik toko, saya ingin mengimpor produk dari Excel, agar ratusan barang masuk sekaligus | M | CORE-10 | 6 |
| US-025 | Sebagai pemilik, saya ingin mengarsipkan produk, agar hilang dari kasir tanpa merusak laporan lama | S | CORE-08 | 1 |

## E3 · Perangkat (Sprint 1)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-030 | Sebagai pemilik, saya ingin membuat kode pasang 6 digit, agar tablet kedua bisa dipasang tanpa login saya | S | CORE-04 |
| US-031 | Sebagai staf, saya ingin memasukkan kode di tablet baru dan langsung siap, agar tidak perlu bantuan | M | CORE-04 |
| US-032 | Sebagai pemilik, saya ingin melihat dan mencabut perangkat, agar tablet hilang tidak bisa dipakai | S | CORE-04 |

## E4 · Staf dan izin (Sprint 3)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-040 | Sebagai pemilik, saya ingin menambah kasir hanya dengan nama, peran, dan PIN, agar staf baru langsung bekerja | M | CORE-05 |
| US-041 | Sebagai kasir, saya ingin masuk dengan PIN dan berganti kasir tanpa keluar, agar serah terima cepat | M | CORE-06 |
| US-042 | Sebagai pemilik, saya ingin mengatur izin tambahan per staf, agar kepercayaan bisa diberikan bertahap | M | CORE-05 |
| US-043 | Sebagai kasir, saya ingin meminta PIN supervisor saat aksi butuh izin, agar tidak perlu menelepon pemilik | M | CORE-07 |
| US-044 | Sebagai pemilik, saya ingin perangkat terkunci otomatis saat ditinggal, agar tidak dipakai orang lain | S | CORE-06 |

## E5 · Transaksi (Sprint 2, 4)

| ID | Cerita | Ukuran | Fitur | Sprint |
|---|---|---|---|---|
| US-050 | Sebagai kasir, saya ingin grid produk, cari, dan keranjang, agar penjualan umum selesai dalam tiga ketukan | L | CORE-11 | 2 |
| US-051 | Sebagai kasir, saya ingin memindai barcode dengan kamera atau pemindai, agar toko retail cepat melayani | M | CORE-11 | 2 |
| US-052 | Sebagai kasir, saya ingin keranjang tetap ada setelah aplikasi tertutup, agar tidak mengulang pesanan | S | CORE-11 | 2 |
| US-053 | Sebagai kasir, saya ingin nomor struk unik tanpa internet, agar setiap transaksi bisa dilacak | S | CORE-11 | 2 |
| US-054 | Sebagai kasir, saya ingin memberi diskon per item atau per pesanan dalam batas peran, agar promo di tempat tercatat | M | CORE-12 | 4 |
| US-055 | Sebagai pemilik, saya ingin mengatur pajak, biaya layanan, dan pembulatan, agar total sesuai aturan usaha | M | CORE-13 | 4 |
| US-056 | Sebagai kasir, saya ingin memilih tipe pesanan, agar biaya layanan hanya berlaku untuk makan di tempat | S | CORE-11, 13 | 4 |

## E6 · Pembayaran (Sprint 2, 5, 7)

| ID | Cerita | Ukuran | Fitur | Sprint |
|---|---|---|---|---|
| US-060 | Sebagai kasir, saya ingin bayar tunai dengan tombol uang pas dan nominal cepat, agar kembalian dihitung otomatis | M | CORE-16 | 2 |
| US-061 | Sebagai kasir, saya ingin mencatat kartu EDC dan transfer, agar semua metode masuk laporan | S | CORE-18 | 5 |
| US-062 | Sebagai kasir, saya ingin menggabungkan beberapa metode dalam satu pesanan, agar pelanggan bebas membayar | M | CORE-19 | 5 |
| US-063 | Sebagai kasir, saya ingin QRIS dinamis yang lunas otomatis, agar tidak perlu memeriksa mutasi | L | CORE-17 | 7 |
| US-064 | Sebagai pemilik, saya ingin melihat dan menautkan pembayaran yatim, agar tidak ada uang tanpa catatan | M | CORE-17 | 7 |
| US-065 | Sebagai pemilik, saya ingin mengatur metode bayar yang tampil, agar kasir hanya melihat yang dipakai | S | CORE-18 | 5 |

## E7 · Tagihan terbuka dan split (Sprint 4, 5)

| ID | Cerita | Ukuran | Fitur | Sprint |
|---|---|---|---|---|
| US-070 | Sebagai kasir kafe, saya ingin menyimpan pesanan dengan label dan membayarnya nanti, agar tamu bisa memesan dulu | M | CORE-14 | 4 |
| US-071 | Sebagai kasir, saya ingin melihat dan menambah item ke tagihan dari tablet lain, agar dua kasir bisa melayani satu meja | L | CORE-14 | 4 |
| US-072 | Sebagai kasir, saya ingin split bill per item, bagi rata, atau nominal bebas, agar satu meja bisa bayar terpisah | M | CORE-15 | 5 |

## E8 · Struk (Sprint 2, 8)

| ID | Cerita | Ukuran | Fitur | Sprint |
|---|---|---|---|---|
| US-080 | Sebagai kasir, saya ingin struk tercetak otomatis dan laci terbuka setelah bayar tunai | L | CORE-21 | 2 |
| US-081 | Sebagai kasir, saya ingin mengulang cetak yang gagal tanpa mengulang transaksi | S | CORE-21 | 2 |
| US-082 | Sebagai pemilik, saya ingin mengatur lima pilihan struk dengan pratinjau | M | CORE-21 | 8 |
| US-083 | Sebagai kasir, saya ingin mengirim struk digital lewat WhatsApp, agar tanpa printer pun pelanggan dapat bukti | M | CORE-22 | 8 |

## E9 · Shift dan kas (Sprint 3)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-090 | Sebagai kasir, saya ingin membuka shift dengan kas awal, agar uang di laci tercatat sejak awal | M | CORE-25 |
| US-091 | Sebagai kasir, saya ingin mencatat kas masuk dan keluar, agar pengeluaran kecil tidak menjadi selisih | S | CORE-26 |
| US-092 | Sebagai kasir, saya ingin menutup shift dengan menghitung uang tanpa melihat angka sistem | M | CORE-27 |
| US-093 | Sebagai pemilik, saya ingin melihat rincian kas seharusnya dan selisih per shift | M | CORE-25, 27 |

## E10 · Koreksi (Sprint 5)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-100 | Sebagai kasir, saya ingin membatalkan item atau pesanan yang belum dibayar dengan alasan | M | CORE-23 |
| US-101 | Sebagai supervisor, saya ingin melakukan refund sebagian atau penuh, termasuk untuk pembayaran campuran | L | CORE-24 |
| US-102 | Sebagai kasir, saya ingin melihat riwayat transaksi dan mencetak ulang struk sebagai salinan | M | CORE-34 |

## E11 · Pelanggan dan kasbon (Sprint 6)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-110 | Sebagai kasir, saya ingin memilih atau menambah pelanggan dari layar kasir | M | CORE-30 |
| US-111 | Sebagai kasir warung, saya ingin memberi kasbon dengan jatuh tempo dan batas | M | CORE-20 |
| US-112 | Sebagai kasir, saya ingin mencatat pelunasan kasbon sebagian atau penuh | M | CORE-20 |
| US-113 | Sebagai pemilik, saya ingin melihat kasbon yang jatuh tempo di HP | S | CORE-20, 32 |

## E12 · Stok (Sprint 6)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-120 | Sebagai pemilik, saya ingin stok berkurang otomatis saat terjual dan kembali saat batal atau refund | M | CORE-28 |
| US-121 | Sebagai pemilik, saya ingin riwayat stok dengan pelaku dan alasan | S | CORE-28 |
| US-122 | Sebagai pemilik, saya ingin penyesuaian dan stock opname | M | CORE-29 |
| US-123 | Sebagai pemilik, saya ingin peringatan stok di bawah minimum | S | CORE-28 |

## E13 · Laporan (Sprint 7)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-130 | Sebagai pemilik, saya ingin lima laporan standar yang angkanya saling cocok | L | CORE-31 |
| US-131 | Sebagai pemilik, saya ingin ringkasan hari ini di HP dengan peringatan perangkat yang belum sinkron | M | CORE-32 |
| US-132 | Sebagai pemilik, saya ingin mengekspor laporan ke Excel | S | CORE-31 |

## E14 · Offline dan sinkron (Sprint 1, 2, 8)

| ID | Cerita | Ukuran | Fitur | Sprint |
|---|---|---|---|---|
| US-140 | Sebagai perangkat, saya ingin bootstrap dan pull dengan kursor | M | CORE-33 | 1 |
| US-141 | Sebagai perangkat, saya ingin kotak keluar dan push idempoten | L | CORE-33 | 2 |
| US-142 | Sebagai kasir, saya ingin indikator sinkron yang selalu terlihat | S | CORE-33 | 2 |
| US-143 | Sebagai pemilik, saya ingin melihat dan menangani mutasi yang ditolak | M | CORE-33 | 8 |
| US-144 | Sebagai perangkat, saya ingin SSE untuk perubahan tagihan dan status QRIS | M | CORE-14, 17 | 4 |
| US-145 | Sebagai engineer, saya ingin simulasi sinkron panjang di CI malam | M | CORE-33 | 8 |

## E15 · Admin dan platform (Sprint 8)

| ID | Cerita | Ukuran | Fitur |
|---|---|---|---|
| US-150 | Sebagai pemilik, saya ingin log audit yang bisa disaring | M | CORE-35 |
| US-151 | Sebagai pemilik, saya ingin mengekspor seluruh data usaha | M | CORE-36 |
| US-152 | Sebagai pemilik, saya ingin memberi akses dukungan sementara | S | — |
| US-153 | Sebagai pemilik, saya ingin mengubah preset jenis usaha | S | CORE-02 |

## E16 · Kesiapan pilot (Sprint 9)

| ID | Cerita | Ukuran |
|---|---|---|
| US-160 | Uji perangkat nyata lengkap di semua perangkat uji | M |
| US-161 | Uji kinerja terhadap NFR-01 sampai NFR-05 dan perbaikan | M |
| US-162 | Tinjauan keamanan internal (`docs/architecture/security.md` bagian 6) | M |
| US-163 | Dasbor observability dan peringatan | M |
| US-164 | Prosedur siaga dan insiden | S |
| US-165 | Materi bantuan berbahasa Indonesia: video singkat dan panduan per layar | M |
| US-166 | Uji pemulihan cadangan database | S |

## Tidak masuk MVP

Semua yang tercantum di `docs/product/PRD.md` bagian 5.2.
