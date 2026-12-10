# DESIGN.md

Bahasa visual produk: warna, huruf, ukuran, komponen, dan tata letak per permukaan. Agent dan engineer membaca berkas ini sebelum membuat atau mengubah tampilan apa pun di `apps/pos`, `apps/web`, atau `packages/ui`.

| | |
|---|---|
| Sumber | Kanvas desain "POS Resto — 6 layar (Edmi UI, orange)", 6 Des 2026: https://claude.ai/artifact/RRCz3zVYdSZbZ3K86ugmwP |
| Status | Acuan visual MVP. Nilai token di sini adalah nilai di kanvas; yang berbeda dari kanvas ditandai **Keputusan** |
| Pembagian tugas | **Perilaku** layar (tiga ketukan, offline, kata, ukuran sentuh minimum) ada di `docs/ux/ux-principles.md`. **Tampilan** ada di sini. Jika bertentangan, `docs/ux/ux-principles.md` menang dan berkas ini yang diperbaiki |
| Nama di desain | "santap" dan "Warung Sore" adalah nama kerja dan usaha contoh. Nama produk belum diputuskan (`docs/delivery/open-questions.md` Q2) |

---

## 1. Karakter

Tenang, padat, dan jelas soal uang. Tampilan ini dipakai delapan jam sehari di bawah lampu terang, jadi ia tidak boleh ramai.

1. **Dasar hangat, bukan putih dingin.** Latar `#F5F4F0`, panel putih, garis tipis hangat. Tidak ada gradien, tidak ada bayangan besar.
2. **Satu warna untuk aksi.** Oranye (`accent`) hanya untuk tindakan utama, pilihan aktif, dan sorotan data hari ini. Jika semuanya oranye, tidak ada yang penting.
3. **Angka selalu monospace.** Semua rupiah, jumlah, jam, nomor pesanan, dan persentase memakai JetBrains Mono dengan angka tabular, supaya kolom rata dan angka tidak melompat saat berubah.
4. **Status selalu berteks.** Warna status selalu disertai titik dan label ("Dimasak", "Siap diambil"), tidak pernah warna saja.
5. **Ukuran mengikuti jarak mata.** Admin di laptop padat (tinggi kontrol 32 px); kasir di tablet lebih besar; kiosk dan monitor pelanggan paling besar. Lihat bagian 5.

---

## 2. Token

Token ditulis sekali di `packages/ui/src/tokens.css` sebagai CSS variables. Komponen memakai token lewat kelas Tailwind, tidak pernah hex langsung. Nama di kolom pertama adalah nama desain. Nama variabel CSS-nya mengikuti edmi-ui dan ada di tabel §2.8 (ADR-0018).

### 2.1 Warna dasar

| Token | Hex | Dipakai untuk | Kontras |
|---|---|---|---|
| `bg` | `#F5F4F0` | Latar halaman | — |
| `surface` | `#FFFFFF` | Panel, kartu, header, tile | — |
| `surface-sunken` | `#FAF9F6` | Kepala tabel, kaki panel total | — |
| `surface-muted` | `#F8F7F4` | Kolom cari | — |
| `track` | `#EDEBE5` | Latar segmented control, latar foto kosong, lintasan bar | — |
| `track-strong` | `#E4E2DA` | Batang pembanding grafik | — |
| `border` | `#E4E2DA` | Garis panel dan kontrol | — |
| `divider` | `#EEECE6` | Garis antar baris di dalam panel | — |
| `border-strong` | `#D9D6CC` | Tombol sekunder, garis putus-putus total | — |
| `text` | `#20201E` | Teks utama | 14,8:1 di `bg` |
| `text-2` | `#4B4A45` | Teks kedua, label total | 8,9:1 di putih |
| `text-3` | `#6B6962` | Meta, label kolom, satuan | 5,5:1 di putih; 5,0:1 di `bg` |
| `icon-faint` | `#A8A49A` | Ikon dekoratif saja (placeholder foto, chevron) | 2,1:1, **jangan untuk teks** |
| `disabled-text` | `#C9C5B9` | Pemisah breadcrumb, segmen grafik ketiga | Dekoratif |

