# Observability

Masalah di POS sering terjadi di perangkat yang tidak bisa dilihat langsung. Karena itu perangkat ikut melaporkan kesehatannya.

## 1. Log

- JSON terstruktur, satu baris per kejadian.
- Kolom wajib: `ts`, `level`, `msg`, `request_id`, `business_id`, `device_id` (jika ada), `route`, `duration_ms`.
- Dilarang di log: lihat `docs/architecture/security.md` bagian 4.
- Retensi: 30 hari dapat dicari, 1 tahun diarsipkan.

## 2. Jejak (tracing)

- OpenTelemetry untuk HTTP, query DB, panggilan penyedia pembayaran, dan pemrosesan outbox.
- Jejak sinkron push mencakup setiap mutasi dalam batch sebagai span terpisah.

## 3. Metrik utama

| Metrik | Mengapa | Peringatan |
|---|---|---|
| Latensi dan tingkat kesalahan API per rute | Kesehatan umum | p95 > 500 ms atau 5xx > 1% selama 5 menit |
| Hasil mutasi per jenis (`applied`, `needs_review`, `rejected`) | Kesehatan sinkron | `rejected` > 0,1% per jam |
| Jumlah kotak keluar per perangkat (dari heartbeat) | Perangkat yang tertinggal | Ada perangkat > 500 mutasi tertunda atau tidak terlihat > 24 jam saat jam buka |
| Selisih `created_at` dan `recorded_at` | Jam perangkat dan keterlambatan sinkron | Median > 10 menit |
| `total_mismatch` per hari | Bug perhitungan uang | Lebih dari 0 |
| Latensi pembuatan tagihan QRIS dan waktu sampai webhook | Pengalaman bayar | p95 pembuatan > 3 detik; webhook > 30 detik |
| Pembayaran yatim per hari | Masalah QRIS | Naik tajam dibanding minggu lalu |
| Outbox belum terbit | Pemrosesan latar | > 1.000 atau umur tertua > 5 menit |
| Kegagalan cetak (dari heartbeat) | Perangkat keras | Satu perangkat gagal > 20% dalam satu jam |

## 4. Heartbeat perangkat

Mutasi `device.heartbeat` setiap 5 menit saat online, berisi:

- Versi aplikasi dan sistem operasi
- Jumlah mutasi di kotak keluar dan yang perlu ditinjau
- Kursor sinkron terakhir
- Status printer dan jumlah kegagalan cetak
- Sisa penyimpanan
- Selisih jam terhadap server

Data ini muncul di admin (daftar perangkat) dan di dasbor internal tim.

## 5. Laporan kesalahan klien

- Kesalahan tak tertangani di aplikasi web dan Android dikirim ke layanan pelaporan kesalahan, dengan `business_id` dan `device_id`, tanpa data pribadi.
- Kesalahan saat offline disimpan dan dikirim saat online.

## 6. Tujuan layanan (SLO) MVP

| Hal | Target |
|---|---|
| Ketersediaan API | 99,5% per bulan |
| Sinkron push berhasil (tidak termasuk `rejected` karena data) | 99,9% |
| Webhook QRIS diproses dalam 10 detik setelah diterima | 99% |

Catatan: karena kasir bekerja offline, gangguan API tidak menghentikan penjualan. SLO ini mengukur kesegaran data dan QRIS, bukan kemampuan berjualan.

## 7. Siaga

Selama pilot, satu engineer siaga pada jam operasional outlet (misalnya 07.00–23.00 waktu usaha). Prosedur insiden, mematikan fitur, dan memberi tahu usaha pilot ada di `docs/engineering/incident-runbook.md`.

## 8. Yang sudah ada di kode

- `GET /metrics` (teks Prometheus, tanpa dependensi baru): tertutup (404) kecuali `METRICS_TOKEN` diisi, lalu wajib `Authorization: Bearer <token>`. Label hanya pola rute dan kode hasil, tidak ada id. Kode: `apps/api/internal/platform/metrics`, `apps/api/internal/http/metrics.go`, `apps/api/cmd/api/metrics.go`.
- Log akses memuat `business_id` dan `device_id` bila permintaan terautentikasi.
- Definisi peringatan: `ops/observability/alerts.yaml` (format aturan Prometheus; tiap aturan menunjuk bagian runbook). Dasbor: `ops/observability/dashboard.json` (Grafana). Belum ada Prometheus atau Grafana terpasang; berkas ini siap diimpor.
- Belum ada: metrik per perangkat dari heartbeat, kegagalan cetak, pembayaran yatim, waktu webhook (alasannya di komentar akhir `alerts.yaml`).
