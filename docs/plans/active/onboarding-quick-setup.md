# CORE-37 · Atur cepat toko (onboarding dan setup ulang)

Status: aktif (dibuat 2026-12-10, menunggu jawaban pertanyaan terbuka di bawah sebelum ONB-2 dan ONB-3 memasukkan teks final)
Pemilik: sesi agent orkestrator, atas permintaan user ("rancang onboarding atau setup cepat toko, dinamis menurut daftar modul, ada ilustrasi untuk setiap modul")
Spec: `docs/specs/onboarding-quick-setup.md`
ADR terkait: `docs/decisions/0007-no-delete-transactions.md` (panduan tidak menyentuh transaksi), `docs/architecture/module-system.md`
Dasar: `docs/design/illustrations.md`, `docs/plans/active/parity-kasirpintar.md` (aturan 13: pengaturan meniru pesaing, angka diisi pemilik).

## Tujuan

Pemilik yang mendaftar langsung dituntun memilih jenis toko, cara berjualan, metode bayar, tim, dan modul yang cocok, dan tokonya terpasang tanpa membuka banyak halaman pengaturan; warung selesai kurang dari dua menit dengan jawaban bawaan. Panduan bisa dibuka lagi kapan saja dari Pengaturan dan halaman Modul, hanya menyarankan, tidak pernah mencabut apa pun. Pertanyaan modul dibentuk dari daftar modul sehingga modul baru ikut muncul. Gambar tiap modul, jenis toko, dan langkah disediakan lewat daftar prompt di `docs/design/illustrations.md`; sampai gambar ada, ikon Phosphor dipakai.

## Di luar lingkup

- Contoh produk berharga dan transaksi contoh (hanya kategori awal, meja, dan kanal bawaan).
- Pengaturan tarif pajak atau biaya apa pun dari ingatan; angka selalu diketik pemilik.
- Panduan di tablet kasir (offline); panduan hanya di admin web.
- Membuat outlet kedua, memasang perangkat, atau menyambungkan penyedia nyata dari panduan (hanya tautan ke halamannya).
- Alat analitik produk pihak ketiga (v1: log JSON terstruktur).
- Mengubah modul apa pun selain menambah kolom `depends_on` pada daftar modul.
- Membuat gambar (dikerjakan pengguna dengan prompt di `docs/design/illustrations.md`).

## Aturan kerja untuk semua tugas

Setiap tugas dikerjakan satu agent Sonnet tanpa konteks lain, di cabang dan worktree sendiri (`onb-N-<slug>`). Baca dulu: `AGENTS.md`, `DESIGN.md` (tugas UI), `docs/specs/onboarding-quick-setup.md` (seluruhnya), `docs/ux/ux-principles.md`, `docs/architecture/module-system.md`, dan skill di `.claude/skills/` yang disebut tugasnya. Jangan mengedit berkas di luar bagian "Area milik" kecuali "Titik bersama". Selesai dengan `bun run check:changed` hijau dan bukti di PR. Semua teks Indonesia mengikuti tabel "Contoh teks kartu modul" di spec; kode, nama, komentar, dan pesan commit berbahasa Inggris.

Kontrak bersama: blok kode `ModuleSetup`, `InlineInput`, `Effect`, `BusinessSubtype`, `SellingWay`, `TeamSize`, `Fit` di spec adalah antarmuka yang ditulis ONB-2 ke `apps/web/src/lib/onboarding/setup/types.ts` sebagai commit pertamanya. ONB-3 dan ONB-5 memulai dengan menyalin blok itu ke berkas sementara bernama sama dan menggantinya begitu ONB-2 digabung (rebase). Kontrak API ONB-1 ada di bagian "Kontrak API" spec; ONB-3 dan ONB-5 memakai klien tiruan sampai `bun run gen` menghasilkan klien nyata.

## Tugas

Kelima tugas mulai bersamaan. Urutan gabung yang disarankan: ONB-2 (hanya `types.ts` dulu), ONB-1, ONB-4, ONB-5, ONB-3.

### ONB-1 · Status dan progres di server (backend)