### 2.2 Aksen

| Token | Hex | Dipakai untuk | Kontras |
|---|---|---|---|
| `accent` | `#CE4508` | Isi tombol utama, item navigasi aktif, garis bawah tab aktif, batang data "hari ini", badge jumlah di keranjang | Teks putih 4,7:1 |
| `accent-strong` | `#A93A07` | Garis tepi tombol utama, tautan, teks aksen di atas latar terang, batang puncak | 6,4:1 di putih |
| `accent-hover` | `#7C2A05` | Tautan saat hover | — |
| `accent-soft` | `#FFF4EC` | Latar banner info, chip "Meja 07", status "Dimasak", kategori aktif di kiosk | — |
| `accent-soft-border` | `#F3CDB2` | Garis tepi elemen `accent-soft` | — |
| `accent-soft-text` | `#7C3306` | Teks di dalam banner `accent-soft` | 8,3:1 |
| `brand` | `#F2701E` | Logo usaha, batang "Menu terlaris". **Tidak pernah untuk teks atau isi tombol** | 3,0:1, dekoratif saja |

### 2.3 Status

Setiap status punya latar, teks, dan garis tepi. Teks di atas latarnya lulus 4,5:1.

| Token | Latar | Teks | Tepi | Dipakai untuk |
|---|---|---|---|---|
| `success` | `#EAF5EC` | `#2F7D3F` | `#C6E3CB` | Siap diambil, lunas, tren naik, tag "Baru" |
| `danger` | `#FBEDEA` | `#B4372A` | — | Stok habis atau menipis, tren turun, tunggu terlalu lama, tag "Pedas" |
| `info` | `#EDF1FC` | `#2F55C8` | `#CDD8F6` | Menunggu bayar |
| `warning-text` | — | `#8A5A0A` | — | Stok mendekati batas (5,9:1 di putih) |
| `neutral` | `#F5F4F0` | `#4B4A45` | `#E4E2DA` | Baru, belum diproses |
| `accent` (status) | `#FFF4EC` | `#A93A07` | `#F3CDB2` | Dimasak, menunggu pembayaran |

Pemetaan status pesanan (dashboard, daftar pesanan):

| Status | Token |
|---|---|
| Baru | `neutral` |
| Dimasak | `accent` (status) |
| Siap diambil | `success` |
| Menunggu bayar | `info` |

Tren angka: naik `#2F7D3F`, turun `#B4372A`, tetap `text-3`. Tanda minus memakai `−` (U+2212), bukan `-`.

### 2.4 Navigasi gelap (sidebar admin)

| Token | Hex | Dipakai untuk |
|---|---|---|
| `nav-bg` | `#1C1714` | Latar sidebar |
| `nav-raised` | `#251E1A` | Tombol pindah usaha |
| `nav-line` | `#3A302A` | Tepi tombol, latar badge, avatar |
| `nav-divider` | `#2E2621` | Garis di atas profil |
| `nav-text` | `#C9BFB6` | Item menu (9,8:1) |
| `nav-text-2` | `#A89A8E` | Teks kedua (6,5:1) |
| `nav-label` | `#8E8076` | Judul grup menu (4,7:1) |

### 2.5 Warna grafik dan metode bayar

Urutan tetap supaya warna yang sama selalu berarti hal yang sama:

| Urutan | Hex | Arti tetap |
|---|---|---|
| 1 | `#CE4508` | QRIS / data hari ini |
| 2 | `#4B4A45` | Tunai |
| 3 | `#C9C5B9` | Kartu dan lainnya |
| Pembanding | `#E4E2DA` / `#D9D6CC` | Periode lalu |

Grafik garis grid `#EEECE6`, sumbu `#D9D6CC`. Batang punya sudut atas 2–3 px. Setiap grafik punya `role="img"` dan `aria-label` yang menyebut angka pentingnya.

### 2.6 Huruf

