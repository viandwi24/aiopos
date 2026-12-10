# Laporan kinerja (US-161)

Tanggal ukur: 9 Desember 2026. Kode: commit `3662956` ditambah perubahan kerja yang belum di-commit (modul tahap 2 sedang dibangun agen lain di checkout yang sama).

Yang diukur dibandingkan dengan NFR di `docs/product/PRD.md` bagian NFR. Semua angka NFR dibaca dari PRD, tidak ditambah atau diubah.

## Ringkasan

| NFR | Target | Yang bisa diukur tanpa perangkat | Hasil | Status |
|---|---|---|---|---|
| NFR-01 Tambah item ke keranjang | < 100 ms di perangkat acuan | Biaya hitung (tambah item + total) di CPU laptop | p99 0,03 ms untuk keranjang 100 baris | Hitungan jauh di bawah anggaran. Waktu ketuk sampai layar berubah (render) **belum diukur**, butuh tablet acuan (US-160) |
| NFR-02 Bayar tunai termasuk simpan lokal | < 300 ms | Hitung pembayaran + satu tulis ke IndexedDB palsu | p99 0,32 ms (keranjang 30 baris) | Sama: kode kita murah; kecepatan penyimpanan flash tablet **belum diukur** |
| NFR-03 Buka aplikasi dari tertutup | < 3 detik | Tidak bisa tanpa perangkat | **Belum diukur** | Terbuka, butuh tablet acuan |
| NFR-04 Berjalan tanpa internet | Semua fitur kecuali QRIS dan laporan lintas perangkat | Bukan ukuran waktu | Dicakup tes skenario offline | Di luar laporan ini |
| NFR-05 Sinkron 500 transaksi di 3G | < 60 detik | Simulasi harness `syncsim` (waktu tautan virtual, profil 3G, 25% permintaan hilang) + kerja server | Perangkat terburuk 51 detik, yang lain 13 detik; server memproses 500 penjualan dalam 2,9 detik | Lulus di simulasi dengan margin tipis pada tautan yang sangat buruk. Spike tablet nyata (C13) **belum** |

Kesimpulan: tidak ada titik panas yang perlu perbaikan kode atau migrasi (migrasi 0031 **tidak dipakai**). Dua batasan keras tersisa untuk US-160 (perangkat nyata): waktu render dan penyimpanan di tablet acuan untuk NFR-01 sampai NFR-03, dan 3G nyata untuk NFR-05.

## Cara mengukur

Catatan: angka kasir di bawah dari satu jalan; jalan berikutnya bisa berbeda beberapa kali lipat di persentil tinggi (derau mesin), nilai p50 stabil.

Mesin: Apple M2 (macOS), Postgres 18 di Docker lokal (`pos-platform-db-1`), satu mesin menjalankan server dan database. Angka ini adalah **batas bawah** untuk server kecil di jaringan nyata dan **tidak** mewakili tablet.

```
# Server: push, pull, laporan (memuat 1 juta pesanan, sekitar 2 menit)
cd apps/api && go test -tags 'integration perf' -run TestPerfServer -timeout 60m -v ./cmd/api
#   PERF_BUSINESSES (100) dan PERF_ORDERS per usaha (10000) bisa diubah untuk uji cepat

# Hitung keranjang dan bayar di sisi kasir (NFR-01, NFR-02)
cd apps/pos && bun src/lib/cashier/perf.bench.ts

# Simulasi sinkron 3G (NFR-05)
cd apps/api && go test -tags integration -run TestSyncSimulation500On3G -v ./internal/syncsim
```

Ketiganya dijalankan setiap malam oleh `.gitea/workflows/nightly.yml` (belum ada runner). Hasil di bawah adalah salinan keluaran satu kali jalan.

## 1. Hitung di sisi kasir (NFR-01, NFR-02)

Berkas: `apps/pos/src/lib/cashier/perf.bench.ts`. Keranjang memakai pajak 11%, biaya layanan 5%, dan pembulatan, jadi `computeOrder` mengerjakan seluruh langkahnya. Penyimpanan lokal memakai `fake-indexeddb` (IndexedDB di memori): menunjukkan biaya kode kita di sekitar penyimpanan (baris, satu mutasi kotak keluar, satu transaksi), bukan kecepatan flash.