Irisan vertikal: migrasi, query, domain, handler, OpenAPI, klien, tes. Skill: `db-migration`, `add-endpoint`; tinjauan oleh agent lain karena RLS.

Area milik:
- migrasi tambahan baru di `db/migrations` (nomor bebas berikutnya; tabel `business_setup`, RLS, kunci komposit)
- query sqlc dan `store` hasil `bun run gen` di domain platform: `apps/api/internal/core/platform`
- `apps/api/internal/core/platform/onboarding.go` dan `apps/api/internal/core/platform/api/onboarding.go` (baru)
- tes: apps/api/cmd/api/onboarding_integration_test.go (berkas tes integrasi baru), tambahan di tes isolasi seluruh tabel
- daftar modul: kolom `depends_on` pada respons `GET /v1/modules` (berkas modul di `apps/api/internal/core/platform`)

Titik bersama (ubah sekecil mungkin, rebase bila bentrok): `docs/architecture/openapi.yaml` (tag baru `onboarding`), `apps/api/cmd/api/main.go` (pendaftaran rute), `docs/architecture/events.md` (satu baris audit `business.setup_applied`), `docs/specs/onboarding-quick-setup.md` bila kontrak berubah.

Langkah:
- [x] 1. Migrasi `business_setup`: `business_id` kunci utama, `status` (`not_started`, `in_progress`, `done`, `dismissed`), `step`, `subtype`, `answers` jsonb (batas 8 KB, `CHECK`), `version`, `started_at`, `completed_at`, `updated_at`; RLS; hanya `pos_app`.
- [x] 2. Domain: baca (baris belum ada = `not_started`), simpan dengan `version` sebagai kunci optimistis (409 `version_conflict` membawa jawaban terbaru), validasi kunci jawaban yang dikenal (tanpa teks bebas panjang), tolak kunci bernama `pin` atau `password`, tandai selesai dengan audit `business.setup_applied` berisi jumlah butir saja.
- [x] 3. Endpoint `GET`, `PUT` `/v1/onboarding`, `POST /v1/onboarding/complete`, `POST /v1/onboarding/events` (daftar nama tetap, batas laju, tulis log JSON terstruktur tanpa muatan bebas); izin `settings.manage`; usaha dari sesi.
- [x] 4. `GET /v1/modules` menambah `depends_on` per modul (aditif); OpenAPI dan `bun run gen`.
- [x] 5. Tes: RLS (usaha A tidak membaca B), 403 tanpa `settings.manage`, idempotensi `complete`, konflik versi, penolakan kunci terlarang, `depends_on` untuk `fnb.qr_order`.

### ONB-2 · Mesin, isi, dan teks panduan (klien murni)

Tanpa jaringan dan tanpa Svelte; semuanya fungsi murni yang bisa diuji dengan `bun test`.

Area milik (semua baru): `apps/web/src/lib/onboarding/setup/types.ts`, `subtypes.ts` (16 jenis toko dan preset turunannya), `fit.ts` (peta jenis toko ke modul), `cards.ts` (memilih dan mengurutkan kartu: pemicu, `onlyIf`, batas enam, kartu umum untuk modul tanpa entri), `plan.ts` (jawaban + keadaan sekarang menjadi daftar butir berurutan, termasuk urutan `depends_on` dan aturan "tidak pernah mencabut"), `starter.ts` (kategori awal), `modules/<kunci>.ts` (satu `ModuleSetup` per modul terdaftar, 18 berkas), `*.test.ts`, dan `apps/web/src/lib/messages/setup.ts` (teks kartu, jenis toko, nama langkah).

Titik bersama: `apps/web/src/lib/messages/id.ts` (satu baris pendaftaran `setup`).

