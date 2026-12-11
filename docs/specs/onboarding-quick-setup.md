# Spec: Atur cepat toko (onboarding dan setup ulang)

| | |
|---|---|
| Kode | server: `apps/api/internal/core/platform` (status dan progres); klien: `apps/web/src/lib/onboarding/setup` dan rute admin `atur-cepat` |
| Fitur | CORE-37 |
| Rujukan | `docs/specs/tenancy.md` (CORE-01, 02), `docs/architecture/module-system.md`, `docs/specs/billing.md`, `docs/ux/ux-principles.md`, `DESIGN.md`, `docs/design/illustrations.md`, `docs/plans/active/onboarding-quick-setup.md`, `docs/plans/active/parity-kasirpintar.md` (aturan 13) |

Spec adalah kontrak perilaku. Mengubah perilaku fitur ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik yang baru membuat usaha, atau yang kapan saja ingin merapikan tokonya, dibantu memilih jenis toko, cara berjualan, metode bayar, tim, dan modul yang cocok, lalu semuanya dipasang dengan benar tanpa membuka sepuluh halaman pengaturan. Warung selesai dalam kurang dari dua menit dengan hampir semua jawaban bawaan; toko yang kompleks mendapat pertanyaan lebih dalam. Daftar pertanyaan modul dibentuk dari daftar modul, jadi modul baru ikut muncul tanpa mengubah alurnya.

## Invarian

1. **Hanya menyarankan, tidak pernah mencabut.** Menjalankan ulang tidak mematikan modul, tidak mengarsipkan, tidak menghapus, dan tidak menimpa pengaturan yang sudah diisi pemilik. Mematikan modul tetap hanya di `/admin/modul` (`docs/architecture/module-system.md` bagian 4).
2. **Modul mati kecuali dipilih.** Panduan hanya menyalakan modul yang dijawab "Ya" oleh pemilik di kartu modul dan dikonfirmasi di ringkasan. "Dipilih awal" hanya mengisi jawaban awal sebuah kartu; tidak pernah menyalakan apa pun sendiri.
3. **Tidak ada nilai hukum atau tarif dari ingatan.** Pajak, biaya layanan, komisi, MDR, dan biaya apa pun diketik pemilik; bawaannya kosong atau mati (aturan keras 8, `docs/plans/active/parity-kasirpintar.md` aturan 13). Contoh di teks bantuan memakai angka netral seperti 10% atau Rp100 dan tidak pernah menjadi isi kolom.
4. **Tidak ada paket berbayar yang didorong.** Panduan tidak menampilkan harga, perbandingan paket, atau ajakan naik paket. Bila penagihan aktif, kartu hanya menyebut masa coba apa adanya (lihat "Penagihan").
5. **Kasir inti tidak berubah.** Panduan hanya memakai endpoint yang sudah ada (modul, pengaturan, metode bayar, kategori, staf, modul masing-masing). Tidak ada perhitungan uang baru.
6. **Boleh dilewati di setiap langkah, dan tidak menghalangi berjualan.** Tanpa panduan, usaha berjalan seperti sekarang (CORE-01 sampai CORE-02).
7. **Tidak ada rahasia di progres.** PIN, kata sandi, dan nomor rekening tidak pernah masuk ke jawaban yang disimpan.

## Gotcha

- Jenis usaha ada empat (`fnb`, `retail`, `service`, `other`) dan disebut **preset** di server (`docs/specs/tenancy.md`). Panduan menambah **jenis toko** yang lebih rinci (lihat daftar di bawah). Jenis toko selalu menurunkan satu preset; preset tidak bertambah. Menyimpan jenis toko tidak menimpa preset kecuali pemilik mengonfirmasi (preset hanya memengaruhi tampilan awal kasir).
- Daftar "bidang usaha" Kasir Pintar belum tercatat di berkas riset (hanya disebut sebagai kolom di Toko Fisik, `docs/product/research/kasirpintar-backoffice-2026-12.md`). Daftar jenis toko di bawah **usulan kita**, bukan salinan pesaing; belum diverifikasi terhadap aplikasi mereka.
- Tablet kasir tidak menjalankan panduan: panduan ada di admin web (HP, laptop, tablet lewat peramban) dan hanya jalan saat daring. Hasilnya sampai ke tablet lewat sinkron biasa.
- Pengaturan `order_types_enabled` disalin dari preset hanya saat usaha dibuat (`docs/specs/tenancy.md`); panduan mengubahnya lewat `PATCH /v1/settings` (kolomnya ada di OpenAPI) dan hanya bila pemilik memilih jawaban yang menuntutnya.
- Modul yang bergantung pada modul lain (`fnb.qr_order` pada `fnb.tables`) harus dinyalakan berurutan; server menolak urutan terbalik (409 `module_dependency_missing`).
- Menyalakan modul pertama kali memulai masa coba bila penagihan aktif; panduan tidak boleh menyalakan modul "diam-diam" demi memamerkannya.

## Fitur

### CORE-37 · Atur cepat toko

**Tujuan.** Setelah mendaftar, pemilik dituntun beberapa pertanyaan sehari-hari dan tokonya langsung terpasang: jenis tombol kasir, cara jual, metode bayar, kategori awal, dan hanya modul yang memang ia pilih. Pemilik boleh membukanya lagi kapan saja.

#### Titik masuk

| Titik masuk | Kapan | Perilaku |
|---|---|---|
| Setelah daftar | Usaha baru selesai dibuat di `/mulai` | Mengarah ke `/admin/atur-cepat?dari=daftar` (menggantikan langsung ke `/admin`). Langkah pertama sudah terisi dari jenis usaha yang dipilih saat mendaftar |
| Spanduk beranda admin | Status `not_started` atau `in_progress` | "Selesaikan pengaturan toko" dengan tombol "Lanjutkan" (kembali ke langkah terakhir). Tombol "Tutup" mengubah status menjadi `dismissed` dan spanduk hilang |
| Pengaturan, tab Usaha | Kapan saja | Tombol "Atur ulang toko" |
| Halaman Modul | Kapan saja | Tombol "Atur dengan panduan" di kepala halaman |

