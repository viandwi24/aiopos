# C12: jalur cetak ESC/POS untuk web/PWA dan Android, tanpa perangkat

| | |
|---|---|
| Penanya | Arka (Project Lead), issue #15, project POS (`LunarAxel/pos-platform`) |
| Penulis | Raka (Tech Researcher) |
| Tanggal akses semua sumber | 2026-12-08 |
| Status | Draf untuk review Fajar. Bukan hasil uji perangkat. |

## Jawaban

Satu generator byte ESC/POS di TypeScript sudah cukup untuk semua koneksi; yang berbeda per platform hanya "pipa" pengirimnya. Untuk Android, pembungkus Capacitor dengan plugin native tetap jalur utama, karena WebView Android tidak punya WebUSB, Web Serial, maupun Web Bluetooth. Di Chrome/Edge (laptop, atau Chrome Android) cetak langsung hanya mungkin lewat WebUSB, Web Serial, atau Web Bluetooth (hanya printer BLE); Safari/iPad tidak punya satupun, dan browser tidak bisa mengirim ke printer LAN (port 9100). **Keyakinan: sedang-tinggi** untuk peta kemampuan platform (dari data kompatibilitas MDN dan dokumen Chrome); **rendah** untuk "printer murah di pasar Indonesia akan bekerja", karena tidak ada perangkat yang diuji dan jenis Bluetooth printer itu (Classic atau BLE) tidak terbukti dari sumber mana pun.

Kriteria lulus spike C12 di `docs/architecture/devices-and-printing.md` bagian 6 (≥ 99% struk, pemulihan otomatis) **tidak bisa dibuktikan** tanpa printer. ADR-0009 karena itu tetap "Usulan"; draf ADR-0019 menguatkan arahnya dengan syarat uji perangkat nanti.

## Cara membaca label

- **Verified**: saya buka sumbernya atau menjalankannya sendiri hari ini.
- **Reported**: dinyatakan sumber yang saya buka, tidak saya uji.
- **Inference**: kesimpulan saya dari fakta Verified.
- **Unknown**: tidak ditemukan atau belum diuji.

Sumber bernomor S1 dst. ada di bagian akhir. "Uji-1" dan "Uji-2" adalah percobaan saya sendiri (lampiran A dan B), bukan sumber terbitan.

## Tabel klaim

### 1. Encoder ESC/POS (lisensi bebas)

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 1.1 | `@point-of-sale/receipt-printer-encoder` versi 4.0.1 berlisensi MIT, mengubah perintah (teks, gambar, barcode, QR, pulse laci, potong) menjadi byte ESC/POS, StarLine, atau StarPRNT. | Verified | S8 |
| 1.2 | Pustaka ini sengaja tidak mengirim byte ke printer; pengiriman memakai pustaka saudara (WebUSB, Web Serial, Web Bluetooth di browser; jaringan dan sistem di Node). | Verified | S8, S9 |
| 1.3 | Paket lama `esc-pos-encoder` 3.0.0 (MIT) ditandai deprecated di npm dan digantikan paket di 1.1. | Verified | S8 |
| 1.4 | Lima dependensi langsung semuanya MIT (`@canvas/image-data`, `@point-of-sale/codepage-encoder`, `canvas-dither`, `canvas-flatten`, `resize-image-data`). Ukuran terpasang 2,0 MB di `node_modules` (6 paket). | Verified | Uji-1 |
| 1.5 | Pemasangan dan eksekusi di Bun 1.4.5 berhasil; keluaran memuat `ESC @`, `ESC t`, teks tebal, QR lewat `GS ( k`, pulse laci `ESC p 0 50 250` (hex `1b 70 00 32 fa`), dan potong `GS V 0`. | Verified | Uji-1 |
| 1.6 | Pustaka mengisi rata tengah dengan spasi (bukan `ESC a`) dan mengakhiri baris dengan `LF CR`. Baris rule memakai byte `c4` (code page 437). | Verified | Uji-1 |
| 1.7 | Gambar untuk logo memakai API kanvas (`canvas-dither`, `@canvas/image-data`); perilaku di web worker atau tanpa DOM tidak saya uji. | Unknown | S8 |
| 1.8 | Pustaka mendukung pilihan `columns`, model printer, dan mode gambar `column` atau `raster`. Daftar model yang didukung dan apakah printer 58 mm merek lokal ada di dalamnya tidak saya verifikasi. | Reported | S8 |

