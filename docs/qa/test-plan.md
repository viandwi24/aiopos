# Daftar uji manual CORE-01 sampai CORE-36

Penulis: Laras (QA). Sumber kriteria: `docs/product/feature-catalog.md` dan spek di `docs/specs/`. Data dan akun: `docs/qa/seed-spec.md`. Aturan uang: `docs/architecture/data-model.md` bagian 4.

Daftar ini dipakai di **staging** setelah fitur digabung dan dideploy. Hasil tiap putaran ditulis Laras sebagai komentar di issue fitur (PASS, FAIL, atau BLOCKED, satu baris per kriteria) dan bukti disimpan di komentar itu.

## 1. Cara membaca

- **ID uji** `T<nomor fitur>.<urut>`, misalnya `T11.3` = fitur CORE-11, uji ketiga.
- **K#** = nomor kriteria terima di spek (urutan kotak centang). Satu kriteria lulus jika semua uji yang menunjuknya lulus. `Aturan` = aturan bisnis yang tidak punya kriteria sendiri.
- **Mode**: `UI` kasir atau admin di browser; `OFF` dikerjakan tanpa internet (DevTools: Network Offline di profil kasir); `2P` butuh dua perangkat (dua profil browser terpisah, K1 dan K2); `API` pemeriksaan lewat respons atau ekspor, bukan layar; `OTO` sudah ada tes otomatis, QA hanya memeriksa sebagian secara acak.
- **Mock**: perangkat keras dan penyedia tidak nyata (lihat `docs/qa/seed-spec.md` bagian 9). Uji printer, laci, dan kamera fisik **di luar lingkup tahap ini** (keputusan user via Keith, 8 Des 2026). Baris yang butuh perangkat nyata ditandai `NYATA` dan dicatat BLOCKED-di-luar-lingkup, bukan gagal.
- Kondisi awal setiap putaran: reset seed, siapkan K1 dan K2 (bagian 2). Angka rupiah mengacu skenario `H1` sampai `H9` di seed-spec bagian 8.
- Bukti minimum per uji: tangkapan layar hasil akhir, atau nilai yang dibaca dari ekspor. Kegagalan: langkah bernomor, hasil yang diharapkan, hasil nyata, kondisi layar (format "Bug Triage").

## 2. Persiapan putaran uji

| Langkah | Hasil |
|---|---|
| P1. Reset seed usaha A, B, C | Tiga usaha uji ada; semua login diambil dari Vault, bukan dari dokumen ini |
| P2. Masuk admin sebagai Rani, buat kode pasang untuk usaha A, outlet KSM | Kode 6 digit tampil dengan masa berlaku |
| P3. Profil browser 1: buka aplikasi kasir, pasang dengan kode | Perangkat jadi K1 di outlet KSM |
| P4. Ulangi P2 dan P3 di profil browser 2 | Perangkat jadi K2 |
| P5. Di tiap perangkat, tunggu sinkron selesai | Status "Tersinkron"; katalog usaha A tampil |

Jika P2 sampai P5 gagal, semua uji kasir BLOCKED. Ini juga bukti uji T4.

## 3. Uji lintas fitur (jalankan di setiap putaran, sebelum uji per fitur)

| ID | Uji | Hasil yang diharapkan |
|---|---|---|
| X1 | Isolasi tenant: masuk sebagai Rani, cari `ZZ-Bocor` di kasir, katalog, pelanggan, riwayat, laporan, ekspor, log audit | Tidak ada hasil dari usaha C di mana pun |
| X2 | Isolasi tenant: masuk sebagai Tono, cari `Es Kopi Susu`, `Bu Rina`, struk O1 | Tidak ada data usaha A atau B; tautan struk A tidak terbuka dari sesi Tono |
| X3 | Bahasa: semua teks yang terlihat dalam Bahasa Indonesia; pesan galat menyebut alasan dan langkah berikutnya | Tidak ada teks Inggris atau kode galat mentah |
| X4 | Tidak ada permintaan jaringan ke domain luar (font, aset) saat memuat kasir | Hanya domain aplikasi |
| X5 | Rahasia: PIN, password, token tidak tampil di layar setelah dibuat, tidak ada di respons API yang dilihat dan tidak di log yang bisa dibuka QA | Tidak ada nilai asli |
| X6 | Izin di server: panggil aksi yang tidak diizinkan peran (mis. kasir memanggil refund tanpa persetujuan) lewat penyuntingan permintaan | Ditolak server dengan galat jelas, bukan hanya disembunyikan di layar |

## 4. Uji per fitur

### CORE-01 · Daftar dan buat usaha (`docs/specs/tenancy.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T1.1 | Profil bersih. Daftar dengan HP `0899 0000 0099` dan password dari Vault. Masukkan OTP mock | Akun dibuat setelah OTP benar; OTP salah ditolak, tiga permintaan OTP per 10 menit dibatasi | Aturan 1 | UI |
| T1.2 | Lanjut: isi nama usaha, pilih jenis, nama outlet pertama. Tidak ada kolom lain wajib | Sampai ke layar kasir dengan katalog kosong dalam satu alur tanpa keluar aplikasi | K1, Aturan 3 | UI |
| T1.3 | Cek peran pembuat di admin | Pembuat berperan `owner` | Aturan 2 | UI |
| T1.4 | Daftar lagi memakai HP `0899 0000 0001` (sudah terdaftar) | Muncul pilihan "Masuk"; tidak ada akun ganda | K2 | UI |
| T1.5 | Masuk sebagai Rani, buka menu akun, pindah usaha A ke B dan kembali | Daftar usaha A dan B tampil; di tiap usaha hanya data usaha itu (produk, pelanggan, laporan). Jangan ada produk A di B | K3 | UI |
| T1.6 | Periksa zona waktu bawaan, ubah ke zona lain, simpan | Bawaan mengikuti perangkat; perubahan tersimpan dan tanggal laporan mengikuti | Aturan 4 | UI |

### CORE-02 · Preset jenis usaha

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T2.1 | Buat usaha baru jenis "Toko retail" (atau buka B). Buka kasir | Kolom cari dan pindai barcode di atas grid produk | K1 | UI |
| T2.2 | Buat usaha baru jenis "Kafe dan restoran" (atau buka A). Simpan tagihan terbuka | Label tagihan "Meja" | K2 | UI |
| T2.3 | Usaha A: catat jumlah produk, jumlah transaksi, pajak. Ganti preset ke "Jasa dan salon" lalu kembali ke "Kafe dan restoran" | Produk, transaksi, dan pajak tidak berubah | K3, Aturan 4 | UI |
| T2.4 | Periksa empat pilihan jenis usaha | Kafe dan restoran, Toko retail, Jasa dan salon, Lainnya | Aturan 1 | UI |

