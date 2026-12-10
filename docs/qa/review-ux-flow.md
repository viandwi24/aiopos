# Tinjauan UX dan alur (reviewer independen)

Tanggal: 9 Des 2026. Cakupan: seluruh alur utama kasir, admin, ringkasan pemilik, dan modul, dibaca dari kode dan dokumen produk.
Acuan sasaran: `docs/ux/ux-principles.md` (terutama prinsip 1, 2, 6), US-050 (penjualan umum tiga ketukan), `docs/product/competitor-research.md`, dan arahan pemilik produk: "sederhana, polos, mudah, tetapi fleksibel; tidak boleh lebih sulit dari Qasir dan Kasir Pintar".

Batasan tinjauan: ini tinjauan baca-kode. Aplikasi tidak dijalankan di perangkat, dan tidak ada waktu nyata yang diukur. Jumlah ketukan dihitung dari komponen. Dokumen riset kompetitor sendiri menyatakan aplikasi kasir kompetitor tidak dijalankan, jadi "baseline kompetitor" di bawah adalah pembanding wajar berdasarkan isi dokumen itu dan prinsip UX repo, bukan angka yang diamati. Tidak ada fakta kompetitor baru yang ditambahkan.

## 1. Ringkasan putusan

**Kasir inti sudah baik. Alur pemasangan awal dan lapisan admin yang menumpuk adalah yang menyimpang dari tujuan.**

Yang sudah sesuai tujuan:
- Penjualan tunai umum: produk, Bayar, Uang pas = 3 ketukan (lalu Pesanan baru untuk menutup layar berhasil). Tunai terpilih otomatis, Uang pas paling atas dan paling besar (`payment-dialog.svelte:272-279`). Sesuai US-050.
- Form produk baru hanya nama dan harga (`product-sheet.svelte:277-290`, sisanya di "Isian lain (opsional)").
- Modul mati benar-benar tidak terlihat di kasir: setiap slot modul tidak menggambar apa pun tanpa data (`table-badge.svelte:49`, `header.svelte` loyalti, `header-chip.svelte:27`, `channel-chip.svelte:45`). Item navigasi admin modul disaring (`nav.ts:266-270`). Ini mengikuti prinsip 2.
- Nyalakan modul = satu tombol tanpa pengaturan wajib (`modul/+page.svelte:56-63`).
- Pesan kesalahan umumnya menyebut apa yang terjadi dan apa yang dilakukan; offline dan QRIS offline ditangani baik (`kasir.ts` qris.offline, sync indicator selalu ada).

Yang tidak sesuai (ringkas):
1. **Waktu sampai penjualan pertama hampir pasti melampaui 10 menit (G1 PRD) dan punya jalan buntu.** Pemilik yang memasang tablet tanpa kode tidak punya PIN, jadi layar PIN kasir kosong; PIN harus dibuat di admin lebih dulu (P1-1).
2. **Pendaftaran meminta lebih banyak dari yang perlu**: kode outlet, nama outlet, zona waktu, jenis usaha yang ternyata tidak mengubah apa pun, ulang password (P1-2, P2).
3. **Menu admin dengan semua modul mati sudah 18 butir untuk pemilik**, dan beberapa bukan modul (Rekonsiliasi, Integrasi, Pembayaran QRIS, Perlu ditinjau, Data & akses). Dengan semua modul menyala 28 butir, tanpa pengelompokan yang berarti (P1-3).
4. **Kasir "mati-modul" tidak sepolos yang dijanjikan**: menu kasir selalu memuat Antrean, Pelanggan, Tagihan, plus pemilih jenis pesanan Makan di sini / Bawa pulang / Antar di setiap usaha, termasuk toko retail (P2).

Putusan: belum boleh dibilang "tidak lebih sulit dari kompetitor" sampai P1 dibereskan. Setelah P1 (empat perbaikan kecil) dan sebagian P2, targetnya tercapai tanpa mengubah arsitektur.

## 2. Alur per alur

### 2.1 Onboarding: daftar, OTP, buat usaha, produk pertama, penjualan pertama

Langkah yang ada sekarang (dari kode):

| # | Layar | Isian / ketukan |
|---|---|---|
| 1 | `/daftar` | 4 isian (nama lengkap, HP/email, password, ulangi password) + Daftar |
| 2 | `/verifikasi` | 6 angka OTP + Verifikasi |
| 3 | `/mulai` | nama usaha, jenis usaha (kartu), nama outlet, kode outlet, zona waktu + Buat usaha |
| 4 | `/admin` beranda | daftar "Mulai berjualan" 3 langkah; ketuk Tambah produk, isi nama dan harga, Simpan |
| 5 | admin: Pasang tablet kasir | Perangkat, Buat kode pasang, pilih outlet dan peran, Buat kode; ATAU di aplikasi kasir (alamat lain) `/pasang`, "Tablet pemilik? Masuk tanpa kode" |
| 5b | `/pasang` mode pemilik | login ULANG (HP + password), pilih usaha/outlet bila lebih dari satu, nama perangkat, Pasang tablet ini |
| 6 | `/kasir` | layar PIN: "Belum ada kasir dengan PIN" |
| 6b | admin: Staf | Atur PIN untuk diri sendiri (6 angka + ulangi), lalu tunggu tablet sinkron |
| 7 | `/kasir` PIN | pilih nama, ketik PIN |
| 8 | `/kasir` | ketuk produk, Bayar, "Buka kasir dulu": isi uang awal laci, Buka shift, Uang pas, Pesanan baru |

