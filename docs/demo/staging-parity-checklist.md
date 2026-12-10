# Daftar uji paritas di staging (untuk penguji non-teknis)

Status: draf untuk PAR-26. Cakupan: PAR-01 sampai PAR-23 beserta butir kecil. Disusun dari spec yang berubah sejak paritas gelombang 1 dan dari `docs/product/research/gap-analysis-2026-12.md`. Kolom "Setara KasirPintar?" menunjuk ID kemampuan di analisis itu (mis. P6 = foto barang). "Lebih baik" berarti kita sengaja melampaui, "Beda" berarti sengaja berbeda.

Ini lingkungan uji (staging), bukan toko sungguhan. Semua data, penyedia pembayaran, kurir, akuntansi, dan pembaca faktur adalah **tiruan**. Alamat layar dan cara masuk dasar: lihat `docs/demo/kasir-staging.md`. Cara menjalankan alur kasir harian: `docs/demo/operasional-tablet.md`.

## Aturan

1. **Tidak ada kata sandi atau PIN di berkas ini.** Akun contoh ada di Vault tim. Jangan menuliskannya di chat, tangkapan layar, atau laporan bug.
2. Usaha di bawah ini adalah usaha demo hasil seed (PAR-25). Bila nama usaha di staging berbeda, pakai yang paling mirip dan catat di laporan.
3. Beberapa fitur adalah **modul** yang mati bawaan. Bila menu tidak muncul, buka Admin, Modul, nyalakan modulnya. Bila sudah menyala dan menu tetap tidak ada, itu bug.
4. Uji di dua tempat bila diminta: **Admin** (peramban Chrome komputer), **Kasir** (tablet atau Chrome Android, profil bersih), dan **Halaman publik** (peramban HP tanpa masuk akun).
5. Setiap fitur punya "Bug bila". Hal di luar daftar yang janggal tetap dilaporkan.

## Akun dan usaha (nama peran saja)

| Sebutan di berkas ini | Dipakai untuk |
|---|---|
| Akun pemilik demo | Admin, semua halaman pengaturan, laporan |
| Akun manajer demo | Mengecek hak akses (hanya bila disebut) |
| Akun kasir demo | Kasir tablet (masuk dengan PIN dari Vault) |
| Usaha kafe demo | Persona kafe/restoran ("Kopi Senja Demo" atau setara) |
| Usaha toko demo | Persona toko ritel |
| Usaha warung demo | Persona warung sederhana (semua modul mati) |
| Usaha multi-outlet demo | Persona multi-outlet (dua outlet atau lebih) |

## Batas yang sudah diketahui (jangan dilaporkan sebagai bug, tetapi cek bahwa perilakunya sesuai)

| Batas | Perilaku yang benar | Di bagian |
|---|---|---|
| Label barcode Code 128 | Harus terbaca pemindai sungguhan atau kamera HP; ini satu-satunya cara memastikan | 15 |
| Penyedia QRIS tiruan | Tidak ada uang nyata. Pembayaran hanya lunas lewat tombol simulasi | 11, 18 |
| Pembulatan toko online | Total tagihan kasir bisa selisih dari total pesanan bila pembulatan menyala dan ongkir bukan kelipatan | 18 |
| IMEI lewat kamera asli | Pemindaian kamera hanya teruji di perangkat sungguhan, bukan di simulasi | 20 |
| Paket (bundel) di kasir | Kasir tidak menampilkan isi paket atau sisa isi; stok isi turun setelah pesanan lunas sampai server | 17 |
| Pesanan lunas QR (bayar sekarang) | Baru sampai ke kasir setelah ada yang membuka halaman status atau Admin, Pesan QR | 11 |
| Kurir dan ongkir | Tiruan, tarif contoh, bukan tarif kurir sungguhan | 18 |
| Akuntansi (Jurnal.id) dan faktur AI | Penyedia tiruan; hasil faktur tetap dari nama berkas | 21, 22 |
| Absensi | Lokasi hanya penanda; tanpa foto; satu radius untuk seluruh usaha | 14 |
| Komisi | Hanya kasir penutup; bukan pembayaran komisi | 9 |
| Tidak ada hapus transaksi | Koreksi lewat batal atau refund; ini disengaja | semua |
| Tarif pajak, biaya kartu, kurir | Tidak ada nilai bawaan; yang tampil diisi pemilik atau contoh berlabel "contoh" | 16, 23 |

---

# A. Persona: pemilik warung sederhana (kasir inti, tanpa modul)

Masuk sebagai akun pemilik demo, usaha warung demo, kecuali disebut lain.

## 1. Foto produk, logo, pemakaian penyimpanan (PAR-01)