### CORE-03 · Outlet

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T3.1 | Usaha A, tambah outlet baru dengan kode `KSM` (sudah dipakai) | Ditolak: kode harus unik dalam satu usaha | K1 | UI |
| T3.2 | Tambah outlet dengan kode 6 huruf atau 1 huruf | Ditolak: kode 2 sampai 5 huruf | Aturan 1 | UI |
| T3.3 | Setelah satu transaksi di K1, lihat nomor struk | Berawalan `KSM-K1-` + tanggal `YYMMDD` + urutan | K1 | UI |
| T3.4 | Usaha B (paket gratis): tambah outlet kedua | Ditolak dengan penjelasan batas paket | Aturan 2 | UI |
| T3.5 | Arsipkan outlet yang sudah punya transaksi (KSM) lalu coba hapus | Tidak ada tombol hapus; hanya arsip | Aturan 3 | UI |
| T3.6 | Buat outlet uji baru, pasang satu perangkat, arsipkan outlet | Perangkat terlepas; perangkat itu tidak bisa membuat transaksi lagi | K2 | 2P |

### CORE-04 · Pasang perangkat (`docs/specs/devices.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T4.1 | Buat kode pasang, pakai di perangkat baru | Perangkat terikat ke satu outlet, peran `cashier`, kode pendek K1 | Aturan 1-3 | UI |
| T4.2 | Pasang perangkat kedua | Kode pendek K2 unik per outlet | Aturan 3 | UI |
| T4.3 | Pakai kode yang sama dua kali | Ditolak dengan alasan "sudah dipakai" | K1 | UI |
| T4.4 | Buat kode, tunggu lewat 10 menit (atau percepat jam staging), pakai | Ditolak dengan alasan "kedaluwarsa" | K1 | UI |
| T4.5 | Masukkan kode salah 5 kali dari satu alamat dalam 10 menit | Percobaan keenam dibatasi (batas kode pasang) | Aturan batas percobaan | API |
| T4.6 | Setelah dipasang, tutup dan buka aplikasi | Hanya minta PIN staf; tidak meminta login pemilik | Aturan 5 | UI |
| T4.7 | K1: matikan jaringan, buat transaksi. Dari admin cabut K1. Nyalakan jaringan | Transaksi yang belum tersinkron tetap terkirim, lalu K1 terkunci; K1 tidak bisa membuat transaksi baru | K2 | OFF 2P |
| T4.8 | Lihat daftar perangkat di admin | Menampilkan waktu terakhir terlihat dan jumlah data belum tersinkron per perangkat | K3 | UI |
| T4.9 | Cek penyimpanan: token perangkat | Hanya terlihat sekali saat pemasangan, tidak ada di respons daftar perangkat | Invarian 1 | API |

### CORE-05 · Staf, peran, dan PIN (`docs/specs/staff.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T5.1 | Admin A: tambah kasir hanya dengan nama, peran, PIN | Berhasil, tanpa kolom email atau password wajib | K1 | UI |
| T5.2 | Tambah staf kedua dengan PIN sama dengan staf lain di usaha A | Ditolak: PIN harus unik dalam usaha | K2 | UI |
| T5.3 | Tambah staf peran `manager` atau `supervisor` dengan PIN 4 digit; lalu kasir dengan 4 dan 6 digit | 4 digit ditolak untuk tiga peran itu; kasir boleh 4 sampai 6 | Aturan 3 | UI |
| T5.4 | Setelah PIN dibuat: lihat layar, respons API, dan log yang bisa diakses | PIN tidak tampil, tidak tercatat di log, tidak dikirim bentuk asli setelah dibuat | K3 | API |
| T5.5 | K1 (online): masukkan PIN Dewi salah 5 kali berturut-turut | Dewi terkunci 5 menit di K1; K2 tidak terkunci | Aturan 5 | UI |
| T5.6 | Ulangi T5.5 dengan jaringan mati | Kunci 5 menit tetap berlaku | K4 | OFF |
| T5.7 | Setelah kunci lewat, masukkan PIN benar | Berhasil masuk | Aturan 5 | UI |
| T5.8 | Nonaktifkan Eko saat K1 online; coba PIN Eko di K1 | Langsung ditolak | Aturan 6 | UI |
| T5.9 | Nonaktifkan Eko; K2 dalam keadaan offline; coba PIN Eko di K2; lalu online | Masih bisa masuk saat offline sampai tersinkron, lalu ditolak | Aturan 6 | OFF 2P |
| T5.10 | Pakai Fitri (nonaktif) dengan PIN-nya di K1 | Ditolak | Aturan 6 | UI |
| T5.11 | Usaha B (paket gratis, dua pengguna aktif penuh): tambah staf ketiga | Ditolak dengan penjelasan batas paket | Aturan 7 | UI |
| T5.12 | Ubah izin satu kasir (tambah `report.view`, kurangi `cash.pay_in`) | Berlaku di perangkat setelah sinkron; manajer tidak bisa memberi izin yang tidak ia miliki dan tidak bisa mengubah pemilik | Aturan 2 | 2P |

### CORE-06 · Ganti kasir dengan PIN

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T6.1 | Masuk sebagai Dewi di K1; lihat layar kasir | Nama kasir aktif selalu tampil | Aturan 1 | UI |
| T6.2 | Isi keranjang 2 item sebagai Dewi. Ketuk nama kasir, masukkan PIN Eko | Ganti kasir dengan paling banyak dua ketukan ditambah PIN; keranjang tetap ada, tercatat atas nama Dewi (pembuat) | K1, Aturan 2 | UI |
| T6.3 | Selesaikan keranjang T6.2 sebagai Eko, lalu transaksi baru | Transaksi baru atas nama Eko; transaksi lama tetap Dewi di riwayat | K2 | UI |
| T6.4 | Ulangi T6.2 dengan jaringan mati | Berfungsi | K3 | OFF |
| T6.5 | Diamkan perangkat 10 menit (atau ubah batas ke 1 menit di pengaturan lalu tunggu) | Terkunci otomatis dan minta PIN; keranjang tetap | Aturan 3 | UI |
| T6.6 | Buka shift sebagai Dewi, ganti ke Eko | Shift tetap terbuka | Aturan 4 | UI |

### CORE-07 · Persetujuan supervisor

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T7.1 | Dewi (kasir) memicu aksi tanpa izin (mis. refund atau batal pesanan) | Muncul permintaan "PIN supervisor", bukan penolakan | Aturan 1 | UI |
| T7.2 | Masukkan PIN Sari | Aksi jalan sekali; aksi kedua meminta persetujuan lagi | Aturan 2 | UI |
| T7.3 | Masukkan PIN Dewi sendiri sebagai penyetuju | Ditolak (pelaku tanpa izin tidak boleh menyetujui dirinya) | K1 | UI |
| T7.4 | Masuk sebagai Sari (punya izin) dan lakukan aksi yang sama sendiri | Tidak diminta persetujuan | K1 | UI |
| T7.5 | Setelah T7.2 lihat laporan batal dan refund | Menampilkan pelaku dan penyetuju | K2, Aturan 3 | UI |
| T7.6 | Uji tujuh aksi bawaan: diskon manual di atas batas, batal item tercetak, batal pesanan, refund, buka laci tanpa transaksi, kas keluar, kasbon melewati batas | Semua meminta persetujuan untuk kasir | Aturan 4 | UI |
| T7.7 | Ulangi T7.2 dengan jaringan mati | Berfungsi; setelah sinkron `approved_by` terisi di riwayat | K3 | OFF |
| T7.8 | Token persetujuan: tunggu lebih dari 60 detik setelah PIN supervisor lalu lanjutkan aksi | Persetujuan kedaluwarsa, diminta ulang | Aturan 5 auth | UI |