Hitungan: sekitar 12 layar, 4 + 6 + 5 + 2 + 2 + 6 + 6 + 1 isian bermakna, dan dua pindah-aplikasi (admin web ke aplikasi kasir dan kembali ke admin untuk PIN). Baseline sederhana yang wajar: daftar (2 isian), OTP, nama usaha (1 isian), produk (nama + harga), jual: sekitar 6 layar dan di bawah 10 isian.

Masalah:

**P1-1. Pemilik tidak punya PIN setelah pasang tanpa kode; layar PIN kasir jalan buntu.**
- Bukti: pendaftaran tidak membuat PIN (`apps/api/internal/core/tenancy/tenancy.go`, tidak ada logika PIN; pemasangan K1 di `devices.go` juga tidak). `docs/ux/flows.md` F1 langkah 5 menulis "Pemilik membuat PIN 6 digit" dan langkah 4 "memasangkan tablet itu sebagai K1 tanpa kode", tetapi tidak ada di kode.
- Akibat: layar PIN menampilkan "Belum ada kasir dengan PIN ... Minta pemilik membuat PIN di admin (menu Tim)" (`apps/pos/src/lib/messages/pin.ts:36`). Pemilik adalah si pemilik, dan menu itu bernama **Staf**, bukan "Tim" (`apps/web/src/lib/messages/shell.ts:25`).
- Perbaikan minimal: (a) di `OwnerEnroll` (`apps/pos/src/lib/device/owner-enroll.svelte`) tambah satu langkah terakhir "Buat PIN untuk Anda" (6 angka, sekali ketik) yang memanggil endpoint atur PIN staf milik pemilik sendiri sebelum sesi pemilik ditutup; (b) perbaiki teks `pin.ts:36` menjadi "menu Staf". Bila (a) belum bisa, minimal ganti pesan layar PIN kosong agar menyebut nama menu yang benar dan tautan, dan tampilkan langkah ini di daftar "Mulai berjualan" (lihat P2-2).

**P1-2. Pendaftaran usaha menanyakan hal yang tidak perlu untuk menjual.**
- `/mulai` mewajibkan nama outlet DAN kode outlet 2-5 huruf besar (`mulai/+page.svelte:131-153`, `onboarding.ts:77-81`), ditambah zona waktu. Kode outlet adalah detail internal nomor struk; pengguna warung tidak punya pendapat tentang itu.
- Jenis usaha wajib dipilih, tetapi tidak mengubah apa pun di kasir: `tenancy.sql.go:106` hanya menyimpan kunci `preset`; `order_types_enabled` dan `require_shift` tetap default `true` untuk semua jenis (`db/migrations/0001_schema.sql:58,68`). Bahkan kalimat "Toko retail: cari dan pindai barcode di atas grid" (`onboarding.ts:73`) tidak benar, karena kolom cari selalu ada di kasir. Pengguna menjawab pertanyaan yang tidak punya efek.
- Perbaikan minimal: `/mulai` jadi dua isian (nama usaha, jenis usaha). Outlet pertama dibuat otomatis dengan nama = nama usaha (atau "Utama") dan kode dari `suggestOutletCode` (sudah ada, `rules.ts`). Zona waktu otomatis dari `guessZone` (sudah ada), cukup tampil sebagai tautan "Ubah" kecil. Nama/kode outlet diubah nanti di Pengaturan, tab Outlet (sudah ada). Dan: buat jenis usaha berarti sesuatu (lihat perbaikan 6) atau hapus dari onboarding.

**P2-1. Ulang password di daftar.** `daftar/+page.svelte:121`. Ganti dengan tombol "tampilkan password". Mengurangi satu isian pada layar pertama. Hapus juga ulang password di `lupa-password` bila ada.

**P2-2. Daftar "Mulai berjualan" tidak urut sesuai kenyataan.** `admin/+page.svelte:48-56`: produk, perangkat, staf ("Tambah kasir"). Tidak ada langkah "buat PIN Anda" dan "uji jual". Setelah P1-1 diperbaiki, langkah 3 cukup menjadi "Coba jual satu produk"; "Tambah kasir" dijadikan opsional.

**P2-3. Layar kasir kosong tidak menolong.** `kasir.ts:88-89`: "Produk muncul setelah perangkat tersinkron." Padahal pada pemasangan baru produk memang belum ada. `flows.md` F1 langkah 6 menjanjikan dua pilihan "Tambah produk" dan "Impor dari Excel". Perbaikan minimal: bila katalog kosong dan sinkron pertama sudah selesai (`emptyHint === "none"`), tampilkan "Belum ada produk. Tambahkan di admin, menu Produk." dengan tautan/QR ke admin; boleh juga tombol "Tambah produk cepat" nama + harga untuk peran berizin `catalog.manage`.

**P2-4. Pemasangan K1 meminta login ulang dan ada di aplikasi terpisah.** Pemilik sudah login di admin pada perangkat yang sama, lalu diminta HP + password lagi di `/pasang`. Perbaikan minimal: tombol "Pasang tablet ini sebagai kasir" di beranda admin yang meneruskan ke aplikasi kasir dengan token sekali pakai; bila tidak bisa, setidaknya tulis tautan dan nama aplikasi dengan jelas pada langkah "Pasang tablet kasir" (`home.ts:62-66`).