- **Di mana**: Admin, Produk (sheet produk) dan Pengaturan, Struk; Kasir (tile produk); Halaman publik (struk digital).
- **Setara KasirPintar?** Ya: P6 foto barang, B6 dan G9 penyimpanan, G2 logo. Kita tanpa kuota berbayar.
- **Langkah**
  1. Admin, Produk, buka satu produk, unggah foto JPEG kecil. Simpan.
  2. Pengaturan, Struk, unggah logo usaha (PNG). Simpan.
  3. Buka halaman pemakaian penyimpanan, catat angkanya.
  4. Di tablet kasir, tunggu sinkron, lihat tile produk tadi.
  5. Jual satu barang, buka struk digital dari tautan struk.
  6. Coba unggah berkas bukan gambar (mis. PDF atau .txt) sebagai foto produk.
- **Hasil**: foto muncul di tile kasir setelah sinkron; logo tampil di struk digital dan pratinjau cetak; pemakaian bertambah setelah unggah; berkas bukan gambar atau terlalu besar ditolak dengan pesan jelas.
- **Bug bila**: foto tidak muncul setelah sinkron; berkas bukan gambar diterima; pesan galat teknis mentah; pemakaian tidak berubah; usaha lain bisa membuka berkas Anda (uji dengan akun usaha lain bila ada).

## 2. Diskon siap pakai (PAR-02)

- **Di mana**: Admin, Pengaturan, tab Diskon; Kasir, dialog diskon.
- **Setara KasirPintar?** Ya: X1 master diskon.
- **Langkah**
  1. Admin: buat diskon "Member 10%" (persen) dan satu diskon rupiah.
  2. Kasir: isi keranjang, buka dialog diskon, pilih "Member 10%".
  3. Coba diskon yang melebihi batas peran kasir.
  4. Selesaikan penjualan, lihat laporan diskon (alasan tercatat sebagai "preset: Member 10%").
- **Hasil**: dua ketukan dari dialog diskon sampai terpasang; di atas batas peran meminta PIN supervisor; alasan di laporan benar.
- **Bug bila**: diskon salah hitung (cek dengan kalkulator); batas peran bisa dilewati tanpa PIN; diskon yang diarsipkan masih muncul di kasir.

## 3. Keuangan sederhana, Laba Rugi, nilai persediaan (PAR-03)

- **Di mana**: Admin, Keuangan; Admin, Laporan, Laba Rugi dan Nilai Stok.
- **Setara KasirPintar?** Ya: T6 keuangan, L1 dan L2 laba rugi, L10 modal.
- **Langkah**
  1. Catat satu pengeluaran (kategori Listrik dan air) dan satu pemasukan lain.
  2. Batalkan satu catatan dengan alasan; pastikan ada catatan pembalik, bukan hilang.
  3. Buka Laba Rugi bulan berjalan; hitung manual: laba bersih = laba kotor - pengeluaran lain + pemasukan lain.
  4. Buka Nilai Stok: jumlah saldo x modal; cari varian "Tanpa modal".
- **Hasil**: angka cocok hitungan manual; catatan tidak bisa dihapus atau diubah, hanya dibalik; varian tanpa modal diberi penanda.
- **Bug bila**: ada tombol hapus catatan; Laba Rugi tidak berubah setelah catatan baru; nilai persediaan tidak sama dengan saldo x modal.

## 4. Pelanggan: impor, ekspor, laporan (PAR-04)

- **Di mana**: Admin, Pelanggan, Impor; Admin, Laporan, Pelanggan.
- **Setara KasirPintar?** Ya: S5 impor dan ekspor pelanggan, S6 laporan pelanggan.
- **Langkah**
  1. Impor `docs/demo/pelanggan-impor.csv` (atau `.xlsx`). Impor ulang berkas yang sama.
  2. Ekspor daftar pelanggan.
  3. Buka laporan pelanggan; cocokkan jumlah transaksi satu pelanggan dengan riwayat belanjanya.
  4. Cek pelanggan yang punya kasbon: saldo kasbon tidak berubah setelah impor.
- **Hasil**: baris sah masuk, baris salah ditandai per baris; impor ulang tidak membuat ganda; laporan cocok riwayat.
- **Bug bila**: pelanggan ganda setelah impor ulang; kasbon berubah; satu baris salah menggagalkan seluruh impor tanpa penjelasan.

## 5. Produk: ekspor, edit massal, aksi massal, impor stok (PAR-05)

- **Di mana**: Admin, Produk, Massal; Admin, Stok, Impor.
- **Setara KasirPintar?** Ya: P3 ekspor dan impor edit, P5 bulk, S1 impor stok.
- **Langkah**
  1. Ekspor produk ke Excel. Impor `docs/demo/produk-ekspor-diedit.csv` lewat "Impor hasil edit".
  2. Pilih beberapa produk, ubah kategori dan harga sekaligus, arsipkan satu.
  3. Impor berkas stok contoh (satu baris jumlah fisik, satu baris selisih).
  4. Lihat riwayat stok dan log audit.
