# Riset: pembayaran digital di POS pesaing (Qasir, Kasir Pintar, Moka, majoo, Pawoon)

Tanggal riset: 11 Des 2026. Hanya web publik; tanpa login, daftar, atau kirim formulir.
Aturan: angka tarif ditulis apa adanya dari sumber. "Tidak ditemukan" berarti tidak ada di halaman yang bisa dibaca. Tanda **[?]** = tidak pasti, sumber bertentangan, atau hanya dari kutipan mesin pencari.

## Batasan riset (baca dulu)

- `kasirpintar.co.id` (termasuk `/qris`, `/tos/`, `/solusi/...`) membalas HTTP 403 pada pengambilan otomatis, dan `help.kasirpintar.co.id` menolak koneksi (ECONNREFUSED) dari mesin ini. Tidak ada upaya melewati proteksi itu. Fakta Kasir Pintar di bawah berasal dari (a) halaman yang berhasil dibaca (`kasirpintar.co.id` beranda, daftar isi help center) dan (b) ringkasan hasil pencarian atas halaman resmi mereka. Kutipan dari kategori (b) ditandai **[kutipan pencarian]** dan perlu diverifikasi manual sebelum dijadikan dasar keputusan.
- Gambar tabel tarif MDR di artikel Qasir tidak terbaca (berupa gambar).
- Tidak ada akun, jadi alur dalam aplikasi tidak diamati.

## Catatan lama di repo (dipakai ulang)

- `docs/product/research/kasirpintar-backoffice-2026-12.md` (baris 11, 44-48, 65-66, 80, 84): Kasir Pintar punya pembayaran langganan lewat "Coin Premium" (QRIS, VA, e-wallet, minimarket, kartu kredit, transfer manual dengan bukti, voucher), tabel MDR per metode/kartu yang diisi merchant, laporan Biaya/MDR, EDC BCA, pembayaran QRIS di QR Order, dan "QRIS lewat Winpay". Cocok dengan temuan web di bawah (Winpay, pengaturan MDR, QRIS di QR Order).
- `docs/product/research/gap-analysis-2026-12.md` (baris 46, 186, 210, 237, 273): QRIS nyata menunggu Q3/Q27; "dokumen riset tidak membaca aplikasi Qasir", jadi tidak ada fakta Qasir sebelumnya. Dokumen `docs/product/competitor-research.md` yang dirujuk di sana tidak ada di pohon `docs/product/` saat ini.
- `docs/scope.md` baris 100 (Q3): "pilih penyedia yang punya submerchant dan sandbox". `docs/PROJECT.md` baris 251-258: hanya adaptor QRIS `mock`. Temuan di bawah relevan untuk Q3.
- `docs/plans/active/parity-kasirpintar.md` baris 35 (butir 13): MDR/tarif tidak boleh jadi nilai bawaan; diisi pemilik.

## Tabel perbandingan

