# Strategi pengujian

Yang paling mahal jika salah di POS adalah uang, isolasi tenant, dan data yang hilang saat offline. Pengujian disusun sesuai urutan itu.

## 1. Lapisan tes

| Lapisan | Alat | Cakupan | Kapan berjalan |
|---|---|---|---|
| Unit Go | `testing` | Logika domain, perhitungan uang | Setiap PR |
| Unit TS | `bun test` | Perhitungan uang, mesin sinkron, status keranjang | Setiap PR |
| **Vektor uji bersama** | JSON di `packages/contracts/test-vectors`, dibaca `go test` dan `bun test` | Uang dihitung identik di Go dan TS (sudah berjalan: V1–V5 lulus di keduanya) | Setiap PR |
| Aturan repo | `bun test scripts` | Pemeriksaan ukuran, batas impor, dokumen, dan hook agent | Setiap PR |
| Integrasi Go | Postgres nyata dalam kontainer | Repositori, RLS, migrasi, alur push | Setiap PR |
| **Isolasi tenant** | Tes otomatis per tabel | Lihat `docs/architecture/multitenancy.md` bagian 7 | Setiap PR |
| Kontrak | OpenAPI vs server | Bentuk jawaban sesuai `docs/architecture/openapi.yaml` | Setiap PR |
| **Simulasi sinkron** | Harness Go dengan perangkat virtual | Lihat `docs/architecture/offline-sync.md` bagian 8 | Setiap PR (singkat), setiap malam (panjang) |
| Komponen | `bun test` + Testing Library (diverifikasi di Sprint 0; fallback Vitest dijalankan dengan Bun) | Komponen kasir penting | Setiap PR |
| E2E | Playwright, dijalankan lewat `bunx playwright test` | Alur F1–F12 di `docs/ux/flows.md` | Setiap PR (alur utama), setiap malam (semua) |
| Perangkat nyata | Manual dengan skrip + Playwright di Android | Printer, laci, offline, kinerja | Setiap rilis |
| Kinerja | Tes Go dengan tag `perf`, skrip `bun` | NFR-01 sampai NFR-05; hasil dan cara membaca di `docs/qa/performance-report.md` | Setiap malam dan setiap rilis |

## 2. Yang wajib diuji

### Uang
- Setiap aturan di `docs/architecture/data-model.md` bagian 4 punya vektor uji.
- Uji properti: untuk ribuan pesanan acak, jumlah alokasi diskon dan pajak per baris selalu sama dengan totalnya; total tidak pernah negatif; refund berulang sampai penuh selalu berakhir di nol.
- Uji regresi: setiap bug uang yang ditemukan menjadi vektor uji baru.

### Kriteria terima
Setiap kriteria terima di spec modul (`docs/specs/`) punya minimal satu tes otomatis yang namanya menyebut ID fitur, atau satu langkah di daftar uji manual jika tidak bisa diotomatisasi (misalnya printer fisik).

### Sinkron
- Mutasi ganda, tidak berurutan, dan terlambat berhari-hari.
- Staf dinonaktifkan saat mutasinya masih di kotak keluar.
- Tagihan terbuka diubah di dua perangkat (semua baris tabel `docs/architecture/offline-sync.md` bagian 5.1).
- Aplikasi dimatikan paksa di setiap titik alur bayar.

### Pembayaran
- Adaptor penyedia diuji dengan sandbox penyedia dan dengan penyedia palsu di tes otomatis.
- Webhook ganda, tanda tangan salah, nominal berbeda, pembayaran setelah kedaluwarsa.

## 3. Perangkat uji

| Perangkat | Peran |
|---|---|
| Tablet Android 8 inci, RAM 3 GB, Android 10 | Perangkat acuan (NFR-09) |
| Tablet Android 10–11 inci kelas menengah | Pembanding |
| HP Android kelas bawah | Mode HP |
| iPad (Safari) | Kasir browser tanpa printer |
| Laptop (Chrome) | Admin dan kasir browser |
| 3 printer 58 mm Bluetooth berbeda merek, 1 printer 80 mm LAN, 1 printer USB, 1 laci kas | Spike C12 dan uji rilis |

## 4. Data uji

- `db/seed/demo`: satu usaha kafe dan satu toko dengan katalog, staf, dan transaksi 30 hari untuk demo dan uji laporan.
- `db/seed/load`: generator data ukuran pilot (100 usaha, 1 juta transaksi) untuk uji kinerja query laporan.
- Tidak ada data pribadi asli di lingkungan selain produksi.

## 5. Gerbang kualitas di CI