- **Hasil**: tidak ada produk ganda; satu harga naik, satu diarsipkan, satu min stok berubah; tidak ada yang terhapus; impor stok menghasilkan gerakan dengan rujukan impor; aksi massal tercatat di audit.
- **Bug bila**: produk terhapus; produk ganda; gerakan stok tanpa rujukan; aksi massal tidak ada di audit.

## 19. Akun, profil toko, struk lanjutan, bunyi QRIS (PAR-19)

- **Di mana**: Admin, Profil; Pengaturan, Usaha dan Struk (panel Lanjutan); Kasir.
- **Setara KasirPintar?** Ya: G1 ganti password, G2 profil toko, G11 opsi struk, I3 bunyi QRIS.
- **Langkah**
  1. Profil: ubah nama; ganti password (data masuk dari Vault; jangan tuliskan di laporan); pastikan sesi di perangkat lain keluar.
  2. Pengaturan, Struk: panel Lanjutan tertutup bawaannya; buka, nyalakan total kuantitas, awalan nomor struk, tanda tangan kasbon.
  3. Jual (satu penjualan kasbon), cetak atau lihat struk digital.
  4. Di kasir, bayar QRIS tiruan (lihat bagian 11 untuk simulasi) dan dengarkan bunyi.
- **Hasil**: password lama salah ditolak; opsi lanjutan tercermin di struk cetak dan digital; panel Lanjutan tertutup bawaan; tablet berbunyi saat QRIS lunas (bunyi bisa dimatikan di pengaturan perangkat).
- **Bug bila**: sesi lain tetap aktif setelah ganti password; opsi menyala tapi struk tidak berubah; tidak ada bunyi padahal pengaturan hidup; kata sandi tampil di layar atau tautan.

## 23a. Butir kecil: laporan "sebelum piutang dibayar" (D2)

- **Di mana**: Admin, beranda atau Laporan, ringkasan penjualan (pilihan dasar kas atau akrual).
- **Setara KasirPintar?** Ya: D2.
- **Langkah**: bandingkan angka dasar akrual dengan dasar kas pada hari yang ada penjualan kasbon.
- **Hasil**: dasar kas hanya menghitung pembayaran selain kasbon pada hari bayar ditambah pelunasan; akrual sama seperti sebelumnya.
- **Bug bila**: dua dasar menampilkan angka sama padahal ada kasbon; dasar akrual berubah dari sebelumnya.

## 23b. Butir kecil: kartu member QR (S8)

- **Di mana**: Admin, Pelanggan (cetak kartu); Kasir (pindai kamera).
- **Setara KasirPintar?** Ya: S8.
- **Langkah**: cetak kartu satu pelanggan, di kasir pindai QR-nya dengan kamera tablet. Ganti token lalu pindai kartu lama.
- **Hasil**: pelanggan terpilih di keranjang; QR berisi kode acak, bukan nomor HP; kartu lama tidak berlaku setelah token diganti.
- **Bug bila**: QR memuat nomor HP; kartu lama masih berfungsi; kamera tablet tidak bisa membaca QR layar cetak yang jelas (catat jenis perangkat).

## 23c. Butir kecil: struktur bundel langganan (B4)

- **Di mana**: Admin, Langganan.
- **Setara KasirPintar?** Sebagian: B4 (angka kosong sampai harga diputuskan).
- **Langkah**: buka halaman Langganan.
- **Hasil**: bila belum ada bundel, bagian bundel tidak tampil.
- **Bug bila**: ada angka diskon atau harga yang tampil tanpa Anda mengisinya.

---

# B. Persona: kafe / restoran

Usaha kafe demo. Modul yang dipakai: `fnb.qr_order`, `loyalty.promo`, `staff.commission`, `staff.attendance`, `inventory.purchasing`, `finance.accounting`, `retail.bundles`.

## 9. Komisi staf (PAR-09)

- **Di mana**: Admin, Komisi.
- **Setara KasirPintar?** Ya: M8 dan L20 komisi staf.
- **Langkah**: lihat grup "Kasir" dan "Barista", aturan kategori Minuman 5% dan satu produk 0%. Buka laporan komisi per staf per periode; cocokkan satu staf: penjualan bersih x persen.
- **Hasil**: komisi cocok hitungan; refund tampil sebagai baris negatif pada hari refund; produk 0% tidak berkomisi.
- **Bug bila**: angka tidak cocok; refund tidak mengurangi; penjualan sebelum staf masuk grup dihitung belakangan (itu batas yang benar: tidak dihitung).
- **Batas**: hanya kasir penutup, bukan pembayaran komisi, refund sebagian bisa selisih Rp1.

## 10. Penilaian toko dan kritik saran dari struk (PAR-10)