| Token | Keluarga | Bobot | Dipakai untuk |
|---|---|---|---|
| `font-sans` | Instrument Sans, `system-ui` | 400, 500, 600 | Semua teks |
| `font-mono` | JetBrains Mono, `ui-monospace`, dengan `font-variant-numeric: tabular-nums` | 400, 500, 600 | Semua angka (kelas `.m` di kanvas) |
| `font-wordmark` | Sora | 600 | Nama produk dan nama usaha di header kiosk, monitor, menu QR. **Tidak untuk judul halaman** |

Huruf dimuat dari berkas lokal di `packages/ui` (bukan Google Fonts saat berjalan), karena kasir harus tampil sama saat offline.

Skala ukuran (px) dan pemakaiannya:

| Ukuran | Bobot | Tracking | Dipakai untuk |
|---|---|---|---|
| 11 | 400–500 | 0 | Label sumbu (mono), badge kecil, label tab bar HP |
| 12 | 400–500 | 0 | Meta, badge status, catatan di bawah angka |
| 13 | 400–500 | 0 | Teks kedua, tautan kecil, segmented admin |
| 14 | 400–500 | 0 | **Teks badan** semua permukaan kerja; baris tabel; nama produk di kasir |
| 15 | 600 | 0 | Judul panel (`h2`) |
| 16–18 | 500–600 | 0 | Tombol bayar kasir, badan kiosk dan monitor |
| 22 | 500 (mono) | −0,5 | Angka statistik admin, judul HP (`h1`), total di keranjang |
| 26 | 500 | −0,6 | Judul halaman admin (`h1`), judul monitor pelanggan |
| 28–30 | 500 | −0,8 | Angka utama di HP pemilik, judul kiosk |
| 44 | 600 (mono) | −1,5 | Nominal QRIS di monitor pelanggan |

Aturan: judul `h1` berbobot 500 dengan tracking negatif, bukan tebal. Penekanan di badan memakai 600, bukan warna.

### 2.7 Jarak, sudut, bayangan

| Token | Nilai | Kelas Tailwind | Catatan |
|---|---|---|---|
| Jarak | 2, 4, 6, 8, 10, 12, 14, 16, 20, 24, 28 px | `p-0.5` … `p-7` (skala 4 px bawaan, plus `*-[14px]`) | Celah antar panel admin 14; padding panel 14–16; padding halaman admin 20–24; kiosk 24–28 |
| `radius-xs` | 6 px | `rounded-sm` | Badge, tag, chip kecil |
| `radius-sm` | 8 px | `rounded-md` | Tombol, kolom input, item navigasi |
| `radius-md` | 10 px | `rounded-lg` | Segmented control, tile produk, banner, tombol bayar |
| `radius-lg` | 12 px | `rounded-xl` | Panel dan kartu |
| `radius-xl` | 16 px | `rounded-2xl` | Tile kiosk, panel monitor pelanggan, tombol kiosk |
| `radius-pill` | 999 px | `rounded-full` | Status besar di monitor pelanggan |
| `shadow-selected` | `0 1px 1px rgba(0,0,0,.08)` | `shadow-selected` | Segmen terpilih di segmented control |
| `shadow-primary` | `inset 0 1px 0 rgba(255,255,255,.22)` | bawaan tombol `primary` (`--primary-inset`) | Kilau atas tombol utama (kiosk: `inset 0 2px 0 rgba(255,255,255,.2)`) |
| `shadow-float` | `0 1px 2px rgba(0,0,0,.08)` | `shadow-float` | Tombol tambah yang menempel di foto |

Skala `rounded-*` di `tokens.css` sengaja digeser, supaya kelas bawaan komponen edmi (tombol dan input `rounded-md`, kartu `rounded-xl`) langsung menghasilkan nilai di atas.

Tidak ada bayangan lain. Kedalaman dibuat dengan garis dan latar, bukan bayangan.

### 2.8 Token dalam CSS

Sumbernya `packages/ui/src/tokens.css` (ADR-0018, strategi (a)). Nilai DESIGN dimasukkan ke variabel semantik yang sudah dibaca komponen edmi-ui. Kode memakai kelas Tailwind dari nama variabelnya (`--primary` → `bg-primary`, `--muted-foreground` → `text-muted-foreground`). `packages/ui/src/tokens.test.ts` membandingkan tabel ini dengan `tokens.css` dan menghitung kontras. Kalau satu berubah tanpa yang lain, `bun run check` gagal.