Hanya pemilik (`settings.manage` dan `module.manage`, `docs/architecture/auth-and-roles.md`) yang melihat titik masuk. Panduan menyembunyikan langkah yang izinnya tidak dimiliki penggunanya.

**Menjalankan ulang aman.** Jawaban awal diturunkan dari keadaan nyata saat itu (modul yang sudah menyala, metode bayar aktif, kategori yang ada), bukan dari jawaban lama. Kartu modul yang sudah menyala menampilkan "Sudah aktif" dengan tautan "Buka" dan tidak punya pilihan "Matikan". Kategori awal yang namanya sudah ada (tanpa beda huruf besar kecil) tidak dibuat lagi. Mengganti jenis toko menampilkan saran baru ("Disarankan untuk jenis ini") dan tidak menghapus apa pun dari jenis sebelumnya.

#### Alur

Setiap langkah satu layar, satu pertanyaan, tombol "Lanjut", "Kembali", dan "Lewati langkah ini". Dari langkah 2 ada juga "Pakai saran dan selesai" yang melompat ke ringkasan dengan jawaban bawaan.

1. **Jenis toko.** "Toko Anda jenis apa?" Kartu bergambar (16 jenis toko, tabel di bawah), jenis yang cocok dengan jenis usaha saat mendaftar tampil dulu; "Jenis lain" membuka sisanya. Memilih jenis dari preset berbeda meminta konfirmasi singkat: "Ini mengubah tampilan awal kasir (label tagihan, pemindai barcode). Produk dan transaksi tidak berubah."
2. **Skala.** "Berapa orang yang bekerja, dan berapa outlet?" Pilihan: "Saya sendiri", "2 sampai 5 orang", "Lebih dari 5 orang"; satu outlet atau lebih dari satu. Jawaban hanya menaikkan kartu terkait (absensi, komisi) dan memunculkan satu catatan netral "Outlet tambahan ditambah di Pengaturan, tab Outlet" bila lebih dari satu. Tidak ada kolom yang membuat outlet di langkah ini.
3. **Cara berjualan.** Pilihan ganda berupa chip, sesuai preset: "Makan di tempat" dan "Bawa pulang" (kafe dan restoran), "Antar sendiri", "Lewat aplikasi ojek online", "Toko online sendiri", "Marketplace", "Grosir atau reseller". Bawaan mengikuti jenis toko (kolom "Cara jual bawaan" di bagian peta). Jawaban memengaruhi `order_types_enabled` dan `service_order_types` serta kartu yang muncul.
4. **Pembayaran.** Daftar metode bayar yang sudah ada (Tunai, Kartu (EDC), Transfer, Kasbon) dengan saklar; panduan **hanya menyalakan**: metode yang sudah aktif tidak pernah dimatikan oleh panduan (sejalan dengan invarian 1), jadi mematikan tetap di Pengaturan, tab Pembayaran. QRIS tidak ada saklar di sini: satu baris info dengan tautan ke layar "Pembayaran digital" (`/admin/pembayaran/digital`, CORE-38) tempat QRIS diaktifkan (dan label mode uji bila penyedia masih tiruan). Pertanyaan pajak: "Apakah struk Anda memungut pajak atau biaya layanan?" bawaan **Tidak**. Bila "Ya": nama pajak, persen pajak, biaya layanan (persen), dan "harga sudah termasuk pajak", semuanya kosong atau mengikuti nilai pengaturan sekarang; langkah tidak bisa dilanjutkan sebelum pemilik mengetik angka sendiri (atau memilih "Atur nanti").
5. **Staf.** "Siapa yang memakai kasir?" "Saya sendiri" atau "Saya dan kasir lain". Untuk yang kedua: tambah sampai tiga kasir (nama dan PIN 4 sampai 6 digit, `docs/specs/staff.md`). Tombol "Tambah" langsung membuat staf lewat endpoint staf yang ada dengan id UUIDv7 dari klien; ini satu-satunya langkah yang menulis segera (supaya PIN tidak pernah mampir di progres). Peran tetap "kasir"; peran lain diatur di Staf.
6. **Kartu modul.** Pertanyaan per modul, dibentuk dari data modul (bagian "Model data"). Paling banyak enam kartu di jalur utama, urut: dipilih awal, lalu ditawarkan menurut bobot. Sisanya di daftar ringkas "Modul lain yang mungkin berguna" (nama, gambar kecil, satu baris, saklar). Setiap kartu: gambar, pertanyaan, satu paragraf penjelasan, pilihan "Ya, nyalakan" atau "Nanti saja" (nanti saja bawaan, kecuali kartu "dipilih awal"), dan, bila modul punya, satu isian kecil (mis. jumlah meja).
7. **Ringkasan.** Daftar apa yang akan dipasang, dikelompokkan: "Pengaturan kasir", "Metode bayar", "Modul", "Data awal" (kategori, meja, kanal). Tiap baris bisa dibatalkan satu per satu. Kategori awal bercentang bawaan dan dapat diubah namanya atau dibuang. Tombol "Terapkan". Menerapkan menunjukkan kemajuan per butir; kegagalan satu butir (mis. 409 `module_payment_required`) tidak menghentikan butir lain dan ditampilkan dengan tombol "Coba lagi".
8. **Selesai.** Daftar langkah berikutnya sesuai yang dipasang: "Tambah produk pertama" (atau impor Excel), "Pasang tablet kasir", "Cetak QR meja" (bila `fnb.qr_order`), "Atur persen komisi" (bila `staff.commission`). Tidak ada ajakan paket.

Jalur cepat (target kurang dari dua menit, enam ketukan): jenis toko, Lanjut di langkah 2 sampai 6 dengan jawaban bawaan, Terapkan. Pada jalur ini tidak ada modul yang menyala kecuali pemilik memilih "Ya" pada kartu yang ia baca.

#### Jenis toko

Kunci disimpan di progres (bukan di `business_settings`, bukan label). Preset yang diturunkan dalam kurung.