- **Di mana**: Halaman publik (tautan struk di HP); Admin, Lainnya, Ulasan pembeli.
- **Setara KasirPintar?** Ya: L18 penilaian toko.
- **Langkah**
  1. Admin, Ulasan pembeli: pastikan saklar menyala.
  2. Jual barang, buka tautan struk di HP, beri bintang 4 dengan teks pendek dan nama panggilan, kirim.
  3. Coba menilai lagi dari tautan yang sama.
  4. Admin: lihat rata-rata dan sebaran bintang, saring bintang, sembunyikan satu ulasan dengan alasan.
  5. Matikan saklar, buka struk baru.
- **Hasil**: ulasan tampil dan rata-rata benar; tidak bisa dua kali; ulasan disembunyikan keluar dari rata-rata tapi tidak hilang; saklar mati = struk tidak menampilkan blok nilai; halaman mengingatkan tidak menulis nomor HP.
- **Bug bila**: ulasan bisa dua kali; ada tombol hapus; nomor HP atau data pembeli tampil di daftar admin.

## 11. QR Order lanjutan (PAR-11)

- **Di mana**: Admin, Pesan QR; Halaman publik (buka QR meja di HP); Kasir.
- **Setara KasirPintar?** Ya: G5 buku menu dan G6 masa aktif, bayar nanti atau sekarang, menu per kategori.
- **Langkah**
  1. Admin, Pesan QR: lihat meja ber-QR, satu QR kedaluwarsa, satu produk bertanda "Habis".
  2. Buka QR yang kedaluwarsa di HP: tidak boleh bisa memesan.
  3. Buka QR sehat: produk habis tidak boleh bisa dipesan; pilih kategori menu; pesan dengan mode **bayar nanti**; di kasir pesanan muncul sebagai tagihan baru.
  4. Atur mode **bayar sekarang** (butuh penyedia QRIS tiruan menyala). Pesan, lalu tekan tombol **simulasi bayar** di halaman pesanan (hanya ada di staging). Buka Admin, Pesan QR (ini yang membuat pesanan lunas sampai ke kasir). Cek di kasir.
  5. Ganti token QR sebuah meja, lalu muat ulang halaman yang masih terbuka.
- **Hasil**: QR kedaluwarsa menolak; bayar nanti menampilkan subtotal saja (pajak dan layanan dihitung kasir); bayar sekarang menampilkan total yang dibekukan, lunas setelah simulasi, dan kasir menerima pesanan lunas; token lama menampilkan "QR tidak dikenal".
- **Batas yang dicek**: (a) pesanan lunas baru sampai ke kasir setelah halaman status atau Admin Pesan QR dibuka; (b) bila pengaturan pajak diubah antara kirim dan bayar, layar bayar menampilkan "kurang" atau "melebihi" dan kasir menyelesaikan manual; (c) tombol simulasi tidak ada bila penyedia bukan tiruan; (d) pesanan basi lebih dari 2 jam disembunyikan dari kasir, bukan dihapus.
- **Bug bila**: QR kedaluwarsa tetap menerima pesanan; produk "Habis" bisa dipesan; setelah simulasi bayar status tidak berubah padahal Admin Pesan QR sudah dibuka; uang tercatat dua kali.

## 12. Loyalti lanjutan (PAR-12)

- **Di mana**: Admin, Loyalti; Kasir (pilih pelanggan, tukar poin); Admin, Laporan, Poin.
- **Setara KasirPintar?** Ya: M4 poin per barang, M6 tukar jadi barang, M7 reset poin, S7 impor poin, L8 laporan poin.
- **Langkah**
  1. Jual 1 kopi untuk pelanggan berpoin; cek poin bertambah menurut aturan kategori "Kopi" (2 poin per satuan) dan aturan produk (1 poin per kelipatan Rp5.000).
  2. Tukar 50 poin jadi "Kopi gratis" untuk pelanggan bersaldo 120 poin.
  3. Refund penjualan itu; cek poin hadiah kembali.
  4. Impor koreksi saldo dengan alasan "saldo awal dari buku lama"; impor ulang tidak boleh mengubah.
  5. Reset poin satu pelanggan; cek riwayat tidak hilang.
- **Hasil**: poin benar; hadiah satu satuan per baris; reset menambah baris koreksi, tidak menghapus; pelanggan nonaktif tidak bisa menukar.
- **Batas yang dicek**: hadiah tidak ditawarkan selama varian yang sama sudah ada di keranjang (tombol menolak dengan pesan); satu diskon pesanan per pesanan (promo cakupan pesanan dan tukar poin tidak bersama); poin dihitung dari total bayar.
- **Bug bila**: poin salah hitung; reset menghapus riwayat; refund tidak menarik poin; impor ulang mengubah saldo.

## 13. Pembelian lanjutan (PAR-13)