### CORE-08 · Katalog (`docs/specs/catalog.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T8.1 | Admin A: buat produk hanya dengan nama dan harga | Tersimpan; SKU otomatis; langsung muncul di K1 setelah sinkron | K1, Aturan 1 | 2P |
| T8.2 | Ubah harga P2 dari 18.000 ke 19.000 setelah ada transaksi P2 (O2) | Transaksi O2 tetap 18.000 di riwayat dan struk | K2 | UI |
| T8.3 | Arsipkan P11 (sudah terjual) | Hilang dari K1; tetap ada di laporan periode lama; tidak ada tombol hapus | K3, Aturan 6 | UI |
| T8.4 | Buat produk dengan SKU `SKU-AIR600` | Peringatan SKU sudah dipakai sebelum disimpan | K4 | UI |
| T8.5 | Produk tanpa varian: periksa di kasir | Satu varian bawaan tidak ditampilkan | Aturan 2 | UI |
| T8.6 | Buat produk dengan dua varian dengan harga jual dan modal berbeda | Harga dan modal per varian tersimpan | Aturan 3 | UI |
| T8.7 | Buat produk jasa; matikan pelacakan stok di satu produk barang | Jasa tidak dilacak; pelacakan bisa dimatikan | Aturan 4 | UI |
| T8.8 | Tandai produk bebas pajak, jual | Tidak dikenai pajak (lihat T13.5) | Aturan 5 | UI |
| T8.9 | Matikan jaringan di K1, buka admin ubah katalog | Perubahan katalog butuh online: pesan jelas, tidak hilang diam-diam | Aturan 7 | OFF |
| T8.10 | Kasir Dewi mencoba membuka pengelolaan katalog | Tidak tersedia; server menolak panggilan langsung | Izin `catalog.manage` | API |

### CORE-09 · Opsi tambahan (modifier)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T9.1 | K1: ketuk P1 lalu coba masukkan ke keranjang tanpa memilih Ukuran dan Level gula | Tidak bisa masuk keranjang sampai grup wajib dipilih | K1, Aturan 1 | UI |
| T9.2 | Pilih topping ketiga (batas maksimal 2) | Ditolak atau pilihan ketiga tidak bisa dipilih | Aturan 1 | UI |
| T9.3 | 2 gelas P1 Large, Normal, Boba | Baris = (22.000 + 4.000 + 5.000) × 2 = 62.000, dikurangi diskon baris jika ada | K2 | UI |
| T9.4 | Selesaikan T9.3, buka struk dan riwayat | Opsi tampil di struk dan riwayat | K3 | UI |
| T9.5 | Ubah harga opsi Boba di admin setelah T9.3; buka riwayat T9.3 | Nama dan harga opsi di baris lama tidak berubah | Aturan 4 | UI |
| T9.6 | Pasang grup Level gula ke produk lain (P5) | Berfungsi; satu grup di banyak produk | Aturan 3 | UI |

### CORE-10 · Impor produk dari Excel

Berkas uji disiapkan QA (fiktif) dan disimpan di Vault atau di lampiran issue, bukan di repo jika berisi data bisnis. Templat diunduh dari admin.

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T10.1 | Unduh templat; periksa kolom | nama, varian, harga jual, harga modal, kategori, SKU, barcode, stok awal, lacak stok | Aturan 2 | UI |
| T10.2 | Impor .xlsx 1.000 baris valid, ukur waktu | Selesai kurang dari 30 detik | K1 | UI |
| T10.3 | Impor .csv dengan beberapa baris salah (harga huruf, nama kosong, SKU ganda di berkas) | Laporan menyebut nomor baris, kolom, dan alasan | K2 | UI |
| T10.4 | Dari T10.3 pilih "impor yang valid saja" | Baris benar masuk; baris salah tidak; tanpa pilihan itu tidak ada yang masuk | Aturan 3 | UI |
| T10.5 | Impor berkas yang sama dua kali (SKU terisi) | Tidak ada produk ganda | K3 | UI |
| T10.6 | Impor berkas 5.001 baris | Ditolak dengan penjelasan batas 5.000 | Aturan 4 | UI |
| T10.7 | Setelah impor, K1 sinkron | Produk impor muncul di kasir | Aturan 7 katalog | 2P |

### CORE-11 · Keranjang dan transaksi (`docs/specs/sales.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T11.1 | K1: ketuk P2, Bayar, Uang pas | Selesai dalam tiga ketukan | K1 | UI |
| T11.2 | Ketuk P2 dua kali | Jumlah menjadi 2 | Aturan 2 | UI |
| T11.3 | Skenario H6: 0,350 kg P9 | Jumlah desimal tiga angka; baris 56.000 | Aturan 2 | UI |
| T11.4 | Isi catatan baris P4 "es terpisah" | Catatan tersimpan dan tampil di riwayat | Aturan 3 | UI |
| T11.5 | Isi keranjang 2 item, tutup paksa tab/aplikasi, buka lagi | Keranjang kembali | K2, Aturan 4 | UI |
| T11.6 | Buat transaksi di K1 dan K2 pada hari yang sama, termasuk saat offline | Nomor struk berbeda; format `KSM-K1-YYMMDD-0001` dst.; urutan reset tiap hari per perangkat | K3, Aturan 5 | OFF 2P |
| T11.7 | Pilih tipe pesanan di tempat, bawa pulang, antar; di usaha retail matikan tipe pesanan | Tipe dicatat; bisa dimatikan | Aturan 6 | UI |
| T11.8 | Cari produk lewat kolom cari dan pilih kategori; pindai barcode `8990000000017` dengan pemasukan teks (pemindai eksternal meniru papan ketik) | Produk tepat muncul; kamera fisik NYATA di luar lingkup | Aturan 1 | UI |

### CORE-12 · Diskon

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T12.1 | Skenario H5 (P5 + P6, diskon pesanan 10%) | Diskon dibagi 2.000 dan 3.000 per baris (lihat detail baris) | K1 | UI |
| T12.2 | Diskon baris persen dan nominal | Kedua bentuk jalan; hasil sesuai data-model | Aturan 1 | UI |
| T12.3 | Kasir (batas 0%) memberi diskon | Memicu persetujuan (T7) dan wajib alasan | Aturan 3, 4 | UI |
| T12.4 | Diskon nominal melebihi nilai baris | Total baris tidak negatif (dibatasi ke nilai baris) | Aturan 5 | UI |
| T12.5 | Selesaikan T12.3 lalu buka laporan diskon | Menampilkan pelaku, penyetuju, dan alasan | K2 | UI |
| T12.6 | Supervisor memberi 15% (di bawah batas 20%) dan 25% (di atas) | 15% langsung; 25% minta persetujuan peran yang lebih tinggi | Aturan 3 | UI |

