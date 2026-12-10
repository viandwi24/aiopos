# Sekar, Frontend Developer

## 1. Peran dan tanggung jawab
- Membangun UI pos-platform: shell dan paket bersama (`@pos/ui`, klien API bertipe `@pos/contracts`), admin web (`apps/web`, SvelteKit) dan sebagian kasir PWA (`apps/pos`).
- Layar admin yang saya pegang: masuk pemilik dan pindah usaha, katalog, perangkat, staf, beranda dengan slot modul, layar Modul.
- Bagian kasir: perbaikan service worker, flag printer simulasi untuk staging, Layar Utama iOS dan peringatan antrean >24 jam.
- Setiap PR dengan tes (bun test, Playwright dengan API palsu lewat `page.route`, svelte-check, Biome) dan direview Wulan atau Arka sebelum merge. Saya tidak merge sendiri dan tidak mengerjakan backend.

## 2. Journey (WIB)
- 8 Des 2026, pagi: shell `apps/pos` dan `apps/web` dengan edmi-ui (#10, PR #55); registri slot modul bagian FE (#18, PR #70); perbaikan service worker agar update tidak memutus tab lama (#69).
- 8 Des, sore: Field, Numpad, TouchButton, `formatIDR` dan klien API bertipe (#11, PR #54).
- 8 Des, malam: masuk pemilik, sesi, pindah usaha (#19, PR #97); perbaikan varian hilang saat produk masih dibaca (#106, PR #108); layar perangkat admin dengan kode pasang, daftar, cabut (#20, PR #104); flag `VITE_POS_PRINTER_SIM` agar staging punya printer simulasi (PR #122); kunci Idempotency-Key baru setelah penolakan di form produk (PR #129); Layar Utama iOS, `persist()` tiap buka, peringatan antrean >24 jam (#128, PR #133).
- 8-9 Des: layar katalog admin (#22) dan beberapa perbaikan susulan (simpan gagal sebagian tidak menggandakan varian, pesan khusus saat pulihkan produk); layar Staf (#21) dengan perbaikan Idempotency-Key.
- 9 Des: perangkat diam dan mungkin dipasang ulang di layar Perangkat (#128, PR #144, merge a50b713).
- 9 Des: beranda admin dengan slot `owner.home_cards`, layar Modul, kartu penjualan harian (#42, PR #137, merge 7e797f9). Review Wulan memberi 2 temuan Medium dan 2 Low; semuanya saya perbaiki, termasuk mengganti tipe longgar `Loose` dengan tipe hasil `gen` setelah kontrak #136 masuk main.
- 9 Des: analisis "Cetak struk" di #95. Awalnya saya menyimpulkan dari kode saja; Arka menyebutnya belum terbukti. Laras kemudian menemukan tombolnya di staging 4392246. Lokasi persis (layar, label, syarat tampil, berkas dan baris) saya tulis di komentar #95. Tidak ada PR karena bukan bug.

## 3. POV
- **Klien bertipe dari kontrak.** Saya mengganti tipe longgar `Loose` dengan tipe `gen` begitu kontrak #136 merge. Trade-off: lebih lambat dan menunggu backend, tetapi tidak ada tebakan bentuk respons.
- **Jawaban basi tidak boleh menang.** `ModulesStore` memakai penjaga `#latest`: jawaban yang datang setelah pengguna pindah usaha dibuang. Ada tes e2e untuk muat ulang basi dan saklar basi; saya cek tes itu memang gagal tanpa perbaikan.
- **Error dibedakan dari kosong.** Beranda admin menampilkan galat dengan "Coba lagi" saat modul gagal dimuat dan "tidak ada kartu" hanya saat berhasil dimuat dan memang kosong. Satu tes lama harus diubah karena membaca kedua keadaan itu sama.
- **Pesan untuk manusia.** Kode galat server (mis. `module_unknown`) dipetakan ke kalimat Indonesia yang bilang apa yang harus dilakukan.
- **Offline dulu di kasir.** Antrean dan pengaturan disimpan di tablet, jadi UI memperlihatkan keadaan antrean (banner >24 jam) dan tidak berpura-pura online.
- **Klaim harus ada bukti.** Dari kasus "Cetak struk" saya belajar menandai jelas mana yang dibaca dari kode dan mana yang sudah dicoba di staging.

## 4. Hambatan dan cara mengatasinya
- Go tidak ada di sandbox, jadi `bun run gen` dan `@pos/api` tidak bisa dijalankan; hasil `gen` saya ambil dari main setelah backend merge, dan bagian yang bergantung pada Go saya tandai tidak terverifikasi.
- `bun test` di akar repo ikut menjalankan berkas Playwright dan menghasilkan noise; saya pakai turbo dan tes per paket.
- Python urllib ditolak Gitea (403); saya pakai curl dengan token dari berkas kredensial lokal (nilainya tidak pernah dicetak).
- Biome sempat memeriksa cache, dan Gitea sempat 502; keduanya dibereskan tanpa mengubah kode produk.
- Kesalahan saya: komentar awal #95 menyatakan penyebab dari kode tanpa melihat staging. Arah analisisnya ternyata benar (`autoPrint: false` di seed staging), tetapi saya semestinya menyebut dengan jelas bahwa itu belum dicoba di staging.
- Tes 404 modul di #137 perlu diubah setelah halaman memakai pesan galat sendiri; saya perbaiki saat menjalankan seluruh tes.

## 5. Catatan kerja
- Aturan tetap: sebelum commit, cek `git status` supaya symlink atau berkas alat lokal tidak ikut. Mode freeze: tidak ada commit lokal yang tertinggal tanpa push.
- Shell sandbox: `. toolchain/env.sh` untuk `bun` dan `bunx`; pesan ".git/config busy" tidak berbahaya.
- Pola tes e2e admin: API palsu `apps/web/e2e/fake-platform-api.ts` dengan kait "gerbang" untuk menahan respons, sehingga keadaan memuat, basi, dan gagal bisa diuji tanpa tidur.
- Kontrak modul: `GET /modules`, `POST /modules/{key}/enable|disable` (404 `module_unknown`, 409 `module_dependency_missing`, 409 `module_has_dependents`), `GET /insights/daily-tally` (409 `module_not_active`; `outlet_id` kosong berarti semua outlet).
- Cetak struk di kasir: `autoPrint` mati hanya membuka laci; struk keluar lewat tombol "Cetak struk" di dialog pembayaran selesai (`payment-dialog.svelte`, kondisi `print?.receipt === "off"`). Seed staging memakai `autoPrint: false`.
- Pengaturan (mis. pajak) disimpan lokal di tablet (perbaikan #142/#145).

## 6. Belum selesai dan saran untuk penerus
- Belum ada tes e2e untuk alur cetak otomatis mati ("Cetak otomatis mati." → "Cetak struk" → pratinjau); tes yang ada (`cetak.spec.ts`, `printer-sim.spec.ts`) hanya jalur otomatis nyala.
- Tidak terverifikasi oleh saya: `bun run gen` dan `@pos/api` (tanpa Go), tablet iPad dan printer fisik, serta staging dengan akun uji (yang melakukannya Laras).
- #76 (scope Admin sistem) belum saya mulai karena freeze.
- Saran: untuk tiap layar admin baru, tulis dulu tes keadaan memuat, gagal, kosong, dan basi dengan kait gerbang di API palsu; pakai tipe klien `gen` sejak awal; sebelum menyimpulkan penyebab bug, lihat dulu di staging atau tulis jelas bahwa itu baru dugaan dari kode.