### 2. Perintah yang dibutuhkan ada di spesifikasi Epson

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 2.1 | `ESC p m t1 t2` ("Generate pulse") mengirim pulsa ke pin 2 (m = 0 atau 48) atau pin 5 (m = 1 atau 49) konektor laci; lama ON = t1 × 2 ms, OFF = t2 × 2 ms. Hanya berlaku di model yang punya konektor laci. | Verified | S11 |
| 2.2 | `GS v 0 m xL xH yL yH d1..dk` mencetak gambar raster; k = (xL + xH × 256) × (yL + yH × 256). Batas ukuran berbeda per model. | Verified | S11 |
| 2.3 | `GS V` memilih mode potong dan memotong kertas; parameter berbeda per model. | Verified | S11 |
| 2.4 | `GS ( k` dengan cn = 49, fn = 81 mencetak QR dari area simpan; data diisi lebih dulu dengan fungsi simpan. | Verified | S11 |
| 2.5 | `ESC @` mengosongkan buffer cetak dan mengembalikan mode ke kondisi saat dinyalakan, tidak menghapus isi buffer terima. | Verified | S11 |
| 2.6 | Printer 58 mm merek Indonesia mendukung semua perintah di atas. | Unknown | none |

Catatan sumber: situs `epson-biz.com` ditutup 2024-06-16 dan mengarahkan ke `epson.sn`; halaman referensi ESC/POS yang saya buka tetap tersedia (S11).

### 3. Kemampuan platform (data kompatibilitas)

Nilai di tabel ini dari `@mdn/browser-compat-data` 8.1.12 (cap waktu 2026-12-03). Angka = versi pertama yang mendukung.

| API | Chrome desktop | Chrome Android | Edge | Firefox | Safari / iOS | Android WebView | Label | Sumber |
|---|---|---|---|---|---|---|---|---|
| WebUSB | 61 | 61 | 79 | tidak | tidak | tidak | Reported | S4 |
| Web Serial | 89 | 148 | 89 | 151 (desktop), Android tidak | tidak | tidak | Reported | S4 |
| Web Bluetooth | 70 | 56 | 79 | tidak | tidak | tidak | Reported | S4 |

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 3.1 | MDN menandai ketiganya "Limited availability" (bukan Baseline). WebUSB dan Web Bluetooth juga "Experimental". WebUSB dan Web Serial hanya di konteks aman (HTTPS). | Verified | S1, S2, S3 |
| 3.2 | Setiap koneksi butuh izin pengguna lewat prompt peramban (WebUSB: prompt saat menyambung; Web Bluetooth: prompt saat `requestDevice()`). Pustaka printer menyatakan `connect()` pertama harus dipicu klik, tidak bisa saat halaman dimuat. | Verified | S1, S3, S10 |
| 3.3 | Web Bluetooth hanya untuk periferal Bluetooth Low Energy. | Verified | S3 |
| 3.4 | Printer termal murah yang berbicara Bluetooth Classic (SPP) tidak terjangkau Web Bluetooth. Berapa persen printer 58 mm di pasar Indonesia yang Classic dan berapa yang BLE: tidak ditemukan sumbernya. | Inference (dari 3.3), proporsi Unknown | S3 |
| 3.5 | Web Serial menjangkau perangkat serial yang terhubung lewat port serial, USB, atau Bluetooth yang menirukan port serial. | Verified | S6 |
| 3.6 | Di Windows, driver printer biasanya mengklaim printer USB secara eksklusif sehingga WebUSB gagal. Jalan keluar yang dinyatakan: driver membuat port serial virtual, lalu pakai Web Serial. Printer Star: jalan keluar ini tidak bekerja (ketidakcocokan dengan port virtual driver Star). | Reported | S9 |
| 3.7 | Di Linux, perangkat USB umumnya hanya-baca untuk Chrome; perlu aturan udev (butuh akses admin di komputer kasir). | Reported | S5 |
| 3.8 | Karena WebView Android tidak mendukung ketiga API (S4), aplikasi Capacitor tidak bisa memakai API web ini dan butuh plugin native. Ini sesuai dasar ADR-0009. | Inference | S4 |
| 3.9 | Chrome Android (sebagai PWA terpasang atau tab) memiliki WebUSB (61), Web Bluetooth (56), dan Web Serial (148); jadi PWA di tablet Android bisa mencetak langsung ke printer USB OTG atau BLE tanpa Capacitor. Tidak diuji. | Inference | S4 |
| 3.10 | iPad (Safari) tidak punya cara cetak langsung ke printer termal lewat web. Cocok dengan `docs/architecture/devices-and-printing.md` bagian 2 dan R4. | Inference | S4 |

