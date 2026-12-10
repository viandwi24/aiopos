# Rencana: menyelesaikan backlog MVP (tanpa QRIS live)

Status: aktif, mulai 2026-12-09. Pemilik: sesi agent orkestrator, atas permintaan user.

## Tujuan

Menyelesaikan cerita di `docs/delivery/backlog-mvp.md` berurutan, sekaligus merombak UI/UX kasir
(`apps/pos`) dan admin (`apps/web`) supaya enak dipakai. Kerja langsung di `main` lokal (keputusan
user 2026-12-09), commit per gelombang setelah pemeriksaan hijau.

## Aturan kerja

- Setiap fitur satu irisan vertikal: migrasi → query → domain → handler → OpenAPI → klien → UI → tes.
- Spec di `docs/specs/` diperbarui bersama perilakunya. Aturan yang belum diputuskan memakai
  rekomendasi di docs, dibuat bisa diatur, dan dicatat di tabel asumsi `docs/PROJECT.md`.
- Tarif pajak, fee pembayaran, teks hukum, dan detail API penyedia tidak ditulis dari ingatan.
- Perubahan uang, sinkron, RLS, dan pembayaran ditinjau agent terpisah yang tidak menulis kodenya.
- Nomor migrasi dibagi di awal gelombang supaya agent paralel tidak bertabrakan.

## Gelombang

| # | Isi | Cerita |
|---|---|---|
| 1 | UX ulang kasir dan admin; daftar akun/OTP/usaha di web; opsi tambahan dan impor katalog; diskon, pajak/layanan/pembulatan, tipe pesanan, metode bayar manual, pembayaran campuran (server); persetujuan PIN, laporan shift, riwayat transaksi (server) | US-010–013, 023–024, 043, 054–056, 061–062, 065, 093, 102 |
| 2 | UI kasir dan admin untuk fitur gelombang 1; tagihan terbuka + SSE; split bill; batal dan refund | US-070–072, 100–101, 144 |
| 3 | Pelanggan, kasbon, stok dan opname, laporan standar + ekspor Excel, ringkasan HP | US-110–113, 120–123, 130–132 |
| 4 | Pengaturan struk, struk digital (tautan wa.me), audit log, ekspor data, akses dukungan, preset, mutasi ditolak | US-082–083, 143, 150–153 |
| 5 | QRIS: hanya lapisan penyedia tiruan (mock) di belakang antarmuka, karena penyedia belum dipilih (Q3) | US-063–064 |

Di luar jangkauan sesi ini (butuh perangkat fisik, keputusan pendiri, atau orang): US-006, US-160,
US-163–166, CI runner sungguhan, penyedia OTP/QRIS nyata.