Semua gerbang dijalankan oleh satu perintah, `bun run check`, yang juga dijalankan CI. PR tidak bisa digabung jika:

1. Ada tes yang gagal.
2. Ada tabel usaha tanpa kebijakan RLS atau tanpa tes isolasi.
3. Vektor uji uang berbeda hasil antara Go dan TS.
4. Bundel kasir melebihi anggaran.
5. Kontrak OpenAPI tidak cocok dengan server.
6. Pemeriksaan repo gagal: berkas terlalu besar, impor melanggar batas, rujukan dokumen putus, atau hasil generate basi.
7. Cakupan tes untuk paket `sales/money`, `payments`, `sync`, dan `cash` turun di bawah 90%.

## 6. Simulasi sinkron panjang (malam) dan ukuran kinerja

Dua harness berjalan di atas handler sungguhan dan Postgres sungguhan. Yang pendek ikut `bun run check`; yang panjang hanya malam hari dan sebelum rilis, di balik tag build supaya tidak memperlambat PR.

| Apa | Perintah (dari `apps/api`) | Yang dibuktikan |
|---|---|---|
| Simulasi kanal 3G, dua perangkat, 500 mutasi (NFR-05) | `go test -tags integration -run TestSyncSimulation -v ./internal/syncsim` | Tidak ada mutasi hilang atau ganda di jaringan yang kehilangan permintaan, waktu tautan di bawah 60 detik |
| **Simulasi malam: banyak perangkat, handler sungguhan** (US-145) | `go test -tags 'integration nightly' -run TestNightlySyncConvergence -timeout 30m -v ./cmd/api` | Setelah semua kotak keluar kosong, server memuat persis yang dibuat perangkat (lihat di bawah) |
| Ukuran kinerja server (US-161) | `go test -tags 'integration perf' -run TestPerfServer -timeout 60m -v ./cmd/api` | Angka di `docs/qa/performance-report.md` |
| Ukuran kinerja keranjang dan bayar | `cd apps/pos && bun src/lib/cashier/perf.bench.ts` | NFR-01 dan NFR-02 sisi hitung |

### Simulasi malam (`apps/api/cmd/api/syncsim_nightly_integration_test.go`)

Enam perangkat (bawaan) satu outlet, masing-masing 400 penjualan tunai dipukul offline lalu disambung kembali, melalui `core/sync` dan semua handler yang didaftarkan `main.go`, dengan semua modul menyala. Kekacauan yang disuntikkan, semuanya acak tetapi tetap per `seed`:

- jawaban hilang, sehingga satu paket dikirim ulang;
- mutasi yang sudah dijawab dikirim lagi;
- paket tidak berurutan;
- paket yang sama dikirim dua kali sekaligus (sambung ulang yang berlomba dengan permintaan yang masih jalan);
- penjualan yang sama dikirim ulang dalam mutasi baru;
- konflik: beberapa perangkat memakai nomor struk yang sama, dan beberapa perangkat menambah baris ke tagihan terbuka yang sama.

Pemeriksaan akhir (semuanya dihitung dari kotak keluar perangkat, bukan dari jawaban server):

1. tanda terima: satu per mutasi, tidak ada yang `rejected`;
2. pesanan: tiap pesanan tepat satu kali, nomor struk unik, yang bentrok diganti nama sekali per nomor bersama, tidak ada `total_mismatch`;
3. uang: jumlah total pesanan, jumlah pembayaran, dan uang tunai per shift sama dengan yang dicatat perangkat;
4. stok: setiap unit terjual keluar dari rak tepat satu kali, `stock_balances` sama dengan jumlah `stock_movements`, jumlah gerakan jual sama dengan jumlah baris pesanan;
5. kejadian: satu `order.paid` per pesanan, semua pengiriman kejadian selesai;
6. tagihan terbuka: semua baris dari semua perangkat ada tepat satu kali dan total sama dengan baris, juga bila ditarik dari nol.

Variabel: `SYNC_NIGHTLY_DEVICES`, `SYNC_NIGHTLY_ORDERS` (per perangkat), `SYNC_NIGHTLY_SEED`. Seed dicetak di awal; kegagalan diulang dengan `SYNC_NIGHTLY_SEED=<seed>`. Workflow malam (`.gitea/workflows/nightly.yml`) memakai 8 perangkat x 1.500 penjualan. Belum ada runner, jadi sementara dijalankan dengan tangan sebelum rilis.

Batas: perangkat virtual memanggil layanan sinkron langsung (tanpa HTTP dan model tautan; keduanya sudah di harness `syncsim`). Gabungan keduanya (HTTP + 3G + handler sungguhan) belum ada.