Langkah:
- [x] 1. Commit pertama: `types.ts` persis dari blok di spec; gabungkan lebih dulu agar yang lain bisa rebase.
- [x] 2. `subtypes.ts` dan `fit.ts` menerjemahkan tabel "Peta jenis toko ke modul" tanpa menambah atau mengurangi baris; tes tabel-per-baris (tiap jenis toko: dipilih awal, ditawarkan, disembunyikan sama dengan spec).
- [x] 3. `cards.ts`: aturan pemicu, `onlyIf`, batas enam kartu, urutan; tes: `jajanan` bawaan tanpa kartu dipilih awal, `kafe` + makan di tempat memunculkan `fnb.tables` dipilih awal, `fnb.qr_order` menarik `fnb.tables`, modul tak dikenal menjadi kartu umum.
- [x] 4. `plan.ts`: tes `TestSetupDefaultsEnableNothing`-setara (bawaan tidak menyalakan modul apa pun), jalankan ulang tidak menghasilkan butir `disable` atau `archive`, kategori yang ada dilewati, urutan menyalakan menurut `depends_on`, pajak tidak punya nilai bawaan.
- [x] 5. Tes kesesuaian: setiap modul di `MODULE_ICONS` (`apps/web/src/lib/platform/module-icons.ts`) punya entri atau pernyataan `generic`; `dependsOn` cocok dengan data modul; kunci gambar ada di `art-keys` (tes ini aktif setelah ONB-4 digabung).
- [x] 6. `messages/setup.ts`: teks persis tabel spec; tidak ada angka pajak atau tarif.

### ONB-3 · Layar panduan dan titik masuk (UI)

Skill: `add-feature`. Baca `DESIGN.md` dan komponen di `packages/ui` sebelum membuat komponen; jangan hex baru.

Area milik: rute `apps/web/src/routes/(admin)/admin/atur-cepat` (`+page.svelte`, `+page.ts`), komponen di `apps/web/src/lib/onboarding/setup/ui/` (kerangka langkah, kartu jenis toko berbasis `type-picker.svelte` yang ada, chip cara jual, daftar metode bayar, langkah staf, kartu modul, ringkasan, layar selesai), `apps/web/src/lib/onboarding/setup/state.svelte.ts` (penyimpan progres: baca, simpan tiap langkah, lanjutkan), `apps/web/src/lib/messages/setup-ui.ts` (tombol, galat, `aria`), tes komponen dan, bila ONB-5 belum ada, `apps/web/e2e/atur-cepat-ui.spec.ts`.

Titik bersama (edit sekecil mungkin): `apps/web/src/routes/(auth)/mulai/+page.svelte` (arahkan ke `/admin/atur-cepat?dari=daftar` setelah usaha dibuat), `apps/web/src/routes/(admin)/admin/+page.svelte` (spanduk lanjutkan), `apps/web/src/routes/(admin)/admin/pengaturan/+page.svelte` (tombol "Atur ulang toko" di tab Usaha), `apps/web/src/routes/(admin)/admin/modul/+page.svelte` (tombol "Atur dengan panduan"), `apps/web/src/lib/messages/id.ts`, dokumen `docs/ux/flows.md` (F1 langkah 6) dan `docs/help/admin.md`. Jangan menambah ID layar berpola `[K-..]` atau Q-nomor yang tidak terdefinisi (pemeriksaan dokumen).

Langkah:
- [x] 1. Kerangka langkah: indikator "Langkah n dari m" bertulis, fokus ke `<h1>` saat pindah, Lanjut, Kembali, Lewati langkah ini, "Pakai saran dan selesai" (dari langkah 2), "Lewati semuanya".
- [x] 2. Tujuh langkah dan layar selesai menurut spec; kartu modul dengan dua radio ("Ya, nyalakan", "Nanti saja"), isian kecil, daftar "Modul lain", penanda "Sudah aktif" dan "Mode uji".
- [x] 3. Ringkasan: kelompokkan butir dari `plan.ts`, setiap butir bisa dibatalkan, kategori bisa diubah nama atau dibuang; kemajuan per butir dan "Coba lagi".
- [x] 4. Titik masuk: setelah daftar, spanduk beranda, tombol di Pengaturan dan Modul; hanya untuk pemilik.
- [x] 5. Aksesibilitas dan HP (satu kolom, sentuh 44 px, `prefers-reduced-motion`); gambar lewat `SetupArt` dari ONB-4.
- [x] 6. Perbarui F1 di `docs/ux/flows.md` dan bantuan admin.
- [x] 7. Tes: jalur cepat enam ketukan tidak menyalakan modul, kartu Meja dengan Ya dan jumlah meja, QR menarik Meja, ulang tanpa tombol Matikan, kembali dan lanjutkan, hanya papan ketik.