**P2-5. Shift wajib sejak penjualan pertama.** `require_shift` default `true` untuk semua usaha (`0001_schema.sql:58`), jadi penjualan pertama bertambah satu layar "Buka kasir dulu" (`engine.ts:352-353`). Kewajiban ini ada di spec (F2), tetapi untuk warung kecil yang baru mencoba, sebaiknya bawaan mati untuk preset non-F&B atau layar pertama diganti "Mulai dengan uang awal Rp0?" satu ketukan. Pemilik tetap bisa menyalakan di Pengaturan, tab Kasir. Ini keputusan produk; tandai di `docs/delivery/open-questions.md`.

**P3.** Nama perangkat default "Tablet kasir" sudah baik; ketik nama bukan wajib. Pesan setelah buat usaha ("Usaha {name} siap.") baik.

### 2.2 Kasir inti

| Alur | Ketukan sekarang | Baseline wajar | Catatan |
|---|---|---|---|
| Jual tunai pas | produk, Bayar, Uang pas (+ Pesanan baru) = 3 (+1) | 3 | Sesuai US-050. Layar berhasil memaksa satu ketukan tambahan; boleh. Bila shift belum dibuka: +2 (ketik uang awal, Buka shift) |
| Jual tunai dengan kembalian | produk, Bayar, nominal cepat = 3 | 3-4 | Baik |
| Dengan opsi/varian wajib | +1 dialog `options-dialog` | +1 | Wajar |
| Diskon pesanan | Diskon pesanan, jenis, ketik, Pasang = 4 | 3-4 | Baik. Perlu PIN supervisor di atas batas: +nama +PIN |
| Bayar campuran | Bayar, ketik nominal, "Catat sebagian", metode, Uang pas = 5-6 | 5 | Baik, ada daftar pembayaran tercatat |
| Tagihan terbuka | Simpan, ketik nama tagihan (wajib), Simpan tagihan = 3; buka lagi: Tagihan, ketuk = 2 | 2-3 | Nama wajib; lihat P2-6 |
| Kasbon | Bayar, pilih Kasbon, pilih/tambah pelanggan (dialog), jatuh tempo (bawaan 7 hari), konfirmasi = 5-7 | 5-6 | Wajar |
| Refund | Menu, Riwayat, pilih transaksi, Refund, PIN supervisor (nama + 6 angka), pilih baris atau "Semua", alasan (bawaan "Dikembalikan"), centang stok, Refund Rp = 8-10 | 6-8 | Cukup; PIN diminta di akhir sesudah mengisi form (`kasir/+page.svelte:326-344`). Lebih baik minta PIN di awal agar pengisian tidak terbuang |
| Buka/tutup shift | Buka: 2 + angka; tutup: Menu/lencana Shift, Tutup shift, angka, Lanjut, Ya = 5 | 4-5 | Tutup buta sesuai CORE-27 |
| Pelanggan di pesanan | ketuk bar pelanggan, cari/tambah, pilih = 3 | 3 | Baik |

Masalah:

**P2-6. Simpan tagihan memaksa mengetik nama.** `kasir-bills.ts` `labelRequired`/`saveLead`, `bill-layer.svelte:121,132`. Untuk kedai tanpa meja, "Simpan" lalu mengetik nama adalah langkah berat. Perbaikan minimal: isi bawaan "Tagihan 1, 2, ..." (nomor urut perangkat) dan fokuskan kolom, jadi cukup satu ketukan "Simpan tagihan". Modul Meja sudah menyediakan label otomatis lewat `billHooks.labelFor`; samakan perilakunya di inti.

**P2-7. Kasir "tanpa modul" tidak sepolos janji prinsip 2.**
- Menu kasir selalu memuat "Antrean" (`kasir/+page.svelte:651`, label `peran.ts:31`: "Panggil pesanan yang sudah siap") padahal tanpa layar antrean atau modul dapur tidak ada gunanya. Perbaikan: tampilkan hanya bila ada perangkat berperan `queue_display` di outlet (atau modul dapur menyala).
- Pemilih "Makan di sini / Bawa pulang / Antar" (`cart-panel.svelte:105-114`) tampil untuk semua usaha karena `order_types_enabled` default true. CORE-11 aturan 6 menyebut retail mematikannya, tetapi kode tidak melakukannya (lihat perbaikan 6 di daftar). Perbaikan: default `false` untuk preset `retail`, `service`, `other`; `true` hanya untuk `fnb`.
- Baris tombol di bawah Bayar: Kosongkan, Tagihan, Simpan, ditambah "Diskon pesanan" dan bar pelanggan; semuanya selalu ada. Ini bukan modul, jadi sah, tetapi untuk usaha yang tidak memakai tagihan, "Tagihan" dan "Simpan" menambah dua tombol netral. Pertimbangkan satu tombol "Simpan" saja yang membuka daftar bila perlu, atau pindahkan "Tagihan" ke Menu bila usaha belum pernah menyimpan tagihan.

**P2-8. Jargon dan kode mentah di pesan kasir.** `kasir-bills.ts` notices.rejected: "Server menolak {kind} ({code})" dan kode seperti "nomor struk bentrok" (`kasir-codes.ts:64`). Kasir tidak bisa bertindak atas itu. Perbaikan minimal: "Penjualan {nomor} belum diterima server. Datanya aman di tablet; beri tahu pemilik." Detail kode cukup di admin, layar "Perlu ditinjau".