| | Qasir | Kasir Pintar | Moka POS | majoo | Pawoon |
|---|---|---|---|---|---|
| Metode digital | QRIS (MDR di Saldo QRIS); "Pembayaran Online": VA + e-wallet + QR bank (payment link); BCA Unique Code via payment link; riwayat: OVO digital payment | QRIS (statis & dinamis, QR Order/QR Meja/Kiosk, struk online), VA/e-wallet/PPOB (backoffice), kartu EDC (BCA, dicatat), toko online Olshopin (QRIS statis) | GoPay/QRIS, debit, kredit; "satu payment gateway untuk banyak partner" | QRIS "majoo Pay" (termasuk QRIS di bill); metode lain tidak ditemukan | QRIS (BNI QRIS), GoPay, ShopeePay, OVO, DANA, kartu debit/kredit (integrasi) |
| Model | (a) terpusat: saldo di aplikasi, KYC via Qasir. Mitra tidak disebut. Ada juga jalur rekening tersendiri? tidak ditemukan | (a) terpusat via Winpay (QRIS); (c) QRIS statis di Olshopin (manual) | (a) terpusat; GoPay via Midtrans (email aktivasi dari Midtrans) | (a) terpusat "majoo Pay"; PJP tidak disebut | (a) terpusat per integrasi/penyedia (BNI QRIS, GoPay dst.); tidak ada indikasi (b) |
| Mitra | Tidak disebut ("platform payment gateway yang terpercaya"); OVO (alur lama) | Winpay | Midtrans, GoPay/GoTo | Tidak disebut | BNI, GoPay, ShopeePay, OVO, DANA, Dimo |
| MDR/biaya | QRIS 0% s.d. Rp100.000 dan 0,7% di atasnya; UMI 0% s.d. Rp500.000; VA Rp3.108/transaksi | 0,7% (merchant Winpay) **[kutipan pencarian]** | Tarif 0,7% / 1% / 1,5% per transaksi, pemetaan metode tidak terbaca | Biaya Transaksi majoo Pay 0,7% (mulai 1 Okt 2026), terpisah dari MDR QRIS | Tidak ditemukan |
| Settlement | QRIS maks. H+3; VA H+2; min. cair Rp10.000; biaya transfer Rp2.000 (beranda) | H+1 hari kerja, min. Rp10.000; biaya Rp2.000/pencairan akan berlaku untuk self-withdrawal **[?]** | H+1 (bank besar), H+2/H+3 (lainnya); min. Rp10.000 | Mulai H+1; tanpa biaya disbursement | Tidak ditemukan |
| Onboarding | Form: KTP, NPWP, foto pemilik, rekening; waktu persetujuan tidak ada | Buku tabungan, KTP, selfie+KTP, foto lokasi usaha; waktu 1-3 / 3-5 / 5-14 hari kerja (sumber beda) **[?]** | E-FPM online; 2-3 hari kerja aktivasi | Tidak ditemukan | Tidak ditemukan |
| NMID | Tidak ditemukan | Dibuat Winpay setelah verifikasi **[?, inferensi]** | Tidak dinyatakan | Tidak ditemukan | Tidak ditemukan |
| Pendapatan POS dari bayar | Tidak dinyatakan; selisih MDR vs biaya mitra tidak diketahui | Tidak dinyatakan | Tidak dinyatakan | Biaya Transaksi majoo Pay 0,7% adalah biaya POS sendiri, terpisah dari MDR | Tidak ditemukan |

Kesimpulan model: **semua lima memakai model (a) terpusat** (aktivasi di dalam POS, KYC lewat POS, dana masuk saldo/rekening merchant). Tidak ada bukti model (b) (merchant memasukkan kunci Xendit/Midtrans sendiri) pada kelimanya. Model (c) hanya ada sebagai pelengkap: QRIS statis di Olshopin Kasir Pintar dan pencatatan EDC manual.

## Qasir

