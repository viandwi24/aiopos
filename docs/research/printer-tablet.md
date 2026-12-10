# Printer struk fisik untuk tablet: iPad Safari dan Android Chrome tanpa aplikasi native

| | |
|---|---|
| Penanya | Arka (Project Lead), celah "printer fisik belum terbukti" di laporan akhir, project POS (`LunarAxel/pos-platform`) |
| Penulis | Raka (Tech Researcher) |
| Tanggal akses semua sumber | 2026-12-09 |
| Status | Draf untuk review Wulan. Bukan hasil uji perangkat; tidak ada yang dibeli, didaftarkan, atau dihubungi. |

Melanjutkan `docs/research/c12-printing.md` (2026-12-08). Dokumen itu mencatat bahwa iPad tidak punya jalur cetak langsung; dokumen ini mencari jalur yang tetap ada di iPad dan memperbarui peta Android.

## Jawaban

Di iPad Safari, satu-satunya jalur cetak struk termal yang terdokumentasi tanpa aplikasi native kita adalah **printer yang punya layanan web di jaringan lokal (LAN/Wi-Fi)**: Star webPRNT atau Epson ePOS-Print. PWA mengirim HTTP(S) ke printer; browser tidak perlu USB/Bluetooth. WebUSB, Web Bluetooth, dan Web Serial tidak ada di Safari iOS. AirPrint (`window.print()`) hanya mencetak halaman, bukan byte ESC/POS, sehingga tidak bisa membuka laci kas atau memotong kertas (Inference). Di Android Chrome ada dua jalur tambahan: WebUSB dan, yang baru, **Web Serial lewat Bluetooth Classic (SPP)** mulai Chrome 148, yang membuka printer Bluetooth murah yang dulu tidak terjangkau browser.

**Rekomendasi uji (maksimal 2 model):**
1. **Epson TM-m30III** (varian Wi-Fi + Bluetooth), lebar kertas 80 mm dengan mode 58 mm, LAN/Wi-Fi, mendukung ePOS SDK for JavaScript dan Server Direct Print, tersedia di situs Epson Indonesia.
2. **Star mC-Print3 (MCP31LB)**, LAN + Bluetooth, mendukung webPRNT dan CloudPRNT, `rawdata` untuk byte mentah, manual publik lengkap.

**Keyakinan: sedang** bahwa jalur LAN vendor adalah jalur yang tepat untuk diuji; **rendah** bahwa byte ESC/POS kita lolos tanpa perubahan dan bahwa iPad Safari saat ini benar-benar bisa memanggil printer dari PWA HTTPS (belum ada sumber yang menguji; lihat Unknown). Keputusan model tidak boleh diambil sebelum uji perangkat di bagian "Rencana uji".

## Cara membaca label

- **Verified**: saya buka sumbernya hari ini.
- **Reported**: dinyatakan sumber yang saya buka, tidak saya uji.
- **Inference**: kesimpulan saya dari fakta di atas.
- **Unknown**: tidak ditemukan atau belum diuji.

Sumber bernomor S1 dst. ada di bagian akhir.

## Tabel klaim

### 1. Apa yang tidak ada di iPad Safari

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 1.1 | Safari dan Safari iOS tidak mendukung WebUSB, Web Bluetooth, maupun Web Serial. | Reported (data kompatibilitas browser) | S1 |
| 1.2 | Browser tidak bisa membuka koneksi TCP mentah (port 9100) ke printer LAN. | Inference (tidak ada API soket mentah di web platform) | S1 |
| 1.3 | Jadi jalur langsung ESC/POS dari kode kita di iPad hanya lewat HTTP(S) ke layanan di printer atau aplikasi jembatan. | Inference dari 1.1 dan 1.2 | S1 |

### 2. Layanan web di printer (jalur utama untuk iPad)

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 2.1 | Star webPRNT: halaman web mengirim cetakan lewat HTTP ke printer di LAN; mendukung elemen `rawdata` untuk byte mentah. | Reported | S2 |
| 2.2 | Halaman HTTPS yang memanggil webPRNT harus memakai HTTPS ke printer, dengan sertifikat dipasang di printer dan di browser/klien. | Reported | S2 |
| 2.3 | Star CloudPRNT: printer yang menarik pekerjaan dari server kita. Butuh server online; tidak cocok untuk offline-first. | Reported (protokol) + Inference (offline) | S3 |
| 2.4 | Epson ePOS-Print / ePOS SDK for JavaScript: cetak dari web app lewat LAN/Wi-Fi ke printer TM. | Reported | S4, S5 |
| 2.5 | Rentang dukungan yang tertulis di SDK Epson (v2.27.0, diunggah 2023-10-02): Safari iOS 5 sampai 16.0, Chrome 21 sampai 108. Sudah lama; apakah masih jalan di iPad Safari terkini tidak diketahui. | Reported; kelayakan sekarang Unknown | S6 |
| 2.6 | Odoo mendokumentasikan sertifikat self-signed untuk printer ePOS agar halaman HTTPS bisa mencetak. | Reported | S7 |
| 2.7 | Epson TM-m30III: 420 dot (58 mm) / 576 dot (80 mm), 203 dpi, Ethernet; opsi Wi-Fi + Bluetooth 5.0; mendukung ePOS SDK (JavaScript), TM-Print Assistant, Server Direct Print. | Reported (halaman produk Epson Indonesia) | S8 |
| 2.8 | Epson Indonesia mencantumkan TM-m30II-H/-NT/-SL dan TM-m30III. Epson US menandai TM-m30II "Discontinued". | Reported | S8, S9 |
| 2.9 | Apakah webPRNT `rawdata` atau ePOS menerima byte ESC/POS dari encoder kita tanpa perubahan. | Unknown | S2 (hanya menyebut elemen) |