| Pengukuran | n | p50 | p95 | p99 | maks |
|---|---|---|---|---|---|
| Tambah item + total, keranjang 0 baris | 20.000 | 0,002 ms | 0,004 ms | 0,009 ms | 3,0 ms |
| Tambah item + total, keranjang 10 baris | 20.000 | 0,003 ms | 0,004 ms | 0,010 ms | 1,2 ms |
| Tambah item + total, keranjang 30 baris | 20.000 | 0,006 ms | 0,008 ms | 0,011 ms | 1,2 ms |
| Tambah item + total, keranjang 100 baris | 20.000 | 0,017 ms | 0,022 ms | 0,029 ms | 1,1 ms |
| Bayar tunai, hitung saja, 3 baris | 2.000 | 0,008 ms | 0,012 ms | 0,035 ms | 0,6 ms |
| Bayar tunai, hitung + simpan lokal, 3 baris | 2.000 | 0,044 ms | 0,067 ms | 0,235 ms | 1,2 ms |
| Bayar tunai, hitung + simpan lokal, 10 baris | 2.000 | 0,057 ms | 0,070 ms | 0,094 ms | 0,9 ms |
| Bayar tunai, hitung + simpan lokal, 30 baris | 2.000 | 0,106 ms | 0,130 ms | 0,324 ms | 1,4 ms |

Cara membaca: anggaran 100 ms dan 300 ms dipakai hampir seluruhnya oleh hal lain (render Svelte, sentuhan, penyimpanan flash, cetak struk). Biaya hitung kita memakai kurang dari 0,5 ms di laptop. Walau tablet 50 kali lebih lambat dari laptop (perkiraan kasar untuk kelas RAM 3 GB), hitungan masih di bawah 20 ms. Pengukuran yang menentukan NFR-01 dan NFR-02 harus dilakukan di tablet acuan dengan alat ukur dari aplikasi (halaman `/bench/pin` di `apps/pos` adalah contoh pola yang sudah ada untuk PIN).

## 2. Server: sinkron push dan pull (NFR-02 sisi server, NFR-05)

`TestPerfServer`, penjualan tunai dua baris lewat handler `order.complete` sungguhan dan Postgres sungguhan (layanan sinkron dipanggil langsung; tidak termasuk jaringan dan middleware HTTP).

| Pengukuran | n | p50 | p95 | p99 | maks |
|---|---|---|---|---|---|
| Push 1 penjualan per permintaan, satu perangkat | 1.000 | 4,93 ms | 11,75 ms | 16,2 ms | 46,7 ms |
| Push 50 penjualan per permintaan | 10 | 271,9 ms | 564,5 ms | | |
| Push 1 penjualan, 8 perangkat paralel | 2.000 | 12,6 ms | 19,5 ms | 25,7 ms | 40,1 ms |
| Pull satu halaman 500 perubahan | 10 | 3,81 ms | 8,5 ms | | |
| Pull tanpa perubahan baru (polling) | 200 | 1,38 ms | 3,52 ms | 5,41 ms | 6,4 ms |

Laju: sekitar 166 penjualan per detik dari satu perangkat, sekitar 590 per detik untuk satu usaha dengan 8 perangkat. Sehari penuh dua tablet (1.000 penjualan) selesai diproses server dalam sekitar 6 detik.

Catatan: penjualan tidak ikut dalam pull (hanya katalog, pengaturan, dan tagihan terbuka); karena itu 5.000 baris `change_log` produk disuntikkan agar halaman pull punya isi.

### NFR-05 dengan model 3G

`TestSyncSimulation500On3G` (`apps/api/internal/syncsim`), dua perangkat virtual, 500 mutasi masing-masing, profil 3G, 25% permintaan hilang (lebih keras dari bawaan profil), mutasi ganda dan tidak berurutan, jam virtual:

| Perangkat | Mutasi | Permintaan | Hilang | Ganda terkirim | Terkirim (KB) | Waktu tautan |
|---|---|---|---|---|---|---|
| K1 | 500 | 10 | 1 | 2 | 396 | 13,1 detik |
| K2 | 500 | 10 | 7 | 3 | 590 | 51,0 detik |

Waktu tautan terburuk 51,0 detik, di bawah 60 detik. Margin tipis hanya pada jalan dengan tujuh permintaan hilang beruntun (setiap kegagalan menambah jeda 1, 2, 4, atau 8 detik). Untuk tautan yang tidak kehilangan permintaan, 500 mutasi selesai dalam belasan detik. Hasil ini bergantung pada model tautan di `network.go`; spike C13 di tablet nyata tetap diperlukan.