| Token desain | Hex | Variabel CSS | Catatan |
|---|---|---|---|
| `bg` | `#F5F4F0` | `--background`, `--stage` | |
| `surface` | `#FFFFFF` | `--card`, `--popover` | |
| `surface-sunken` | `#FAF9F6` | `--surface-sunken` | |
| `surface-muted` | `#F8F7F4` | `--muted` | |
| `track` | `#EDEBE5` | `--secondary` | |
| `track-strong` | `#E4E2DA` | `--accent` | Permukaan hover netral edmi. **Bukan oranye.** |
| `border` | `#E4E2DA` | `--border` | |
| `divider` | `#EEECE6` | `--border-2` | |
| `border-strong` | `#D9D6CC` | `--input` | |
| `text` | `#20201E` | `--foreground`, `--card-foreground`, `--popover-foreground` | |
| `text-2` | `#4B4A45` | `--foreground-2` | |
| `text-3` | `#6B6962` | `--muted-foreground` | |
| `icon-faint` | `#A8A49A` | `--muted-foreground-2` | Dekoratif saja |
| `disabled-text` | `#C9C5B9` | `--disabled-text` | Dekoratif saja |
| `accent` | `#CE4508` | `--primary`, `--brand`, `--sidebar-primary` | Oranye aksi utama |
| `accent-strong` | `#A93A07` | `--primary-strong`, `--brand-text`, `--ring` | Tautan, teks oranye, cincin fokus |
| `accent-hover` | `#7C2A05` | `--primary-hover` | |
| `accent-soft` | `#FFF4EC` | `--brand-soft` | |
| `accent-soft-border` | `#F3CDB2` | `--brand-soft-border` | |
| `accent-soft-text` | `#7C3306` | `--brand-soft-text` | |
| `brand` | `#F2701E` | `--logo` | Logo dan batang dekoratif, tidak pernah teks |
| `success-bg` | `#EAF5EC` | `--success-soft` | |
| `success` | `#2F7D3F` | `--success-text`, `--success` | `--success` juga isi badge; teks putih 5,1:1 |
| `success-border` | `#C6E3CB` | `--success-border` | |
| `danger-bg` | `#FBEDEA` | `--destructive-soft` | |
| `danger` | `#B4372A` | `--destructive`, `--destructive-text` | |
| `info-bg` | `#EDF1FC` | `--info-soft` | |
| `info` | `#2F55C8` | `--info-text`, `--info` | |
| `info-border` | `#CDD8F6` | `--info-border` | |
| `warning-text` | `#8A5A0A` | `--warning-text` | |
| `nav-bg` | `#1C1714` | `--sidebar` | |
| `nav-raised` | `#251E1A` | `--sidebar-accent` | |
| `nav-line` | `#3A302A` | `--sidebar-border` | |
| `nav-divider` | `#2E2621` | `--nav-divider` | |
| `nav-text` | `#C9BFB6` | `--sidebar-foreground`, `--sidebar-accent-foreground` | |
| `nav-text-2` | `#A89A8E` | `--nav-text-2` | |
| `nav-label` | `#8E8076` | `--nav-label` | |
| `chart-1` | `#CE4508` | `--chart-1` | QRIS / data hari ini (§2.5) |
| `chart-2` | `#4B4A45` | `--chart-2` | Tunai |
| `chart-3` | `#C9C5B9` | `--chart-3` | Kartu dan lainnya |
| `chart-compare` | `#D9D6CC` | `--chart-4` | Periode lalu |

Status `neutral` memakai `--background`, `--foreground-2` dan `--border`. Status `accent` memakai `--brand-soft`, `--brand-text` dan `--brand-soft-border`.

Tambahan dari edmi yang tidak punya padanan di DESIGN. Boleh dipakai hanya dengan aturan berikut:

| Variabel | Hex | Aturan |
|---|---|---|
| `--warning` | `#E39A3D` | Isi dekoratif (ikon, batang). Teks di atasnya wajib `--foreground`; teks putih hanya 2,3:1 |
| `--warning-soft` | `#FCEFD9` | Latar badge peringatan, teks `--warning-text` |
| `--chart-5` | `#2F55C8` | Seri grafik kelima, hanya jika empat seri tetap sudah terpakai |
| `--primary-hi`, `--brand-hi`, `--destructive-*` (hi/edge/lip) | — | Hanya untuk fitur elevation edmi, yang tidak dipakai di layar produk |

Huruf: `--font-sans` (Instrument Sans), `--font-mono` (JetBrains Mono), `--font-wordmark` (Sora), semua dari berkas lokal. Angka memakai kelas `num` (mono + `tabular-nums`).

---

## 3. Komponen

Semua komponen tinggal di `packages/ui` dan memakai elemen asli (`<button>`, `<a href>`, `<input>` dengan `<label>`). Tinggi di bawah adalah nilai di kanvas per kepadatan; kasir dan kiosk memakai kolom "Sentuh".

### 3.1 Tombol

| Varian | Tampilan | Admin | Sentuh (kasir) | Kiosk |
|---|---|---|---|---|
| Utama | Isi `accent`, tepi `accent-strong`, teks putih 600, `shadow-primary` | 32 | 56 (bayar) | 72 |
| Sekunder | Putih, tepi `border-strong` atau `border`, teks `text` 500 | 32 | 48 | 72 |
| Teks | Tanpa latar, teks `accent-strong` 500 ("+ Catatan untuk dapur") | 32 | 48 | — |
| Ikon | Kotak putih bertepi, ikon garis 16–18 px, wajib `aria-label` | 32 | 48 | 54 |

Satu tombol utama per area. Tombol bayar menampilkan nominal di dalamnya dengan mono: `Bayar  Rp158.400`.

### 3.2 Segmented control

Wadah `track`, padding 2 px, sudut `radius-md`. Segmen terpilih: putih, 500–600, `shadow-selected`. Segmen lain: transparan, `text-2`. Dipakai untuk rentang tanggal (Hari ini · 7 hari · 30 hari), jenis pesanan (Makan di sini · Bawa pulang), dan metode bayar di keranjang (`role="radiogroup"`). Badge jumlah di dalam segmen memakai mono `accent-strong` ("Antrean 3").

### 3.3 Tab kategori

Baris putih bertepi bawah, tombol `role="tab"` setinggi 44 (kasir: 48), tanpa latar. Aktif: teks `text` 600 dengan garis bawah `inset 0 -2px 0 accent`. Jumlah item di sebelah label dalam mono 12 `text-3`. Bergulir horizontal, tidak membungkus.

Kiosk memakai versi vertikal: kolom 168 px, tombol 68 px, aktif berlatar `accent-soft` dengan garis kiri `inset 3px 0 0 accent`.

### 3.4 Kolom cari

Latar `surface-muted` (HP: `bg`), tepi `border`, ikon kaca pembesar 14–16 px, `<input>` dengan `aria-label`. Admin menampilkan pintasan `⌘K` sebagai keycap mono kecil.

### 3.5 Panel dan kartu

Putih, tepi `border`, sudut `radius-lg`, padding 14–16. Kepala panel: `h2` 15/600 di kiri, tautan atau satuan 12–13 di kanan. Baris di dalam panel dipisah `divider`. Panel tidak pernah bertumpuk di dalam panel.

### 3.6 Strip statistik

Satu panel dengan grid sel sama lebar, dipisah garis kiri `divider` (bukan kartu terpisah). Isi sel: label 13 `text-3`, angka mono 22/500, baris perubahan mono berwarna tren + catatan `text-3` ("+12,4% vs Sen lalu"). HP: satu angka besar 28 di atas, tiga sel kecil di bawah.

### 3.7 Tabel

Kepala `surface-sunken`, 12/500 `text-3`. Sel padding 9×12, garis bawah `divider`, `white-space: nowrap`. Angka rata kanan dan mono. Tabel lebar dibungkus `overflow-x: auto`; di HP tabel diganti daftar baris (lihat dashboard HP).

### 3.8 Badge status