- Beranda (dibaca 11 Des 2026) https://qasir.id: "Transaksi QRIS hingga Rp100.000 tanpa biaya. Di atas angka itu, biayanya 0,7% per transaksi, dan 'Syarat berlaku'." Uang pembeli masuk ke saldo di aplikasi, dicairkan ke rekening bank paling lambat H+3 hari kerja; biaya transfer Rp2.000, minimal pencairan Rp10.000. Pembayaran QRIS tercatat otomatis. Mitra pembayaran tidak disebut.
- Artikel bantuan "Ketentuan dan Biaya Transaksi QRIS Terbaru (MDR)" https://bantuan.qasir.id/id/articles/17461132-ketentuan-dan-biaya-transaksi-qris-terbaru-mdr (tanggal artikel 12 Okt 2026, berlaku 1 Okt 2026, merujuk BI No. 28/4/KEP.DpG/2026 dan SE ASPI Sek.ASPI/118/VIII/2026): contoh Rp200.000 kena MDR 0,7% (Rp1.400); contoh di bawah Rp100.000 MDR 0%; UMI "tarif MDR 0% berlaku untuk transaksi hingga Rp 500.000". "Biaya MDR ditanggung oleh pihak merchant"; merchant "dilarang keras" membebankan MDR terpisah ke pelanggan. Settlement "maksimal H+3" ke rekening settlement; riwayat dan potongan MDR di "Riwayat Transaksi"/"Saldo QRIS". **[?]** Dua ambang (Rp100.000 dan Rp500.000) tidak didamaikan di teks; tabel tarif berupa gambar.
- Pembayaran Online https://bantuan.qasir.id/id/articles/5796136-pembayaran-online-di-aplikasi-qasir : VA, e-wallet, QR bank; minimum transaksi Rp10.000; biaya VA "Rp. 3.108 sesuai dengan bank yang di pilih" (2.800 + 11% dari 2.800); pencairan "H+2 setelah settlement"; mitra "platform payment gateway yang terpercaya" tanpa nama. Tanggal artikel tidak ada.
- Aktivasi Pembayaran Digital https://bantuan.qasir.id/id/articles/3531981-aktivasi-pembayaran-digital-di-aplikasi-qasir : Pengaturan > Kelola Pembayaran Digital > Daftar (alur OVO). Pilih Pedagang (tanpa SIUP) atau Badan Usaha (SIUP); isi jam buka/tutup, nomor KTP, NPWP; unggah foto pemilik, KTP, NPWP; isi rekening bank penerima. Waktu persetujuan: tidak ditemukan. **[?]** Artikel tampak lama (OVO), mungkin bukan alur QRIS terkini.
- BCA Unique Code https://bantuan.qasir.id/id/articles/9505413-fitur-pembayaran-bca-unique-code : transfer manual lewat tautan pembayaran; cut-off 03.00-20.30 WIB; kode kedaluwarsa 3 jam; tautan berlaku 24 jam; biaya tidak disebut.
- Syarat & Ketentuan https://www.qasir.id/syarat-ketentuan : hanya bagian umum biaya; tidak ada QRIS/PJP/KYC.
- Penerbit NMID, dokumen KYC QRIS terbaru, pendapatan Qasir dari pembayaran: tidak ditemukan.

## Kasir Pintar