### ONB-4 · Gambar: komponen, kunci, dan cadangan ikon

Area milik (baru): `apps/web/src/lib/onboarding/setup/art.svelte` (`SetupArt`), `apps/web/src/lib/onboarding/setup/art-keys.ts` (49 kunci, bentuk `h` atau `s`, ikon cadangan, folder), `apps/web/src/lib/onboarding/setup/art-keys.test.ts`, folder `apps/web/src/lib/assets/illustrations/` (`modules`, `types`, `steps`, `empty`, masing-masing dengan berkas penanda agar folder ada di git).

Titik bersama: `DESIGN.md` bagian 3.16 sudah ditambahkan; hanya perbarui bila perilaku berubah. `docs/design/illustrations.md` diperbarui bila kunci berubah (satu sumber kebenaran).

Langkah:
- [x] 1. `art-keys.ts` dari tabel `docs/design/illustrations.md` (tanpa mengubah kunci); tes dua arah antara tabel dan berkas (membaca markdown) dan terhadap `MODULE_ICONS`.
- [x] 2. `SetupArt`: `import.meta.glob` untuk gambar yang ada, `<img>` dengan `srcset` dan `alt=""`, rasio tetap, cadangan kotak `bg-brand-soft` dengan ikon Phosphor (nama diperiksa terhadap `phosphor-svelte` terpasang; tak ada menjadi `PuzzlePiece`).
- [x] 3. Potongan tengah 1:1 untuk gambar kecil modul (`object-fit: cover`), tanpa pergeseran tata letak saat gambar datang.
- [x] 4. Tes anggaran ukuran berkas (`H` paling besar 70 KB, `S` paling besar 35 KB) yang lolos saat folder kosong dan menggagalkan berkas kelebihan.
- [ ] 5. Tangkapan layar komponen di 56, 160, dan 480 px dengan dan tanpa gambar (isi satu gambar uji sementara, jangan digabung). (Dilewati: tidak ada gambar uji di repo; periksa visual saat gambar pertama masuk.)

### ONB-5 · Pelaksana penerapan, isian modul, dan e2e

Menjalankan daftar butir dari `plan.ts`: hanya endpoint yang sudah ada. Tinjauan oleh agent lain karena menyentuh pengaturan pajak dan biaya (uang) walau tanpa perhitungan baru; baca skill `review` dan `money-change` untuk batasannya.

Area milik (baru): `apps/web/src/lib/onboarding/setup/apply/executor.ts` (urutan, idempotensi, kegagalan sebagian, coba lagi hanya yang gagal), `apps/web/src/lib/onboarding/setup/apply/items/` (satu berkas per jenis butir: preset, pengaturan kasir, metode bayar, pajak dan biaya, modul, isian modul, kategori, staf), `apps/web/src/lib/onboarding/setup/apply/api.ts` (pembungkus klien yang sudah ada), tes unit dengan API tiruan, `apps/web/e2e/atur-cepat.spec.ts` (pola `fake-catalog-api.ts`).

Titik bersama: tidak ada berkas bersama; memakai klien modul yang sudah ada di `apps/web/src/lib` (meja, kanal online, toko online, tipe harga, kategori, staf, modul, pengaturan, metode bayar) tanpa mengubahnya.