### CORE-13 · Pajak, biaya layanan, dan pembulatan

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T13.1 | Skenario H1 | Subtotal 72.000, pajak 7.920, total **79.920** | K1 | UI |
| T13.2 | Skenario H2 (atur layanan 5%, pajak mencakup layanan, pembulatan Rp100 terdekat, diskon 10%) | Diskon 7.200, layanan 3.240, pajak 7.484, pembulatan −24, total **75.500** | K1 | UI |
| T13.3 | Skenario H3 (mode sudah termasuk pajak) | Total 22.000; pajak di dalamnya 2.180 | K1 | UI |
| T13.4 | Buka struk H2 | Urutan: subtotal, diskon, biaya layanan, pajak, pembulatan, total. Pembulatan sebagai baris terpisah | K2, Aturan 4 | UI |
| T13.5 | Skenario H4 dalam mode belum dan sudah termasuk pajak | P7 bebas pajak di kedua mode; H4 belum termasuk = 29.420 | K3 | UI |
| T13.6 | Layanan: bawa pulang dengan layanan dimatikan untuk tipe itu | Layanan 0 untuk bawa pulang, 5% untuk di tempat | Aturan 2 | UI |
| T13.7 | Pembulatan ke bawah, ke atas, terdekat dengan satuan 100, 500, 1.000 | Selisih tercatat sebagai baris; hasil sesuai data-model | Aturan 4 | UI |
| T13.8 | Buat pesanan terbuka, ubah tarif pajak di pengaturan, lanjutkan pesanan lama | Pesanan lama memakai tarif saat dibuat | Aturan 6 | UI |
| T13.9 | Bandingkan angka layar dengan respons server (ekspor transaksi) untuk H1 sampai H4 | Sama persis | K1 | API OTO |
| T13.10 | Hanya pemilik mengubah pajak dan layanan; kasir, supervisor, dan manajer tidak | `settings.manage` hanya pemilik; server menolak lainnya | Izin | API |

### CORE-14 · Tagihan terbuka

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T14.1 | K1: isi 2 item, Simpan dengan label "Meja 7" | Label bebas diterima | Aturan 1 | UI |
| T14.2 | K2 online: lihat daftar tagihan terbuka | "Meja 7" muncul dalam 5 detik | K1, Aturan 2 | 2P |
| T14.3 | K2 tambah item ke "Meja 7" | Item masuk; K1 melihatnya | Aturan 3 | 2P |
| T14.4 | K1 membuka "Meja 7"; K2 lihat | Ditandai "sedang dibuka di K1"; K2 bisa menambah item tapi tidak bisa membayar | Aturan 5 | 2P |
| T14.5 | K1 diam 2 menit tanpa aktivitas | K2 boleh membayar | Aturan 5 | 2P |
| T14.6 | Matikan jaringan di K1 dan K2; tambahkan item berbeda ke tagihan yang sama; nyalakan | Tagihan berisi semua item dari kedua perangkat | K2, Aturan 4 | OFF 2P |
| T14.7 | K1 dan K2 menekan Bayar untuk tagihan yang sama hampir bersamaan, termasuk satu dari offline | Hanya satu pembayaran lunas; tidak ada pembayaran ganda; satu perangkat diberi tahu | K3 | OFF 2P |
| T14.8 | Tutup paksa K1 saat membuka tagihan | Tagihan tidak terkunci selamanya (lepas atau habis 2 menit) | Aturan 5 | 2P |

### CORE-15 · Split bill

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T15.1 | Pesanan 1× P1, 1× P4, 1× P5; split per item ke tiga pesanan | Tiga pesanan anak, masing-masing nomor struk sendiri, merujuk induk | Aturan 2 | UI |
| T15.2 | Jumlahkan total anak | Sama dengan total induk | K1 | UI |
| T15.3 | Bayar semua anak; buka laporan penjualan | Tidak dihitung ganda dengan induk | K2 | UI |
| T15.4 | Skenario H9: H4 dibagi rata 3 orang | 9.806, 9.806, 9.808; satu pesanan dengan tiga pembayaran | Aturan 3, 4 | UI |
| T15.5 | Nominal bebas: bayar 10.000 lalu sisanya | Dua pembayaran pada satu pesanan; tidak memecah pesanan | Aturan 3 | UI |
| T15.6 | Pesanan sudah dibayar sebagian lalu coba split per item | Ditolak | Aturan 5 | UI |

### CORE-16 · Pembayaran tunai (`docs/specs/payments.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T16.1 | H1, layar bayar tunai | Ada "Uang pas" dan tiga pecahan terdekat di atas total (mis. 80.000, 90.000, 100.000) | Aturan 1 | UI |
| T16.2 | H1, numpad 100.000 | Kembalian 20.080 (skenario H7) | K2, Aturan 2 | UI |
| T16.3 | Masukkan 50.000 untuk total 79.920 sebagai pembayaran tunai penuh | Tidak bisa diselesaikan; boleh jadi bagian pembayaran campuran | K1 | UI |
| T16.4 | Bayar tunai tanpa shift terbuka | Diminta membuka shift lebih dulu | Aturan 3 | UI |
| T16.5 | Bayar tunai, buka laporan shift | Penjualan tunai bersih (79.920) masuk kas seharusnya | K2 | UI |
| T16.6 | Laci terhubung | `NYATA`: tidak dapat diuji tanpa laci; cek hanya bahwa perintah buka laci dikirim ke mock | Aturan 4 | Mock |

### CORE-17 · QRIS dinamis

Penyedia = mock. QA memicu kondisi lewat sakelar staging.

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T17.1 | Pilih QRIS pada H1 | Kode QR tampil dengan nominal 79.920 | Aturan 1 | UI |
| T17.2 | Konfirmasi lewat mock (notifikasi masuk) | Status berubah otomatis menjadi lunas | Aturan 2 | UI |
| T17.3 | Tahan notifikasi; tunggu | Perangkat menanyakan status setiap 3 detik; lunas saat notifikasi tiba | Aturan 2 | UI |
| T17.4 | Biarkan tagihan kedaluwarsa (bawaan mock 15 menit; percepat lewat pengaturan staging) | Status kedaluwarsa; kasir bisa membuat ulang | Aturan 3 | UI |
| T17.5 | Batalkan tagihan yang belum dibayar | Tagihan batal | Aturan 4 | UI |
| T17.6 | K1 offline, buka layar bayar | Tombol QRIS nonaktif dengan "Butuh internet" | Aturan 5 | OFF |
| T17.7 | Kirim notifikasi mock yang sama dua kali | Hanya satu pembayaran | K1 | API |
| T17.8 | Kirim notifikasi dengan tanda tangan salah | Ditolak dan dicatat | K2 | API |
| T17.9 | Batalkan tagihan lalu kirim notifikasi bayar | Tercatat sebagai pembayaran yatim; muncul di daftar rekonsiliasi admin dalam 1 menit | K3, Aturan 6 | API UI |
| T17.10 | Notifikasi dengan nominal berbeda dari tagihan | Tidak melunasi pesanan; muncul di rekonsiliasi | Aturan 6, test strategy | API |