### 3. Aplikasi jembatan dan AirPrint

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 3.1 | Star webPRNT Browser dan Epson TM Print Assistant ada di App Store: aplikasi jembatan yang membuka web lewat aplikasi vendor. | Reported | S10, S11 |
| 3.2 | Memakainya berarti kasir bekerja di dalam aplikasi vendor, bukan PWA kita di Safari. Bisa tidaknya PWA kita memicu aplikasi itu dari Safari: tidak diketahui. | Inference + Unknown | S10, S11 |
| 3.3 | Star TSP100 III W (Shopify) disebut AirPrint-certified; AirPrint pertama kali untuk printer struk diumumkan 2017. | Reported | S12, S13 |
| 3.4 | `window.print()` mencetak dokumen halaman lewat dialog sistem. | Reported | S14 |
| 3.5 | Karena itu AirPrint tidak mengontrol pulsa laci kas atau potong kertas, dan tampilannya mengikuti CSS cetak, bukan byte kita. | Inference (3.4) | S14 |
| 3.6 | Perilaku nyata AirPrint terhadap laci/potong pada model tertentu. | Unknown | - |

### 4. Android Chrome

| # | Klaim | Label | Sumber |
|---|---|---|---|
| 4.1 | Chrome Android: WebUSB sejak 61, Web Bluetooth sejak 56 (hanya BLE). | Reported | S1 |
| 4.2 | Web Serial lewat Bluetooth RFCOMM (Classic SPP) di Android: catatan rilis Chrome 148. | Reported | S15 |
| 4.3 | Intent to Ship Web Serial over Bluetooth on Android memperkirakan rilis lebih awal (sekitar Android 137). | Reported | S16 |
| 4.4 | Chrome 148 sudah rilis stabil di perangkat kasir kita, dan printer SPP murah di Indonesia benar-benar Classic. | Unknown | - |
| 4.5 | Chrome Local Network Access (LNA): halaman yang memanggil alamat jaringan lokal meminta izin pengguna; pengecualian mixed-content berlaku untuk IP privat literal, `.local`, atau `targetAddressSpace: "local"`. | Reported | S17 |
| 4.6 | Perilaku LNA di Chrome Android dan untuk XHR/fetch ke printer. | Unknown | - |

### 5. Konflik antar sumber (ditampilkan berdampingan)

| Topik | Sumber A | Sumber B | Dampak |
|---|---|---|---|
| Web Serial via Bluetooth Android | S16: rencana rilis sekitar Android 137 | S15: tercantum di Chrome 148 | Pakai 148 sebagai batas aman; uji versi nyata. |
| Sertifikat printer LAN | S2: sertifikat harus dipasang di printer dan klien | S7: tidak perlu self-signed sejak Chromium 142 (LNA) | Kemungkinan keduanya benar untuk browser berbeda; Safari iOS belum ada sumber. Uji di iPad. |
| Epson di Safari iOS | S6: didukung sampai iOS 16.0 | Tidak ada sumber untuk iOS terkini | Unknown; uji. |

## Dampak ke jalur cetak kita sekarang

