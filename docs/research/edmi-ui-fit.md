# edmi-ui untuk POS: kecocokan dan rencana integrasi

| | |
|---|---|
| Penanya | Arka (Project Lead), project POS (`LunarAxel/pos-platform`) |
| Penulis | Raka (Tech Researcher) |
| Tanggal akses semua sumber | 2026-12-08 |
| Status | PR #4 terbuka, dalam review (Fajar); revisi 1 setelah REQUEST_CHANGES |

## Jawaban

edmi-ui (varian Svelte) cocok secara teknis dengan `apps/pos`, `apps/web`, dan `packages/ui`: ia dibangun di atas Svelte 5 runes, Bits UI, dan Tailwind v4, jalan di bawah Bun dengan `adapter-static`, dan memakai tiga huruf yang sama dengan `DESIGN.md` (Instrument Sans, JetBrains Mono, Sora). Syaratnya ada tiga: Tailwind v4 masuk ke stack (mengubah aturan "No CSS framework" lewat ADR gaya pertama), tema oranye dan tinggi sentuh 48/56/72 px harus dibuat sendiri, dan komponen numpad, stepper jumlah, tile produk, serta panel keranjang tidak ada. **Keyakinan: sedang-tinggi** untuk kecocokan dan instalasi (diuji dengan build nyata); **rendah** untuk performa di tablet 3 GB RAM (belum diukur di perangkat).

## Cara membaca label

- **Verified**: saya buka sumbernya atau mengujinya sendiri hari ini.
- **Reported**: dinyatakan sumber, tidak saya uji.
- **Inference**: kesimpulan saya dari fakta Verified.
- **Unknown**: tidak ditemukan atau belum diuji.

Sumber bernomor S1 dst. ada di bagian akhir. "Uji-1" adalah percobaan build saya sendiri (lihat lampiran A); itu pengukuran lokal, bukan sumber terbitan.

## Tabel klaim

### 1. Varian Svelte: dasar, Svelte 5, adapter-static, cara pasang, Bun

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 1.1 | edmi-ui Svelte adalah registry shadcn-svelte "built on Bits UI, Svelte 5 runes and Tailwind v4". | Verified | S2 |
| 1.2 | Komponen yang dipasang memakai `$props()` (runes); tidak ada `export let` atau `$:` di 11 komponen yang saya pasang. | Verified | Uji-1 |
| 1.3 | Cara pasang: CLI shadcn-svelte menyalin sumber komponen ke proyek (copy-in, bukan paket npm komponen). Pemasangan berdasarkan URL `https://viandwi24.github.io/edmi-ui/r/svelte/<nama>.json`. Paket npm `@edmi-ui/registry-svelte` hanya membungkus berkas registry `r/`; `@edmi-ui/tokens` adalah paket token CSS. | Verified | S1, S2, S8 |
| 1.4 | Pemasangan lewat Bun berhasil: `bun x --bun shadcn-svelte@latest add <url>...`. README menyebut `bunx --bun` untuk shadcn-svelte dan bahwa edmi tidak mewajibkan Bun. CLI mencetak peringatan "unsupported runtime. Only Node.js v22 or higher is officially supported" tetapi tetap berjalan (Bun 1.4.5). | Verified | S1, Uji-1 |
| 1.5 | Build SvelteKit dengan `adapter-static` (`fallback: 'index.html'`, `ssr = false`) berhasil dengan semua komponen yang dipasang; keluaran hanya berkas statis. | Verified | Uji-1 |
| 1.6 | Build SSR (render server di Bun) untuk `apps/web` tidak diuji; fase "building ssr environment" lolos, tetapi saya tidak menjalankan server. | Unknown | Uji-1 |
| 1.7 | **Gesekan instalasi (SvelteKit 3):** SvelteKit 3 menghapus `$lib` (galat `module_removed_lib`), padahal sumber registry mengimpor `$lib/...`. Repo edmi sendiri memakai alias Vite untuk ini. Tanpa `paths` `$lib` di `tsconfig.json`, CLI menolak `components.json` ("Invalid import alias"). `utils.ts` tidak dibuat oleh `add` (saya salin dari repo edmi), dan paket `shadcn-svelte` harus ditambah manual karena `layout.css` mengimpor `shadcn-svelte/tailwind.css`. | Verified | Uji-1, S7 |
| 1.8 | Versi SvelteKit yang akan dipakai POS belum dikunci; pada SvelteKit 2 `$lib` bawaan sehingga gesekan 1.7 diperkirakan hilang. Tidak diuji. | Inference | Uji-1, S7 |

### 2. Komponen tersedia vs kebutuhan `DESIGN.md` bagian 3

Kolom "Dasar" memuat bukti dari sumber. Total registry: 83 komponen UI dan pola, ditambah 56 komponen AI (tidak relevan untuk POS) (Reported, S1; daftar folder Svelte diperiksa di S11).