- **Di mana**: Admin, Pembelian (Supplier, Retur, Hutang, Laporan).
- **Setara KasirPintar?** Ya: T4 retur pembelian, X5 HPP rata-rata, S13 impor ekspor supplier, L7 laporan pembelian.
- **Langkah**
  1. Pembelian demo: kopi diterima tiga kali @5.000, @6.000, @7.000 (10, 10, 20). Cek harga pokok metode rata-rata.
  2. Retur 5 pcs @5.000 ke supplier (cara: potong tagihan). Cek stok turun 5 dan hutang turun Rp25.000.
  3. Retur kedua cara nota kredit; pakai nota kredit di Hutang.
  4. Impor dan ekspor supplier; laporan pembelian dibanding daftar.
- **Hasil**: rata-rata benar menurut contoh di spec; retur menurunkan stok dan hutang; laporan cocok daftar.
- **Batas**: FIFO dan LIFO tidak ada (disengaja); tidak ada konversi satuan beli; pembayaran tunai ke supplier tidak masuk kas shift.
- **Bug bila**: stok atau hutang tidak berubah setelah retur; harga retur di atas harga terima tertinggi diterima; terima lebih dari pesanan diterima.

## 14. Absensi lanjutan (PAR-14)

- **Di mana**: Admin, Absensi; Kasir (absen masuk dan pulang).
- **Setara KasirPintar?** Ya: L19, G13 jadwal massal, G14 radius. Selfie sengaja tidak ada (G15).
- **Langkah**
  1. Admin: terapkan jadwal massal ke beberapa staf dalam satu langkah.
  2. Di tablet, absen masuk dari dalam radius dan dari luar radius (atau lihat data kemarin).
  3. Absen pulang lewat jam jadwal; cek lembur di rekap (termasuk shift malam melewati tengah malam).
  4. Outlet tanpa koordinat: tampil "Lokasi tidak diperiksa".
- **Hasil**: di luar radius ditandai (bukan ditolak); lembur muncul di rekap; jadwal massal 10 staf satu langkah.
- **Batas yang dicek**: tidak ada foto; satu radius untuk seluruh usaha; hari libur dan cuti belum ada; menit dipotong ke bawah.
- **Bug bila**: tidak ada tanda di luar radius; lembur salah hitung; koordinat tampil mentah ke kasir lain.

## 16. Pajak ganda, biaya tambahan, laporan pajak dan biaya (PAR-16)

- **Di mana**: Admin, Pengaturan, tab Uang; Admin, Laporan, Pajak dan Biaya; Kasir.
- **Setara KasirPintar?** Ya: X2 banyak pajak, X3 biaya, L13 laporan biaya, L14 laporan pajak, G8 tabel MDR (diisi pemilik).
- **Langkah**
  1. Siapkan dua pajak dan satu biaya sesuai contoh di spec Penjualan CORE-13 (tarif diisi dari spec atau yang diberikan tim; **jangan memakai tarif dari ingatan**).
  2. Jual barang, cocokkan total di kasir, struk digital, dan laporan dengan hitungan manual.
  3. Refund sebagian; cek pajak dan biaya ikut kembali proporsional.
  4. Usaha warung dengan satu pajak: hitungan harus identik dengan sebelumnya.
- **Hasil**: total sama di kasir dan server; refund proporsional; laporan pajak dan biaya cocok.
- **Bug bila**: total kasir berbeda dengan total Admin; usaha satu pajak berubah hasilnya; tarif bawaan muncul tanpa Anda mengisi.

## 17. Paket / bundel (PAR-17)

- **Di mana**: Admin, Paket; Kasir.
- **Setara KasirPintar?** Ya: P12 tipe paket.
- **Langkah**
  1. Lihat tiga paket demo (Paket Hemat Rp25.000, Paket Sarapan Rp18.000, Paket Keluarga Rp60.000) dan sisa komponen terendah.
  2. Catat stok 2 Kopi Susu dan 1 Roti Bakar. Jual 2 Paket Hemat dan bayar. Tunggu sampai server memproses.
  3. Cek stok: Kopi Susu turun 4, Roti Bakar turun 2.
  4. Refund 1 dari 2 paket (dengan stok kembali): stok pulih setengahnya. Refund tanpa stok kembali: stok tidak pulih.
  5. Ubah isi paket; penjualan lama tidak berubah.
- **Hasil**: stok komponen turun dan pulih sesuai; penjualan lama utuh setelah paket diubah.
- **Batas yang dicek**: kasir **tidak** menampilkan isi paket atau sisa terendah, dan struk tidak memuat isi; penjualan offline yang tiba sangat terlambat memakai isi paket saat itu (jangan ubah isi paket sebelum tablet offline sinkron saat menguji); paket tidak bisa bersarang; produk paket tidak melacak stok sendiri.
- **Bug bila**: stok isi tidak turun setelah pesanan lunas; dua kali turun untuk satu penjualan; paket bisa berisi paket.
- **Catatan**: kriteria rencana menyebut "struk menampilkan nama paket dan komponen"; spec v1 mengakui ini belum ada. Catat sebagai "belum", bukan bug baru.