Jalur sekarang (satu generator ESC/POS di `packages/ui/print`, antarmuka `PrintTransport`, antrean `PrintQueue`, aturan pulsa laci #75) tetap berlaku. Yang perlu ditambah, bukan diganti:

- **Transport baru di balik `PrintTransport`**: satu untuk layanan HTTP vendor (webPRNT/ePOS), satu untuk Web Serial. `TransportKind` belum punya jenis HTTP.
- **`bytesAccepted`**: respons HTTP printer tidak memberi hitungan byte; kode `PrintError` (offline/io) perlu dipetakan dari status HTTP (Inference).
- **Pengaturan alamat printer** (IP/hostname), dan antarmuka izin LNA yang harus dipicu oleh gestur pengguna (Inference).
- **Cek CSP dan service worker** terhadap permintaan ke printer LAN.
- **Saat ini** `cashier.svelte.ts` hanya memakai printer demo; belum ada transport nyata terpasang.
- **Dokumen yang menjadi usang**: ADR-0019 butir 4 ("iPad tanpa cetak langsung") dan klaim Android 3.3/3.4/3.9 di `c12-printing.md` perlu direvisi setelah uji. Saya tidak mengubahnya di PR ini.
- **AirPrint** hanya cadangan: butuh perender struk HTML/CSS terpisah, dan tidak membuka laci.

## Rekomendasi dan rencana uji

Model: Epson TM-m30III (Wi-Fi + Bluetooth) dan Star mC-Print3 MCP31LB. Alasan: keduanya punya layanan web LAN terdokumentasi, 58/80 mm (mC-Print3: tidak saya verifikasi lebar 58 mm di sumber yang dibuka, Unknown), dan salah satunya (TM-m30III) tercantum resmi di Indonesia. Harga dan stok distributor Indonesia: Unknown (tidak dicek, tanpa menghubungi penjual).

Yang diuji sebelum keputusan:
1. iPad Safari, PWA HTTPS ke printer LAN: apakah panggilan lolos (mixed content, sertifikat).
2. Chrome Android: izin LNA dan WebUSB.
3. Chrome Android 148+: Web Serial via Bluetooth dengan printer SPP murah.
4. Byte ESC/POS dari encoder kita lewat `rawdata`/ePOS: hasil cetak dan pulsa laci.
5. AirPrint sebagai cadangan.
6. Perilaku offline dan printer mati (printer tidak merespons, antrean bertahan).

## Yang akan mengubah jawaban

- Uji iPad menunjukkan Safari memblokir panggilan ke printer LAN: jalur iPad jatuh ke aplikasi jembatan atau AirPrint.
- Byte kita ditolak webPRNT/ePOS: perlu perender ke XML/elemen vendor atau jalur berbeda.
- Printer SPP murah ternyata BLE-only atau Chrome kasir di bawah 148: Web Serial tidak berlaku.
- Epson mengubah dukungan JavaScript SDK, atau model dihentikan di Indonesia.

## Sumber

Semua diakses 2026-12-09 (S8, S9 juga 2026-12-09). Tanggal terbit "tidak tertera" berarti halaman tidak menampilkannya.

- S1. Browser compat data (BCD) untuk WebUSB, Web Bluetooth, Web Serial; MDN/Chrome Platform Status; sumber ini disalin dari data BCD yang saya unduh; tanggal terbit tidak tertera.
- S2. "Star webPRNT User's Manual", Star Micronics, tanggal terbit tidak tertera. `starmicronics.com/support/download/webprnt-sdk/`.
- S3. "Star CloudPRNT Protocol Guide", Star Micronics, tidak tertera.
- S4. "Epson ePOS SDK for JavaScript" (readme), Epson, 2023-10-02 (diunggah).
- S5. "Epson TM Print Assistant App", Apple App Store, tidak tertera. `apps.apple.com/us/app/epson-tm-print-assistant/id1324935555`.
- S6. Readme Epson ePOS SDK for JavaScript v2.27.0 (sama dengan S4 untuk rentang dukungan).
- S7. "Self-signed certificate for ePOS printers", Odoo documentation (20.0), tidak tertera. `odoo.com/documentation/20.0/applications/sales/point_of_sale/hardware_network/epos_ssc.html`.
- S8. "C31CK50302 | Epson TM-m30III Thermal Receipt POS Printer", Epson Indonesia, tidak tertera. `epson.co.id/p/C31CK50302`.
- S9. "TM-m30II POS Receipt Printer", Epson US, tidak tertera. `epson.com/For-Work/Printers/POS/TM-m30II-POS-Receipt-Printer/p/C31CJ27022`.
- S10. "Star webPRNT Browser App", App Store, tidak tertera. `apps.apple.com/us/app/star-webprnt-browser/id854408228`.
- S11. "Epson TM Print Assistant App", App Store (lihat S5).
- S12. "Star Micronics TSP143IIIW Wi-Fi receipt printer", Shopify Help Center, tidak tertera. `help.shopify.com/en/manual/sell-in-person/hardware/receipt-printers/tsp100iiiw`.
- S13. "Star Micronics announces first AirPrint-certified point-of-sale receipt printer", AppleInsider, 2017-11-15.
- S14. "Window: print() method", MDN Web Docs, tidak tertera. 
- S15. "Chrome 148 | Release notes", Chrome for Developers. `developer.chrome.com/release-notes/148`.
- S16. "Intent to Ship: Web serial over Bluetooth on Android", blink-dev (Google Groups), tidak tertera. `groups.google.com/a/chromium.org/g/blink-dev/c/BqUGCcurReE`.
- S17. Dokumentasi Chrome tentang Local Network Access, Chrome for Developers, tidak tertera.

Tidak dibuka, tidak dikutip: caniuse (cuplikan pencarian), harga Tokopedia (cuplikan), `download4.epson.biz` dan `rawbt.ru` dan `headless.starmicronics.com` (tidak terjangkau: 403/tidak bisa dibuka).