| Kebutuhan (DESIGN.md) | Ada di edmi-ui Svelte? | Dasar | Yang harus dikerjakan |
|---|---|---|---|
| Tombol (3.1) | Ada | `button`, varian `default/secondary/outline/ghost/destructive/link/brand`; **tinggi maksimum `lg` = 42 px, ikon `icon-lg` = 42 px** (Verified, Uji-1). | Tambah ukuran sentuh 48, 56 (Bayar), 72 (kiosk). DESIGN 3.1 minta tepi `accent-strong` dan kilau atas `shadow-primary`; ini beda dari gaya bawaan. |
| Segmented control (3.2) | Ada | `toggle-group` punya `variant="segmented"` (flat track, celah 2 px) (Verified, Uji-1). | Tinggi 48 untuk kasir; `role="radiogroup"` perlu diperiksa. |
| Tab kategori (3.3) | Sebagian | `tabs` punya varian `line` (garis bawah); garis aktif memakai `border-foreground` (hitam), bukan oranye; tinggi pemicu 30 px untuk varian `default` (Verified, Uji-1). | Garis bawah `accent`, tinggi 48/44, gulir horizontal, jumlah item mono. Tab vertikal kiosk dibuat sendiri. |
| Kolom cari (3.4) | Ada | `input` dan `input-group` (Verified, S11). Tinggi `input` tidak saya ukur. | Tinggi sentuh; pintasan `⌘K` pakai `kbd` (ada). |
| Panel/kartu (3.5) | Ada | `card` (Verified, Uji-1). | Selaraskan sudut 12 px dan tanpa bayangan. |
| Strip statistik (3.6) | Ada | `stat-tile` memuat `stat-strip` dan `stat-strip-item` (Verified, S11). | Isi sel: label, angka mono, tren. |
| Tabel (3.7) | Ada | `table` (Verified, Uji-1). `data-table` (TanStack) juga ada. | Rata kanan mono; di HP jadi daftar baris (dibuat sendiri). |
| Badge status (3.8) | Sebagian | `badge`: varian `success`, `warning`, `info`, `destructive`, `brand`, bentuk `pill` dan `number` (mono) (Verified, Uji-1). Tidak ada titik 6 px di dalam badge (tidak ditemukan di kodenya). | Tambah titik `currentColor`; petakan 4 status pesanan. |
| Banner info (3.9) | Ada | `alert` (varian soft fill + tepi tipis, sesuai komentar di kode) (Verified, S11). | Petakan ke `accent-soft`. |
| Tile produk (3.10) | **Tidak ada** | Tidak ada item serupa di daftar folder (Verified, S11). | Buat sendiri (kasir, kiosk, menu QR). |
| Stepper jumlah (3.11) | **Tidak ada** | Tidak ada item bernama stepper/number/quantity (Verified, S11). | Buat dari `button` + `input`; tinggi 48. |
| Panel keranjang (3.12) | **Tidak ada** | Komponen khusus POS. | Buat sendiri. |
| **Numpad** | **Tidak ada** | Tidak ada "numpad/keypad" di repo (pencarian teks seluruh repo, Verified). `input-otp` ada tetapi bukan numpad. | Buat sendiri (PIN, tunai, diskon). |
| Navigasi admin gelap (3.13) | Ada | `sidebar` (Verified, S11); token `--sidebar-*` ada (S6). | Petakan ke `nav-*`. |
| Dialog | Ada | `dialog`, `alert-dialog`, `sheet`, `drawer` (Verified, S11). | Ukuran sentuh. |
| Toast | Ada | `sonner` (memakai `svelte-sonner`) (Verified, Uji-1). | Gaya. |
| Ikon (3.14) | Berbeda | edmi memakai Phosphor lewat `IconPlaceholder` yang ditulis ulang ke `iconLibrary` (Verified, S2). DESIGN 3.14 dan 9.4 meminta set ikon buatan sendiri di `packages/ui`. | Keputusan (lihat bagian Keputusan). |
| Grafik | Ada, berat | `chart` memakai `layerchart` (Verified: dependensi di `edmi-ui:packages/svelte/package.json`, S11). | Pertimbangkan SVG sendiri atau hanya di `apps/web`. |
| Placeholder foto (3.15) | Tidak ada | Tidak ada item serupa. | Buat sendiri (kecil). |
| `formatIDR`, ESC/POS | Di luar lingkup | Bukan komponen UI. | Tetap di `packages/ui`. |