**P3.**
- Tagihan terbuka tidak bisa membawa diskon: "Hapus diskon dulu; diskon diberikan saat bayar" (`kasir-bills.ts` `hasDiscount`). Kalimatnya membingungkan; tulis "Beri diskon saat membayar, bukan saat menyimpan."
- Metode bayar bawaan: Tunai, Kartu (EDC), Transfer, Kasbon (`0026_qris_intents_orphans.sql` trigger). Empat tab di layar bayar usaha baru. Tunai terpilih, jadi tidak menambah ketukan, tetapi untuk warung pertimbangkan hanya Tunai dan Kasbon aktif, sisanya dinyalakan di Pengaturan.
- "Mode latihan" di Menu hanya untuk yang berizin; baik.
- Kolom cari dengan tulisan "SKU, atau barcode" boleh; "Pindai" tampil hanya bila kamera bisa membaca barcode; baik.

### 2.3 Admin

| Alur | Langkah | Catatan |
|---|---|---|
| Tambah produk | Produk, Tambah, nama, harga, Simpan = 4 ketukan, 2 isian | Baik. Teks pengantar `catalog.ts:54` ("disimpan per varian ... varian bawaan") jargon: ganti "Cukup nama dan harga. Yang lain boleh diisi nanti." |
| Impor | Produk, Impor, unduh templat, pilih berkas, pilih dua opsi ("Jika ada baris yang salah", "Jika SKU sudah ada"), Periksa, Simpan = wizard 3 layar | Dua pilihan wajib di wizard menambah beban. Beri bawaan ("Simpan yang benar saja", "Lewati") dan sembunyikan di "Opsi lanjutan" |
| Stok / opname | Stok, Opname, Mulai, isi jumlah, Selesaikan | Sesuai F12; "opname" istilah lazim retail Indonesia, tetapi tambahkan padanan "hitung stok" di judul |
| Laporan | satu halaman, 6 tab (Ringkasan, Per produk, Metode bayar, Shift & kasir, Kasbon, Per outlet) | Baik; "Per outlet" tampil di usaha satu outlet? Sembunyikan bila outlet tunggal |
| Staf/PIN | Staf, Tambah, nama, peran, PIN + ulang PIN, Simpan | Sesuai; batas diskon per orang ada di form (lihat P3) |
| Pasang perangkat | Perangkat, Buat kode pasang, (outlet), PERAN, Buat kode, ketik 6 angka di tablet | Kolom Peran (kasir, layar pelanggan, layar antrean, kios, layar dapur) selalu tampil walau 95% pengguna hanya kasir. Sembunyikan di "Jenis perangkat lain" |
| Pengaturan | 6 tab: Uang, Metode pembayaran, Kasir, Struk, Usaha, Outlet | Baik. Struk punya 5 saklar + pratinjau; sesuai CORE-21 |
| Langganan | halaman terpisah dari Modul | Lihat P2-11 |

**P1-3. Navigasi admin: 18 butir (pemilik, semua modul mati), 28 (semua menyala), dan item non-modul yang seharusnya tersembunyi.**
Hitungan dari `apps/web/src/lib/shell/nav.ts`:
- Utama (3): Ringkasan, Transaksi, Laporan.
- Penjualan (6 tanpa modul): Produk, Stok, Pelanggan, Shift & Kas, **Pembayaran QRIS** (`nav.ts:194`), **Rekonsiliasi** (`nav.ts:196-202`). Dengan modul: +Meja, Pesan QR, Bahan baku, Pembelian, Dapur, Absensi, Akuntansi, Pesanan online, Loyalti, Broadcast, Marketplace (+11 menjadi 17).
- Usaha (9): Staf, Perangkat, **Perlu ditinjau** (`nav.ts:218`), Modul, Langganan, Log audit, **Data & akses**, **Integrasi** (`nav.ts:238`), Pengaturan.
Masalah:
1. Rekonsiliasi (PKG-03, mencocokkan pencairan penyedia), Integrasi (kunci API dan webhook), dan Pembayaran QRIS (pembayaran yatim) bukan kebutuhan pemilik warung dan tidak ditandai modul, jadi muncul selalu. QRIS bahkan mati bawaan (`0026_qris_intents_orphans.sql`), tetapi menunya terlihat.
2. Grup "Penjualan" menampung Absensi, Akuntansi, Broadcast, Bahan baku, Pembelian: bukan penjualan.
3. Ikon dipakai ganda ("cash" untuk Shift, QRIS, Rekonsiliasi, Langganan; "staff" untuk Log audit), jadi menu sulit dibedakan sekilas.
4. "Perlu ditinjau" tidak menjelaskan apa yang ditinjau.
5. Tidak ada pencarian atau pelipatan grup; pada 28 butir layar laptop harus menggulir.
Perbaikan minimal:
- Jadikan `reconcile`, `integrations`, dan `payments` (yatim) muncul hanya bila relevan: tandai `module: "payments.reconcile"` / `"platform.public_api"` (modul kecil atau penanda fitur), atau pindahkan ketiganya ke satu halaman "Lainnya" di grup Usaha. `payments` cukup ditautkan dari Pengaturan > Metode pembayaran saat QRIS menyala, dan dari kartu peringatan di Ringkasan bila ada pembayaran yatim.
- Gabungkan "Log audit", "Data & akses", "Integrasi", "Perlu ditinjau" menjadi satu butir "Keamanan dan data" dengan tab (atau satu butir "Lainnya").
- Pecah grup: **Utama** (3), **Jualan** (Produk, Stok, Pelanggan, Shift & Kas), **Tambahan** (semua modul, tampil hanya bila ada yang menyala; grup menghilang bila kosong), **Usaha** (Staf, Perangkat, Pengaturan, Modul & Langganan, Lainnya).
- Targetkan 12 butir untuk usaha tanpa modul. Target kompetitor tidak dikutip di sini; patokannya prinsip 2 dan 6.