## 21. Sambungan akuntansi eksternal tiruan (PAR-21)

- **Di mana**: Admin, Akuntansi, Integrasi.
- **Setara KasirPintar?** Sebagian: I2 Jurnal.id (di sini penyedia tiruan berlabel "Mode uji").
- **Langkah**: lihat koneksi tiruan "Jurnal tiruan (demo)", pemetaan akun, riwayat dorong. Tekan **simulasi gagal**, lihat jurnal gagal dengan alasan, ulangi, lalu **simulasi sukses**.
- **Hasil**: jurnal harian terdorong sekali; kegagalan tampil dan bisa diulang; kunci uji tidak tampil utuh di layar.
- **Batas**: tidak ada pengulangan otomatis; tidak membaca balik dari penyedia; satu sambungan per usaha.
- **Bug bila**: jurnal yang sama terdorong dua kali; kunci tampil jelas di layar; tidak ada label "tiruan".

## 22. Faktur AI tiruan (PAR-22)

- **Di mana**: Admin, Pembelian, Faktur AI.
- **Setara KasirPintar?** Ya: T5 AI Invoicing (penyedia tiruan).
- **Langkah**
  1. Buka faktur demo berstatus siap; petakan baris ke varian; buat draf pembelian.
  2. Unggah JPEG atau PDF kecil. Unggah berkas bukan gambar/PDF.
  3. Cek stok sebelum dan sesudah membuat draf.
- **Hasil**: draf pembelian bisa disunting; **stok tidak berubah sampai barang diterima manual**; berkas bukan gambar/PDF ditolak.
- **Batas**: isi hasil baca tetap dari nama berkas, bukan membaca isi gambar.
- **Bug bila**: stok berubah sebelum penerimaan; berkas aneh diterima.

---

# C. Persona: toko ritel

Usaha toko demo. Modul: `retail.units`, `retail.price_types`, `retail.imei`, `retail.bundles`, `sales.storefront`.

## 6. Multi satuan, konversi, harga grosir (PAR-06)

- **Di mana**: Admin, Satuan; Kasir.
- **Setara KasirPintar?** Ya: P9 multi satuan.
- **Langkah**
  1. Admin, Satuan: lihat Mie Instan Goreng (pcs Rp3.500, dus = 40 pcs Rp135.000, grosir mulai 12 pcs Rp3.300).
  2. Kasir: ketuk Mie Instan, pilih dus x 2; bayar. Cek stok turun 80 pcs.
  3. Jual 12 pcs: harga Rp3.300 per pcs. Jual 11 pcs: harga normal.
  4. Pindai barcode satuan dus bila ada. Refund 1 dus.
  5. Barang tanpa satuan tambahan: ketukan produk tidak berubah.
  6. Matikan modul: kasir kembali seperti semula.
- **Hasil**: struk memuat "2 dus"; stok dalam satuan dasar; grosir berlaku tepat di batas; baris satuan sama tergabung.
- **Batas**: bagian "Satuan" tidak ada di sheet produk (pakai halaman Satuan); impor produk belum punya kolom satuan; harga tipe pelanggan hanya satuan dasar.
- **Bug bila**: stok salah konversi; grosir tidak berlaku di batas atau berlaku di bawah batas; ada ketukan tambahan pada produk biasa saat modul mati.

## 7. Tipe pelanggan dan harga per tipe (PAR-07)

- **Di mana**: Admin, Tipe Harga; Admin, Pelanggan; Kasir.
- **Setara KasirPintar?** Ya: P8 tipe harga, S9 tipe pelanggan.
- **Langkah**
  1. Lihat tipe Umum, Reseller, Grosir. Pasang pelanggan bertipe Reseller ke keranjang.
  2. Cek harga turun sekitar 10% untuk produk yang diatur; ganti pelanggan ke Umum: harga normal kembali.
  3. Bayar, lalu ganti pelanggan: baris yang sudah dibayar tidak berubah.
- **Hasil**: harga mengikuti tipe; riwayat tidak berubah.
- **Batas**: harga tipe hanya satuan dasar; tidak berlaku untuk toko online; impor pelanggan inti tidak punya kolom tipe.
- **Bug bila**: harga tidak berubah saat pelanggan dipasang; harga lama tersisa setelah ganti pelanggan.

## 8. Laporan tambahan (PAR-08)