- Beranda https://kasirpintar.co.id : QRIS dan metode lain "hanya dengan scan barcode"; Pro bisa menambah OVO, GoPay, QRIS; EDC dicatat. Tautan: /qris, /harga, /tos/, help.kasirpintar.co.id.
- Daftar isi help center https://help.kasirpintar.co.id (dibaca): artikel "Cara Mengaktifkan Pembayaran QRIS dan Mengatur MDR", "Laporan Transaksi QRIS", "Cara Mengaktifkan Pembayaran QRIS pada Fitur QR Order, QR Meja, dan Kaspin Kiosk", "Cara Menggunakan Metode Pembayaran QRIS Statis di Olshopin", "Cara Mengatur Metode Pembayaran dan MDR-nya", "Cara Mengelola Metode Pembayaran Custom dan MDR-nya", "Laporan Biaya & MDR", "Cara Verifikasi Identitas (PPOB)". Isi artikel tidak terbaca (host menolak koneksi).
- **[kutipan pencarian]** https://help.kasirpintar.co.id/knowledge-base/laporan-transaksi-qris/ : "Dana transaksi QRIS akan ditransfer ke rekening merchant pada H+1 hari kerja setelah pengajuan penarikan saldo. Proses settlement tidak diproses pada hari Sabtu, Minggu, cuti bersama, dan hari libur nasional." dan "Nominal yang diterima merchant sudah dipotong biaya Merchant Discount Rate (MDR) sebesar 0,7%."
- **[kutipan pencarian]** https://help.kasirpintar.co.id/knowledge-base/cara-mengatur-metode-pembayaran-qris-di-aplikasi-kasir-pintar/ : "biaya MDR QRIS Winpay adalah 0,7% dari total transaksi+pajak." Contoh Rp500.000 menghasilkan Rp3.500.
- **[kutipan pencarian]** https://kasirpintar.co.id/qris : "Proses pencairan dana dapat dilakukan apabila saldo sudah mencapai minimal Rp 10.000 dengan estimasi waktu H+1 hari kerja"; verifikasi "1 - 3 hari".
- **[kutipan pencarian, status terkini tidak pasti]** https://help.kasirpintar.co.id/knowledge-base/informasi-settlement-qris-dan-self-withdrawal/ : biaya Rp2.000 per pencairan untuk semua bank pada metode Self-Withdrawal ("Dalam waktu dekat, Winpay akan menerapkan biaya settlement..."). Blog https://kasirpintar.co.id/blog/2025/03/18/pengenalan-sistem-self-withdrawal-qris-winpay/ (18 Mar 2025, judul "Perubahan Sementara Sistem Pencairan Dana QRIS Winpay") menurut ringkasan: Winpay sementara kembali ke Auto Settlement, transfer otomatis H+1 hari kerja. Mana yang berlaku sekarang: tidak diketahui.
- **[kutipan pencarian]** Pendaftaran https://help.kasirpintar.co.id/knowledge-base/cara-mendaftar-merchant-winpay-qris/ : login backoffice sebagai pemilik > E-Wallet > Aktifkan di kartu QRIS > isi form dan rekening > unggah lampiran > Ajukan. Dokumen: halaman buku tabungan (nama dan nomor rekening), KTP, selfie memegang KTP, foto lokasi usaha; NPWP pribadi/perusahaan opsional (Badan Usaha wajib NPWP). KTP dan nomor rekening hanya bisa dipakai sekali untuk pendaftaran QRIS. Waktu verifikasi bertentangan: 5-14 hari kerja (help center), 3-5 hari kerja (artikel UMKM https://kasirpintar.co.id/solusi/detail/qris-yang-cocok-untuk-usaha-umkm), 1-3 hari (halaman /qris). **[?]**
- Siapa yang menerbitkan NMID: tidak dinyatakan eksplisit. Winpay (PJP berizin BI sejak 2018 menurut kutipan perusahaan induknya di hasil pencarian) memverifikasi dan membuat merchant; NMID oleh Winpay adalah inferensi **[?]**.
- Catatan repo: `docs/product/research/kasirpintar-backoffice-2026-12.md` baris 84 sudah mencatat "QRIS lewat Winpay".
- Biaya QRIS statis Olshopin, MDR kartu EDC (merchant mengisi sendiri tabel MDR di POS): tarif bank tidak ditemukan.
- Pendapatan Kasir Pintar dari pembayaran: tidak dinyatakan di sumber yang terbaca.

## Moka POS

- https://www.mokapos.com/en/payment : "A single payment gateway for multiple partners"; tarif per transaksi 0,7% (empat logo), 1,5% (dua logo), 1% (satu logo), logo tak berlabel sehingga pemetaan tidak diketahui; aktivasi "2 to 3 working days"; tanpa biaya aktivasi, hanya MDR.
- https://help.mokapos.com/tentang-gopay : settlement H+1 hari kerja bank besar (Mandiri, BCA), bank lain maks H+2/H+3; minimum Rp10.000 sebelum MDR; pendaftaran lewat E-FPM (formulir merchant online), satu E-FPM per rekening; nama rekening harus sama dengan KTP (perorangan) atau nama PT/CV; email konfirmasi aktivasi datang dari Midtrans (jadi Midtrans jadi pemroses GoPay). Penerbit merchant ID/NMID tidak dinyatakan. Halaman tanpa tanggal.
- Katadata 3 Juli 2024 https://katadata.co.id/amp/digital/fintech/6684febd5a461/klarifikasi-goto-sistem-kasir-moka-terima-semua-pembayaran-e-wallet/ : Moka bisa menerima QRIS dari PJP manapun; surel awal ke merchant menyebut e-wallet non-GoPay dimatikan 30 Juni. (Laporan Katadata lain https://katadata.co.id/amp/digital/fintech/66824452ac014/sistem-kasir-moka-kini-hanya-bisa-pakai-gopay/ melaporkan sebaliknya; **[?]**.)
- Biaya Moka Order 1,5% per transaksi sejak 15 Mei 2022 (hasil pencarian, **[?]**, halaman FAQ tidak dibuka).

