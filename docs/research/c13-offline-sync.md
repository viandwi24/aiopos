# Laporan spike C13: offline dan sinkron (jalur web/PWA)

| | |
|---|---|
| Issue | #17 (data dari #12 / PR #58 + #63, dan #13 / PR #59) |
| Tanggal | 2026-12-08 |
| Penulis | Arka |
| Keputusan | ADR-0020 |

## Pertanyaan

Apakah penyimpanan lokal dan protokol push/pull memenuhi NFR-05 (500 transaksi tersinkron < 60 detik di 3G) dan NFR-06 (nol kehilangan data transaksi)? Lihat `docs/plans/active/sprint-0.md` bagian C13.

## Kesimpulan

**C13 lulus bersyarat untuk jalur PWA.**

- Kecepatan tulis, kecepatan sinkron, atomisitas per penjualan, dan determinisme harness lulus dengan selisih lebar.
- Ketahanan IndexedDB terhadap proses yang dimatikan paksa **tidak bisa dijamin** oleh browser. Karena itu NFR-06 di PWA dipenuhi dengan mitigasi, bukan dengan jaminan.
- SQLite (Capacitor) tidak diuji di tahap ini.

## Hasil per kriteria

| Uji C13 | Batas lulus | Hasil | Status |
|---|---|---|---|
| 1. Tulis 500 pesanan lengkap (order + 5 baris + pembayaran + mutasi outbox, satu transaksi) | < 50 ms per pesanan | Sekitar 1 ms saat mesin sepi (rata-rata 1,08 ms, p99 2,3 ms, maks 4,6 ms; run lain 0,91–0,96 ms). Sampai ±4 ms saat mesin ramai (rata-rata 3,58 ms, p99 11,6 ms, maks 22,7 ms). Semua dengan durability `strict` | Lulus (Chromium headless di server dev, bukan tablet) |
| 2. Matikan paksa saat menulis, cek tidak ada data setengah jadi | 0 setengah jadi | 0 penjualan setengah jadi di semua run. Kontrol negatif (tanpa transaksi bersama) terdeteksi | Lulus untuk atomisitas |
| 2b. Ketahanan setelah mati paksa (temuan) | 0 data hilang | Pada tulis beruntun, Chromium kadang menghapus **seluruh** database setelah SIGKILL (`checksum mismatch`). Detail di tabel bawah | **Tidak terjamin** |
| 3. Sinkron 500 mutasi di 3G | < 60 detik | 2 perangkat × 500 mutasi: 3G standar (hilang 14%) sekitar 7,1 detik; 3G keras (hilang 25%) 51,03 detik, waktu nyata 51,68 detik | Lulus (simulasi) |
| 4. Harness dua perangkat, jaringan putus-sambung, mutasi ganda | Hasil server = harapan, deterministik | Kirim ulang selalu `duplicate`, tidak pernah dobel. Seed sama memberi kejadian dan hasil sama (diuji) | Lulus |

Data database terhapus setelah SIGKILL (12 run × 6 kill per baris, durability `strict`, PR #58):

| Jeda antar penjualan | Run lulus | Database terhapus |
|---|---|---|
| 40 ms | 12/12 | 0 |
| 5 ms | 8/12 | 4 |
| 0 ms (jenuh) | 8/12 | 4 |

Jumlah kejadian "terhapus" sama dengan jumlah run gagal: tiap run gagal berisi tepat satu penghapusan database. Durability `relaxed` tidak lebih baik. Kasir nyata tidak menyimpan penjualan tiap 5 ms, tetapi aplikasi lain di perangkat bisa membuat disk sibuk. Jadi risikonya nyata walau kecil.

## Yang tidak diukur

- Tablet acuan nyata, jaringan 3G nyata, dan 50 kali mati paksa di perangkat. Tidak ada perangkat fisik di tahap ini (asumsi "tanpa uji perangkat nyata").
- SQLite lewat Capacitor. Pembungkus Android hanya dibuat jika murah (#43), dan C12 menunjukkan PWA terbatas ke printer BLE/USB (usulan ADR C12 di PR #60).
- `go test -race`: tidak ada cgo di mesin pengembang.
- Angka sinkron adalah waktu tautan perangkat paling lambat, tanpa biaya handler domain nyata (baru `device.heartbeat`). Ukur ulang saat handler domain masuk di M2 (#23).
- Pull dan bootstrap data penuh belum diukur. Penyimpanan celah `device_seq`, isi `bootstrap`, dan `/v1/sync/stream` masih terbuka (#23, #30).
- Angka sinkron berasal dari simulasi tautan di `apps/api/internal/syncsim` (waktu virtual, dicek sekali dengan waktu nyata), bukan dari jaringan sungguhan.

## Mitigasi yang dipakai di PWA

1. **Penyimpanan permanen:** `navigator.storage.persist()` diminta saat perangkat dipasangkan, dan statusnya tampil di pengaturan perangkat. Fungsinya ada di PR #63; layarnya di #23.
2. **Kirim secepatnya:** outbox didorong segera setelah tiap penjualan bila online, sehingga jendela data yang belum tersinkron pendek (#23).
3. **Hitungan belum terkirim:** kasir melihat jumlah mutasi yang belum terkirim. Ada peringatan bila jumlahnya lebih dari 0 selama 5 menit padahal online (#23).
4. **Deteksi database hilang:** penanda pemasangan disimpan di luar IndexedDB. Database kosong dengan penanda ada dianggap "hilang", bukan perangkat baru. Kasir mendapat pesan jelas, lalu bootstrap ulang (PR #63, layar di #23).

Dengan mitigasi ini, yang bisa hilang hanya penjualan yang belum terkirim pada saat browser membuang database. Kejadian itu terdeteksi dan terlihat selama penanda di localStorage masih ada. Kalau seluruh data situs dihapus (penanda ikut hilang), perangkat tampak baru dan kehilangan itu tidak terdeteksi di perangkat.

## Rekomendasi

- MVP memakai IndexedDB (`strict`, satu transaksi per penjualan) di PWA, plus empat mitigasi di atas. Rinciannya di ADR-0020.
- Jalur pengerasan adalah SQLite di Capacitor Android. Dikerjakan bersama keputusan C12 setelah user mengonfirmasi perangkat dan printer.
- Uji tutup paksa varian jenuh (`CRASH_PACE_MS=0`) tetap ada sebagai tes manual. Varian ini memang bisa gagal karena Chromium menghapus database. Itu baru dianggap regresi kalau muncul penjualan setengah jadi.
- Saat ada tablet acuan, ulangi uji 1–3 di perangkat dan tambahkan hasilnya ke laporan ini.