Chip 12 px, sudut 6, padding 2×8, latar + teks + tepi dari token status, didahului titik 6 px `currentColor`. HP boleh tanpa latar (titik + teks berwarna).

### 3.9 Banner info

Latar `accent-soft`, tepi `accent-soft-border`, teks `accent-soft-text`, ikon lingkaran, `role="status"`. Kalimat pertama tebal (apa yang terjadi), lalu apa artinya, lalu satu tautan tindakan. Contoh: **QRIS masih mode uji.** Data bisnis sedang diperiksa… · Lihat status.

### 3.10 Tile produk

| Permukaan | Bentuk |
|---|---|
| Kasir | Tombol putih tanpa foto, min-tinggi 76, grid `minmax(168px, 1fr)`, celah 8. Nama 14/500, harga mono 13 `text-2`. Stok menipis: "sisa 6" merah. Di keranjang: tepi `accent` 1 px + `inset 0 0 0 1px accent` dan badge jumlah oranye di pojok kanan atas |
| Kiosk | Kartu 3 kolom, foto 150 px di atas, nama 18/500, harga mono 17, tag di kanan. Di keranjang: tepi 2 px dan badge 36 px |
| Menu QR | Baris daftar: teks di kiri, foto 88×88 di kanan dengan tombol `+` 36 px menempel di sudut; setelah ditambah berubah jadi stepper oranye; "Habis" menggantikan tombol dan teks diredupkan |

Kasir sengaja tanpa foto: lebih banyak menu terlihat dan lebih cepat dipindai. Foto hanya untuk pelanggan (kiosk, menu QR).

### 3.11 Stepper jumlah

Wadah `bg` sudut 8–12, tombol `−` dan `+` tanpa latar dengan `aria-label` ("Kurangi", "Tambah"), angka mono 600 di tengah. Tinggi tombol: kasir 48 (lihat bagian 8), kiosk 52, menu QR 28 di dalam stepper oranye.

### 3.12 Panel keranjang (kasir)

Kolom kanan min 360 px. Atas: judul meja atau pesanan + meta mono (`#0087 · 2 tamu`) + tombol sekunder kecil. Tengah: baris item (nama, harga satuan mono 12, stepper, total baris mono rata kanan); keadaan kosong berupa satu kalimat tindakan. Bawah: subtotal, pajak, garis putus-putus, Total mono 22/600, metode bayar, tombol Bayar, dua tombol sekunder.

### 3.13 Navigasi

| Permukaan | Bentuk |
|---|---|
| Admin | Sidebar gelap 220 px: wordmark, tombol pindah usaha (avatar huruf `brand`), grup menu berlabel, item 34 px dengan ikon 16 px, aktif berisi `accent`, badge jumlah mono, profil di bawah |
| HP pemilik | Tab bar bawah 5 kolom, item min 50 px, ikon 20 + label 11; aktif `accent-strong` 600 |
| Kasir | Header satu baris: wordmark, outlet dan nomor kasir, jenis pesanan, cari, nama kasir aktif + jam shift, menu lain |

### 3.14 Ikon

Ikon garis dari Phosphor (`phosphor-svelte`, bobot `regular`, diimpor per ikon), karena edmi-ui memakainya (ADR-0018). Warna `currentColor`, `aria-hidden="true"` jika ada label teks. Ukuran 14–16 (admin), 18–20 (HP), 22–30 (placeholder foto). Tidak ada emoji. Ikon yang tidak ada di Phosphor digambar sendiri dengan gaya yang sama (viewBox 24, garis 1,8–2, ujung bulat).

### 3.15 Placeholder foto

Kotak `track` dengan ikon gambar `icon-faint` di tengah, `role="img"` dan `aria-label="Foto <nama>"`. Dipakai saat produk belum punya foto, bukan hanya di desain.

### 3.16 Ilustrasi

Ilustrasi datar (tanpa gradien dan bayangan) dipakai hanya di panduan "Atur cepat toko", kartu modul, dan keadaan kosong admin; tidak di kasir. Latarnya `accent-soft`, palet dan tokoh berulang ada di `docs/design/illustrations.md`. Selalu dekoratif (`alt=""`). Sebelum gambar ada, tampil kotak `accent-soft` dengan ikon Phosphor.