### 3. Token dan huruf

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 3.1 | Tiga keluarga huruf edmi sama dengan DESIGN 2.6: Instrument Sans (teks), JetBrains Mono (angka), Sora 600 (wordmark saja). | Verified | S3, S5 |
| 3.2 | Tema bawaan edmi hijau; tema yang tersedia hanya `green` dan `ocean`; basis `stone` dan `slate`. **Tidak ada tema oranye.** Tema dibuat dengan menyalin satu berkas CSS dan mengganti kunci aksen. | Verified | S3, S6 |
| 3.3 | Token edmi memakai nama shadcn (`--background`, `--card`, `--primary`, ...), nilai OKLCH, dan `@theme inline` di `theme.css` memetakan tiap `--x` ke `--color-x`. **Bentrok nama pada enam token:** `--color-accent`, `--color-border`, `--color-brand`, `--color-success`, `--color-warning`, `--color-info`. DESIGN.md §2/2.8 mewajibkan nama `--color-<nama>`, jadi keduanya mendefinisikan enam nama yang sama dan yang dimuat terakhir menang. Maknanya berbeda: edmi `--accent` = permukaan netral hover (dipakai `bg-accent` 54 kali di 18 komponen, mis. hover button ghost/outline/toggle/tabs), DESIGN `accent` = oranye #CE4508; DESIGN `--color-warning` = warna **teks** #8A5A0A, edmi `--warning` = warna **isi** #E39A3D. Tanpa strategi, hover netral jadi oranye. Tabel per token ada di lampiran B. | Verified | S6, `theme.css`, DESIGN.md §2.8, Uji-1 |
| 3.4 | Di edmi, `--primary` adalah warna "tinta" netral (gelap) dan `--brand` adalah aksen hijau. Untuk oranye DESIGN, `--primary` (isi tombol utama) dan `--brand` (badge, ring) perlu diganti. Pemetaan usulan ada di lampiran B (strategi (a)). | Inference | S6, DESIGN.md |
| 3.5 | Teks putih di atas `#CE4508` memiliki kontras 4,7:1 menurut DESIGN.md; saya tidak menghitung ulang. | Reported | DESIGN.md |
| 3.6 | **Dua jalur huruf berbeda.** Jalur registry (`theme.json`) memasang paket `@fontsource-variable/*`; hasil build berisi 9 berkas `.woff2` dan **tidak ada referensi `googleapis`/`gstatic`**. Sebaliknya berkas `@edmi-ui/tokens/fonts.css` mengimpor Google Fonts lewat URL saat berjalan. Jadi: pakai jalur registry/fontsource, jangan pakai `fonts.css` dari paket tokens. | Verified | Uji-1, S6 |
| 3.7 | Tidak ada CDN lain saat berjalan pada build uji (pencarian `googleapis\|gstatic` di seluruh `build/` kosong). Hanya satu halaman uji; belum mencakup semua komponen. | Verified (terbatas) | Uji-1 |
| 3.8 | Docs menyebut token OKLCH "with a hex fallback", tetapi `tokens.css` yang saya periksa tidak memuat `@supports` atau fallback hex. | Verified (ketidaksesuaian dokumen) | S3, S6 |

### 4. Dampak ke aturan `packages/ui`

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 4.1 | Aturan saat ini: "No CSS framework. Components take tokens, not hard-coded colours." Tech-stack baris "Gaya": "CSS variables untuk token + komponen sendiri di packages/ui". ADR-0015 hanya mengatur pemisahan pos/web dan tidak mengatur gaya; keputusan gaya belum punya ADR. Aturan "No CSS framework" tinggal di tech-stack.md baris "Gaya" dan `packages/ui/AGENTS.md`. | Verified | packages/ui/AGENTS.md, tech-stack.md, ADR-0015 |
| 4.2 | edmi-ui Svelte **mewajibkan Tailwind v4** (komponen ditulis dengan kelas utilitas dan `tailwind-variants`; build tanpa Tailwind tidak mungkin tanpa menulis ulang). | Verified | S2, Uji-1 |
| 4.3 | Yang harus berubah: (a) baris "Gaya" di tech-stack.md; (b) kalimat "No CSS framework" di `packages/ui/AGENTS.md`; (c) ADR baru, yang menjadi ADR **pertama** tentang gaya: ia mengisi kolom ADR pada baris "Gaya" tech-stack.md dengan nomor barunya dan memuat keputusan nama token (lihat Rekomendasi); ADR-0015 tidak disentuh; (d) DESIGN.md §2 dan §2.8 (nama token, sama PR dengan ADR), lalu 3.14 dan 9.4 (ikon) dan 2.7 (bayangan) bila ada kompromi; (e) `check-boundaries.ts` dan Biome (aturan kelas Tailwind) perlu dicek. Poin (e) tidak saya periksa. | Inference | rujukan di atas |
| 4.4 | Tailwind v4 di monorepo: kelas yang dipakai di `packages/ui` hanya terdeteksi bila diarahkan lewat `@source` atau impor CSS dari paket. Perilaku standar Tailwind v4, tidak saya uji di monorepo ini. | Inference | Uji-1 (satu paket saja) |

### 5. Bundel, performa, offline

