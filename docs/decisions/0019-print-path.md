# ADR-0019: Jalur cetak: satu generator byte ESC/POS, banyak pipa

| | |
|---|---|
| Status | Usulan (draf dari riset #15; menunggu uji perangkat sebelum Diterima) |
| Tanggal | 2026-12-08 |
| Pengambil keputusan | CTO |

Nomor 0018 dicadangkan untuk ADR gaya (#14). Draf ini menguatkan arah ADR-0009 dan tidak mengubah statusnya; status ADR-0009 baru berubah saat ADR ini Diterima.

## Konteks
Struk dan buka laci harus bekerja offline di tablet Android, dan sebisa mungkin di laptop. Riset tanpa perangkat (`docs/research/c12-printing.md`) menunjukkan: WebView Android tidak punya WebUSB, Web Serial, maupun Web Bluetooth; Chrome punya ketiganya (Web Bluetooth hanya untuk BLE); Safari tidak punya satupun; browser tidak bisa membuka koneksi TCP mentah ke printer LAN. Tidak ada printer asli yang diuji, jadi keandalan plugin dan jenis Bluetooth printer pasar Indonesia belum diketahui.

## Keputusan
1. **Satu generator byte.** Struk dibuat sebagai byte ESC/POS di TypeScript (`packages/ui/print`), dari data pesanan lokal, tanpa server. Lebar 58 mm = 32 kolom, 80 mm = 48 kolom.
2. **Encoder: dibuat sendiri, tanpa pustaka** (diubah 2026-12-08, lihat Riwayat keputusan). Pembangun byte ESC/POS ada di `packages/ui/print/escpos.ts` dan hanya dipanggil lewat `renderReceipt`. Alasan: perintah yang dipakai sedikit, tidak ada dependensi baru, dan `bun.lock` tidak bentrok. Tes regresi: snapshot byte struk 58 mm dan 80 mm. Jika nanti tidak cocok dengan printer uji, `@point-of-sale/receipt-printer-encoder` (MIT, lima dependensi MIT) bisa menggantikannya tanpa mengubah antarmuka.
3. **Satu antarmuka pipa:** `PrintTransport` (`write(bytes)`, `close()`, `PrintError` dengan kode `offline`, `io`, `unsupported`). Spike: `packages/ui/print/transport.ts`.
4. **Pipa per platform:**
   - Android, aplikasi Capacitor: plugin native untuk Bluetooth, USB, dan LAN. Jalur utama MVP (menguatkan ADR-0009).
   - Chrome/Edge (laptop, atau PWA di Chrome Android): WebUSB, Web Serial (Windows dengan driver), Web Bluetooth (BLE saja). Jalur cadangan, bukan janji dukungan.
   - iPad, Safari, dan printer LAN dari browser: tidak ada cetak langsung; struk digital atau jembatan cetak (`docs/architecture/devices-and-printing.md` bagian 2).
5. **Antrean dan kegagalan** tetap seperti `docs/architecture/devices-and-printing.md` bagian 4.2. Kirim ulang selalu mengirim pekerjaan utuh yang diawali `ESC @`; antrean mencatat `bytesAccepted` dari kegagalan untuk laporan, tidak untuk melanjutkan separuh.
6. **Printer mock** (`packages/ui/print/mock-printer.ts`) adalah pipa resmi untuk tes dan demo; keluaran struk diuji sebagai byte (golden) dan sebagai pratinjau teks.
7. **Syarat sebelum Diterima:** uji perangkat sesuai `docs/architecture/devices-and-printing.md` bagian 6 pada minimal satu printer 58 mm yang umum, dengan hasil Classic atau BLE tercatat. Pembelian perangkat atau layanan adalah keputusan user.

## Riwayat keputusan
- 2026-12-08: butir 2 diubah dari "pakai `@point-of-sale/receipt-printer-encoder`" menjadi "encoder sendiri tanpa pustaka" (PR #75). Disetujui Arka. Status ADR tetap Usulan.

## Catatan implementasi (#26)
Generator produksi (`packages/ui/print/escpos.ts`, `receipt.ts`, `print-queue.ts`) ditulis sendiri, tanpa `@point-of-sale/receipt-printer-encoder`. Alasan: perintah yang dipakai struk hanya sedikit (teks ASCII, rata, tebal, QR bawaan printer, raster 1-bit, pulsa laci, potong), tidak ada dependensi baru yang menyentuh `bun.lock`, dan byte-nya persis terkunci oleh snapshot. Teks dibatasi ASCII (aksen dibuang, karakter lain jadi `?`) sampai ada printer asli untuk menguji code page. Antrean juga membuang pulsa laci yang sudah lewat 60 detik, kalah oleh penjualan yang lebih baru, atau tertahan karena printer gagal (status `expired`, tercatat): laci hanya berarti "sekarang". Pustaka tetap bisa menggantikan `EscPosBuilder` karena kode aplikasi hanya memanggil `renderReceipt`.

## Alternatif yang dipertimbangkan
- **PWA murni tanpa Capacitor.** Menghemat plugin, tetapi tidak menjangkau Safari/iPad, printer Classic, dan printer LAN; WebUSB di Windows terhalang driver.
- **Menulis encoder sendiri.** Tidak ada ketergantungan, tetapi perlu menguji tabel code page, gambar, dan QR di banyak model; encoder MIT yang aktif sudah ada. Tetap menjadi cadangan karena antarmuka memisahkannya.
- **Cetak lewat dialog sistem (HTML ke printer biasa).** Tidak membuka laci, tidak memotong, dan hasil bergantung pada driver; tidak cocok untuk printer struk.
- **Isolated Web App dengan Direct Sockets untuk LAN.** Membuka TCP langsung dari web, tetapi pemasangan oleh pemilik toko biasa belum terbukti.

## Konsekuensi
- Templat dan antrean tidak bergantung pada plugin; mengganti plugin hanya mengubah satu berkas driver.
- Pemilihan plugin Capacitor ditunda sampai versi Capacitor dikunci (#43) dan README plugin kandidat dibaca dan diuji.
- Risiko R1 dan R4 tetap terbuka sampai ada uji perangkat.
- Satu dependensi baru (encoder) beserta lima turunannya menjadi tanggungan pembaruan.