| Kunci | Label | Preset |
|---|---|---|
| `warung_makan` | Warung makan atau depot | `fnb` |
| `kafe` | Kafe atau kedai kopi | `fnb` |
| `restoran` | Restoran | `fnb` |
| `jajanan` | Jajanan dan minuman (gerobak, kios) | `fnb` |
| `kue_roti` | Kue dan roti | `fnb` |
| `kelontong` | Toko kelontong atau minimarket | `retail` |
| `grosir` | Grosir | `retail` |
| `fashion` | Pakaian dan aksesori | `retail` |
| `elektronik` | Ponsel dan elektronik | `retail` |
| `kecantikan` | Kosmetik dan perawatan | `retail` |
| `toko_online` | Jualan online | `retail` |
| `salon` | Salon dan barbershop | `service` |
| `laundry` | Laundry | `service` |
| `bengkel` | Bengkel | `service` |
| `jasa_lain` | Jasa lainnya | `service` |
| `lainnya` | Lainnya | `other` |

Layanan khusus jasa (janji temu, nota kerja, harga per kilo) belum ada di inti; panduan tidak menjanjikannya. Pemilik laundry dan bengkel mendapat kasir inti apa adanya (lihat pertanyaan terbuka).

#### Peta jenis toko ke modul

Singkatan modul: tables = `fnb.tables`, kitchen = `fnb.kitchen`, qr = `fnb.qr_order`, recipes = `fnb.recipes`, purchasing = `inventory.purchasing`, accounting = `finance.accounting`, loyalty = `loyalty.promo`, broadcast = `crm.broadcast`, online = `sales.online_orders`, marketplace = `sales.marketplace`, storefront = `sales.storefront`, attendance = `staff.attendance`, commission = `staff.commission`, price_types = `retail.price_types`, units = `retail.units`, imei = `retail.imei`, bundles = `retail.bundles`, tally = `insights.daily_tally`.

Arti kolom. **Dipilih awal**: kartu tampil dengan "Ya" sudah tercentang (tetap harus dikonfirmasi di ringkasan). **Ditawarkan**: kartu tampil dengan "Nanti saja". **Disembunyikan**: tidak tampil di jalur utama; tetap ada di "Modul lain" dan di `/admin/modul`. Syarat "(jika X)": kartu hanya tampil bila jawaban langkah 2 atau 3 cocok; jawaban cocok juga menaikkan kartu yang disembunyikan menjadi ditawarkan (aturan "pemicu"). Kartu paling banyak enam di jalur utama; yang melebihi turun ke "Modul lain".

| Jenis toko | Dipilih awal | Ditawarkan | Disembunyikan | Alasan |
|---|---|---|---|---|
| `warung_makan` | tables (jika makan di tempat) | online (jika ojek online), recipes, purchasing, loyalty, kitchen (jika makan di tempat dan 2 orang atau lebih), attendance (jika tim), storefront (jika toko online) | qr, retail.*, marketplace, commission, accounting, broadcast, tally | Warung paling sederhana: hanya meja bila memang ada tamu duduk; sisanya tawaran |
| `kafe` | tables (jika makan di tempat) | kitchen, qr, recipes (hitung modal per menu), loyalty, online (jika ojek online), attendance, purchasing, broadcast | retail.*, marketplace, commission, accounting, tally | Kafe butuh meja dan sering peduli modal resep; QR dan dapur menambah, bukan wajib |
| `restoran` | tables, kitchen (jika makan di tempat) | qr, recipes, purchasing, accounting, loyalty, attendance, online (jika ojek online), broadcast | retail.*, marketplace, commission, tally | Dapur dan meja hampir pasti perlu; akuntansi dan pembelian untuk usaha yang lebih besar |
| `jajanan` | (tidak ada) | online (jika ojek online), loyalty, bundles (paket hemat), recipes, tables (jika makan di tempat) | kitchen, qr, purchasing, accounting, retail (kecuali bundles), marketplace, commission, tally | Gerobak dan kios: bawa pulang, cepat; tidak ada meja kecuali dijawab ada |
| `kue_roti` | (tidak ada) | bundles (hampers dan paket), recipes, purchasing, storefront (pesan lewat toko online), loyalty, price_types (jika grosir atau reseller), units (jika grosir) | tables, kitchen, qr, imei, marketplace, accounting, tally | Pesanan titip dan hampers umum; resep untuk modal |
| `kelontong` | units (jika grosir atau reseller) | loyalty, purchasing, bundles, price_types, attendance (jika tim), online (jika ojek online) | fnb.*, imei, commission, marketplace, accounting, tally | Barang dijual per pcs dan per dus; satuan hanya bila memang ada penjualan grosir |
| `grosir` | units, price_types | purchasing, accounting, storefront, marketplace (mode uji), attendance (jika tim), bundles | fnb.*, imei, commission, tally | Grosir hampir selalu punya satuan besar dan harga bertingkat per tipe pelanggan |
| `fashion` | (tidak ada) | loyalty, bundles, storefront (jika toko online), marketplace (jika marketplace, mode uji), commission (jika tim), attendance (jika tim), price_types (jika reseller), broadcast | fnb.*, units, imei, accounting, tally | Varian ukuran dan warna sudah di inti; modul hanya untuk promo dan kanal jual |
| `elektronik` | imei | bundles, purchasing, marketplace (mode uji), storefront, commission (jika tim), loyalty, accounting | fnb.*, units, tally | Ponsel dan barang bernomor seri perlu pelacakan IMEI |
| `kecantikan` | (tidak ada) | loyalty, broadcast, bundles, storefront, marketplace (mode uji), commission (jika tim), attendance (jika tim) | fnb.*, units, imei, accounting, tally | Pelanggan berulang: poin dan pesan promo |
| `toko_online` | storefront | marketplace (mode uji), bundles, broadcast, loyalty, purchasing, units (jika grosir) | fnb.*, imei, attendance, commission, tally | Jualan online: halaman toko adalah kebutuhan utama; marketplace jujur ditandai mode uji |
| `salon` | (tidak ada) | commission (jika tim), attendance (jika tim), loyalty, broadcast, bundles (paket perawatan) | fnb.*, retail.units, imei, marketplace, purchasing, accounting, tally | Komisi per staf umum di salon; belum ada janji temu (tidak dijanjikan) |
| `laundry` | (tidak ada) | loyalty, broadcast, attendance (jika tim), purchasing, price_types (langganan), accounting | fnb.*, imei, marketplace, bundles, commission, tally | Pelanggan langganan dan bahan habis pakai; harga per kilo belum didukung inti |
| `bengkel` | (tidak ada) | purchasing (suku cadang), commission (jika tim), attendance (jika tim), loyalty, accounting | fnb.*, retail.units, imei, marketplace, broadcast, tally | Suku cadang dibeli dari supplier; komisi mekanik; tanpa nota kerja |
| `jasa_lain` | (tidak ada) | attendance (jika tim), loyalty, broadcast, commission (jika tim), accounting | fnb.*, retail.*, marketplace, tally | Jasa umum: tim dan pelanggan langganan |
| `lainnya` | (tidak ada) | loyalty, purchasing, attendance (jika tim), accounting, storefront | fnb.* (kecuali dijawab makan di tempat), imei, marketplace, tally | Tidak tahu jenisnya: tampilkan yang paling umum saja |