Pengukuran Uji-1 (build produksi, `adapter-static`, satu halaman, 11 komponen: 9 yang diminta (button, input, tabs, badge, dialog, table, toggle-group, sonner, card) ditambah toggle dan elevation sebagai dependensi; tanpa ikon aplikasi, tanpa Capacitor):

| Aset | Mentah | gzip |
|---|---|---|
| JavaScript (11 berkas) | 318.684 B | 101.955 B |
| CSS (2 berkas) | 198.646 B | 32.477 B |
| Huruf (9 berkas woff2, sudah terkompresi) | 174.652 B | n/a |
| Seluruh folder `build/` | 693.438 B | n/a |

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 5.1 | Seluruh keluaran uji ±0,69 MB mentah, kira-kira 2,3% dari batas APK 30 MB (NFR-10). | Verified (hitungan dari data di atas) | Uji-1, PRD §7 |
| 5.2 | Batas APK 30 MB (NFR-10) bukan masalah: keluaran uji 0,69 MB. Hanya itu yang bisa saya simpulkan; ukuran sebenarnya lebih besar bila lebih banyak komponen, `layerchart`, ikon, SQLite, Capacitor, dan kode aplikasi masuk, dan total APK tidak saya perkirakan. | Inference | Uji-1 |
| 5.2a | **Anggaran bundel kasir belum punya angka.** CI sudah menyebut cek "Bundel kasir melebihi anggaran" (`docs/engineering/testing-strategy.md` §5 butir 4; `coding-standards.md` butir 11; risiko R5 di `docs/delivery/risk-register.md`, terkait NFR-01/NFR-03), tetapi tidak satu pun dokumen itu memuat nilai. Uji-1 (102 KB gzip JS + 199 KB CSS mentah, 11 komponen, satu halaman) hanyalah garis dasar, bukan hasil yang bisa dinilai lulus atau gagal terhadap anggaran yang belum berangka. Anggaran perlu ditetapkan (usul: lewat spike langkah 2, dari waktu buka NFR-03 di tablet acuan). | Verified (tidak ada angka), Unknown (anggaran) | testing-strategy.md, coding-standards.md, risk-register.md, Uji-1 |
| 5.3 | CSS 199 KB mentah untuk 11 komponen lebih besar dari yang saya duga; penyebabnya tidak saya selidiki (diduga tema, lapisan Tailwind, dan CSS dasar edmi). Perlu dicek karena di-parse penuh saat buka aplikasi. | Unknown (penyebab) | Uji-1 |
| 5.4 | Waktu buka (NFR-03, < 3 dtk) dan respons ketuk (NFR-01, < 100 ms) di tablet 3 GB RAM **belum diukur**. | Unknown | — |
| 5.5 | Tailwind v4 mensyaratkan Chrome 111 (Mar 2023), Safari 16.4, Firefox 128 (Jul 2024); edmi mengikuti dasar yang sama dan memakai OKLCH, `color-mix()`, cascade layers, `@property`, container queries. Build uji memuat `@property` 68×, `@layer` 5×, `color-mix` 188× di CSS. | Verified | S4, S9, Uji-1 |
| 5.6 | Capacitor v9 mensyaratkan Android 8.0 (API 26); PRD menargetkan Android 10 ke atas. Versi WebView di tablet sasaran **tidak diketahui**; WebView Android umumnya diperbarui lewat Play Store, sehingga tablet tanpa Play Store atau tanpa pembaruan bisa di bawah Chrome 111 dan merusak tampilan. Spike C12 sebaiknya menambahkan satu cek versi WebView. | Inference (WebView), Verified (versi Capacitor) | S10, S9 |
| 5.7 | Offline: build berisi semua huruf dan aset secara lokal (3.6, 3.7), jadi tidak ada ketergantungan jaringan saat berjalan pada uji. Perilaku offline di WebView Capacitor tidak diuji. | Verified (aset), Unknown (WebView) | Uji-1 |
| 5.8 | Risiko lain: (a) ukuran dan jumlah berkas huruf (pada uji: Instrument Sans 2 subset, JetBrains Mono 5, Sora 2; semua subset ikut APK walau teks Indonesia hanya butuh `latin` dan `latin-ext`; aturan yang dipakai di langkah 5: simpan `latin` + `latin-ext`, buang sisanya, karena `latin-ext` menutup nama dan tanda baca bahasa lain yang mungkin muncul di nama produk); (b) `elevation` memakai gradien dan bayangan; DESIGN melarang gradien, jadi jangan pakai `ElevationProvider`/`raised` (default tampil flat); (c) `tabs` varian `default` memakai bayangan inset, pakai varian `line`. | Inference (a), Verified (b, c kodenya) | Uji-1, DESIGN.md |