**P2-9. Modul dan Langganan memisah tempat menyalakan modul.** `/admin/modul` ("Nyalakan") dan `/admin/langganan` (bagian Modul: "Coba 14 hari" / "Aktifkan" / "Perpanjang", `billing.ts` modules.*) mengatur modul yang sama dengan kata kerja berbeda. Pengguna tidak tahu bahwa "Nyalakan" pertama memulai hitung mundur 14 hari. Perbaikan minimal: satu tempat. Di `/admin/modul`, tombol berbunyi "Coba gratis {n} hari" saat pertama dan teks "Setelah itu Rp.. per bulan" (harga dari server); Langganan hanya menampilkan ringkasan tagihan dan tautan "Kelola modul".

**P2-10. Halaman Modul datar dan tanpa petunjuk kapan perlu.** `modul/+page.svelte:44-79`: daftar 12 modul urut server dengan satu kalimat (dua modul tanpa deskripsi sama sekali: Layar dapur dan Pesanan online, karena tidak ada di `platform.ts:28-77`; modul contoh `insights.daily_tally` ("Penjualan harian per jam") ikut tampil sebagai modul biasa). Perbaikan minimal: kelompokkan dengan judul (Restoran dan kafe, Stok dan keuangan, Pelanggan, Penjualan online), tambahkan `known` untuk `fnb.kitchen` dan `sales.online_orders`, tandai syarat ("Butuh Meja") dengan tautan, dan tampilkan hanya modul yang relevan dengan jenis usaha di bagian atas ("Disarankan untuk Kafe dan restoran"). Sembunyikan modul demo di produksi.

**P3.**
- `integrations.ts:5` memuat jalur repo "docs/integrations/public-api.md" di UI. Ganti tautan ke panduan atau hapus.
- Kata "Penyedia", "Rute penyedia", "Pembayaran yatim", "pencairan" (`reconcile.ts`, `payments.ts`): istilah finansial teknis. "Yatim" sebaiknya "Pembayaran tanpa penjualan".
- Sapaan tidak konsisten: "kamu" (`reconcile.ts:4`, `kasir-bills.ts` held) dan "Anda" di tempat lain.
- "Shift & Kas" (nav) vs "Shift dan kas" (kasir): satu bentuk.
- "Broadcast WhatsApp" dan "Marketplace" memakai kata Inggris; padanan: "Siaran WhatsApp", "Toko marketplace" (atau biarkan sebagai nama merek yang dikenal pengguna; putuskan sekali).

### 2.4 Ringkasan pemilik (HP)

Layar `/owner` memuat penjualan hari ini dibanding kemarin, peringatan (tablet belum sinkron, selisih kas, kasbon jatuh tempo, perlu ditinjau, pembayaran yatim), dan daftar shift. Sudah ringkas dan sesuai tujuan (prinsip 10). Catatan:
- **P3**: peringatan "pembayaran yatim" dan "perlu ditinjau" di HP sebaiknya satu kalimat jelas dengan satu tombol; periksa kata "yatim" (lihat 2.3).
- **P3**: `TrialBanner` (`owner/+page.svelte:154`, `(admin)/+layout.svelte:120`) muncul di atas halaman; pastikan hanya saat masa coba menyisakan kurang dari 3 hari (sesuai `module-system.md` bagian 4.4), bukan sepanjang masa coba.

### 2.5 Modul

Yang baik: modul mati tidak meninggalkan jejak di kasir (periksa slot satu per satu: Meja, Pesan QR, Pesanan online, Loyalti, Dapur, Absensi). Semua modul menyala tanpa pengaturan wajib. Modul Meja tidak mewajibkan memilih meja (chip "Pilih meja" opsional dan hanya muncul bila outlet punya meja, `table-badge.svelte:49`). Loyalti hanya menggambar saat ada pelanggan atau promo yang berlaku (`header.svelte`). Tidak ada langkah tambahan pada jalur 3 ketukan.

Catatan terhadap "modul menyala, apakah alur minimal":
- Meja: butuh tambah meja di admin lebih dulu; tanpa itu modul menyala tetapi tidak terlihat apa-apa di kasir (baik untuk prinsip 2, tetapi pemilik mengira rusak). Setelah Nyalakan, arahkan ke "Tambah meja pertama" (toast dengan tautan, atau langkah "Mulai" di halaman modul).
- Pesan QR bergantung Meja (`platform.ts:41`): dependensi sudah dijaga server (409 `module_dependency_missing`) dan pesan jelas. Baik.
- Dapur: tanpa perangkat berperan "Layar dapur" modul tidak berguna; tampilkan petunjuk di halaman Dapur.

**P3 (kode).** Modul contoh `example.note` ikut dikirim di bundel produksi (`apps/pos/src/lib/modules/index.ts:5,13`, `modules/example/`). Hapus dari registri produksi (tetap boleh di tes).

### 2.6 Keadaan kosong, offline, dan kata membingungkan