- **Di mana**: Admin, Laporan (Kategori, Refund dan Batal, Pengunjung, Poin, Promo).
- **Setara KasirPintar?** Ya: L5 kategori, L11 retur, L16 pengunjung, L8 poin, L17 promosi.
- **Langkah**: buka tiap laporan, ekspor ke Excel/CSV, bandingkan jumlah per kategori dengan total per produk; cek jam tersibuk di laporan pengunjung; lihat alasan dan pelaku refund.
- **Hasil**: jumlah kategori = total produk; jam tersibuk disebut; semua bisa diekspor.
- **Bug bila**: total tidak cocok; ekspor kosong padahal laporan berisi; refund tanpa alasan atau pelaku.

## 15. Label, barcode, pembuat varian (PAR-15)

- **Di mana**: Admin, Produk, Label; sheet produk (varian); Kasir (pindai).
- **Setara KasirPintar?** Ya: P4 ekspor barcode dan Label Maker, P10 varian dua dimensi.
- **Langkah**
  1. Produk tanpa barcode: tekan "Buatkan barcode internal"; hasil EAN-13 berawalan 2.
  2. Label: pilih produk berbarcode EAN-13 (mis. `5901234123457`), EAN-8 (`96385074`), dan Code 128; cetak ke PDF atau kertas.
  3. **Pindai hasil cetak dengan pemindai sungguhan dan dengan kamera kasir di tablet.** Wajib untuk Code 128: layar tablet saja tidak cukup, cetak lalu pindai.
  4. Pembuat varian: Kaos, Warna Merah, Biru, Hijau x Ukuran S, M, L; buat.
- **Hasil**: label terbaca dan hasil pindai sama dengan angka di label; 9 varian bernama "Merah / S" dan seterusnya dalam satu langkah; barcode dengan angka periksa salah ditolak.
- **Batas**: server tidak memaksa keunikan barcode (jarang, dua varian bisa sama; laporkan bila terjadi).
- **Bug bila**: pindaian gagal pada label cetak jelas (catat jenis pemindai, ukuran label, jenis kode); angka hasil pindai berbeda; 9 varian tidak terbentuk.

## 18. Toko online, E-Katalog, kurir tiruan (PAR-18)

- **Di mana**: Admin, Toko Online; Halaman publik (`toko` ber-slug demo di HP); Kasir (tagihan online).
- **Setara KasirPintar?** Ya: G3 toko online, G4 halaman tautan, E1 sampai E4 pesanan dan kurir. Kurir dan ongkir tiruan.
- **Langkah**
  1. Admin: lihat profil toko, 12 produk tayang, tabel ongkir 3 kota, enam status pesanan.
  2. Buka halaman publik di HP tanpa masuk. Produk habis tidak boleh bisa dipesan.
  3. Pesan, pilih **ambil sendiri**, lalu **COD**, lalu **kurir toko** (ongkir kota), lalu **kurir tiruan**.
  4. Bayar QRIS dengan tombol simulasi (khusus staging). Cek pesanan lunas masuk kasir sebagai tagihan.
  5. Admin: konfirmasi, isi resi, tandai dikirim, lihat status kurir tiruan, selesaikan.
  6. Halaman tautan: buka dan cek tautan.
  7. Matikan modul: semua halaman publik dan menu hilang (404).
- **Hasil**: status tidak mundur dan tidak bisa dihapus; stok dan laporan ikut; ongkir tampil terpisah dari barang.
- **Batas yang dicek**:
  - **Pembulatan**: bila pembulatan di kasir menyala dan ongkir bukan kelipatan satuan pembulatan, total tagihan kasir bisa berbeda beberapa rupiah dari total pesanan. Uji dengan ongkir Rp12.000 dan Rp15.000 pada pembulatan hidup; catat selisihnya. Selisih kecil dari pembulatan adalah batas yang diketahui, bukan bug; selisih besar adalah bug.
  - Tarif pajak kasir dipakai saat tagihan dibuka.
  - Tidak ada reservasi stok antara pesan dan konfirmasi.
  - Tidak ada foto produk di halaman publik.
  - Pesanan QRIS lunas masuk kasir lewat kejadian pembayaran; bila tidak muncul, buka daftar pesanan Admin dulu.
  - Kurir bukan nyata.
- **Bug bila**: harga dari halaman publik bisa diubah lewat peramban; produk habis bisa dipesan; nomor HP atau nama pembeli tampil di daftar publik; modul mati tetapi halaman publik masih terbuka.

## 20. IMEI dan nomor seri (PAR-20)

