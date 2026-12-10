# Scope MVP POS, tahap pertama (fondasi, inti, MVP, satu contoh modul)

**Versi 1.2, 8 Desember 2026. Status: Approved 8 Desember 2026 (user via Keith, berlaku sampai versi 1.1); butir I11 diasumsikan, menunggu konfirmasi user**

Penulis: Nadia (Product Owner). Rencana kerja: POS Board, milestone M1 Fondasi (#5–#17), M2 Inti (#18–#27), M3 MVP (#28–#47). Asumsi default: `docs/PROJECT.md` (PR #48).

## 1. Masalah dan tujuan

**Masalah (sumber: `docs/product/PRD.md` bagian 2):** pemilik usaha kecil di Indonesia harus memilih antara POS sederhana yang cepat mentok dan POS lengkap yang perlu pelatihan. Fitur sehari-hari (split bill, pembayaran campuran, kasbon, shift per laci) dijual terpisah di kompetitor.

**MVP (PRD bagian 4 dan 5.1):** aplikasi kasir lengkap, tetap jalan tanpa internet, dengan 36 fitur inti CORE-01 sampai CORE-36. Rincian fitur ada di `docs/product/feature-catalog.md`, tidak disalin di sini.

**Lingkup tahap pertama (disetujui user via Keith, 8 Des 2026):** (1) fondasi (Sprint 0); (2) inti plus semua fitur MVP wajib CORE-01 sampai CORE-36, kecuali uji perangkat nyata; (3) sistem modul dengan tepat satu contoh modul. Bagian 2 sampai 4 di bawah menjelaskan fondasi; butir I9 dan I10 serta ukuran selesai 11 sampai 13 menambah dua lingkup lainnya.

**Tujuan Sprint 0 (`docs/plans/active/sprint-0.md` bagian 1):** semua fondasi berdiri dan dua risiko teknis terbesar terjawab, supaya Sprint 1 bisa langsung membangun fitur. Fondasi sendiri tidak menghasilkan fitur untuk pengguna. Durasi sumber: 2 minggu. Tanggal mulai dan selesai: **to agree** (lihat bagian 5).

**Hubungan ke MVP:** Sprint 0 adalah E0 di `docs/delivery/backlog-mvp.md` (US-001 sampai US-007) dan membuka gerbang M0 di `docs/delivery/roadmap.md`. Fitur yang dilindungi langsung: CORE-13 (uang), CORE-21 (cetak), CORE-33 (offline).

## 2. In (hasil tahap pertama; I1–I8 = fondasi Sprint 0, I9–I10 = inti, MVP, modul; I11 = admin sistem, diasumsikan)

| # | Hasil yang terlihat | Backlog | Pemilik |
|---|---|---|---|
| I1 | `bun run setup`, `bun run dev`, `bun run check` berjalan di mesin baru; CI Gitea Actions bertahap: Sprint 0 hanya `.gitea/workflows/ci.yml` (commitlint, gen+diff, Biome, `bun run check`, gitleaks). Release, Android, preview, Renovate ditunda (keputusan CI, `docs/PROJECT.md`, 8 Des 2026). Sampai runner tersedia, `bun run check` lokal wajib dan dicantumkan di deskripsi tiap PR | US-001, US-002 | Bima (CI), Dimas, Sekar |
| I2 | Satu perubahan kecil lewat dari komit sampai staging (Dokploy `lunar-axel-apps`) tanpa langkah manual | US-005 | Bima |
| I3 | Kerangka backend: `apps/api`, migrasi awal dari `schema.sql` di Postgres 18, `tenant.Tx`, tes isolasi tenant otomatis untuk semua tabel di CI, kerangka `sync` yang mencatat mutasi ke `sync_receipts` | US-003 | Dimas; Arka untuk `tenant.Tx` |
| I4 | Kerangka frontend: `apps/pos`, `apps/web`, `packages/ui`, `packages/contracts`, `packages/sync`. Vektor uji uang V1–V5 tetap lulus di Go dan TS | US-004 | Sekar |
| I5 | **edmi-ui** sebagai library UI wajib di `packages/ui` (permintaan user, 8 Des 2026; riset Raka: `docs/research/edmi-ui-fit.md`, issue #3). Integrasi (keputusan Arka): komponen Svelte edmi-ui (shadcn-svelte + Bits UI + Tailwind v4) disalin ke `packages/ui` lewat CLI dan versinya dikunci; token `DESIGN.md` menjadi sumber tunggal; tema edmi disesuaikan supaya tidak ada nama token yang bentrok (detail di `docs/research/edmi-ui-fit.md`); font lewat `@fontsource` lokal, bukan `@edmi-ui/tokens/fonts.css` (Google Fonts). Hasil: (a) ADR gaya baru: Tailwind v4 masuk stack, ubah `tech-stack.md` dan aturan "No CSS framework" di `packages/ui/AGENTS.md`; (b) Tailwind di `apps/pos`, `apps/web`, `packages/ui`; (c) varian ukuran sentuh 48/56/72 px dan tab aktif oranye; (d) komponen yang belum ada dibuat sendiri: numpad, stepper jumlah, tile produk, panel keranjang, placeholder foto; (e) cek CI yang menolak `googleapis`; (f) berkas `THIRD_PARTY_NOTICES` untuk lisensi MIT edmi-ui dan shadcn-svelte (saran Raka, keputusan hukum di user) | — | Sekar, Raka (riset), Arka (ADR) |
| I6 | Spike C13 offline dan sinkron: laporan, ADR penyimpanan per platform. Uji: 500 pesanan, 50 kali matikan paksa, sinkron 3G, harness dua perangkat | US-007 | Arka, Dimas, Sekar |
| I7 | Jalur cetak C12 tanpa perangkat nyata: riset ESC/POS untuk web/PWA, mock printer, draf ADR (issue #15). Uji perangkat nyata (US-006, US-160) tidak masuk tahap ini | US-006 (sebagian) | Raka, Arka |
| I9 | **Inti dan semua fitur MVP wajib**: CORE-01 sampai CORE-36 (PRD 5.1, `docs/delivery/backlog-mvp.md`), tanpa uji perangkat nyata. Printer = kode ESC/POS plus mock; QRIS dan OTP = antarmuka penyedia plus mock/konfirmasi manual; struk WhatsApp lewat tautan `wa.me`. Dikerjakan bertahap di M2 (#18–#27) dan M3 (#28–#47) | CORE-01..36 | Dimas, Sekar, Laras (uji) |
| I10 | **Sistem modul plus tepat satu contoh modul** `insights.daily_tally`: tabel sendiri, bereaksi pada `order.paid`, `order.voided`, `refund.created`, dan menampilkan kartu di `owner.home_cards`. Modul lain tidak dibuat | — | Dimas, Sekar |
| I11 | **Admin sistem (platform), diasumsikan, dikonfirmasi user nanti** (permintaan user via Keith, 8 Des 2026: tiga lapis peran; lapis 1 belum ada). Tim LunarAxel mengelola semua usaha tanpa membaca isi data toko: akun admin sistem terpisah dari peran usaha, daftar dan cari usaha beserta pemiliknya (metadata saja), suspend dan aktifkan usaha, nonaktifkan akun, log audit platform. Rincian dan kriteria terima di issue #76; desain di ADR yang ditulis Arka. Jadwal: M3 (Backlog), dimulai setelah alur kasir dan M2 selesai. Tidak menghalangi demo kasir | — | Dimas, Sekar; Arka (ADR) |
| I8 | Pemeriksaan PR: setiap PR direview Fajar sebelum digabung ke `main`; QA Laras menyusun daftar uji manual dari kriteria terima CORE-01 sampai CORE-36 dan data seed demo | — | Fajar, Laras |

Catatan I5: edmi-ui belum ada di PRD atau sprint-0.md. Butir ini ditambahkan atas permintaan user dan menambah pekerjaan `packages/ui` (token, ukuran sentuh, 5 komponen buatan sendiri). Estimasi: **to agree** (tidak ada di sumber).

## 3. Out

**Tidak masuk MVP (PRD 5.2):**

- O1. Meja, layar dapur, printer dapur per kategori (Tahap 2).
- O2. Resep dan bahan baku; loyalti dan promo berjadwal (Tahap 2).
- O3. Multi-outlet, transfer stok, harga per outlet (Tahap 3).
- O4. Kiosk, layar pelanggan, layar antrean; gateway pembayaran kedua (Tahap 3).
- O5. FIFO/LIFO (tidak direncanakan); IMEI dan multi satuan (setelah pilot).
- O6. Aplikasi native iOS dan penagihan langganan otomatis (PRD bagian 4).

**Tidak dikerjakan di tahap pertama:**

- O7. Modul selain `insights.daily_tally` (tahap berikut).
- O12. Admin sistem yang membaca atau mengubah isi data toko, tagihan langganan otomatis, dan pendaftaran admin sistem lewat jalur publik (I11 hanya metadata dan suspend, tanpa tulis ke data toko).
- O10. Penyedia QRIS dan SMS/OTP nyata atau layanan berbayar apa pun.
- O11. Uji perangkat nyata (US-160), iPad, dan Capacitor/Android native kecuali murah (#43, nanti).
- O8. Deploy produksi. Butuh persetujuan user. Staging di Dokploy `lunar-axel-apps` setelah Keith menyiapkan app.
- O9. Pekerjaan GitHub di `.github/` (Q14 diganti, lihat bagian 4). Perlindungan `main` memakai branch protection Gitea, sudah aktif (lihat bagian 4 butir 7).

**Batas tim agent (risiko atau keputusan user):**

| Batas | Dampak | Tipe |
|---|---|---|
| Printer Bluetooth 58 mm, laci kas, dan tablet acuan (NFR-09) tidak dimiliki tim agent | Uji perangkat nyata di luar lingkup (O11); kualitas cetak nyata belum terbukti | Diterima user: tanpa uji perangkat nyata |
| Uji pakai B6 butuh 5 pemilik usaha dan prototipe | B6 tidak masuk tahap pertama; ditunda atau dijalankan user | Keputusan user |
| Android native (Capacitor, plugin printer, laci, SQLite) | Dikerjakan hanya jika murah (#43, nanti); pemilik Sekar; uji perangkat nyata di luar tahap ini (O11) | Risiko diterima |
| Desain (B4, layar) tidak punya desainer tetap | Desain mengikuti `DESIGN.md` dan edmi-ui, ditinjau Arka | Risiko diterima |

## 4. Ukuran selesai

**Kriteria keluar Sprint 0 (M1), butir 1–10:**

Sumber: `sprint-0.md` bagian 5, disesuaikan ke Gitea. Setiap butir ya atau tidak.

1. `bun run setup`, `bun run dev`, `bun run check` berjalan di mesin baru, persiapan kurang dari 15 menit.
2. Satu perubahan kecil lewat dari komit sampai staging Dokploy tanpa langkah manual. `ci.yml` berjalan di Gitea Actions (butuh runner, lihat bagian 5).
3. Tes isolasi tenant berjalan di CI untuk semua tabel di skema.
4. Vektor uji V1–V5 lulus di Go dan TS.
5. Spike C13 lulus (tulis per pesanan < 50 ms, tanpa kerusakan data, sinkron 500 mutasi < 60 detik, harness deterministik), atau rencana pengganti disetujui user.
6. Riset C12 selesai: ADR jalur cetak ESC/POS web/PWA digabung dan mock printer berjalan di tes (tanpa perangkat nyata).
7. `main` dilindungi branch protection Gitea, **sudah aktif** (dipasang Keith, 8 Des 2026): push langsung mati, PR butuh 1 persetujuan Fajar, merge oleh Arka atau Keith. (Menggantikan Q14.) Issue kickoff: #2.
8. edmi-ui terpasang di `packages/ui`, ADR gaya baru digabung, build `apps/pos` dengan edmi-ui menambah aset tidak lebih dari ±0,7 MB (ukuran terukur Raka, 11 komponen: 0,69 MB; sumber: riset Raka, Uji-1) dan tanpa request font eksternal (CI menolak `googleapis`).
9. Keputusan Q1, Q5, Q7, Q11 diambil user; Q3 punya daftar pendek dan jadwal kontrak.
10. Desain layar mengikuti `DESIGN.md` dan edmi-ui, ditinjau Arka.

**Kriteria selesai tahap pertama (M2/M3), butir 11–14:**

11. Semua fitur CORE-01 sampai CORE-36 lulus daftar uji manual Laras (#16) di staging, tanpa perangkat nyata.
12. `insights.daily_tally` bereaksi pada `order.paid`, `order.voided`, `refund.created` dan kartunya tampil di `owner.home_cards`; tidak ada modul kedua.
13. Tidak ada penyedia QRIS/SMS nyata dan tidak ada deploy produksi.
14. (Diasumsikan, I11) Admin sistem bisa melihat daftar usaha dan pemiliknya, suspend dan mengaktifkan usaha, dan tidak bisa membaca isi data toko; kriteria terima ada di #76. Jika user tidak mengonfirmasi, butir ini keluar dari tahap pertama dan I11 pindah ke tahap berikut.

**Butir pertama yang diuji lebih dulu (risiko terbesar):** spike C13. Tim agent bisa menjalankannya sebagian tanpa perangkat fisik (harness, simulasi 3G). Jika C13 gagal, rencana offline MVP berubah sebelum satu fitur dibangun.

## 5. Keputusan yang hanya bisa dijawab user

Aturan sumber (`open-questions.md`): jika batas waktu lewat tanpa keputusan, rekomendasi CTO dipakai sementara dan dicatat. User belum menjawab butir di bawah. Asumsi default berikut dipakai sementara, bisa diubah lewat konfigurasi, dan dikonfirmasi nanti (`docs/PROJECT.md`, PR #48): nama produk = placeholder konfigurasi ("LunarPOS" hanya di UI); segmen pilot F&B kecil; Tailwind v4 diterima; edmi-ui salin-dan-kunci; ikon Phosphor jika dipakai edmi-ui; struk WhatsApp lewat `wa.me`; QRIS = antarmuka plus konfirmasi manual/mock; OTP = antarmuka plus mock; tanpa iPad; Android = jalur web/PWA.

| ID | Pertanyaan | Rekomendasi dari dokumen | Batas (dari dokumen) |
|---|---|---|---|
| Q1 | Segmen pilot pertama | F&B kecil | Akhir Sprint 0 |
| Q2 | Nama produk dan domain (PRD masih `[NAMA PRODUK]`) | Nama mudah diucapkan, domain `.id` dan `.com` tersedia, cek merek | Sebelum Sprint 7 |
| Q3 | Penyedia QRIS | Bicara dengan 3 penyedia, pilih yang punya submerchant dan sandbox | Daftar pendek akhir Sprint 0; kontrak akhir Sprint 5 |
| Q4 | Struk WhatsApp | Tautan `wa.me`, bukan API berbayar | Sprint 0 |
| Q5 | Ukuran tim dan anggaran | Dokumen mengasumsikan 7 orang plus CTO; tim kita 9 agent, tanpa Android dan desain tetap | Sebelum Sprint 0 |
| Q6 | Usaha pilot (juga [JUMLAH] di PRD bagian 8) | 5–10 usaha F&B di satu kota | Daftar awal Sprint 3 |
| Q7 | Batas paket gratis | 1 outlet, 2 pengguna aktif, 2 perangkat kasir, laporan 12 bulan | Akhir Sprint 0 |
| Q11 | Penyedia awan dan lokasi data | Wilayah Jakarta, Postgres 18 terkelola, cek hukum. **Catatan:** staging kita di Dokploy; produksi belum ditentukan | Akhir Sprint 0 |
| Q12 | iPad di MVP | Ya, terbatas: tanpa printer | Sprint 0 |
| Q13 | Koreksi materi investor | Ya, beri catatan perangkat keras penuh hanya Android | Sebelum presentasi berikutnya |
| Q15 | Lisensi kode | Privat tertutup, tinjauan hukum | Sebelum kontributor luar pertama |
| — | (a) Tailwind v4 masuk stack? | Terima (syarat edmi-ui) | Awal Sprint 0, **to agree** |
| — | (b) Ikon: Phosphor atau set sendiri? | Phosphor (riset Raka; asumsi default) | Dikonfirmasi nanti |
| — | (c) edmi-ui: salin-dan-kunci atau ikuti pembaruan? | **Salin-dan-kunci** (rekomendasi Arka) | Awal Sprint 0, **to agree** |
| — | (d) Tablet sasaran punya WebView Chrome 111+, atau user bersedia mensyaratkannya? (Tailwind v4 butuh Chrome 111) | Tidak diketahui; cek versi WebView ikut uji perangkat nyata (di luar tahap ini, O11) | Sebelum Sprint 1, **to agree** |
| — | Kebutuhan CI/staging dari user: `act_runner` untuk org LunarAxel, kredensial read-only Gitea untuk Dokploy, subdomain staging, env staging di Vault | Tanpa ini butir 2 tidak bisa lulus. Diminta lewat Arka dan Keith | Awal Sprint 0 (usulan, **to agree**) |
| — | Tanggal mulai Sprint 0 dan deadline MVP/pilot | Tidak ada di sumber. Peta jalan: sekitar 22 minggu dari persetujuan sampai pilot, perkiraan kasar | **to agree** |
| — | Gerbang Sprint 1 butir 1: persetujuan A2 (lingkup), A5 (paket), A7 (segmen) | A2 dan A5 berstatus Usulan | Akhir Sprint 0 |

Q8, Q9, Q10 jatuh di luar Sprint 0 (Tahap 2 sampai Sprint 8), tidak diminta sekarang. Q14 diganti butir 7 bagian 4.

## 6. Risiko

| Risiko | Pemicu | Respons |
|---|---|---|
| C13 gagal (penyimpanan atau sinkron tidak memenuhi NFR-05/06) | Tulis ≥ 50 ms per pesanan, data rusak, atau sinkron ≥ 60 detik | Berhenti, ubah desain offline lewat ADR sebelum Sprint 1; keputusan Arka dan user |
| Riset C12 tidak menemukan jalur cetak web/PWA yang layak | Riset Raka (#15) menyimpulkan tidak ada jalur layak | Draf ADR mencatat alternatif; Arka memutuskan |
| edmi-ui tidak cocok dengan Svelte 5, offline, atau Capacitor | Riset Raka menemukan konflik | Raka lapor ke Arka; user memutuskan lanjut, bungkus, atau ganti |
| Q-keputusan tidak dijawab | Batas lewat | Pakai rekomendasi dan catat |
| edmi-ui v0.7.0, satu pemelihara, breaking change diperbolehkan | Rilis baru mengubah API komponen | Salin-dan-kunci versi; tidak ikut pembaruan otomatis |
| WebView tablet di bawah Chrome 111 | Tampilan rusak di perangkat acuan | Cek versi WebView di spike C12; user memutuskan mensyaratkan versi minimum |
| Performa tablet 3 GB belum diukur | Lambat di perangkat acuan (NFR-01 sampai 03) | Di luar tahap ini (O11); diukur saat ada perangkat nyata |
| Runner Gitea belum tersedia | Tidak ada `act_runner` saat PR pertama dibuka | `bun run check` lokal wajib per PR; staging otomatis (butir 2) tertunda, tanyakan ke user |
| Tim lebih kecil dari asumsi dokumen | Q5 tanpa jawaban | Lingkup tetap, jadwal mundur (aturan roadmap bagian 1) |

## 7. Persetujuan

- Status: **Approved**
- **Approved by user via Keith, 2026-12-08**

Perubahan berikutnya menjadi versi baru dengan satu baris per perubahan dan alasannya.

## 8. Riwayat versi

| Versi | Tanggal | Perubahan | Alasan |
|---|---|---|---|
| 0.1 | 8 Des 2026 | Draf pertama | Permintaan Arka |
| 1.0 | 8 Des 2026 | Disetujui user via Keith. Lingkup diperluas ke inti plus CORE-01..36 (I9) dan satu contoh modul `insights.daily_tally` (I10); I7 jadi riset plus mock tanpa perangkat nyata; Out dan ukuran selesai disesuaikan; asumsi default dicatat di bagian 5 | Komentar Arka di PR #1 atas persetujuan user |
| 1.1 | 8 Des 2026 | Hapus kalimat C12 yang menunggu perangkat/keputusan user; label "Sprint 0" untuk lingkup penuh diganti "tahap pertama" dan bagian 4 dipecah (butir 1–10 M1, 11–13 M2/M3); pemilik Android (Sekar, hanya jika murah) dan desain (`DESIGN.md` + edmi-ui, ditinjau Arka) disamakan dengan PR #48; ikon Phosphor diisi | Request changes Fajar di PR #1. Lingkup tidak berubah |
| 1.2 | 8 Des 2026 | Tambah I11 Admin sistem (platform) dengan butir selesai 14 dan batas O12, ditandai diasumsikan dan menunggu konfirmasi user; rujukan #76. CORE-01 sampai CORE-36 tidak berubah | Permintaan user via Keith, diteruskan Arka. Lingkup bertambah satu item, jadi versi baru |