- Baik: tablet offline menjual terus; indikator sinkron selalu di pojok; QRIS offline menjelaskan "Butuh internet" dan metode lain tetap aktif; kasir terblokir "Pengaturan usaha belum termuat" menjelaskan penyebab dan jalan keluar.
- **P1-4. Layar PIN kosong dan salah menyebut menu** (lihat P1-1).
- **P2-3** layar kasir tanpa produk.
- **P2**: "Kasir belum bisa dibuka. Muat ulang halaman ini" (`kasir.ts:6`) untuk pengguna tablet awam; tambahkan tombol "Muat ulang".
- **P3**: istilah campur: "Pesanan" (keranjang) vs "Tagihan" (disimpan) vs "Transaksi" (riwayat/admin) vs "Penjualan"; prinsip 7 memakai "Tagihan" untuk open bill. Pertahankan: Pesanan = yang sedang dibuat, Tagihan = yang disimpan, Transaksi = yang sudah dibayar, dan jangan memakai "Penjualan" untuk ketiganya.
- **P3**: "Lacak stok" (`catalog.ts:67`), "Bebas pajak", "SKU", "Varian bawaan" (`catalog.ts:75`) boleh, tetapi tambahkan petunjuk satu baris untuk "Lacak stok".

## 3. Menyimpang dari tujuan ("drift")

Hal-hal yang membuat aplikasi lebih rumit dari yang dimaksud:

1. **Onboarding meminta data internal** (kode outlet, zona waktu, jenis usaha tanpa efek) dan memecah pemasangan tablet ke dua aplikasi dengan login ulang, tanpa PIN pemilik. Kebalikan dari G1 PRD ("kurang dari 10 menit tanpa bantuan").
2. **Nav admin tumbuh karena fitur Tahap 3 ditambahkan sebagai menu tetap** (Rekonsiliasi, Integrasi, Pembayaran QRIS, Perlu ditinjau, Data & akses), bukan sebagai modul. Ini melanggar maksud sistem modul: yang tidak dipakai tidak terlihat.
3. **Bawaan yang lebih berat dari kebutuhan warung kecil**: shift wajib, pemilih jenis pesanan, empat metode bayar, tombol Tagihan/Simpan selalu tampil. Prinsip 6 ("bawaan yang masuk akal") bergantung pada jenis usaha, tetapi jenis usaha tidak mengubah bawaan apa pun.
4. **Dua tempat menyalakan modul** (Modul dan Langganan) dan tiga jenis masa coba (paket Tumbuh, modul 14 hari, pemberitahuan 3 hari) yang harus dipahami pemilik.
5. **Menu kasir selalu memuat "Antrean"**, dan peran perangkat (kios, layar antrean, layar pelanggan, layar dapur) selalu ada di dialog kode pasang.
6. **Pesan teknis ke kasir** (kode penolakan server) dan pesan bagi pemilik berisi istilah finansial teknis ("yatim", "pencairan", "rute penyedia").
7. **Halaman Modul tanpa panduan**: 12 modul, dua tanpa deskripsi, satu modul demo, urutan acak.

## 4. Daftar perbaikan berurutan (maksimum 25, siap dikerjakan)

P1 (wajib):
1. Buat PIN pemilik pada pemasangan K1 tanpa kode: tambah langkah "Buat PIN" di `owner-enroll.svelte`, panggil endpoint atur PIN staf milik sendiri sebelum sesi pemilik berakhir. Sesuaikan `docs/specs/devices.md` dan `docs/ux/flows.md` F1.
2. Perbaiki teks `apps/pos/src/lib/messages/pin.ts:36`: "menu Tim" menjadi "menu Staf"; tambah tautan ke admin.
3. `/mulai`: hanya nama usaha dan jenis usaha; outlet pertama otomatis (nama = nama usaha, kode dari `suggestOutletCode`), zona waktu otomatis dengan tautan "Ubah". Edit `mulai/+page.svelte:129-160` dan `rules.ts` `validateBusiness`.
4. Nav admin: sembunyikan atau gabungkan Rekonsiliasi, Integrasi, Pembayaran QRIS, Perlu ditinjau, Log audit, Data & akses (`nav.ts:194-244`). Target maksimal 12 butir tanpa modul; grup "Tambahan" untuk modul.