- **Di mana**: Admin, Nomor Seri; Kasir.
- **Setara KasirPintar?** Ya: P11 multi IMEI.
- **Langkah**
  1. Admin: lihat 12 unit (Ponsel Android 128GB, 64GB, Laptop 14"). Terima nomor baru lewat ketik dan tempel kolom.
  2. **Pindai nomor dengan kamera di perangkat sungguhan** (tablet atau HP), bukan emulator.
  3. Kasir: jual ponsel, pilih nomor; satu nomor tidak boleh terjual dua kali. Coba dua tablet offline menjual nomor yang sama, lalu sinkron.
  4. Refund; cek status unit menjadi "returned"; riwayat per nomor menunjukkan terima, jual, refund.
- **Hasil**: nomor kedua ditandai perlu ditinjau; stok varian = jumlah unit tersedia.
- **Batas yang dicek**: tombol Bayar tidak diblokir bila nomor kurang (server menandai `imei_missing`); pilihan nomor hilang bila tablet dimuat ulang sebelum penjualan; unit tidak ikut transfer antar outlet; impor berkas belum ada.
- **Bug bila**: nomor sama terjual dua kali tanpa tanda; kamera tidak membaca IMEI jelas (catat perangkat); IMEI tidak valid diterima.

## 6b. Produk bertahap dan varian (pelengkap ritel)

Gunakan produk varian 3 x 3 dari bagian 15 untuk jual, refund, dan laporan kategori.

---

# D. Persona: multi-outlet

Usaha multi-outlet demo, akun pemilik demo (akun manajer demo hanya melihat outlet yang ditugaskan).

## 23d. Transfer stok langsung (C6)

- **Di mana**: Admin, Stok, Transfer.
- **Setara KasirPintar?** Ya: C6 transfer tanpa konfirmasi (C5 dua langkah juga ada).
- **Langkah**
  1. Buat draf transfer 12 kaleng kopi dari outlet utama ke cabang; tekan "Kirim dan terima otomatis" dan konfirmasi.
  2. Bandingkan dengan transfer dua langkah (kirim lalu terima) yang demo sediakan.
  3. Cek stok kedua outlet dan riwayat gerakan (dua gerakan dan nomor TRF).
  4. Akun manajer yang hanya mengelola satu outlet: coba transfer langsung.
- **Hasil**: stok asal turun dan tujuan naik dalam satu langkah; dokumen TRF tetap ada dengan catatan "Terima otomatis"; manajer satu outlet ditolak.
- **Bug bila**: hanya satu sisi berubah; kirim ulang menggandakan stok; manajer satu outlet berhasil.

## 8b. Perbandingan outlet

- **Di mana**: Admin, Laporan, Outlet; beranda pemilik.
- **Setara KasirPintar?** Ya: C1 dashboard pusat, C4 manajemen barang cabang, C7 laporan transfer.
- **Langkah**: bandingkan penjualan per outlet dengan jumlah transaksi masing-masing; cek harga per outlet.
- **Hasil**: total semua outlet = jumlah tiap outlet.
- **Bug bila**: total tidak cocok; data outlet lain tampil untuk manajer yang tidak ditugaskan.

## Pengecekan lintas persona (semua usaha)

| Cek | Hasil benar |
|---|---|
| Matikan modul lalu buka kasir | Alur kasir tidak berubah satu ketukan pun, menu Admin hilang |
| Pindah usaha di Admin | Data usaha lain tidak terlihat |
| Offline: matikan jaringan tablet, jual, nyalakan | Penjualan tersinkron, tidak ada yang hilang atau ganda |
| Tidak ada tombol hapus transaksi, pembayaran, atau catatan stok | Koreksi hanya lewat batal, refund, atau catatan pembalik |
| Tidak ada kata sandi, PIN, kunci, token di layar | Sembunyi atau tersamar |

---

# Laporan bug

Salin templat ini ke tiket atau pesan. Jangan menyertakan kata sandi, PIN, kunci, token, atau data pribadi pembeli asli.

```
Judul singkat:
Nomor bagian di daftar ini (mis. 11 QR Order):
Persona dan usaha demo:
Layar: Admin / Kasir / Halaman publik
Perangkat dan peramban (mis. Tablet Android 12 Chrome 130):
Akun yang dipakai (sebut peran, bukan nama login):
Waktu kejadian (tanggal dan jam, zona WIB):
Langkah (nomor satu per satu):
1.
2.
3.
Hasil yang diharapkan (dari daftar ini):
Hasil yang terjadi:
Seberapa parah:
  [ ] Uang atau stok salah hitung
  [ ] Data bocor atau terhapus
  [ ] Fitur tidak bisa dipakai
  [ ] Tampilan atau teks janggal
Bisa diulang? (selalu / kadang / sekali)
Apakah termasuk "Batas yang sudah diketahui"? (ya, tidak, tidak yakin)
Bukti: tangkapan layar atau rekaman, nomor struk, nomor pesanan
```

Yang dihitung bug: hasil tidak sesuai "Hasil" di atas, kalimat "Bug bila", uang atau stok salah, data usaha lain terlihat, galat teknis mentah di layar, atau layar membeku. Yang bukan bug: perilaku tertulis di "Batas yang sudah diketahui" (cukup catat bila hasilnya berbeda dari yang tertulis).

Ringkas akhir sesi uji: berapa bagian lulus, berapa gagal, berapa tidak bisa diuji (alasannya).