## majoo

- https://majoo.id/blog/detail/pembaruansyaratketentuanmajoopaymulai1oktober2026 (25 Sep 2026): berlaku 1 Okt 2026; "Biaya Transaksi majoo Pay" 0,7% dari nilai transaksi, terpisah dari MDR QRIS (contoh Rp100.000 kena Rp700); MDR QRIS 0% untuk UMI s.d. Rp500.000 dan 0% semua kategori s.d. Rp100.000, selebihnya mengikuti BI; settlement mulai H+1 dan dapat dipantau di dashboard; tanpa biaya disbursement. PJP, KYC, NMID: tidak disebut.
- Panduan Laporan Settlement QRIS https://majoo.id/panduan-pengguna/detail/216 : laporan Total Penjualan, Total Biaya Transaksi, Total Settlement, Settlement Tertunda; transaksi gagal tidak bisa di-settle; tunda biasanya karena perbedaan rekening bank. Pendaftaran/dokumen: dialihkan ke majoo Care.
- Ini satu-satunya pesaing yang menyatakan biaya platform terpisah dari MDR (indikasi pendapatan dari pembayaran).

## Pawoon

- Halaman resmi (hasil pencarian; fetch 403): BNI QRIS di kasir lewat Online Payment > BNI QRIS, QR kedaluwarsa 5 menit https://help.pawoon.com/hc/id/articles/5058390445327-Transaksi-Menggunakan-BNI-QRIS ; aktivasi e-wallet: dashboard > Aplikasi > Metode Pembayaran Digital; integrasi GoPay https://www.pawoon.com/integrasi/gopay/ , ShopeePay https://www.pawoon.com/integrasi/shopeepay/ , DANA https://www.pawoon.com/apps/dana/ , OVO https://www.pawoon.com/apps/ovo/ , Dimo https://www.pawoon.com/dimo-x-pawoon/ . Halaman berumur 3-9 tahun **[?]**.
- Tarif, settlement, KYC, NMID, pendapatan: tidak ditemukan. Produk bernama "Pawoon Pay" tidak ditemukan.

## Konteks regulasi (rujukan, bukan klaim pesaing)

- Kebijakan MDR 0% yang diperluas per 1 Okt 2026 (s.d. Rp100.000 semua kategori; UMI s.d. Rp500.000) dikutip oleh Qasir dan majoo di atas, merujuk peraturan BI/ASPI yang disebut Qasir; nomor peraturan belum diverifikasi ke bi.go.id **[?]**. BI: MDR ditanggung merchant dan tidak boleh dibebankan ke konsumen https://www.bi.go.id/id/publikasi/ruang-media/cerita-bi/Pages/mdr-QRIS.aspx .
- Sesuai aturan keras 8 repo, jangan salin angka di atas ke kode atau teks hukum tanpa verifikasi ulang ke sumber primer.

## Implikasi untuk Q3 (hanya observasi)

- Pola industri: aktivasi QRIS di dalam POS, KYC lewat POS, mitra PJP/agregator (Winpay, Midtrans/GoPay, penyedia tak disebut), dana ke saldo lalu rekening H+1 sampai H+3, minimum cair Rp10.000, biaya transfer Rp2.000 pada beberapa. Hanya majoo yang jelas menambah biaya platform di atas MDR.
- Untuk repo ini, itu cocok dengan "penyedia yang punya submerchant dan sandbox" (`docs/scope.md` Q3).