## 3. Server: laporan pada ukuran pilot

Data: 100 usaha x 10.000 pesanan = 1.000.000 pesanan selama 30 hari (2.000.000 baris pesanan, 1.000.000 pembayaran), dimuat dengan SQL massal dalam 90 detik. Laporan dijalankan untuk satu usaha tengah (10.000 pesanan). Setiap laporan dijalankan 11 kali; yang pertama dibuang (pemanasan).

| Laporan | Rentang | p50 | p95 |
|---|---|---|---|
| Ringkasan penjualan | 30 hari | 163,7 ms | 189,5 ms |
| Penjualan per produk | 30 hari | 89,9 ms | 117,3 ms |
| Metode bayar | 30 hari | 19,5 ms | 26,0 ms |
| Shift dan kasir | 30 hari | 9,7 ms | 10,9 ms |
| Kasbon | 30 hari | 1,4 ms | 5,1 ms |
| Ringkasan penjualan | hari ini | 49,8 ms | 88,4 ms |
| Penjualan per produk | hari ini | 48,4 ms | 55,7 ms |
| Metode bayar | hari ini | 25,1 ms | 33,0 ms |
| Shift dan kasir | hari ini | 6,6 ms | 7,8 ms |
| Kasbon | hari ini | 1,6 ms | 3,2 ms |
| Ringkasan pemilik (beranda) | hari ini | 98,6 ms | 111,9 ms |
| Riwayat pesanan, halaman pertama | | 13,3 ms | 15,5 ms |

Semua di bawah batas peringatan API (p95 500 ms, `docs/engineering/observability.md`). Laporan terberat memakai 38% batas itu pada ukuran pilot.

### Titik panas yang diperiksa

Ringkasan penjualan "hari ini" memakan 50 ms padahal hanya 333 pesanan, lebih dari yang diharapkan. `EXPLAIN (ANALYZE)` pada query `SalesTotals` di salinan data 1 juta pesanan:

- Rentang hari ini: seluruh rencana memakai indeks (`orders_closed`, `order_lines_order`, `payments_order`), 19 ms pada pembacaan pertama. Tidak ada pemindaian tabel penuh pada ukuran 1 juta. (Pada tabel kecil 10.000 pesanan pemindai memilih `Seq Scan` pada `order_lines` karena murah; itu tidak berlaku saat tabel besar.)
- Rentang 30 hari: 56 ms di database. Waktunya dihabiskan oleh pembacaan tumpukan (heap) 10.000 baris `orders` yang tersebar di antara usaha lain (`Bitmap Heap Scan`, sekitar 22 ms) dan 20.000 baris `order_lines` (sekitar 23 ms). Ini sifat tabel yang dipakai bersama banyak usaha, bukan indeks yang hilang.

Keputusan: **tidak ada migrasi 0031**. Ukuran pilot tidak membutuhkannya. Kandidat bila nanti lambat (belum dikerjakan): indeks cakupan `orders (business_id, closed_at) include (outlet_id, discount_total, service_charge_total, tax_total, tax_inclusive, total)` agar ringkasan memakai `Index Only Scan` (perlu `vacuum` yang cukup sering agar peta visibilitas terjaga), dan tabel ringkasan harian `insights_daily_tally`/`SalesDaily` untuk rentang panjang.

## 4. Yang belum diukur

1. Waktu ketuk sampai layar berubah dan penyimpanan di tablet acuan (NFR-01, NFR-02): butuh tablet dan Playwright di Android (US-160).
2. Buka aplikasi dari tertutup (NFR-03): sama.
3. Sinkron 500 transaksi di 3G sungguhan (NFR-05, spike C13).
4. Beban HTTP penuh (TLS, proxy, middleware, banyak koneksi): angka di atas memanggil layanan langsung. Lapisan HTTP menambah pekerjaan kecil (decode JSON, autentikasi token perangkat, log); ukur dengan alat beban (misalnya `k6`) saat staging punya alamat publik.
5. Beban serentak banyak usaha: uji di atas memakai satu usaha aktif di atas data besar. Kunci per-usaha tidak bersaing antar usaha, tetapi kolam koneksi (batas `pos_db_pool_max_conns`) perlu dipantau di staging.