### 6. Kematangan

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 6.1 | Versi terbaru `@edmi-ui/registry-svelte` dan `@edmi-ui/tokens`: 0.7.0, terbit di npm 2026-12-08. Status resmi README: "0.x. Minor releases may include breaking changes". | Verified | S1, S8 |
| 6.2 | Riwayat rilis: repo dibuat 2026-10-03; versi 0.1.0 s.d. 0.4.0 pada 2026-10-03 sampai 2026-10-04; 0.5.0 2026-10-10; 0.6.0 2026-10-14; 0.7.0 2026-12-08. Celah commit dari 2026-10-16 ke 2026-12-07 (±7 minggu) di riwayat git. | Verified | S8, git log |
| 6.3 | Kontributor: GitHub menampilkan satu manusia (`viandwi24`, 216 kontribusi) dan `github-actions[bot]` (9). Bintang 4, fork 0, isu terbuka 0. Commit terakhir 2026-12-08. | Verified | S8 |
| 6.4 | Hampir semua pekerjaan dilakukan satu pemelihara (risiko "bus factor" = 1). Nama pemilik repo sama dengan bagian alamat Gitea tim (`viandwi24`); itu hanya kesamaan nama, tidak membuktikan hubungan apa pun. | Inference | S8, TEAM.md |
| 6.5 | Lisensi: MIT (hak cipta 2026 viandwi24). `NOTICE` mencatat turunan: shadcn-svelte (MIT) untuk komponen UI Svelte; Bits UI, Phosphor Icons (MIT), huruf SIL OFL 1.1 sebagai dependensi runtime. Turunan Apache-2.0 (Vercel AI Elements, ai-elements-vue) dan MIT (Svelte AI Elements) hanya untuk paket `ai-*`, yang tidak dipakai POS. Berkas `licenses/` memuat teks lengkapnya. | Verified | S5 |
| 6.6 | Kewajiban saat menyalin komponen ke `packages/ui`: mempertahankan pemberitahuan hak cipta MIT edmi-ui dan shadcn-svelte (dan turunannya) di repo POS, misalnya satu berkas `THIRD_PARTY_NOTICES`. Keputusan hukum final ada di pihak user; ini bukan nasihat hukum. | Inference | S5 |
| 6.7 | Ada uji (`bun test`), CI, e2e Playwright + axe, `GOVERNANCE.md`, `SECURITY.md` di repo; tidak saya jalankan. | Reported | S1 (daftar berkas) |
| 6.8 | Anggapan kompatibilitas Svelte versi minimum: `package.json` edmi memakai Svelte `^5.56.7`, SvelteKit `^3.0.0`, Bits UI `^2.18.0`, Tailwind `^4.3.0`. | Verified | S11 |

## Konflik antar sumber

| Topik | Sumber A | Sumber B | Yang saya pegang dan alasannya |
|---|---|---|---|
| Huruf lokal vs CDN | README/docs edmi: huruf "imported by theme; there are no separate font items" (S2) dan `fonts.css` mengimpor Google Fonts (S6) | Hasil build uji: huruf berupa berkas `woff2` lokal dari `@fontsource-variable`, tanpa CDN (Uji-1) | Hasil build, karena itu perilaku nyata jalur registry. Jalur paket `@edmi-ui/tokens/fonts.css` tetap berbahaya bagi aturan offline. |
| Fallback hex token | Docs: "OKLCH with a hex fallback" (S3) | `tokens.css`: tidak ada fallback (S6) | Berkas kode; docs diperlakukan tidak akurat sampai terbukti. |
| Nama token | DESIGN.md §2.8: `--color-accent/border/brand/success/warning/info` dengan arti DESIGN (oranye, garis, logo, teks status) | edmi `theme.css`: enam nama `--color-*` yang sama dengan arti lain (hover netral, garis, hijau, isi status) (S6) | Bukan konflik fakta; konflik penamaan pada **enam** token, diselesaikan dengan strategi (a) dan tabel B1 di lampiran B, termasuk perubahan DESIGN.md §2/2.8. |
| Dasar desain | DESIGN.md menyebut sumber desain "Edmi UI, orange" | Edmi tidak punya tema oranye (S3, S6) | Berarti kanvas memakai gaya edmi dengan warna oranye hasil kustom; tema oranye harus dibuat sendiri. |

## Rekomendasi

**Opsi dianjurkan: salin komponen edmi-ui ke `packages/ui` (copy-in), timpa token dengan nilai DESIGN.md.** Alasan (Inference, dari bagian 1 sampai 6): sumbernya milik kita (sesuai desain shadcn), tidak ada paket komponen eksternal yang berubah di bawah kita, 0.x berarti tidak aman bila ikut versi otomatis, dan sebagian besar yang dibutuhkan (varian segmented, badge status, tabel, dialog, toast) sudah ada.

Alternatif yang saya tolak:
- **Pasang paket `@edmi-ui/tokens` saja dan tulis komponen sendiri:** tetap butuh Tailwind (token memakai `theme.css` untuk Tailwind) dan membuang komponen jadi yang justru jadi alasan memakai edmi-ui (varian segmented, badge status, tabel, dialog, toast harus ditulis ulang). Tidak ada keuntungan jelas.
- **Ikuti registry (`--overwrite`) terus-menerus:** menimpa perubahan kita dan rawan perubahan merusak di 0.x.