Pemicu dari jawaban langkah 2 dan 3 (berlaku untuk semua jenis toko, mengangkat modul yang disembunyikan menjadi ditawarkan):

| Jawaban | Modul yang diangkat |
|---|---|
| Makan di tempat | tables (dipilih awal untuk `fnb`), lalu kitchen dan qr sebagai lanjutan |
| Lewat aplikasi ojek online | online |
| Toko online sendiri | storefront |
| Marketplace | marketplace (selalu ditandai "Mode uji", tidak pernah dipilih awal) |
| Grosir atau reseller | units, price_types |
| Tim 2 sampai 5 orang atau lebih dari 5 | attendance (ditawarkan), commission (ditawarkan untuk `salon`, `bengkel`, `fashion`, `elektronik`, `kecantikan`, `jasa_lain`) |
| Lebih dari satu outlet | catatan netral di langkah 2; tidak ada modul |

Cara jual bawaan di langkah 3: `warung_makan`, `kafe`, `restoran`: makan di tempat dan bawa pulang; `jajanan`, `kue_roti`: bawa pulang; jenis `retail`, `service`, `other`: tidak ada chip tercentang (jual langsung di tempat adalah bawaan kasir).

Cap enam kartu: urutan menurut dipilih awal, lalu pemicu yang terjawab, lalu bobot (`weight`) modul; modul `insights.daily_tally` dan modul tanpa entri ada di "Modul lain".

#### Contoh teks kartu modul

Tabel ini sumber tunggal teks Indonesia; pesan di aplikasi (`apps/web/src/lib/messages/setup.ts`) menyalin kata per kata. Kunci gambar: `module-<kunci modul dengan titik menjadi strip>` (`docs/design/illustrations.md`). "Isian" adalah isian kecil di kartu; kosong berarti tidak ada.

| Modul | Pertanyaan | Penjelasan | Isian | Prasyarat |
|---|---|---|---|---|
| `fnb.tables` | Toko Anda mau ada meja? | Lihat denah meja, tahu mana yang terisi, pindah atau gabung meja. Menyimpan dan membayar tetap secepat biasa. | Jumlah meja (1 sampai 40, bawaan 10), membuat "Meja 1" dan seterusnya; "Tambah nanti" | |
| `fnb.kitchen` | Pesanan perlu sampai ke dapur atau bar? | Pesanan muncul sebagai tiket di layar dapur lengkap dengan lama menunggu; bisa dicetak. | Tidak ada (pisah bar diatur di Admin, Dapur) | |
| `fnb.qr_order` | Pelanggan boleh memesan sendiri lewat HP? | Pelanggan memindai QR di meja, memilih menu, lalu mengirim. Kasir tinggal menerima. | Tidak ada; QR dicetak dari Admin, Pesan QR | `fnb.tables` ikut dinyalakan |
| `fnb.recipes` | Mau tahu modal tiap menu? | Catat bahan dan resep; stok bahan berkurang otomatis dan harga pokok menu terhitung. | Tidak ada | |
| `inventory.purchasing` | Anda membeli barang dari supplier? | Catat pesanan, barang datang, dan hutang ke supplier. Stok bertambah otomatis. | Tidak ada | |
| `finance.accounting` | Perlu pembukuan yang rapi? | Jurnal terbentuk otomatis dari penjualan dan kas; ada laba rugi dan neraca sederhana. Tidak perlu paham akuntansi. | Tidak ada | |
| `loyalty.promo` | Mau memberi poin dan promo untuk pelanggan setia? | Pelanggan mengumpulkan poin dan naik tingkat; promo berjadwal seperti happy hour. Kasir tidak bertambah langkah. | Tidak ada (nilai bawaan modul berlaku) | |
| `crm.broadcast` | Mau kirim promo ke pelanggan lewat WhatsApp? | Pilih siapa, tulis pesan, kirim. Hanya ke pelanggan yang sudah setuju. | Tidak ada | |
| `sales.online_orders` | Berjualan lewat GoFood, GrabFood, atau ShopeeFood? | Catat pesanan aplikasi di kasir yang sama dengan harga online, lihat perkiraan komisi dan sisa bersih per aplikasi. | Kotak "Pakai kanal bawaan" (tercentang) | |
| `sales.marketplace` | Berjualan di marketplace juga? | Stok di marketplace mengikuti stok kasir. Saat ini mode uji: belum tersambung ke marketplace sungguhan. | Tidak ada | |
| `sales.storefront` | Mau punya halaman toko online? | Halaman toko dengan katalog, keranjang, dan checkout tanpa akun. Pesanan masuk ke kasir. | Alamat toko (terisi dari nama usaha, dicek unik) | |
| `staff.attendance` | Mau mencatat absensi tim? | Staf absen dengan PIN di kasir; Anda melihat jam kerja dan lembur. Tidak menghitung gaji. | Tidak ada | |
| `staff.commission` | Staf mendapat komisi penjualan? | Atur persen komisi per grup staf dan lihat laporannya. Pembayaran komisi Anda lakukan sendiri. | Tidak ada (persen diisi di Admin, Komisi) | |
| `retail.price_types` | Harga berbeda untuk reseller atau grosir? | Buat tipe pelanggan dan harga per tipe. Pilih pelanggan di kasir, harga ikut tipenya. | Nama tipe (Umum, Reseller, Grosir, Member; tanpa harga) | |
| `retail.units` | Barang dijual dalam satuan berbeda (pcs, dus, karung)? | Satu barang, beberapa satuan dengan harga masing-masing, plus harga grosir bertingkat. | Tidak ada | |
| `retail.imei` | Menjual ponsel atau barang bernomor seri? | Setiap unit tercatat per IMEI atau nomor seri, tidak bisa terjual dua kali, riwayatnya jelas. | Tidak ada | |
| `retail.bundles` | Mau menjual paket hemat? | Gabungkan beberapa produk menjadi satu paket berharga sendiri. Di kasir dijual seperti produk biasa. | Tidak ada | |
| `insights.daily_tally` | Ingin ringkasan penjualan harian? | Kartu ringkas jumlah pesanan dan omzet kotor per hari. | Tidak ada | |