### CORE-18 · Metode manual

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T18.1 | Bayar H1 dengan Kartu (EDC), isi nomor referensi | Tercatat; referensi opsional | Aturan 1, 2 | UI |
| T18.2 | Bayar Transfer tanpa referensi | Berhasil | Aturan 2 | UI |
| T18.3 | Pemilik menambah metode manual "OVO manual" | Muncul di layar bayar | Aturan 1 | UI |
| T18.4 | Matikan "Kartu (EDC)" di pengaturan; buka layar bayar dan transaksi lama | Tidak muncul di layar bayar; transaksi lama tetap menampilkannya | K1 | UI |
| T18.5 | Bayar dengan Kartu lalu lihat kas seharusnya di shift | Tidak berubah akibat pembayaran manual | Aturan 3 | UI |

### CORE-19 · Pembayaran campuran

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T19.1 | Pesanan 79.920: tunai 20.000 + QRIS 59.920 | Lunas | K1 | UI |
| T19.2 | Tunai 20.000, QRIS dibuat gagal oleh sakelar mock | Pembayaran tunai tetap tercatat; sisa 59.920 ditampilkan | K2 | UI |
| T19.3 | Bayar kelebihan non-tunai (kartu 100.000 untuk 79.920) | Ditolak; kelebihan hanya boleh tunai sebagai kembalian | Aturan 2 | UI |
| T19.4 | Refund pesanan hasil T19.1 | Bisa direfund, diarahkan ke metode tertentu | K3, Aturan 3 | UI |
| T19.5 | Status lunas hanya jika pembayaran berhasil ≥ total | Selama sisa > 0 status belum lunas | Aturan 2 | UI |

### CORE-20 · Kasbon (`docs/specs/customers.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T20.1 | Pilih Kasbon tanpa pelanggan | Ditolak: wajib pelanggan dan jatuh tempo | Aturan 1 | UI |
| T20.2 | Kasbon H1 untuk Mbak Lia, jatuh tempo H+7 | Pesanan lunas dari sisi penjualan; piutang tercatat | Aturan 2 | UI |
| T20.3 | Pelunasan sebagian 40.000 tunai | Masuk shift terbuka; sisa 39.920; struk pelunasan menampilkan sisa | K2, Aturan 3 | UI |
| T20.4 | Pelunasan sisa dengan Transfer | Kasbon lunas | Aturan 3 | UI |
| T20.5 | Kasbon baru untuk Pak Anton hingga melewati batas 100.000 | Meminta persetujuan supervisor | Aturan 4 | UI |
| T20.6 | Buka beranda pemilik | Kasbon jatuh tempo (Pak Anton) tampil | Aturan 5 | UI |
| T20.7 | Coba hapus kasbon; hapusbukukan oleh manajer dan oleh pemilik | Tidak ada hapus; hapus buku hanya pemilik dengan alasan | Aturan 6 | UI |
| T20.8 | Laporan kasbon | Per pelanggan: total, dibayar, sisa, jatuh tempo, hari terlambat (angka seed bagian 7.1) | K1 | UI |
| T20.9 | Pelunasan saat offline | Tercatat dan tersinkron tanpa duplikasi | K3 | OFF |

### CORE-21 · Struk cetak (`docs/specs/receipts.md`)

Printer fisik `NYATA` di luar lingkup; uji memakai printer mock dan pratinjau.

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T21.1 | Pengaturan struk: ubah logo, alamat, nama kasir, catatan kaki, kode QR struk digital | Pratinjau berubah langsung | K1 | UI |
| T21.2 | Struk H2 pada pratinjau | Memuat nama usaha dan outlet, alamat, nomor struk, tanggal dan jam, kasir, baris dengan opsi, subtotal, diskon, layanan, pajak, pembulatan, total, pembayaran, kembalian, catatan kaki | Aturan 2 | UI |
| T21.3 | Cetak ke printer mock yang dimatikan (sakelar) | Pesan "Struk belum tercetak" dengan tombol Ulangi; transaksi tetap tersimpan | K2, Aturan 5 | UI |
| T21.4 | Nyalakan printer mock, tekan Ulangi | Struk masuk antrean dan tercetak ke mock | Aturan 5 | UI |
| T21.5 | Nyalakan dan matikan "cetak otomatis" | Mengikuti pengaturan | Aturan 4 | UI |
| T21.6 | Lebar 58 mm dan 80 mm pada pratinjau/mock | Tata letak masuk lebar | Aturan 1 | Mock |
| T21.7 | Cetak fisik, kualitas tulisan, pemotong, laci terhubung | `NYATA`: BLOCKED di luar lingkup | Aturan 1 | NYATA |