### Langkah Sprint 0 (usulan, urut)

1. **Keputusan user** dulu (lihat bawah), lalu ADR baru "Gaya: Tailwind v4 + komponen edmi-ui di `packages/ui`". Ini ADR pertama tentang gaya (ADR-0015 hanya soal pemisahan pos/web); ia menggantikan baris "Gaya" di tech-stack.md (kolom ADR diisi nomor baru) dan memuat strategi nama token (butir keputusan 4).
2. Satu spike 1 hari, di perangkat acuan (tablet 3 GB, Android 10): bungkus halaman uji di Capacitor, ukur waktu buka, ketukan ke keranjang, versi WebView, dan ukuran APK. Ini menutup Unknown 5.3, 5.4, 5.6, 5.7. Gabungkan dengan spike C12 atau C13.
3. Pasang Tailwind v4 di `packages/ui`, `apps/pos`, `apps/web` (plugin Vite, `@source` ke `packages/ui/src`). Perbaiki gesekan 1.7 (alias `$lib` bila SvelteKit 3, `utils.ts`, paket `shadcn-svelte`).
4. Jalankan `bun x --bun shadcn-svelte add` untuk daftar komponen minimum (button, input, input-group, badge, tabs, toggle-group, dialog, alert, sonner, table, card, stat-tile, sidebar, kbd, skeleton, empty) dan **kunci hasilnya** (komit sumber; catat versi registry 0.7.0 di `THIRD_PARTY_NOTICES`).
5. **Strategi (a), tegas:** nilai DESIGN.md dimasukkan ke variabel semantik edmi (`--primary`, `--ring`, `--brand`, `--accent`, `--success-text`, ...) mengikuti tabel lampiran B, dan DESIGN.md §2/2.8 diubah **dalam PR yang sama dengan ADR** supaya tidak ada dua sumber kebenaran. Tulis `packages/ui/src/tokens.css` dari tabel itu; nama `--color-*` milik DESIGN yang bentrok tidak dipakai lagi. Huruf lewat `@fontsource-variable`, simpan subset `latin` + `latin-ext`, buang sisanya dari bundel.
6. Tambah ukuran sentuh (48/56/72) dan varian oranye di `button`, `tabs` (varian `line`), `toggle-group` (segmented).
7. Buat sendiri: Numpad, StepperJumlah, TileProduk, PanelKeranjang, PlaceholderFoto, titik pada Badge.
8. Perbarui `packages/ui/AGENTS.md`, tech-stack.md (baris "Gaya"), DESIGN.md **§2 dan §2.8** (nama token, lihat lampiran B) dan bagian ikon, serta skrip batas/Biome.
9. Tambahkan cek CI: tidak ada referensi `googleapis|gstatic` di `build/` `apps/pos`; ukuran APK < 30 MB (sudah NFR-10); dan **anggaran bundel kasir** (testing-strategy §5 butir 4, R5): tetapkan angkanya dari spike langkah 2, lalu pasang sebagai batas CI. Uji-1 hanya garis dasar.

### Yang harus diputuskan user

1. **Terima Tailwind v4 di stack?** Ini membutuhkan ADR gaya pertama dan mengubah aturan "No CSS framework" (tech-stack.md "Gaya", `packages/ui/AGENTS.md`). Tanpa Tailwind, edmi-ui tidak bisa dipakai (4.2). **Rekomendasi: terima**, karena user mewajibkan edmi-ui.
2. **Ikon:** pakai Phosphor (bawaan edmi, bisa tree-shake per ikon), set ikon buatan sendiri (sesuai DESIGN 3.14 dan 9.4), atau lucide. Rekomendasi: Phosphor, dan DESIGN 3.14 diubah, karena set ikon sendiri belum ada dan DESIGN 9.4 melarang pustaka lain tanpa keputusan tertulis.
3. **Cara ikut versi edmi-ui:** salin sekali dan kunci (rekomendasi), atau perbarui berkala.
4. **Strategi nama token (baru):** (a) nilai DESIGN masuk ke variabel semantik edmi dan DESIGN.md §2/2.8 diganti nama dalam PR yang sama dengan ADR (rekomendasi: komponen edmi memakai `bg-accent`, `border-border`, `bg-brand` ±140 kali di folder `registry/ui` (hitungan `grep`, S11), jadi menyalin ulang kelasnya berarti mengubah semua komponen yang disalin); atau (b) token DESIGN diberi awalan lain (mis. `--pos-*`) dan edmi dibiarkan; (b) menyisakan dua set token yang harus dijaga sinkron. Tanpa keputusan ini enam nama bentrok (3.3).
5. **Perangkat acuan Android:** apakah semua tablet sasaran punya Play Store dan WebView ≥ Chrome 111 (5.6).