#### Model data pertanyaan modul

Setiap modul menyatakan satu `ModuleSetup`. Daftar modul datang dari API (`GET /v1/modules`, ditambah kolom `depends_on`); entri `ModuleSetup` ada di klien, satu berkas per modul di `apps/web/src/lib/onboarding/setup/modules/`, mengikuti pola ikon dan tautan yang sudah ada di `apps/web/src/lib/platform/module-icons.ts`. Modul yang dikembalikan API tetapi tidak punya entri tampil sebagai kartu umum (nama dari server, satu baris dari pesan Modul, gambar `module-generic`, ditawarkan, tanpa isian) di "Modul lain"; jadi modul baru tidak pernah hilang dari panduan. Tes memastikan setiap modul terdaftar punya entri atau dinyatakan `setup: "generic"` dengan alasan.

```ts
type BusinessSubtype = "warung_makan" | "kafe" | "restoran" | "jajanan" | "kue_roti"
  | "kelontong" | "grosir" | "fashion" | "elektronik" | "kecantikan" | "toko_online"
  | "salon" | "laundry" | "bengkel" | "jasa_lain" | "lainnya";
type SellingWay = "dine_in" | "takeaway" | "delivery_own" | "delivery_apps"
  | "online_store" | "marketplace" | "wholesale";
type TeamSize = "solo" | "small" | "large";
type Fit = "preselect" | "offer" | "hide"; // per jenis toko

interface ModuleSetup {
  key: string;                       // kunci modul, mis. "fnb.tables"
  group: "fnb" | "stock" | "customers" | "online" | "team" | "other"; // sama dengan GROUP_OF di summary.ts
  questionKey: string;               // kunci pesan, teks: tabel "Contoh teks kartu modul"
  descriptionKey: string;
  illustration: string;              // kunci di docs/design/illustrations.md, mis. "module-fnb-tables"
  weight: number;                    // urutan antar kartu yang sama pantasnya (kecil = lebih dulu)
  fit: Partial<Record<BusinessSubtype, Fit>>; // tanpa entri = "hide"
  fitByPreset?: Partial<Record<"fnb" | "retail" | "service" | "other", Fit>>; // cadangan bila jenis toko tak disebut
  triggers?: {                       // jawaban yang mengangkat hide menjadi offer
    selling?: SellingWay[];
    team?: TeamSize[];
    multiOutlet?: boolean;
  };
  onlyIf?: { selling?: SellingWay[]; team?: TeamSize[] }; // tanpa jawaban ini kartu ditahan (syarat "(jika ...)" di peta)
  dependsOn: string[];               // cermin depends_on server; tes membandingkan
  worksBetterWith?: string[];        // sekadar petunjuk, mis. inventory.purchasing -> fnb.recipes
  honesty?: "mock";                  // menambah label "Mode uji" (marketplace)
  inline?: InlineInput[];            // isian kecil di kartu
  effects: Effect[];                 // yang terjadi saat "Ya" diterapkan, selain menyalakan modul
  starter?: string;                  // id kumpulan data awal
  nextSteps?: { labelKey: string; href: string }[]; // untuk layar Selesai
}

type InlineInput =
  | { kind: "count"; id: string; labelKey: string; min: number; max: number; default: number }
  | { kind: "text"; id: string; labelKey: string; maxLength: number; derive?: "slug_from_business_name" }
  | { kind: "checkbox"; id: string; labelKey: string; default: boolean }
  | { kind: "multi"; id: string; labelKey: string; options: string[]; defaults: string[] };

type Effect =
  | { kind: "enable_module" }                                   // selalu ada, urut menurut dependsOn
  | { kind: "setting"; field: string; value: unknown }          // PATCH /v1/settings, hanya kolom yang tertulis
  | { kind: "call"; op: string; from: string[] };               // satu operasi modul, dari id isian
```

Isian kecil dan operasi yang dipakai (semua endpoint sudah ada di spec modul masing-masing):

| Modul | Isian | Operasi | Sifat |
|---|---|---|---|
| `fnb.tables` | `count` (bawaan 10) | Buat "Meja 1" sampai "Meja N" lewat endpoint tambah-banyak meja (`docs/specs/modules/fnb-tables.md`, prinsip 2 dan aturan 8, izin `tables.manage`) | Idempoten: meja bernama sama tidak dibuat lagi; paling banyak 200 meja aktif per outlet |
| `sales.online_orders` | `checkbox` kanal bawaan | "Pakai kanal bawaan" (GoFood, GrabFood, ShopeeFood, Lainnya), komisi tetap 0 (`docs/specs/modules/sales-online-orders.md` aturan 2 dan 4) | Idempoten menurut nama kanal |
| `sales.storefront` | `text` alamat toko | Simpan alamat toko publik (`docs/specs/modules/sales-storefront.md`) | Dicek unik; bentrok ditampilkan di kartu, bukan membatalkan butir lain |
| `retail.price_types` | `multi` nama tipe | Buat tipe pelanggan bernama (tanpa harga; `docs/specs/modules/retail-price-types.md`) | Idempoten menurut nama |
| lainnya | tidak ada | hanya `enable_module` | |