P2 (sebaiknya):
5. Hapus "Ulangi password" di daftar; beri tombol tampilkan password (`daftar/+page.svelte:121`).
6. Jadikan jenis usaha berarti: `retail`, `service`, `other` memakai `order_types_enabled=false`; `retail`/`other` memakai `require_shift=false`. Ubah `tenancy.sql.go:106` (atau layanan `tenancy.go`) agar mengisi kolom bawaan sesuai preset; tulis di `docs/specs/tenancy.md` dan CORE-11 aturan 6. Bila tidak jadi: hapus pertanyaan jenis dari onboarding.
7. Layar kasir tanpa produk: pesan yang menunjuk admin, menu Produk (`kasir.ts:88-89`, `product-grid.svelte:34-45`), dan tombol bagi pemilik.
8. Simpan tagihan: nama otomatis ("Tagihan 3"), edit boleh (`bill-layer.svelte:121,132`, `kasir-bills.ts`).
9. Sembunyikan menu "Antrean" bila tidak ada perangkat layar antrean atau modul dapur (`kasir/+page.svelte:651`).
10. Satukan tempat nyalakan modul: halaman Langganan menjadi ringkasan; tombol modul hanya di `/admin/modul` dengan kalimat "Coba gratis {n} hari, setelah itu {harga}".
11. Halaman Modul: kelompokkan, saran sesuai jenis usaha, lengkapi `known` untuk `fnb.kitchen` dan `sales.online_orders` (`platform.ts:28-77`), tandai syarat, sembunyikan modul demo.
12. Impor produk: beri bawaan pada dua opsi wizard dan lipat ke "Opsi lanjutan" (`imports.ts` options.*).
13. Dialog kode pasang: lipat kolom Peran (`perangkat/+page.svelte:298-301`), bawaan Kasir.
14. Refund: minta PIN supervisor sebelum membuka form refund bila izin kurang (`kasir/+page.svelte:326-344`).
15. Daftar "Mulai berjualan": ganti langkah menjadi Produk, Buat PIN dan pasang tablet, Coba jual (`admin/+page.svelte:48-56`, `home.ts:57-73`).
16. Pesan penolakan server di kasir: ganti "{kind} ({code})" dengan kalimat tindakan; kode hanya di admin (`kasir-bills.ts` notices, `kasir-codes.ts`).
17. Pemasangan K1: hilangkan login ulang atau sediakan tautan langsung dari admin (`pasang/+page.svelte`, `home.ts:62-66`).
18. Beri default pembayaran usaha baru lebih ringan: Tunai dan Kasbon aktif, Kartu dan Transfer dinyalakan di Pengaturan (trigger `default_payment_methods`); atau biarkan dan catat sebagai keputusan.

P3 (rapi-rapi):
19. Hapus modul contoh dari registri produksi (`apps/pos/src/lib/modules/index.ts:5,13`).
20. Ikon unik per menu admin (hentikan memakai "cash" dan "staff" untuk 3-4 menu).
21. Satukan sapaan ("Anda"), "Shift dan kas", dan kata "Pesanan/Tagihan/Transaksi" (lihat 2.6).
22. Ganti "Pembayaran yatim" menjadi "Pembayaran tanpa penjualan"; sederhanakan teks rekonsiliasi (`payments.ts`, `reconcile.ts`).
23. Hapus jalur repo dari teks UI (`integrations.ts:5`).
24. Sembunyikan "Per outlet" di Laporan dan di Ringkasan pemilik untuk usaha satu outlet.
25. Teks pengantar form produk: "Cukup nama dan harga" (`catalog.ts:54`); tambah tombol "Muat ulang" pada `kasir.ts:6`.

## 5. Yang disarankan dites ulang setelah perbaikan

- Uji ujung ke ujung onboarding (daftar sampai penjualan pertama) dengan penghitung ketukan dan stopwatch, target di bawah 10 menit (G1) dan tanpa pindah ke admin untuk PIN.
- Uji nav: snapshot jumlah butir untuk peran pemilik, manajer, supervisor, kasir, dengan semua modul mati dan menyala (`apps/web/src/lib/shell/nav.test.ts`).
- Uji kasir tanpa modul: snapshot Menu kasir dan baris tombol keranjang; tidak ada butir yang tidak berguna untuk usaha tersebut.
- Tinjauan terpisah atas perubahan P1-1 karena menyentuh PIN dan pemasangan perangkat (aturan 6 di `AGENTS.md`).

## Status perbaikan (kasir)

Dikerjakan 9 Des 2026 (sisi kasir, `apps/pos` dan API tipis).

| Butir | Status | Catatan |
|---|---|---|
| P1-1 PIN pemilik saat pasang tanpa kode | Selesai | Langkah "Buat PIN Anda" (6 angka, dua kali) di `owner-enroll.svelte`, tampil bila pemilik belum punya PIN; dilewati bila sudah. Memakai `PATCH /v1/staff/{id}` yang sudah ada (hash argon2id, keunikan, audit tetap). Satu tambahan kecil di API: `member_id` pada `GET /v1/auth/session` (aditif). Urutannya PIN dulu, baru pasang, agar pasang yang gagal tidak membuang token. Tes integrasi `TestOwnerPinWhilePairing`. Perlu tinjauan agen terpisah (PIN dan pasang perangkat). |
| P1-1 hilangkan login ulang pemilik | Tidak dikerjakan | Tidak aman dikerjakan tanpa jalur serah-terima token sekali pakai dari admin ke aplikasi kasir (permukaan autentikasi baru, beda origin). Dicatat untuk P2-4 sisi admin. |
| P1-2 nama menu salah di layar PIN kosong | Selesai | "menu Staf, pilih nama, lalu Atur PIN" (`messages/pin.ts`). |
| P2-3 layar kasir tanpa produk | Selesai | Pesan menunjuk admin menu Produk, plus tautan "Buka admin Produk" bila alamat web terpasang. Tombol "Tambah produk cepat" tidak dikerjakan. |
| P2-6 simpan tagihan | Selesai | Nama terisi "Tagihan N" (`cashier/bill-names.ts`), cukup ketuk Simpan; modul Meja tetap menang. |
| P2-7 menu Antrean | Sebagian | Tampil hanya bila modul `fnb.kitchen` menyala. Sinyal "ada layar antrean terpasang" belum ada di tablet kasir (perangkat lain tidak disinkronkan); butuh entitas sinkron baru. Dua bagian lain P2-7 (pemilih jenis pesanan, tombol Tagihan/Simpan) bukan lingkup ini. |
| P2-8 pesan "Server menolak {kind} ({code})" | Selesai | Kalimat tindakan tanpa kode: "... belum diterima server. Datanya aman di tablet; beri tahu pemilik." |
| P2 #14 refund: PIN supervisor di awal | Dibatalkan | Awalnya PIN-dulu, dikembalikan ke urutan formulir lalu PIN (review-wave9 M2): supervisor harus melihat nomor struk dan jumlah yang ia setujui. Teks persetujuan kini memuat keduanya. |
| P3 kalimat diskon tagihan terbuka | Selesai | "Beri diskon saat membayar, bukan saat menyimpan." |
| P3 `kasir.ts:6` tombol Muat ulang | Selesai | Layar "Kasir belum bisa dibuka" punya tombol Muat ulang. |
| P3 hapus modul contoh dari produksi | Tidak dikerjakan | `modules/index.ts` sedang diubah agen lain. |

