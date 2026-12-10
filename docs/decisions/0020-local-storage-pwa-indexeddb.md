# ADR-0020: Penyimpanan lokal MVP: IndexedDB di PWA dengan mitigasi, SQLite sebagai jalur pengerasan

| | |
|---|---|
| Status | Diterima untuk MVP; perlu konfirmasi user (lihat `docs/PROJECT.md` bagian Asumsi) |
| Tanggal | 2026-12-08 |
| Pengambil keputusan | Arka (Project Lead) |

## Konteks
- ADR-0005 memutuskan offline-first dengan kotak keluar mutasi. Penyimpanannya SQLite di Android dan IndexedDB di browser, dengan detail menunggu spike C13.
- Tahap ini memakai jalur web/PWA, tanpa perangkat fisik. Capacitor hanya dibuat jika murah (#43).
- Spike C13 (`docs/research/c13-offline-sync.md`) menunjukkan hal-hal berikut:
  - Tulis lokal sekitar 1 ms per pesanan, sinkron 500 mutasi di 3G simulasi 7–51 detik, atomisitas dan harness lulus.
  - Chromium bisa menghapus seluruh IndexedDB setelah proses dimatikan paksa saat tulis beruntun (4 dari 12 run pada jeda 0–5 ms, 0 dari 12 pada jeda 40 ms).

## Keputusan
1. **MVP memakai IndexedDB di PWA**, lewat antarmuka `LocalStore` di `packages/sync/src`, dengan durability `strict`. Satu penjualan (order, baris, pembayaran, mutasi) ditulis dalam satu transaksi. Tidak ada API hapus untuk data yang belum tersinkron.
2. **Empat mitigasi wajib** sebelum MVP dianggap selesai (#23, PR #63):
   - minta penyimpanan permanen saat pemasangan, dengan statusnya terlihat;
   - kirim outbox segera setelah tiap penjualan;
   - tampilkan hitungan belum terkirim, dengan peringatan bila lebih dari 0 selama 5 menit saat online;
   - deteksi database hilang lewat penanda di luar IndexedDB, dengan pesan jelas dan bootstrap ulang.
3. **SQLite di Capacitor Android adalah jalur pengerasan**, di belakang antarmuka yang sama. Dikerjakan bersama keputusan C12 (usulan ADR di PR #60) setelah user mengonfirmasi perangkat dan printer. Tidak masuk tahap ini kecuali #43 dinaikkan.
4. **NFR-06 untuk PWA** dinyatakan sebagai: nol penjualan setengah jadi, dan kehilangan karena browser membuang database IndexedDB terdeteksi serta terlihat di perangkat. Batasnya: kalau seluruh data situs dihapus (termasuk penanda di localStorage), perangkat tampak seperti baru dan penjualan yang belum terkirim hilang tanpa peringatan di perangkat itu. Ini dicatat sebagai asumsi yang perlu dikonfirmasi user.
5. **Tes yang dijaga:**
   - harness sinkron (`apps/api/internal/syncsim`) tetap di `bun run check`; benchmark tulis dan uji tutup paksa ada di `bun run e2e`;
   - uji tutup paksa berjalan dengan jeda 40 ms;
   - varian jenuh (`CRASH_PACE_MS=0`) dijalankan manual sebelum rilis. Database yang terhapus di varian ini sudah diketahui (lihat laporan) dan bukan regresi. Yang dianggap regresi hanya penjualan setengah jadi atau `device_seq` berlubang.

## Alternatif yang dipertimbangkan
- **Langsung Capacitor + SQLite untuk MVP.** Ketahanan lebih baik, tetapi menambah build Android, penandatanganan dan uji perangkat. Semua itu di luar asumsi tahap ini ("tanpa uji perangkat nyata", Capacitor hanya jika murah).
- **Kasir browser online-first.** Melanggar janji utama produk (NFR-04, tetap jualan tanpa internet).
- **OPFS + SQLite WASM di browser.** Menjanjikan, tetapi belum diukur ketahanannya terhadap mati paksa. Menambah dependensi dan pekerja (worker). Bisa dievaluasi kemudian di belakang `LocalStore`.

## Konsekuensi
- ADR-0005 tetap berlaku. Kalimat "penyimpanan menunggu spike C13" diganti rujukan ke ADR ini.
- Ada risiko sisa di PWA: penjualan yang belum terkirim bisa hilang bila browser membuang database. Mitigasi membuat jendelanya pendek dan kejadiannya terlihat. User perlu menerima risiko ini, atau meminta Capacitor + SQLite.
- Saat ada tablet acuan, uji C13 1–3 diulang di perangkat dan hasilnya ditambahkan ke laporan.