Operasi yang kontraknya belum jelas dari spec (mis. apakah tipe "Umum" sudah ada bawaan) diperiksa pengembang di spec modul sebelum dibuat; jika tidak jelas, isian itu dibuang dari v1 dan pemilik diarahkan ke halaman modulnya lewat `nextSteps`.

**Alamat toko online.** Butir ini membaca pengaturan toko sekarang (`GET /v1/storefront`), menggabungkan alamat, lalu menyimpan seluruh objek (`PUT /v1/storefront/settings`), sehingga pengaturan lain tidak berubah. Isiannya terisi dari nama usaha dan bisa diganti di kartu. Bila alamat sudah dipakai (409 `slug_taken`) atau tidak sah (422 `invalid_slug`), baris itu menampilkan isian ubah dan tombol "Coba lagi dengan alamat ini"; butir lain tidak terhenti.

#### Jawaban menjadi pemasangan

Seluruh jawaban dikumpulkan dulu dan baru diterapkan saat "Terapkan" (kecuali staf di langkah 5). Perencana murni (tanpa jaringan) mengubah jawaban dan keadaan sekarang menjadi daftar butir berurutan; pelaksana menjalankannya.

| Urutan | Butir | Sumber jawaban | Endpoint yang ada | Catatan |
|---|---|---|---|---|
| 1 | Preset | Jenis toko (hanya bila preset berbeda dan dikonfirmasi) | `PUT /v1/settings/preset` | Tidak menimpa pilihan pemilik lain |
| 2 | Cara jual | Langkah 3 | `PATCH /v1/settings`: `order_types_enabled`, `service_order_types` | Dua atau lebih cara jual, atau makan di tempat: pemilih tipe pesanan menyala |
| 3 | Metode bayar | Langkah 4 | `PATCH /v1/payment-methods/{method_code}` (aktif) | Tunai tidak pernah dimatikan; minimal satu aktif |
| 4 | Pajak dan biaya layanan | Langkah 4, **angka diketik pemilik** | `PATCH /v1/settings`: `tax_rate_bp`, `service_charge_bp`, `tax_name`, `tax_inclusive` | Tidak ada nilai bawaan. Persen diubah menjadi basis poin di klien dengan fungsi yang sudah ada untuk pengaturan (bukan perhitungan uang baru) |
| 5 | Modul | Kartu "Ya" | `POST /v1/modules/{module_key}/enable`, berurutan menurut `depends_on` | Menyalakan yang sudah aktif tidak mengubah apa pun |
| 6 | Isian modul | Isian kartu | Operasi di tabel isian | Setelah modulnya menyala |
| 7 | Kategori awal | Ringkasan | `POST /v1/categories` | Id UUIDv7 dibuat klien; nama yang sudah ada dilewati |
| 8 | Status | Selesai | `PUT /v1/onboarding` lalu `POST /v1/onboarding/complete` | Audit `business.setup_applied` berisi jumlah butir, bukan isian |

Setiap butir idempoten dan dapat diulang (kunci idempotensi dari id panduan + butir). Kegagalan satu butir ditandai, butir lain jalan; ringkasan akhir menyebut yang gagal dan menawarkan "Coba lagi". Tidak ada butir yang menghapus atau memperbarui pesanan, pembayaran, kas, atau gerakan stok (aturan keras 3).

**Data awal.** Hanya kategori (nama saja, tanpa produk dan tanpa harga), dan meja serta kanal bila dipilih. Nama kategori per jenis toko (dapat diubah atau dibuang di ringkasan):

| Jenis toko | Kategori awal |
|---|---|
| `warung_makan` | Makanan, Lauk, Minuman, Tambahan |
| `kafe` | Kopi, Non-kopi, Makanan, Camilan |
| `restoran` | Hidangan utama, Pembuka, Penutup, Minuman |
| `jajanan` | Jajanan, Minuman, Tambahan |
| `kue_roti` | Roti, Kue, Kue kering, Minuman |
| `kelontong` | Sembako, Makanan ringan, Minuman, Kebutuhan rumah |
| `grosir` | Sembako, Minuman, Makanan ringan, Kebutuhan rumah |
| `fashion` | Atasan, Bawahan, Aksesori |
| `elektronik` | Ponsel, Aksesori, Perangkat lain |
| `kecantikan` | Perawatan wajah, Perawatan tubuh, Rambut, Rias |
| `salon` | Potong rambut, Perawatan rambut, Perawatan lain |
| `laundry` | Cuci, Setrika, Paket |
| `bengkel` | Jasa servis, Suku cadang, Oli dan cairan |
| `jasa_lain` | Jasa |
| `toko_online`, `lainnya` | (tidak ada) |

Contoh produk berharga sengaja tidak dibuat di v1 (lihat pertanyaan terbuka): harga rekaan mengotori laporan dan sulit dibedakan dari data asli.

#### Progres, lewati, kembali

- Progres disimpan di server per usaha, bukan di peramban, sehingga bisa dilanjutkan dari perangkat lain. Tabel `business_setup` (satu baris per usaha, RLS, migrasi tambahan): `status` (`not_started`, `in_progress`, `done`, `dismissed`), `step` (kunci langkah terakhir), `subtype`, `answers` (JSON, paling besar 6 KB, hanya kunci yang dikenal skema, tanpa teks bebas panjang, tanpa PIN), `version`, `started_at`, `completed_at`, `updated_at`. Hanya `settings.manage`.
- `GET /v1/onboarding` (status dan jawaban), `PUT /v1/onboarding` (simpan jawaban dan langkah; dikirim setelah setiap langkah dan saat tombol Kembali), `POST /v1/onboarding/complete` (menandai `done` dan menulis audit), `POST /v1/onboarding/events` (kejadian analitik, daftar nama tetap). Kontrak masuk `docs/architecture/openapi.yaml` lewat skill `add-endpoint`.
- **Lanjutkan.** Membuka panduan dengan status `in_progress` kembali ke langkah terakhir dengan jawaban tersimpan; jawaban yang sudah usang terhadap keadaan nyata (modul sudah menyala dari halaman lain) ditandai "Sudah aktif".
- **Lewati langkah ini** menyimpan "tidak dijawab": tidak ada perubahan untuk area itu. **Lewati semuanya** (tautan di kepala) menandai `dismissed` dan tidak menerapkan apa pun.
- **Kembali** tidak membatalkan yang sudah diterapkan; sebelum "Terapkan" tidak ada yang tertulis (kecuali staf langkah 5, yang ditandai di layar bahwa staf sudah dibuat). Menutup tab di tengah jalan aman.
- Dua perangkat sekaligus: `version` dipakai sebagai kunci optimistis; yang kalah menerima jawaban terbaru dan diberi tahu.