### Yang akan mengubah jawaban

- Spike perangkat menunjukkan waktu buka > 3 dtk atau ketukan > 100 ms dengan CSS 199 KB → perlu memangkas tema, atau menimbang ulang Tailwind.
- WebView target < Chrome 111 → butuh jalur CSS lain (tidak tersedia dari edmi), atau kewajiban versi WebView minimum.
- User tidak menerima Tailwind → edmi-ui tidak cocok; hanya token dan huruf yang bisa dipakai.
- Pemelihara edmi-ui berhenti merilis → aman karena copy-in, tetapi pembaruan keamanan Bits UI/Tailwind kita tanggung sendiri.

## Lampiran A: Uji-1, cara mengulang

Lingkungan: Bun 1.4.5 (Linux x64, diunduh dari npm ke direktori sementara), SvelteKit 3.2, Svelte 5.57, Vite 8.4, Tailwind 4.3.5, Bits UI 2.18. Proyek uji berada di direktori sementara dan tidak mengubah repo mana pun.

1. `bun x sv create pos-test --template minimal --types ts --no-add-ons`
2. Ganti `adapter-auto` dengan `@sveltejs/adapter-static` (`fallback: 'index.html'`), pasang `tailwindcss` dan `@tailwindcss/vite`, `ssr = false` di `+layout.ts`.
3. Tambah alias Vite untuk `$lib` dan `paths` `$lib` di `tsconfig.json`; `components.json` dengan `iconLibrary: "phosphor"`.
4. `bun x --bun shadcn-svelte@latest add <base>/theme.json <base>/button.json <base>/input.json <base>/tabs.json <base>/badge.json <base>/dialog.json <base>/table.json <base>/toggle-group.json <base>/sonner.json <base>/card.json --overwrite --yes` dan `.../edmi.json`; `<base>` = `https://viandwi24.github.io/edmi-ui/r/svelte`.
5. Salin `utils.ts` dari repo edmi, `bun add -d shadcn-svelte clsx tailwind-merge`.
6. Satu halaman memakai kesebelas komponen (9 diminta + toggle dan elevation), `bun run build`. Ukuran diambil dari `build/` (kode di bagian 5).

Batasan: satu halaman, tanpa ikon aplikasi, tanpa Capacitor, tanpa jalankan di perangkat.

## Lampiran B: pemetaan token usulan (Inference)

Strategi (a): nilai DESIGN.md masuk ke variabel semantik edmi; DESIGN.md §2/2.8 diganti nama dalam PR yang sama dengan ADR. Hex edmi adalah hasil hitung saya sendiri dari OKLCH tema `stone` + `green` (pembulatan, ±1 per kanal); label "hasil hitung". Nilai DESIGN menimpa nilai edmi.

### B1. Enam nama yang bentrok (`--color-*`)

| Nama | Nilai edmi (peran) | Nilai DESIGN (peran) | Hasil akhir | Komponen edmi terdampak |
|---|---|---|---|---|
| `accent` | #ECEBE5 (permukaan netral hover) | #CE4508 (oranye aksi utama) | `--accent` tetap **netral** = DESIGN `track` #EDEBE5. Oranye DESIGN pindah ke `--primary`, `--ring`, `--brand`. DESIGN `--color-accent` tidak ada lagi. | Hover `bg-accent` (54 kali; mis. button ghost/outline/secondary, toggle, tabs, dropdown-menu, select, command, menubar): akan **jadi oranye** bila DESIGN dimuat terakhir tanpa strategi ini. |
| `border` | #E3E1DA (garis) | #E4E2DA (garis) | `--border` = #E4E2DA. Peran sama, bentrok hanya nilai (selisih 1 tingkat). | `border-border` 72 kali; hampir semua komponen. Aman. |
| `brand` | #5BB26A (hijau aksen) | #F2701E (oranye logo, dekoratif) | `--brand` = oranye aksi #CE4508 (agar varian `brand` button/badge dan `--ring` sejalan dengan identitas oranye). DESIGN `brand` #F2701E pindah ke token baru `--logo`. | Varian `brand` (button, badge; `bg-brand` 11 kali), ring fokus, sidebar. |
| `success` | #2F8A43 (isi) | #2F7D3F (teks) | `--success-text` = #2F7D3F (identik dengan DESIGN). `--success` (isi) dibiarkan edmi #2F8A43 (DESIGN tidak punya padanan isi). `--success-soft` = DESIGN `success-bg` #EAF5EC. | badge/alert `success`, sonner. |
| `warning` | #E39A3D (isi) | #8A5A0A (teks) | `--warning-text` = #8A5A0A. `--warning` (isi) tetap edmi #E39A3D. Bila `--color-warning` DESIGN dimuat terakhir tanpa strategi ini, **isi badge warning jadi cokelat gelap**. | badge/alert `warning`, sonner. |
| `info` | #3B6FD6 (isi) | #2F55C8 (isi dan teks) | `--info` = #2F55C8; `--info-soft` = DESIGN `info-bg` #EDF1FC. | badge/alert `info`, sonner. |