---

## 4. Angka dan kata

**Keputusan:** format rupiah mengikuti kanvas dan ejaan baku, **tanpa spasi**: `Rp12.500`, `Rp4.860.000`. Ringkas di grafik dan kartu kecil: `Rp1,2 jt`, `800rb`. `docs/ux/ux-principles.md` bagian 8 sudah diselaraskan. Satu-satunya pembuat teks rupiah adalah `formatIDR` di `packages/ui`.

| Hal | Format | Contoh |
|---|---|---|
| Rupiah | `Rp` + titik ribuan, tanpa desimal, mono | `Rp158.400` |
| Persen | Koma desimal, mono | `+12,4%`, `0,7%` |
| Jam | Titik, 24 jam, mono | `19.42`, `10.00–18.00` |
| Durasi | `mm:ss`, mono | `06:12`, berlaku `04:32` |
| Nomor pesanan | `#` + 4 angka, mono | `#0087` |
| Nomor meja | Dua angka, mono | `Meja 07` |
| Tanggal | `Senin, 7 Des 2026` | |

Kata mengikuti `docs/ux/ux-principles.md` bagian 7 (bahasa sehari-hari). Label pajak diambil dari pengaturan pajak usaha (misalnya "PB1 10%" hanya jika usaha mengisinya), tidak ditulis tetap di komponen.

---

## 5. Permukaan dan tata letak

| Permukaan | Artboard di kanvas | Ukuran acuan | Tata letak | Kepadatan |
|---|---|---|---|---|
| Admin web (`apps/web` `(admin)`) | 1 · Dashboard owner | Lebar 1280–1440, cair | Sidebar 220 + konten `max-width` 1200, panel dalam baris flex yang membungkus (2:1) | Padat: kontrol 32, teks 14 |
| Kasir tablet (`apps/pos`) | 2 · Kasir (POS) | 1366×860 landscape, cair | Header, grid produk (sisa ruang), keranjang kanan min 360 | Sentuh: 48, tombol utama 56 |
| HP pemilik (`apps/web` `(owner)`) | 4 · Dashboard owner (mobile) | 390 | Header usaha, kartu bertumpuk, tab bar bawah | HP: 44–52 |
| Monitor pelanggan (`apps/pos`, peran perangkat) | 3 · Monitor pelanggan | 1280×800 tetap | Pesanan kiri, panel QRIS 440 kanan | Dibaca dari 1–2 m: teks 16–20, total 30, nominal QRIS 44 |
| Menu QR (modul) | 5 · Menu QR meja (mobile) | 390 | Header lengket dengan cari dan tab, daftar bersekat, tombol "Lihat pesanan" lengket di bawah | HP: 40–52 |
| Kiosk (`apps/pos`, peran perangkat) | 6 · Self-service order (kiosk) | 900×1220 portrait | Header, kategori kiri 168, grid 3 kolom, keranjang dan bayar di bawah | Besar: 52–72, teks 17–21 |

Aturan tata letak:

- Halaman admin dan HP **cair**: flex/grid dengan `gap`, `flex-wrap`, `minmax`; di lebar HP sidebar menjadi menu atas dan tabel menjadi daftar.
- Kasir mengisi layar tanpa gulir halaman; hanya grid produk dan daftar item keranjang yang bergulir.
- Monitor pelanggan dan kiosk ukuran tetap per perangkat, tanpa gulir di monitor.
- Tidak ada status bar palsu dan bingkai perangkat di komponen nyata.

---

## 6. Aksesibilitas

- Kontras teks minimal 4,5:1 (semua pasangan di bagian 2 sudah dihitung); `brand` dan `icon-faint` tidak pernah untuk teks.
- Elemen yang bisa diketuk adalah `<button>` atau `<a href>`; tidak ada `onclick` di `div`.
- Tombol ikon punya `aria-label`; ikon dekoratif `aria-hidden="true"`; grafik `role="img"` dengan ringkasan angka.
- Pilihan tunggal memakai `role="radiogroup"`/`radio` atau `tablist`/`tab` dengan `aria-checked`/`aria-selected`.
- Fokus keyboard terlihat di semua permukaan: cincin 2 px `accent-strong` (`--ring`). Tombol memakai `outline-2`, input memakai garis + `shadow-ring`. Cincin minimal 3:1 terhadap latar, dan ini dicek di `tokens.test.ts`.
- Warna status selalu ditemani teks; merah dan hijau juga berbeda terang-gelapnya.