**Kontrak server (dibangun di ONB-1).**

- `GET /v1/onboarding` menjawab `{status, step, subtype, answers, version, started_at, completed_at, updated_at}`. Usaha tanpa baris: `status: "not_started"`, `step` dan `subtype` `null`, `answers: {}`, `version: 0`, tanggal `null`; tidak ada yang ditulis.
- `PUT /v1/onboarding` menerima `{version, answers, status?, step?, subtype?}`. `version` adalah versi yang terakhir dilihat klien (0 bila `not_started`); setelah tersimpan `version` naik satu. `answers` menggantikan seluruh jawaban; `step` dan `subtype` yang tidak dikirim tidak berubah. `status` hanya `in_progress` (bawaan) atau `dismissed`; `done` hanya lewat `complete`. Membuka lagi panduan `done` atau `dismissed` dengan `in_progress` memulai putaran baru (`started_at` baru, `completed_at` kosong).
- Versi tertinggal: 409 `version_conflict`, tubuh problem biasa ditambah `current` (keadaan terbaru, bentuk sama dengan GET).
- Kunci teratas `answers` yang dikenal: `subtype`, `selling`, `team`, `multi_outlet`, `payments`, `tax`, `staff`, `modules`, `inline`, `categories`, `excluded`, `skipped`, `preset_confirmed`, `applied`; kunci lain 422 `setup_answer_invalid`. Di kedalaman mana pun, kunci yang salah satu bagiannya (dipisah `_`, `.`, `-`, dan huruf besar camelCase, mis. `pinCode`, `nomorRekening`) adalah `pin`, `password`, `passcode`, `sandi`, `rekening`, `secret`, `token`, `cvv`, atau nomor kartu/rekening ditolak 422 `setup_answer_forbidden`. Teks paling panjang 80 karakter, daftar paling banyak 64 butir, kedalaman paling banyak 4, seluruhnya paling besar 6 KB.
- `POST /v1/onboarding/complete` (tubuh boleh kosong, atau `{items_ok, items_failed, modules_enabled}`) menandai `done`, menulis audit `business.setup_applied` berisi tiga jumlah itu saja, dan menjawab keadaan terbaru. Idempoten: panduan yang sudah `done` tidak menulis audit lagi. Boleh dipanggil dari status apa pun (`not_started`, `in_progress`, `done`, `dismissed`), jadi menjalankan ulang dan menyelesaikannya lagi diterima. Tubuh boleh memuat `items_total` (ukuran rencana yang diterapkan): bila ada, `items_ok` dan `items_failed` bersama dan `modules_enabled` dipotong sampai sebesar itu sebelum masuk audit; tanpa itu hanya dibatasi 0 sampai 100000.
- `POST /v1/onboarding/events` `{name, data?}` menjawab 204 dan menulis satu log `onboarding_event`. Nama dari tabel "Analitik"; `data` hanya berisi kolom tabel itu untuk nama tersebut (kata huruf kecil bergaris bawah, angka bulat, atau boolean); selain itu 422 `setup_event_invalid`. Paling banyak 120 per menit per usaha (429).
- Semua endpoint: izin `settings.manage`, usaha dari sesi. `GET /v1/modules` menambah `depends_on` (daftar kunci prasyarat, `[]` bila tidak ada) pada setiap modul.

#### Penagihan

Bila penagihan tidak ditegakkan (pilot), tidak ada kata soal biaya. Bila ditegakkan, kartu modul yang punya masa coba menambahkan satu kalimat netral dari data penagihan yang sudah ada ("Uji coba 14 hari" bila memang memulai masa coba) dan ringkasan mencantumkannya per modul. Tidak ada harga, tidak ada kata "upgrade", tidak ada banner paket. Penolakan server (409 `module_payment_required`, `module_price_not_set`) ditampilkan sebagai butir gagal yang bisa dilewati; panduan tetap selesai.

#### Aksesibilitas

1. Satu langkah satu `<h1>`; setelah pindah langkah fokus ke `<h1>` (`tabindex="-1"`) dan pembaca layar membaca "Langkah 2 dari 7: Skala". Indikator langkah punya teks, bukan titik saja.
2. Pilihan memakai elemen asli (radio untuk satu jawaban, kotak centang untuk ganda); kartu jenis toko berupa radio berlabel seperti `type-picker.svelte`; "Ya, nyalakan" dan "Nanti saja" adalah dua radio per kartu.
3. Gambar dekoratif (`alt=""`, `aria-hidden`); semua makna ada di teks. Badge "Disarankan untuk kafe" berupa teks, bukan warna saja (aturan 4 `DESIGN.md`).
4. Target sentuh 44 px; layar HP satu kolom; bekerja pada zoom teks 200% tanpa gulir mendatar.
5. Enter melanjutkan, Esc tidak menutup panduan tanpa bertanya, tidak ada jebakan fokus; urutan tab mengikuti urutan visual.
6. Hormati `prefers-reduced-motion`: tanpa animasi geser; transisi hanya pudar singkat atau tidak ada.
7. Pesan galat `role="alert"` di dekat isian; kegagalan butir diumumkan `role="status"`.
8. Bahasa Indonesia sehari-hari, kalimat pendek, tanpa istilah teknis ("modul" boleh karena sudah dipakai di Admin; "preset", "outbox", "RLS" tidak).

#### Analitik