### 4. Printer jaringan (TCP 9100)

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 4.1 | Aplikasi web biasa tidak bisa membuka koneksi TCP/UDP mentah (hanya HTTP, WebSocket, WebRTC). Direct Sockets membuka TCP/UDP, tetapi hanya untuk Isolated Web Apps (IWA) dengan CSP ketat dan isolasi lintas-origin. | Verified | S7 |
| 4.2 | Pemasangan IWA oleh pemilik toko biasa (tanpa kebijakan perangkat) tidak saya selidiki. | Unknown | S7 |
| 4.3 | Maka printer LAN dijangkau lewat plugin native (Android) atau lewat jembatan cetak yang sudah direncanakan (perangkat Android di outlet menerima pekerjaan dari server). | Inference | S7, S12, S14 |

### 5. Plugin Capacitor (biaya dan risiko)

Semua plugin di tabel ini gratis (lisensi MIT, tanpa biaya langganan). Tidak ada yang saya jalankan di perangkat.

| Plugin | Versi, rilis terakhir | Yang dinyatakan | Risiko yang terlihat | Label | Sumber |
|---|---|---|---|---|---|
| `@capacitor-community/bluetooth-le` | repo diperbarui 2026-12-08 | Plugin Bluetooth Low Energy umum, MIT, 359 bintang; bukan plugin printer (kirim byte lewat GATT dibuat sendiri). | BLE saja; tidak menjangkau printer Classic. | Reported | S13 |
| `capacitor-thermal-printer` | 0.2.5, 2025-02-05 | Printer termal Bluetooth ESC, memakai SDK Rongta (RTPrinter), Android dan iOS, MIT, peer `@capacitor/core` ^7. | Rilis terakhir hampir 2 tahun; versi Capacitor proyek ini belum dikunci (peer ^7); README hanya menyebut Bluetooth (BLE di iOS); Classic, USB, dan LAN tidak disebut (tidak tercantum, belum tentu tidak ada). | Reported | S12 |
| `@devlas/capacitor-thermal-printer` | 0.9.0, 2026-11-07; paket dibuat 2026-07-07 | Metadata npm: USB (OTG), TCP/LAN/WiFi, dan Bluetooth SPP di Android; API byte mentah. | Paket baru, versi 0.x, satu pemelihara; README tidak saya baca. | Reported (hanya metadata npm) | S14 |
| `@delicity/capacitor-thermal-printer` | 8.5.5, 2026-10-30; paket dibuat 2026-06-14 | Metadata npm: multi-merek (ESC/POS, Epson, Star, Brother, Zebra), berbasis gambar, Capacitor 8. | Paket baru; "berbasis gambar" berarti cetak teks mungkin raster; README tidak saya baca. | Reported (hanya metadata npm) | S14 |
| Plugin Kotlin sendiri | tidak ada | Rencana pengganti di `docs/architecture/tech-stack.md` bagian 4 jika plugin tidak andal. | Biaya engineer Android; R14 (titik tunggal). | Inference | tech-stack |

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 5.1 | Capacitor (`ionic-team/capacitor`) berlisensi MIT dan aktif (push terakhir 2026-12-08). | Verified | S15 |
| 5.2 | Tidak ada plugin yang terbukti memenuhi "Bluetooth Classic + BLE + USB + LAN, andal di 3 merek murah". Kecocokan terbaik secara klaim (`@devlas/...`) adalah paket baru yang belum dibaca dan diuji. | Inference | S12, S13, S14 |
| 5.3 | Bagaimanapun plugin yang dipilih, antarmuka ke aplikasi sama: `PrintTransport.write(bytes)`. Ganti plugin = ganti satu berkas driver, bukan templat struk. | Inference | Uji-2 |