### CORE-22 · Struk digital lewat WhatsApp

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T22.1 | Pesanan lunas: tekan "Kirim ke WhatsApp" | Membuka tautan `wa.me` dengan nomor dan teks berisi tautan struk; tidak ada panggilan API berbayar | Aturan 2 | UI |
| T22.2 | Buka tautan struk tanpa login | Hanya baca; token acak (ubah satu karakter token menghasilkan 404); nomor HP pelanggan tidak tampil | Aturan 1, 4 | UI |
| T22.3 | Ketik nomor pelanggan baru, jangan pilih "Simpan sebagai pelanggan" | Nomor tidak tersimpan di daftar pelanggan | Aturan 3 | UI |
| T22.4 | Pilih "Simpan sebagai pelanggan" | Pelanggan tersimpan dengan pengingat persetujuan lisan | Aturan 3 | UI |
| T22.5 | K1 offline: buat pesanan lunas, buka tautan struk di perangkat lain sebelum sinkron | Halaman menampilkan pesan jelas "belum tersinkron"; setelah online struk terbuka | K2 | OFF 2P |
| T22.6 | Buka tautan struk seed O8a (lunas 12 bulan kurang 1 hari lalu) dan O8b (lunas 12 bulan lebih 1 hari lalu), lihat seed-spec | O8a tetap terbuka; O8b menampilkan "Struk sudah kedaluwarsa" (keputusan #62 butir 5, `docs/specs/receipts.md`) | K1 | API |

### CORE-23 · Batal (void)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T23.1 | Hapus item dari keranjang yang belum disimpan | Langsung hilang tanpa alasan atau persetujuan | Aturan 1 | UI |
| T23.2 | Item di tagihan terbuka yang sudah tersimpan: batalkan | Wajib alasan dan izin `order.line.void` (persetujuan untuk kasir) | Aturan 2 | UI |
| T23.3 | Batalkan seluruh pesanan belum dibayar | Wajib alasan dan izin `order.void` | Aturan 3 | UI |
| T23.4 | Buka pesanan lunas | Tidak ada tombol batal; hanya refund | K2, Aturan 4 | UI |
| T23.5 | Setelah T23.3 buka laporan batal dan riwayat | Status `voided`; tidak ada yang terhapus; laporan menampilkan item, nilai, pelaku, penyetuju, alasan | K1, Aturan 5 | UI |
| T23.6 | Tagihan terbuka berisi P7 dibatalkan sebelum lunas. Bandingkan dengan pesanan P7 lunas yang direfund (T24.7) | Pesanan yang tak pernah lunas tidak mengubah stok; pembatalan tidak meninggalkan gerakan stok yatim | Aturan 6 | UI |

### CORE-24 · Refund

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T24.1 | Skenario H8: H1 dibayar tunai; refund 1× P1 | Refund 24.420; sisa 55.500; status `partially_refunded` | K1 | UI |
| T24.2 | Refund sisa sampai penuh | Status `refunded`; jumlah refund tidak melebihi dibayar dikurangi refund sebelumnya | K1, Aturan 7 | UI |
| T24.3 | Refund lebih dari yang bisa dikembalikan | Ditolak | Aturan 7 | UI |
| T24.4 | Kasir melakukan refund | Memerlukan izin `order.refund` dan alasan dari daftar; "lainnya" wajib keterangan | Aturan 2 | UI |
| T24.5 | Refund pesanan campuran T19.1: bawaan proporsional ke metode asal; ubah ke tunai | Berhasil dua cara | Aturan 3, 8 | UI |
| T24.6 | Refund pesanan QRIS | Dicatat sebagai pengembalian manual (tunai atau transfer), terlihat jelas di layar | Aturan 4 | UI |
| T24.7 | Refund P7 dengan "kembalikan ke stok" menyala lalu mati | Menyala: stok bertambah. Mati: stok tidak berubah | Aturan 5 | UI |
| T24.8 | Refund tunai pesanan kemarin saat shift hari ini terbuka | Kas seharusnya shift hari ini berkurang, bukan shift asal | Aturan 6 | UI |
| T24.9 | Refund pesanan kemarin; laporan penjualan kemarin dan hari ini | Penjualan bersih berkurang pada tanggal refund, tidak pada tanggal pesanan | K2 | UI |
| T24.10 | Refund tunai dengan jaringan mati | Berhasil dan tersinkron; QRIS saat offline tidak tersedia | K3 | OFF |
| T24.11 | Refund akhir pada baris mengambil sisa agar tidak ada selisih Rp1 | Jumlah semua refund baris sama dengan nilai baris | Data-model 4.3 | UI |
| T24.12 | Pembulatan hanya dikembalikan pada refund penuh | Pada refund sebagian pembulatan tidak dikembalikan | Data-model 4.3 | UI |

### CORE-25 · Shift dan laci kas (`docs/specs/cash.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T25.1 | Buka shift di K1 dengan kas awal 200.000 | Shift tercatat atas nama pembuka | Aturan 3, 4 | UI |
| T25.2 | Buka shift kedua untuk laci yang sama | Ditolak | K1, Aturan 2 | UI |
| T25.3 | K1 offline buka shift; K1 online di profil lain mencoba buka shift untuk laci sama; sinkron | Tidak ada dua shift terbuka | K1 | OFF 2P |
| T25.4 | Dewi dan Eko bergantian bertransaksi dalam satu shift | Setiap transaksi atas nama kasirnya | Aturan 4 | UI |
| T25.5 | Skenario shift terpadu (seed-spec bagian 8); tutup shift oleh Rani | Kas seharusnya **315.500** dengan rincian per komponen | K2, Aturan 5 | UI |
| T25.6 | Matikan kewajiban shift di pengaturan; jual tunai | Penjualan tunai tercatat tanpa rekonsiliasi | Aturan 6 | UI |

### CORE-26 · Kas masuk dan keluar

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T26.1 | Catat kas masuk 50.000 kategori dan catatan | Tercatat; kasir boleh (`cash.pay_in`) | Aturan 1 | UI |
| T26.2 | Kasir catat kas keluar 30.000 "beli es batu" | Meminta persetujuan supervisor; dengan persetujuan berhasil | Aturan 2 | UI |
| T26.3 | Buka laci tanpa transaksi oleh kasir lalu oleh supervisor | Kasir butuh persetujuan; tercatat | Aturan 3 | UI |
| T26.4 | Setelah T26.3 buka log audit | Ada entri buka laci dengan pelaku dan waktu | K1 | UI |

### CORE-27 · Tutup kasir buta

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T27.1 | Tutup shift sebagai Dewi (tanpa `shift.view_expected`): masukkan uang fisik per pecahan lalu total | Tidak ada angka sistem atau selisih sebelum maupun sesudah menutup | K1, Aturan 1, 2 | UI |
| T27.2 | Selisih lebih besar dari Rp5.000 | Kasir wajib menulis catatan; selisih lebih kecil tidak wajib | Aturan 3 | UI |
| T27.3 | Rani dan Budi (punya izin) membuka laporan shift T27.1 | Melihat kas seharusnya, dihitung, dan selisih | K2 | UI |
| T27.4 | Sari (supervisor, tanpa izin) membuka laporan shift | Tidak melihat angka sistem | K1, Izin | UI |
| T27.5 | Beranda pemilik di HP | Menampilkan selisih shift terakhir | K2 | UI |
| T27.6 | Rekap shift dicetak (mock) dan dikirim ke pemilik | Rekap terbentuk | Aturan 4 | Mock |
| T27.7 | Periksa respons API untuk Dewi | Angka kas seharusnya tidak dikirim ke kasir tanpa izin | K1 | API |

### CORE-28 · Stok dasar (`docs/specs/stock.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T28.1 | Jual 2× P7 lunas; buka riwayat stok P7 | Gerakan −2 dengan pelaku dan rujukan pesanan; stok 45 (dari 47) | K1, Aturan 1, 5 | UI |
| T28.2 | Pesanan belum lunas P7 | Stok belum berkurang sampai lunas | Aturan 2 | UI |
| T28.3 | Jual P8 sampai stok minus (jual 5 saat stok 3) | Penjualan tidak diblokir; stok −2 ditandai; muncul di beranda pemilik | Aturan 3 | UI |
| T28.4 | Atur batas minimum; turunkan stok di bawahnya | Peringatan stok menipis muncul (P8 sudah di bawah 5 sejak seed) | Aturan 4 | UI |
| T28.5 | Refund dengan "kembalikan ke stok" | Gerakan tambah dengan rujukan refund | Aturan 2 | UI |
| T28.6 | Dua perangkat offline menjual P7 (K1 3, K2 4); sinkron | Stok akhir = awal − 7; tanpa duplikasi | K2 | OFF 2P |

### CORE-29 · Penyesuaian dan stock opname

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T29.1 | Penyesuaian tambah dan kurang dengan alasan barang masuk, rusak, hilang, koreksi | Gerakan tercatat dengan alasan dan pelaku | Aturan 1 | UI |
| T29.2 | Mulai opname P7; saat opname berjalan jual 2; masukkan jumlah fisik | Gerakan selisih dengan alasan `opname`, satu per varian; penjualan setelah waktu mulai tidak dihitung dalam selisih | K1, Aturan 2 | UI |
| T29.3 | Kasir mencoba penyesuaian | Tidak diizinkan (`stock.adjust`); server menolak | Izin | API |

### CORE-30 · Pelanggan

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T30.1 | Tambah pelanggan hanya nama | Berhasil; HP dan catatan opsional | Aturan 1 | UI |
| T30.2 | Tambah pelanggan dengan HP `0899 0000 0011` (milik Bu Rina) | Ditolak: HP unik per usaha | Aturan 1 | UI |
| T30.3 | Dari layar kasir: pilih dan buat pelanggan baru | Bisa tanpa meninggalkan layar kasir | Aturan 2 | UI |
| T30.4 | Buka Bu Rina | Riwayat belanja dan kasbon tampil | Aturan 3 | UI |
| T30.5 | Simpan HP pelanggan | Pengingat persetujuan lisan tampil | Aturan 4 | UI |
| T30.6 | Impor 5.000 pelanggan (data uji besar bila seeder menyediakan), cari sebagian nama atau nomor | Hasil dalam 300 ms (ukur dari respons) | K1 | API OTO |

### CORE-31 · Lima laporan standar (`docs/specs/reports.md`)

Rentang: H-6 sampai H-1 pada data seed (angka di seed-spec bagian 7.1).

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T31.1 | Ringkasan penjualan | 6 transaksi, subtotal 306.000, pajak 33.110, total 339.110, laba kotor 163.500 | K1 | UI |
| T31.2 | Penjualan per produk | P1 3 pcs, P4 2 pcs, P6 2 pcs, dst. (seed-spec) | K1 | UI |
| T31.3 | Per metode bayar | Tunai 109.920, Transfer 42.180, QRIS 33.860, Kartu 55.470, Kasbon 97.680 | K1 | UI |
| T31.4 | Shift dan kasir | Setelah skenario shift terpadu: kas seharusnya, dihitung, selisih; per kasir transaksi, nilai, batal, refund | K1 | UI |
| T31.5 | Kasbon | Bu Rina sisa 66.600; Pak Anton sisa 31.080, terlambat | K1 | UI |
| T31.6 | Silang laporan | Jumlah per metode = total ringkasan; jumlah per produk = subtotal | K1 | UI |
| T31.7 | Ekspor tiap laporan ke .xlsx dan .csv, bandingkan dengan layar | Sama | Aturan 3 | API |
| T31.8 | Setelah refund (T24.9) ubah rentang | Refund dihitung pada tanggal refund | Aturan 2 | UI |
| T31.9 | Ubah zona waktu usaha lalu pilih rentang | Batas hari mengikuti zona waktu usaha | Aturan 1 | UI |
| T31.10 | Dewi (kasir) dan Sari (supervisor) membuka laporan | Kasir tidak; supervisor hanya shift sendiri; laba hanya dengan `report.view_profit` | Izin | UI |

### CORE-32 · Ringkasan di HP pemilik

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T32.1 | Rani buka ringkasan di layar sempit (emulasi HP) | Penjualan bersih hari ini dan perbandingan dengan hari yang sama minggu lalu, jumlah transaksi, rata-rata, laba kotor, produk terlaris, stok menipis, kasbon jatuh tempo, selisih kas shift terakhir | Aturan 1 | UI |
| T32.2 | Lihat keterangan waktu sinkron terakhir tiap perangkat | Tampil per perangkat | Aturan 2 | UI |
| T32.3 | Hentikan sinkron K2 selama lebih dari 15 menit | Peringatan "angka mungkin belum lengkap" | K1 | OFF |
| T32.4 | Buat transaksi baru, muat ulang ringkasan | Angka mengikuti dalam waktu dekat | Aturan 2 | UI |

### CORE-33 · Offline (`docs/specs/sync.md`)

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T33.1 | Matikan jaringan; lakukan penjualan, kasbon, refund, ganti kasir | Semua fitur kasir jalan, kecuali QRIS, struk digital tersinkron, perubahan katalog | Aturan 1 | OFF |
| T33.2 | Periksa indikator status | Tersinkron, Menunggu sinkron (n), atau Offline selalu terlihat dan benar | Aturan 2 | OFF |
| T33.3 | Dengan antrean belum terkirim, coba keluar akun dan cabut perangkat dari admin | Aplikasi menolak keluar dengan penjelasan; pencabutan menunggu sinkron | Aturan 3 | OFF |
| T33.4 | Simulasi satu hari: 500 transaksi offline (skrip seeder/harness bila ada; QA memeriksa hasil), nyalakan jaringan | Semua tersinkron tanpa kehilangan atau duplikasi; hitung jumlah dan total cocok dengan sumber | K1 | OFF API |
| T33.5 | Matikan paksa tab di tengah pembayaran (di tiap titik: setelah ketuk Bayar, setelah tunai dicatat, sebelum selesai) | Data lokal tidak rusak; pesanan bisa dilanjutkan | K2 | OFF |
| T33.6 | Jaringan lambat (3G terkendali di DevTools) dengan 50 transaksi | Sinkron selesai tanpa galat | K1 | OFF |
| T33.7 | Hapus data situs di browser (localStorage dan IndexedDB ikut hilang) saat ada antrean | Pengguna diberi tahu data tertunda hilang, bukan diam. Celah diketahui: deteksi #63 memakai penanda di localStorage, jadi perangkat bisa tampak baru; tandai bila gagal dan catat ke #12 | Catatan #12 | OFF |
| T33.7b | Hapus hanya database (DevTools > Application > IndexedDB > Delete database) saat ada antrean | Pengguna diberi pesan "data hilang" dan diminta bootstrap ulang (mitigasi #63) | Catatan #12 | OFF |
| T33.8 | Ubah jam perangkat mundur/maju besar lalu transaksi | Tidak ada nomor struk ganda dan urutan sinkron benar | K1 | OFF |

### CORE-34 · Riwayat transaksi dan cetak ulang

Spek saat ini hanya memuat aturan bisnis. Uji di bawah ditetapkan sebagai kriteria terima resmi (keputusan #62, lihat bagian 6).

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T34.1 | Riwayat K1: cari dengan nomor struk, nama pelanggan, dan nominal | Hasil tepat; hanya transaksi outlet itu | Aturan 1 | UI |
| T34.2 | Buka detail O1 (atau H1 baru) | Menampilkan baris, pembayaran, refund, pelaku, penyetuju | Aturan 2 | UI |
| T34.3 | Cetak ulang struk | Ditandai "SALINAN" | Aturan 3 | Mock |
| T34.4 | Riwayat saat offline | Transaksi lokal tetap bisa dicari | Usulan | OFF |

### CORE-35 · Log audit (`docs/specs/platform.md`)

Uji di bawah ditetapkan sebagai kriteria terima resmi (keputusan #62, lihat bagian 6).

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T35.1 | Lakukan masing-masing: masuk dan keluar admin, ubah PIN, ubah izin, ubah harga, batal, refund, diskon dengan persetujuan, buka laci, kas keluar, ubah pajak, pasang dan cabut perangkat | Setiap aksi muncul di log dengan pelaku, penyetuju (jika ada), waktu | Aturan 1 | UI |
| T35.2 | Cari tombol atau panggilan untuk mengubah atau menghapus entri | Tidak ada; panggilan API langsung ditolak | Aturan 2 | API |
| T35.3 | Pemilik dan manajer menyaring log berdasarkan jenis dan pelaku; kasir dan supervisor mencoba membukanya | Pemilik dan manajer bisa (`audit.view`); lainnya tidak | Aturan 3 | UI |
| T35.4 | Pastikan entri tidak memuat PIN atau password | Tidak ada nilai rahasia | Invarian staff | API |

### CORE-36 · Ekspor data

| ID | Langkah | Hasil yang diharapkan | Kriteria | Mode |
|---|---|---|---|---|
| T36.1 | Rani memulai ekspor seluruh data usaha A | Diproses di belakang; pemberitahuan saat siap | Aturan 2 | UI |
| T36.2 | Unduh dan buka zip | .csv untuk produk, pelanggan, transaksi, stok; jumlah baris cocok dengan layar (mis. semua pesanan seed O1–O8b ditambah transaksi yang dibuat pada putaran uji ini) | Aturan 1 | API |
| T36.3 | Periksa isi ekspor | Tidak berisi data usaha C (`ZZ-Bocor`), tidak berisi hash PIN atau password | X1, X5 | API |
| T36.4 | Budi (manajer) dan kasir mencoba ekspor | Hanya pemilik (`data.export`); server menolak lainnya | Izin | API |
| T36.5 | Sesi admin lebih dari 15 menit lalu ekspor | Meminta password ulang (aksi sensitif) | Auth bagian 2 | UI |

## 5. Sistem modul dan modul contoh `insights.daily_tally` (lingkup I10)

Rincian modul belum ada di `docs/specs/`. Daftar ini mengikuti `docs/architecture/module-system.md` dan scope; kriteria final menyusul saat Dimas dan Sekar membuka PR modul.

| ID | Langkah | Hasil yang diharapkan | Mode |
|---|---|---|---|
| M1 | Usaha A: modul mati. Buka beranda pemilik | Tidak ada kartu `insights.daily_tally`; kasir inti tidak berubah dan tidak memuat kode modul | UI |
| M2 | Pemilik menyalakan modul (masa coba) | Status `trial` atau `active`, kejadian `module.enabled`; perangkat menerima setelah sinkron | UI 2P |
| M3 | Manajer atau kasir mencoba menyalakan | Tidak diizinkan (`module.manage` hanya pemilik); server menolak | API |
| M4 | Dengan modul aktif jual satu pesanan lunas (H1) | Kartu di beranda pemilik naik sesuai `order.paid` | UI |
| M5 | Batalkan satu pesanan belum bayar yang pernah tersimpan | Kartu bereaksi pada `order.voided` | UI |
| M6 | Refund sebagian | Kartu bereaksi pada `refund.created` | UI |
| M7 | Kirim kejadian yang sama dua kali (ulang dari antrean) | Angka kartu tidak berlipat (pelanggan idempoten) | API |
| M8 | Buat kegagalan di modul (sakelar staging) lalu bayar pesanan | Transaksi inti tetap berhasil; kegagalan modul tidak membatalkannya | API |
| M9 | Matikan modul, lalu nyalakan lagi | Slot hilang saat mati; data modul tidak hilang saat nyala lagi | UI |
| M10 | Usaha B dan C dengan modul mati; transaksi di A | Tabel modul punya isolasi: B dan C tidak melihat angka A; kartu tidak tampil | API |
| M11 | Jalankan seluruh daftar T11 sampai T24 ringkas (satu putaran H1, H2, H8) dengan modul aktif | Hasil kasir inti identik dengan modul mati | UI |

## 6. Celah yang ditemukan di spek

Semua sudah diputuskan Arka dan disetujui user via Keith (8 Des 2026) di issue #62. Penulisan ke spek oleh Nadia; uji di atas sudah mengikuti keputusan ini.

| # | Celah | Keputusan (#62) | Pengaruh ke uji |
|---|---|---|---|
| 1 | CORE-34/35/36 tanpa kriteria terima | Uji T34, T35, T36 menjadi kriteria resmi | Kolom kriteria T34 sampai T36 berlaku penuh setelah spek diperbarui |
| 2 | Batas diskon peran selain kasir | Supervisor 20%, manajer 50%, pemilik 100%, bisa diatur pemilik | T12.6 |
| 3 | Pembagian rata | Dibulatkan ke bawah per bagian, sisa ke bagian terakhir | T15.4 (H9) |
| 4 | Basis laba kotor | Subtotal setelah diskon, sebelum pajak dan biaya layanan, dikurangi modal | T31.1 (seed-spec bagian 7.1) |
| 5 | Struk digital 12 bulan | Tautan berlaku 12 bulan; diuji dengan dua struk batas | T22.6 (seed O8a, O8b) |
| 6 | Nilai `[N]` | Kunci otomatis 10 menit, masa berlaku QRIS mock 15 menit, keduanya bisa diatur | T6.5, T17.4 |

Status: menunggu PR spek Nadia (#62). Setelah masuk, baris uji yang menyebut "usulan" dibersihkan.

## 7. Rangkuman cakupan

Setiap CORE punya minimal satu uji di bagian 4. Kriteria terima per fitur dan uji penutupnya:

| Fitur | Kriteria | Uji | Fitur | Kriteria | Uji |
|---|---|---|---|---|---|
| CORE-01 | 3 | T1.2, T1.4, T1.5 | CORE-19 | 3 | T19.1, T19.2, T19.4 |
| CORE-02 | 3 | T2.1, T2.2, T2.3 | CORE-20 | 3 | T20.8, T20.3, T20.9 |
| CORE-03 | 2 | T3.3 (T3.1), T3.6 | CORE-21 | 2 | T21.1, T21.3 |
| CORE-04 | 3 | T4.3-4.4, T4.7, T4.8 | CORE-22 | 2 | T22.6, T22.5 |
| CORE-05 | 4 | T5.1, T5.2, T5.4, T5.6 | CORE-23 | 2 | T23.5, T23.4 |
| CORE-06 | 3 | T6.2, T6.3, T6.4 | CORE-24 | 3 | T24.1, T24.9, T24.10 |
| CORE-07 | 3 | T7.3-7.4, T7.5, T7.7 | CORE-25 | 2 | T25.2-25.3, T25.5 |
| CORE-08 | 4 | T8.1, T8.2, T8.3, T8.4 | CORE-26 | 1 | T26.4 |
| CORE-09 | 3 | T9.1, T9.3, T9.4 | CORE-27 | 2 | T27.1, T27.3 |
| CORE-10 | 3 | T10.2, T10.3, T10.5 | CORE-28 | 2 | T28.1, T28.6 |
| CORE-11 | 3 | T11.1, T11.5, T11.6 | CORE-29 | 1 | T29.2 |
| CORE-12 | 2 | T12.1, T12.5 | CORE-30 | 1 | T30.6 |
| CORE-13 | 3 | T13.1-13.3, T13.4, T13.5 | CORE-31 | 1 | T31.1-31.6 |
| CORE-14 | 3 | T14.2, T14.6, T14.7 | CORE-32 | 1 | T32.3 |
| CORE-15 | 2 | T15.2, T15.3 | CORE-33 | 2 | T33.4, T33.5 |
| CORE-16 | 2 | T16.3, T16.2 | CORE-34 | usulan | T34.1-34.4 |
| CORE-17 | 3 | T17.7, T17.8, T17.9 | CORE-35 | usulan | T35.1-35.4 |
| CORE-18 | 1 | T18.4 | CORE-36 | usulan | T36.1-36.4 |