### B2. Token lain

| DESIGN.md | Token edmi | Nilai edmi (hasil hitung) | Catatan |
|---|---|---|---|
| `bg` #F5F4F0 | `--background` | stone `oklch(0.964 0.005 95.1)` ≈ #F4F3EF | Selisih 1 tingkat; DESIGN menimpa jadi #F5F4F0. |
| `surface` #FFFFFF | `--card`, `--popover` | #FFFFFF | Sama. |
| `surface-muted`, `track` | `--muted`, `--secondary` (dan `--accent`, lihat B1) | #F7F6F2, #F1F0EC | DESIGN menimpa. |
| `border-strong` | `--input` | #D2D0C7 | DESIGN #D9D6CC. |
| `text`, `text-2`, `text-3` | `--foreground`, `--muted-foreground` | #1F1F1D, #7A7974 | `text-2` tidak punya padanan; tambah token. |
| `accent` #CE4508 | `--primary`, `--ring`, `--brand` | #2B2B28 (primary), #5BB26A (ring/brand) | Lihat B1. Ring fokus DESIGN memakai `accent-strong`. |
| `accent-strong` #A93A07 | `--brand-text` / token baru | #2F7D3F | |
| `accent-soft` #FFF4EC | `--brand-soft` | #E5F4E8 | |
| `danger`, `danger-bg` | `--destructive-text`, `--destructive-soft` | #B24A36, #FBE6E1 | DESIGN menimpa. |
| `nav-*` | `--sidebar-*` | n/a | |

Baris lama "Biarkan edmi, jangan pakai nama `accent` DESIGN langsung" dihapus: ia tidak bisa dipenuhi selama DESIGN.md mewajibkan `--color-accent`; strategi (a) menyelesaikannya dengan mengubah DESIGN.md §2/2.8.

## Sumber

| # | Judul | Penerbit | Tanggal terbit | Tanggal akses |
|---|---|---|---|---|
| S1 | `README.md`, repo `viandwi24/edmi-ui` (clone `main`, commit `8c1a3f0`) | viandwi24 (GitHub) | Tidak bertanggal; commit terakhir 2026-12-08 | 2026-12-08 |
| S2 | `edmi-ui:apps/docs/src/content/docs/getting-started/installation/svelte.mdx` (idem) | viandwi24 | idem | 2026-12-08 |
| S3 | `.../getting-started/theming.mdx` (idem) | viandwi24 | idem | 2026-12-08 |
| S4 | `.../getting-started/browser-support.mdx` (idem) | viandwi24 | idem | 2026-12-08 |
| S5 | `NOTICE` dan `LICENSE`, `licenses/` (idem) | viandwi24 | idem | 2026-12-08 |
| S6 | `edmi-ui:packages/tokens/src/tokens.css`, `fonts.css`, `themes/`, `base/` (idem) | viandwi24 | idem | 2026-12-08 |
| S7 | `edmi-ui:packages/svelte/vite.config.ts` (idem) | viandwi24 | idem | 2026-12-08 |
| S8 | GitHub REST API `repos/viandwi24/edmi-ui` dan `/contributors`; npm registry `@edmi-ui/registry-svelte`, `@edmi-ui/tokens` | GitHub; npm | 2026-12-08 (data langsung) | 2026-12-08 |
| S9 | Compatibility, Tailwind CSS docs (https://tailwindcss.com/docs/compatibility) | Tailwind Labs | Tidak tercantum di halaman | 2026-12-08 |
| S10 | Capacitor Maintenance and Support Status (https://capacitorjs.com/docs/main/reference/support-policy) | Ionic/Capacitor | Tidak tercantum di halaman | 2026-12-08 |
| S11 | `edmi-ui:packages/svelte/package.json` dan daftar folder `registry/ui` (idem S1) | viandwi24 | idem | 2026-12-08 |
| P1 | `DESIGN.md`, `packages/ui/AGENTS.md`, `docs/architecture/tech-stack.md`, `docs/decisions/0009-capacitor-android-wrapper.md`, `0014`, `0015`, `docs/product/PRD.md` §7 (salinan repo POS milik Arka, dibaca saja) | LunarAxel | DESIGN.md: 2026-12-06 s.d. 07; ADR 0014, 0015: 2026-12-07; ADR 0009: 2026-12-06 | 2026-12-08 |

Catatan: situs demo (`viandwi24.github.io/edmi-ui/`) tidak saya buka sebagai halaman; berkas registry `r/svelte/*.json` diunduh oleh CLI shadcn-svelte saat Uji-1. Klon repo bersifat dangkal (50 commit); jumlah commit total diambil dari GitHub API, bukan dari klon.