## Matriks jalur cetak

Baris = platform kasir. Isi = cara cetak yang mungkin. "Jembatan" = perangkat Android di outlet yang sama mencetak untuk perangkat lain (sudah dirancang di `docs/architecture/devices-and-printing.md` bagian 2).

| Platform | Bluetooth | USB | LAN (9100) | Catatan |
|---|---|---|---|---|
| Android, aplikasi Capacitor | plugin (Classic/BLE tergantung plugin) | plugin (OTG) | plugin | Jalur utama MVP (ADR-0009) |
| Android, PWA di Chrome | Web Bluetooth (BLE saja) | WebUSB | tidak ada | Cadangan murah jika Capacitor belum siap (Inference) |
| Chrome/Edge laptop, Mac, Linux | Web Bluetooth (BLE saja) | WebUSB | tidak ada | Linux perlu udev |
| Chrome/Edge laptop Windows | Web Bluetooth (BLE saja) | Web Serial lewat port virtual driver (WebUSB terhalang driver; Star tidak bekerja) | tidak ada | Pasang driver printer |
| iPad Safari, Firefox, iPhone | tidak ada | tidak ada | tidak ada | Struk digital atau jembatan |

## Rancangan printer mock

Tujuan: tes dan demo tanpa perangkat, dengan keluaran yang bisa dibandingkan byte-per-byte dan dibaca manusia. Kode ada di `packages/ui/print/` (bagian dari PR #15); dijalankan 12 tes lulus (Uji-2).

```
Templat struk ──▶ generator byte ──▶ PrintTransport ──┬─▶ MockPrinter   (tes, demo)
 (pesanan lokal)   (satu untuk semua)  write(bytes)   ├─▶ driver Capacitor (Android)
                                                      ├─▶ driver WebUSB / Web Serial / Web Bluetooth
                                                      └─▶ jembatan cetak (lewat server)
```

| Berkas | Isi |
|---|---|
| `packages/ui/print/transport.ts` | Antarmuka `PrintTransport` (`kind`, `write(bytes)`, `close()`) dan `PrintError` dengan kode `offline`, `io`, `unsupported` serta `bytesAccepted` (berapa byte sudah diterima sebelum gagal). |
| `packages/ui/print/mock-printer.ts` | `MockPrinter`: merekam byte, `hex`, `decode()`, `preview`, `drawerOpens`; lebar 32 atau 48 kolom; injeksi gagal: `setOffline`, `failNextWrites(n)`, `dieAfterBytes(n)` (mati di tengah struk). |
| `packages/ui/print/decode.ts` | Pembaca ESC/POS (subset struk): teks, rata, ukuran, laci, potong, QR, gambar raster; perintah tak dikenal dilaporkan sebagai `unknown`, tidak dibuang. Pratinjau memuat penanda `[LACI TERBUKA]`, `[POTONG]`, `[QR ...]`. |
| `packages/ui/print/escpos.ts` | Pembangun byte ESC/POS. Semula `reference-builder.ts` (hanya untuk menguji mock); dipromosikan jadi bagian generator produksi di #26. |
| `packages/ui/print/demo.ts` | Mencetak contoh struk 58 mm dan 80 mm ke mock; jalankan `bun packages/ui/print/demo.ts`. |
| `packages/ui/print/mock-printer.test.ts` | Golden byte, pembacaan keluaran pustaka encoder asli, lebar kertas, kegagalan, pemulihan. |

Skenario spike C12 yang **bisa** diuji dengan mock, dan yang **tidak**:

| Skenario di bagian 6 dokumen perangkat | Dengan mock | Perlu printer asli |
|---|---|---|
| Byte benar untuk 58 mm dan 80 mm | Ya (golden, lebar 32 dan 48) | Pastikan hasil cetak sama dengan pratinjau |
| Laci terbuka sekali per pembayaran tunai | Ya (hitung `drawerOpens`) | Pin dan waktu pulsa cocok dengan laci |
| Printer mati di tengah antrean, nyala lagi, antrean lanjut | Logika antrean (gagal, tunggu, kirim ulang pekerjaan utuh dimulai `ESC @`) | Perilaku buffer printer nyata; apakah struk setengah tercetak |
| 200 struk berturut-turut ≥ 99% | Tidak bermakna | Wajib |
| Bluetooth Classic vs BLE, USB, LAN | Tidak | Wajib |
| Chrome laptop dengan Web Bluetooth dan WebUSB | Tidak | Wajib |

## Konflik dan celah

| Hal | Sisi A | Sisi B | Penilaian |
|---|---|---|---|
| Cukupkah web murni (PWA)? | ADR-0009: PWA murni tidak bisa mencetak Bluetooth di semua perangkat | S4: Chrome Android punya WebUSB dan Web Bluetooth (BLE) | Keduanya benar: "tidak di semua perangkat" terbukti (Safari, Classic). PWA cukup sebagai jalur cadangan, bukan pengganti Capacitor. |
| Status Web Serial di Firefox | S4: Firefox 151 (desktop) mendukung | S2 (MDN): "Limited availability" | Tidak bertentangan; Firefox bukan target kasir. Dicatat agar tidak mengejutkan. |
| Versi Capacitor proyek | `capacitor-thermal-printer` meminta peer ^7 | Proyek belum mengunci versi Capacitor (#43 belum dimulai) | Belum bisa dinilai; putuskan saat #43. |

## Yang akan mengubah jawaban

- Uji satu printer 58 mm yang umum di pasar Indonesia: Classic atau BLE? Jika semua Classic, Web Bluetooth tidak berguna dan plugin Classic menjadi wajib.
- Membaca dan menguji README plugin `@devlas/...` dan `@delicity/...` di perangkat; hasil bisa mengganti plugin pilihan atau menggugurkan opsi plugin Kotlin sendiri.
- Versi Capacitor yang dikunci di #43 (menentukan plugin mana yang kompatibel).
- Bukti bahwa pemilik toko biasa bisa memasang IWA (membuka jalur LAN langsung dari web), atau bahwa Safari menambah Web Bluetooth/WebUSB.
- Hasil spike dengan perangkat nyata (≥ 99% struk) yang diputuskan user.

## Sumber

Tanggal terbit: sebagian halaman tidak mencantumkan tanggal terbit; ditulis "tidak tercantum". Semua diakses 2026-12-08.

| # | Judul | Penerbit | Terbit | URL |
|---|---|---|---|---|
| S1 | WebUSB API | MDN Web Docs (Mozilla) | tidak tercantum | https://developer.mozilla.org/en-US/docs/Web/API/WebUSB_API |
| S2 | Web Serial API | MDN Web Docs (Mozilla) | tidak tercantum | https://developer.mozilla.org/en-US/docs/Web/API/Web_Serial_API |
| S3 | Web Bluetooth API | MDN Web Docs (Mozilla) | tidak tercantum | https://developer.mozilla.org/en-US/docs/Web/API/Web_Bluetooth_API |
| S4 | `@mdn/browser-compat-data` 8.1.12 (api.USB, api.Serial, api.Bluetooth) | MDN / npm | 2026-12-03 (cap waktu data) | https://registry.npmjs.org/@mdn/browser-compat-data/-/browser-compat-data-8.1.12.tgz |
| S5 | Access USB Devices on the Web | Chrome for Developers (Google) | diperbarui 2016-03-30 | https://developer.chrome.com/docs/capabilities/usb |
| S6 | Read from and write to a serial port | Chrome for Developers (Google) | diperbarui 2020-08-12 | https://developer.chrome.com/docs/capabilities/serial |
| S7 | Direct Sockets (Isolated Web Apps) | Chrome for Developers (Google) | diperbarui 2025-12-17 | https://developer.chrome.com/docs/iwa/direct-sockets |
| S8 | ReceiptPrinterEncoder: README, `documentation/printing.md`, `documentation/configuration.md`; paket npm `@point-of-sale/receipt-printer-encoder` 4.0.1 dan `esc-pos-encoder` 3.0.0 | at-point-of-sale (Niels Leenheer), npm | tidak tercantum | https://github.com/at-point-of-sale/ReceiptPrinterEncoder |
| S9 | WebUSBReceiptPrinter README | at-point-of-sale | tidak tercantum | https://github.com/at-point-of-sale/WebUSBReceiptPrinter |
| S10 | WebBluetoothReceiptPrinter README | at-point-of-sale | tidak tercantum | https://github.com/at-point-of-sale/WebBluetoothReceiptPrinter |
| S11 | ESC/POS Command Reference: ESC p, GS v 0, GS V, GS ( k (fn 181), ESC @ | Seiko Epson Corporation | tidak tercantum (hak cipta 2003-2026) | https://download4.epson.biz/sec_pubs/pos/reference_en/escpos/ |
| S12 | `capacitor-thermal-printer` 0.2.5 (README + metadata npm) | Malik12tree, npm | rilis 2025-02-05 | https://github.com/Malik12tree/capacitor-thermal-printer |
| S13 | `@capacitor-community/bluetooth-le` README; metadata repo GitHub | Capacitor Community | push terakhir 2026-12-08 | https://github.com/capacitor-community/bluetooth-le |
| S14 | Metadata npm `@devlas/capacitor-thermal-printer` 0.9.0 dan `@delicity/capacitor-thermal-printer` 8.5.5 (deskripsi, lisensi, tanggal; README tidak dibaca) | npm registry | 2026-11-07 dan 2026-10-30 | https://registry.npmjs.org/@devlas/capacitor-thermal-printer |
| S15 | Metadata repo `ionic-team/capacitor` (lisensi, push terakhir) | GitHub | 2026-12-08 | https://github.com/ionic-team/capacitor |

## Lampiran A. Uji-1: encoder pustaka asli (2026-12-08, Bun 1.4.5)

Direktori sementara di luar repo; `bun add @point-of-sale/receipt-printer-encoder` (4.0.1), lalu:

```ts
new ReceiptPrinterEncoder({ columns: 32 })
  .initialize().align("center").bold(true).line("TOKO MAJU").bold(false).align("left")
  .line("Es teh   2 x Rp5.000").rule().qrcode("https://example.test/r/abc").pulse().cut().encode();
```

Keluaran 175 byte. Bagian penting: `1b 40` (ESC @), `1b 70 00 32 fa` (pulse laci), `1d 56 00` (potong), `1d 28 6b ...` (QR). Byte lengkap ada sebagai fixture di `packages/ui/print/mock-printer.test.ts`, dan mock membacanya tanpa perintah `unknown`.

## Lampiran B. Uji-2: mock (2026-12-08)

`bun test packages/ui/print`: 12 tes lulus. Pratinjau demo (`bun packages/ui/print/demo.ts`), 58 mm:

```
       T O K O   M A J U 
        Jl. Contoh No. 1
Es teh 2 x 5.000        Rp10.000
Nasi goreng 1 x 18.000  Rp18.000
TOTAL                   Rp28.000
[QR https://example.test/r/abc]
[LACI TERBUKA]
[POTONG]
```

Huruf ganda lebar ditampilkan berspasi. Pratinjau menggambarkan lebar dan urutan, bukan bentuk huruf.
