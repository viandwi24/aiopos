# Rencana: Tahap 2 dan Tahap 3 (modul, paket, kesiapan pilot)

Status: selesai 2026-12-09 (dimulai 2026-12-09). Pemilik: sesi agent orkestrator, atas permintaan user
("kompletkan semua yang ada di docs/").

## Tujuan

Membangun semua yang di `docs/` masih tertulis sebagai rencana: modul Tahap 2 dan Tahap 3
(`docs/product/feature-catalog.md` bagian 2, `docs/delivery/roadmap.md` bagian 6–7), sisa cerita
kesiapan pilot di `docs/delivery/backlog-mvp.md` E14/E16 yang bisa dikerjakan tanpa perangkat fisik.

## Aturan kerja

- Prinsip produk (user, 2026-12-09): UX terinspirasi Qasir dan KasirPintar; aplikasi harus tetap
  sederhana dan mudah, tidak boleh lebih sulit dari mereka. Modul mati secara bawaan, tidak
  menambah langkah di alur kasir inti saat mati, dan bisa dipakai tanpa konfigurasi wajib saat
  menyala. Di akhir, agent terpisah mereview semua alur terhadap prinsip ini.

- Setiap modul dikompilasi bersama dan dinyalakan per usaha, mengikuti
  `docs/architecture/module-system.md` (contoh hidup: `apps/api/internal/modules/dailytally`).
  Inti tidak mengimpor modul; modul hanya memakai `internal/core/<domain>/api`, `ext`, kejadian,
  kait, dan slot UI.
- Modul belum punya spec. Setiap modul menulis `docs/specs/modules/<kunci>.md` lebih dulu, berisi
  aturan, izin, kejadian, slot, API, dan batas yang diketahui. Aturan yang belum diputuskan memakai
  rekomendasi yang paling sederhana, bisa diatur, dan dicatat di tabel asumsi `docs/PROJECT.md`.
- Penyedia luar (ojek online, marketplace, WhatsApp Business API, gateway pembayaran kedua,
  penagihan) hanya lapisan tiruan di belakang antarmuka, seperti QRIS mock. Tarif, fee, teks hukum,
  dan detail API penyedia tidak ditulis dari ingatan.
- Perubahan uang, sinkron, RLS, dan pembayaran ditinjau agent terpisah sebelum commit gelombang.
- Nomor migrasi dibagi di awal gelombang. Commit per gelombang oleh orkestrator setelah
  `bun run check` hijau.

## Gelombang

| # | Isi | Migrasi |
|---|---|---|
| 6 | MOD-01 Meja · MOD-02 Layar dan printer dapur · MOD-03 Resep dan bahan baku · MOD-05 Loyalti dan promo · Kesiapan pilot (US-145, 161, 162, 163, 164, 165, 166) | 0027–0031 (0031 = pesan lewat QR) |
| 7 | MOD-04 Pesan lewat QR · MOD-06 Pesanan online · Penagihan langganan dan masa coba · Mode latihan · PKG-01 Multi-outlet | 0032 pesanan online, 0033 penagihan, 0034 multi-outlet (mode latihan tanpa migrasi) |
| 8 | MOD-07 Pembelian · MOD-08 Absensi · MOD-09 Akuntansi · MOD-10 Broadcast WhatsApp · MOD-11 Marketplace | 0035–0039 |
| 9 | PKG-02 Kiosk, layar pelanggan, layar antrean · PKG-03 Gateway kedua dan rekonsiliasi · API publik dan webhook · tinjauan akhir | 0040–0042 |

Nomor di tabel adalah nomor migrasi yang benar-benar dipakai.

Di luar jangkauan (butuh perangkat fisik, orang, atau kontrak): US-160 uji perangkat nyata,
penyedia sungguhan, aplikasi iOS (hanya catatan pertimbangan).

## Hasil

- Semua gelombang selesai. Tiap gelombang ditinjau agent terpisah: `docs/qa/review-wave6.md`,
  `docs/qa/review-wave7.md`, `docs/qa/review-wave8.md`, `docs/qa/review-wave9.md`. Temuan
  blocker dan major sudah diperbaiki; status per temuan ada di bagian "Status perbaikan".
- Tinjauan alur akhir terhadap prinsip "sesederhana Qasir/KasirPintar": `docs/qa/review-ux-flow.md`.
  Semua P1 sudah diperbaiki (PIN pemilik saat pasang tablet, `/mulai` cukup nama dan jenis usaha,
  menu admin 12 item saat semua modul mati).
- Belum dikerjakan: menghapus login kedua pemilik saat pasang tablet (butuh mekanisme serah-terima
  baru dan tinjauan keamanan), menu Antrean saat layar antrean terpasang tanpa modul dapur,
  metode bayar bawaan yang lebih ringan (P2-18), uji di peramban/perangkat nyata.
- `bun run check` penuh (termasuk uji integrasi) hijau pada 2026-12-09.