Langkah:
- [x] 1. Eksekutor: butir berurutan, id UUIDv7 dibuat klien dan dipakai sebagai kunci idempotensi, satu kegagalan tidak menghentikan lainnya, hasil per butir (`ok`, `skipped`, `failed` dengan kode).
- [x] 2. Butir pengaturan: `PATCH /v1/settings` hanya kolom yang berubah; pajak dan biaya hanya dari angka yang diketik pemilik (tes: tanpa angka tidak ada panggilan; persen diubah ke basis poin dengan fungsi yang sudah ada).
- [x] 3. Butir modul dan isian: menyalakan menurut `depends_on` (409 `module_dependency_missing` tidak boleh terjadi pada urutan benar), meja 1 sampai N tanpa duplikat, kanal bawaan, alamat toko (bentrok ditampilkan), nama tipe harga; setiap isian yang kontrak spec modulnya tidak jelas dibuang dan dicatat di "Keputusan selama pengerjaan".
- [x] 4. Langkah staf: buat staf lewat endpoint yang ada, PIN tidak disimpan di mana pun selain permintaan, tidak masuk log atau progres (tes).
- [x] 5. Kategori awal: nama yang sudah ada dilewati (tanpa beda huruf besar kecil).
- [ ] 6. e2e (ditulis `test.fixme` sampai halaman ONB-3 ada; fake `apps/web/e2e/fake-setup-api.ts` siap): jalur cepat, jalur kafe dengan meja dan QR, jalankan ulang aman, butir gagal lalu "Coba lagi", usaha tanpa izin.

## Pertanyaan terbuka (butuh jawaban pendiri)

1. Daftar jenis toko final (16 usulan kita; daftar bidang usaha Kasir Pintar belum tercatat di riset), dan apakah perlu jenis khusus seperti apotek atau katering yang punya aturan hukum sendiri.
2. Apakah contoh produk berharga boleh ditawarkan (bawaan mati), atau hanya kategori.
3. Apakah `insights.daily_tally` ditawarkan di panduan; sekarang tersembunyi karena beririsan dengan ringkasan di HP pemilik (CORE-32).
4. Laundry dan bengkel: apakah inti perlu harga per kilo dan nota kerja sebelum jenis itu dipromosikan, atau cukup kasir inti seperti sekarang.
5. Alat analitik produk (v1 hanya log JSON terstruktur).
6. Apakah langkah staf boleh membuat PIN di panduan (usulan: ya, tampil tersamar, langsung dikirim, tidak disimpan) atau hanya tautan ke Staf.
7. Apakah panduan juga ditawarkan kepada pemilik yang sudah punya usaha berjalan (usulan: spanduk satu kali, bisa ditutup).
8. Tampilkan hitungan masa coba di kartu saat penagihan ditegakkan, atau hanya di ringkasan.

## Keputusan selama pengerjaan

- 2026-12-10: Panduan hanya memakai endpoint yang ada dan satu tabel progres baru karena menyentuh banyak domain; endpoint "terapkan sekaligus" di server ditolak sebab melewati batas domain (`AGENTS.md`, "Stop and ask").
- 2026-12-10: Satu gambar `H` per modul dengan subjek di kotak tengah 1:1, supaya gambar kecil adalah potongan tengahnya dan tidak perlu dua gambar per modul.
- 2026-12-10: Daftar jenis toko adalah usulan kita, bukan salinan pesaing; belum diverifikasi.
- 2026-12-10: Pendiri setuju mulai membangun dengan jawaban bawaan untuk pertanyaan terbuka: 16 jenis toko usulan dipakai; data awal hanya kategori; laundry dan bengkel cukup kasir inti; PIN boleh diisi di langkah staf (tersamar, langsung dikirim, tidak disimpan); `insights.daily_tally` tetap tersembunyi; analitik berupa log JSON; spanduk satu kali untuk usaha yang sudah berjalan; masa coba hanya di ringkasan. Pengerjaan di pohon kerja bersama, bukan worktree per tugas.
- 2026-12-10 (ONB-5): Isian `storefront.set_slug` memakai GET lalu PUT seluruh objek pengaturan toko (alamat digabung); konflik `slug_taken` tampil di butir itu dengan isian ubah dan "Coba lagi". Meja dibuat di outlet pertama saja. Kanal bawaan memakai `POST /online/channels/defaults` (server idempoten). Tipe harga yang sudah ada (tanpa beda huruf) dilewati. Pembuatan staf (`createCashier` di `apply/items/staff.ts`) dipanggil ONB-3 pada langkah 5; PIN hanya ada di permintaan.

## Bukti selesai

Tautan PR per tugas, output `bun run check`, tangkapan layar langkah 1, kartu Meja, ringkasan, dan layar selesai di lebar HP dan laptop.