## Status perbaikan (onboarding & admin)

Dikerjakan 9 Des 2026. Semua perubahan di `apps/web`, `apps/api/internal/core/tenancy`, `docs`; tidak ada migrasi.

| Butir | Status | Catatan |
|---|---|---|
| P1-3 `/mulai` hanya nama dan jenis | Selesai | Outlet pertama dibuat server (nama = nama usaha, kode turunan nama, cadangan `UTM`, id UUIDv7 server). Zona waktu tebakan peramban (WIB/WITA/WIT) dengan tautan "Ubah". `outlet` jadi opsional di OpenAPI; klien lama yang mengirim outlet lengkap tetap dilayani. Tes: `TestReducedSignUpAndPresetDefaults`, `TestFirstOutletIsFilledWhenTheSignUpSentNone` |
| P2-6 jenis usaha berarti | Selesai | Bawaan saat usaha dibuat: kafe dan restoran `order_types_enabled` dan `require_shift` nyala; retail, jasa, lainnya mati. Tidak menimpa pilihan pemilik saat preset diganti. Asumsi dicatat di `docs/PROJECT.md`; spek `tenancy.md` (CORE-01, 02) dan `sales.md` (CORE-11 aturan 6) diperbarui |
| P1-4 nav admin | Selesai | Pemilik, semua modul mati: 12 butir (3 Utama, 4 Jualan, 5 Usaha). Grup **Tambahan** hanya ada bila ada modul menyala. Langganan, Perlu ditinjau, Pembayaran QRIS, Cocokkan pembayaran, Log audit, Data dan akses, Integrasi ada di satu butir **Lainnya** (`/admin/lainnya`, tiap butir satu kalimat). Ikon unik per butir. Izin tetap menyaring. Tes di `nav.test.ts` |
| P2-5 ulang password | Selesai | `/daftar` dan `/lupa-password` memakai tombol Tampilkan password |
| P2-10 satu tempat nyalakan modul | Selesai | `/admin/modul` satu-satunya; Langganan menaut ke sana dan hanya menyimpan tombol bayar. Kalimat masa coba sebelum tombol; "Coba gratis N hari" bila penagihan berlaku; `BILLING_ENFORCE` mati: "Selama masa uji coba aplikasi ini, semua modul gratis" |
| P2-11 halaman Modul | Selesai | Dikelompokkan per kategori (Restoran dan kafe didahulukan untuk jenis fnb), deskripsi lengkap termasuk Layar dapur dan Pesanan online, modul demo bertanda "Contoh" di grup terakhir. Syarat modul ("Butuh Meja") tetap di kalimat deskripsi dan dijaga server |
| P2-12 impor produk | Selesai | Bawaan "Simpan yang benar saja" dan "Lewati"; keduanya dilipat di "Opsi lanjutan" |
| P2-13 kode pasang | Selesai | Kolom Peran dilipat di "Opsi lain (jenis tablet)", bawaan Kasir |
| P2-15 Mulai berjualan | Selesai | Produk, Pasang tablet kasir, Coba jual satu produk (selesai bila ada penjualan hari ini atau kemarin). "Tambah kasir" jadi catatan tidak wajib |
| P3-22, 23 istilah teknis | Selesai | "Yatim" jadi "Pembayaran tanpa penjualan"; "pencairan" jadi "uang masuk"; Rekonsiliasi jadi "Cocokkan pembayaran"; jalur repo di teks Integrasi diganti; "kamu" jadi "Anda" |
| P3-21 kata konsisten | Sebagian | "Shift dan kas", "Siaran WhatsApp", "Toko marketplace" di admin; sisi kasir bukan bagian pekerjaan ini |
| P3-20 ikon | Selesai | Lihat P1-4 |
| P3-24 Per outlet | Sudah ada | Tab Per outlet sudah tersembunyi untuk satu outlet (`visibleTabs`) |
| P3-25 teks form produk | Selesai | "Cukup nama dan harga. Yang lain boleh diisi nanti."; "Lacak stok (hitung sisa barang)"; "Opname (hitung stok)" |
| P2-18 metode bayar bawaan | Tidak dikerjakan | Butuh migrasi (pemicu `default_payment_methods`); menunggu keputusan |
| P2-4 login ulang pasang K1, P1-1 PIN | Bukan bagian ini | Dikerjakan agen sisi kasir |

Catatan uji: `go test ./internal/core/tenancy`, tes integrasi tenancy, `bun test src` (web), `svelte-check`, `biome`. Playwright `e2e` (platform, web, login) dijalankan; kegagalan yang tersisa ada di jalur yang tidak disentuh perubahan ini (redirect `next` setelah masuk, ukuran bundel, panggilan produk di beranda palsu).