Kejadian produk ditulis sebagai log JSON terstruktur lewat `POST /v1/onboarding/events` (nama dari daftar tetap, kunci usaha dari sesi, tanpa teks bebas, tanpa nama usaha, tanpa PIN, tanpa angka pajak). Alat analitik produk belum dipilih repo ini (`docs/engineering/observability.md` hanya mencakup OpenTelemetry dan log), jadi v1 hanya log yang bisa diquery.

| Kejadian | Muatan |
|---|---|
| `setup_opened` | `source` (`register`, `banner`, `settings`, `modules`), `resumed` |
| `setup_step_viewed` | `step`, `index` |
| `setup_step_completed` | `step`, `duration_ms`, `skipped` |
| `setup_type_chosen` | `subtype`, `changed_preset` |
| `setup_module_answered` | `module_key`, `answer` (`yes`, `later`), `preselected`, `source` (`main`, `more`) |
| `setup_applied` | `items_ok`, `items_failed`, `modules_enabled`, `duration_ms` |
| `setup_item_failed` | `item`, `code` |
| `setup_completed` | `total_duration_ms`, `steps_skipped` |
| `setup_dismissed` | `at_step` |

Ukuran keberhasilan (dipantau, bukan syarat rilis): median waktu `setup_opened` ke `setup_completed` di bawah 120 detik untuk jenis `fnb` jajanan dan `retail` kelontong; persentase "Ya" pada kartu yang dipilih awal; persentase modul yang dinyalakan lalu dimatikan dalam 7 hari (tanda tawaran terlalu agresif).

#### Yang tidak boleh terjadi

1. Mematikan, mengarsipkan, atau menghapus data atau modul apa pun, termasuk saat dijalankan ulang.
2. Menyalakan modul tanpa "Ya" yang terlihat di ringkasan; menyalakan modul lain di luar prasyarat yang sudah ditampilkan ("Meja ikut dinyalakan").
3. Mengisi tarif pajak, biaya layanan, komisi, MDR, atau teks hukum dari ingatan, termasuk sebagai placeholder yang terlihat seperti nilai. Teks persetujuan broadcast tetap kalimat penanda bawaan modul dan tidak diubah panduan.
4. Menampilkan harga, perbandingan paket, atau ajakan berbayar; menghalangi selesai karena modul butuh bayar.
5. Menyimpan PIN, kata sandi, atau nomor rekening di progres, log, atau analitik.
6. Membuat produk, harga, atau transaksi contoh; menyentuh pesanan, pembayaran, kas, atau stok.
7. Menjanjikan kemampuan yang belum ada (marketplace sungguhan, janji temu, harga per kilo, penyedia nyata). Kartu tiruan ditandai "Mode uji".
8. Memaksa: tidak ada langkah wajib, tidak ada layar yang menutup admin sebelum selesai.
9. Menulis `business_id` dari isi permintaan (aturan keras 1); semua endpoint panduan memakai usaha dari sesi.
10. Memanggil `fetch` dari kasir: panduan hanya di admin web.

#### Kriteria terima

- [ ] Pemilik `jajanan` menyelesaikan panduan dengan jawaban bawaan dalam enam ketukan; tidak ada modul menyala (`TestSetupDefaultsEnableNothing` untuk perencana dan tes e2e jalur cepat).
- [ ] Memilih `kafe` lalu "Makan di tempat" menampilkan kartu Meja dengan "Ya" tercentang dan isian jumlah meja 10; "Terapkan" membuat Meja 1 sampai 10 dan menyalakan `fnb.tables`.
- [ ] Menyalakan `fnb.qr_order` menampilkan di ringkasan bahwa `fnb.tables` ikut dinyalakan dan menerapkannya berurutan; mengubah kartu Meja menjadi "Nanti saja" ikut menurunkan Pesan QR.
- [ ] Menjalankan ulang panduan untuk usaha yang sudah punya Meja menampilkan "Sudah aktif", tidak menggandakan meja, kategori, atau kanal, dan tidak punya tombol Matikan.
- [ ] Mengganti jenis toko ke preset lain meminta konfirmasi dan memanggil `PUT /v1/settings/preset` hanya setelahnya; produk dan transaksi tidak berubah.
- [ ] Langkah pajak: "Ya" tanpa angka tidak bisa dilanjutkan; kolom tidak pernah terisi sendiri; nilai yang diketik sampai di `tax_rate_bp`.
- [ ] Modul yang ada di registri server tetapi belum punya entri `ModuleSetup` tampil di "Modul lain" sebagai kartu umum dengan nama dari server (tes registri).
- [ ] Butir gagal (409 `module_payment_required`) tidak menghentikan butir lain; "Coba lagi" menjalankan hanya yang gagal.
- [ ] Menutup tab di langkah 4 lalu membuka dari perangkat lain melanjutkan di langkah 4 dengan jawaban tersimpan; progres tidak memuat PIN.
- [ ] Pengguna tanpa `settings.manage` tidak melihat titik masuk dan endpoint panduan menjawab 403.
- [ ] Pemeriksa aksesibilitas otomatis tanpa pelanggaran serius; seluruh langkah bisa diselesaikan hanya dengan papan ketik; gambar yang belum ada diganti ikon Phosphor tanpa tata letak bergeser.
- [ ] Tes isolasi usaha: progres usaha A tidak terbaca dari sesi usaha B (RLS, `pos_app`).
- [ ] `bun run check` hijau; spec, `docs/ux/flows.md` (F1), dan `docs/help/admin.md` ikut diperbarui.

#### Izin

`settings.manage` dan `module.manage` (pemilik saja) untuk seluruh panduan. Langkah staf juga butuh `staff.manage`; isian meja `tables.manage`; kategori `catalog.manage`. Pengguna yang kekurangan izin untuk satu butir tidak melihat langkahnya; tidak ada kode izin baru.

#### Pertanyaan terbuka

Dicatat di `docs/plans/active/onboarding-quick-setup.md` bagian "Keputusan selama pengerjaan" dan harus dijawab pendiri sebelum dibangun: daftar jenis toko final, apakah contoh produk berharga diizinkan, apakah `insights.daily_tally` perlu ditawarkan, dan alat analitik produk.