---

## 7. Peta ke layar dan tahap

| Artboard | Layar (`docs/ux/screen-inventory.md`) | Tahap |
|---|---|---|
| 1 · Dashboard owner | A-04 Beranda | MVP |
| 2 · Kasir (POS) | K-04 grid dan keranjang, K-07 metode bayar | MVP |
| 4 · Dashboard owner (mobile) | H-01 Ringkasan hari ini | MVP |
| 3 · Monitor pelanggan | Peran perangkat layar pelanggan (PKG-02); keadaan "QRIS menunggu" dipakai juga untuk K-08 | Tahap 3, kecuali panel QRIS |
| 5 · Menu QR meja | MOD-04 Pesan lewat QR | Tahap 2 |
| 6 · Self-service order | Kiosk (PKG-02) | Tahap 3 |

Layar MVP lain yang belum digambar di kanvas ini (PIN, buka dan tutup shift, refund, kasbon, sinkron) dibangun dari komponen di bagian 3; tidak perlu gaya baru.

---

## 8. Yang sengaja berbeda dari kanvas

Kanvas adalah eksplorasi. Saat dibangun, hal berikut diubah supaya sesuai aturan produk:

| Di kanvas | Dibangun sebagai | Alasan |
|---|---|---|
| Kontrol kasir 36–40 px (segmented header, stepper, metode bayar) | 48 px; tombol Bayar 56 | `docs/ux/ux-principles.md` bagian 9 |
| Teks kecil `#FFE3D1` di atas tombol oranye | Putih | `#FFE3D1` di `accent` hanya 3,8:1 |
| Label "Void & refund" | "Batal & refund" | Kata sehari-hari, `docs/ux/ux-principles.md` bagian 7 |
| "PB1 10%" tertulis tetap | Dari pengaturan pajak usaha | Tarif pajak tidak ditulis dari ingatan (`AGENTS.md`, aturan keras 8) |
| Menu admin "Meja & QR", rail jenis pesanan "Antrean" | Disembunyikan sampai modulnya aktif | Modul yang mati tidak terlihat (`docs/ux/ux-principles.md` bagian 2) |
| Header kasir tanpa indikator sinkron | Tambah indikator sinkron dan nama kasir yang bisa diketuk untuk ganti kasir | Revisi K-04 di `docs/ux/screen-inventory.md` |
| Metode bayar QRIS · Tunai · Kartu | Ditambah Kasbon dan Campuran sesuai pengaturan | Revisi K-07 |
| Huruf dari Google Fonts | Berkas huruf lokal di `packages/ui` | Kasir harus tampil sama saat offline |
| "QRIS cair H+1 · biaya 0,7%" | Dari data penyedia yang dipilih | Biaya penyedia tidak ditulis dari ingatan; penyedia belum dipilih (Q3) |

---

## 9. Aturan untuk agent

1. Baca berkas ini dan `docs/ux/ux-principles.md` sebelum menyentuh tampilan.
2. Pakai token dan komponen `packages/ui`. Hex baru, ukuran huruf di luar skala, atau bayangan baru butuh perubahan berkas ini di PR yang sama.
3. Semua angka lewat kelas mono; semua rupiah lewat `formatIDR`.
4. Tidak ada gradien, emoji, kartu bergaris kiri warna, atau ikon dari pustaka lain tanpa keputusan di sini.
5. Satu tombol utama per area; oranye hanya untuk aksi dan pilihan aktif.
6. PR yang mengubah tampilan menyertakan tangkapan layar di ukuran acuan permukaannya (bagian 5).
7. Jika kanvas dan berkas ini berbeda, berkas ini yang berlaku; jika desain baru disetujui di kanvas, perbarui berkas ini lebih dulu.
