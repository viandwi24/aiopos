# POS – Platform POS ([NAMA PRODUK])

Dokumen kerja Lunar Axel Team untuk project ini. Isi produk dan teknis tetap di dokumen aslinya; berkas ini hanya menautkan, mencatat keputusan, dan melacak progres.

- **Status:** build (GO dari user via Keith, 2026-12-08). Milestone: M1 Fondasi, M2 Inti, M3 MVP
- **Tujuan:** aplikasi kasir (POS) untuk UMKM Indonesia yang lengkap sejak hari pertama dan tetap jalan tanpa internet. Rincian: `docs/product/PRD.md`
- **Deadline:** belum ditentukan (tanggal di dokumen masih placeholder)
- **Repo:** https://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform (private)
- **Papan tugas:** https://int-localhouse-oxkeith-server-gitea.viandwi24.com/LunarAxel/pos-platform/projects/2 (POS Board)
- **Staging:** belum ada (Dokploy project `lunar-axel-apps`, lewat Bima) · **Produksi:** belum ada, butuh persetujuan user
- **Scope:** `docs/scope.md`. Disetujui user via Keith, 2026-12-08: fondasi + inti + semua fitur MVP wajib + sistem modul dengan satu contoh modul

## Dokumen sumber (dari user, 7 Des 2026)

| Topik | Dokumen |
|---|---|
| Ringkasan repo | `README.md`, `AGENTS.md` |
| Produk | `docs/product/PRD.md`, `docs/product/feature-catalog.md`, `docs/specs/` |
| Arsitektur | `docs/ARCHITECTURE.md`, `docs/architecture/`, ADR di `docs/decisions/` |
| Tampilan | `DESIGN.md`, `docs/ux/` |
| Engineering | `docs/engineering/` |
| Rencana | `docs/pre-sprint-checklist.md`, `docs/plans/active/sprint-0.md`, `docs/delivery/` |
| Keputusan terbuka | `docs/delivery/open-questions.md` |

## Tech stack (dari `docs/architecture/tech-stack.md`)

- Backend: Go, modular monolith (`apps/api`), Postgres 18 dengan RLS
- Frontend: Svelte 5 + SvelteKit; `apps/pos` statis (offline), `apps/web` di Bun
- Mobile: Capacitor Android membungkus `apps/pos`
- UI: wajib **edmi-ui** (permintaan user, 8 Des 2026), copy-in dan dipin. Riset: `docs/research/edmi-ui-fit.md`; pemetaan token di ADR gaya (#14)
- Tooling: Bun, Turborepo, Biome, commitlint
- Infra: Gitea (kode, issue, papan), Dokploy `lunar-axel-apps` (staging)

## Penyesuaian untuk Lunar Axel Team

- Repo ini di Gitea lokal, bukan GitHub. Isi `.github/` (workflow, CODEOWNERS, Renovate, release-please) belum aktif. Keputusan CI dicatat di bawah setelah dibahas dengan Bima.
- Peran di dokumen (CTO, Backend, Frontend, Android, Desain, QA) dipetakan ke tim: Arka (CTO/lead), Dimas (backend), Sekar (frontend), Bima (DevOps), Fajar (review), Laras (QA), Nadia (scope/produk), Raka (riset), Gilang (rilis). Android (Capacitor, hanya jika murah) dipegang Sekar; desain mengikuti `DESIGN.md` + edmi-ui, ditinjau Arka.
- Perlindungan `main` memakai branch protection Gitea (menggantikan Q14 / GitHub Team).

## Keputusan

| Tanggal | Keputusan | Alasan | Diputuskan oleh |
|---|---|---|---|
| 2026-12-08 | Project POS menjadi satu-satunya project aktif setelah scope disetujui | Perintah user lewat Keith | User |
| 2026-12-08 | UI web memakai edmi-ui | Permintaan user | User |
| 2026-12-08 | Kode di Gitea LunarAxel, tanpa mirror GitHub | Aturan TEAM.md | User |
| 2026-12-08 | CI memakai Gitea Actions bertahap: Sprint 0 hanya `.gitea/workflows/ci.yml` (commitlint, gen+diff, Biome, `bun run check`, gitleaks CLI). Release, Android, preview, Renovate ditunda. Sampai runner tersedia, `bun run check` lokal wajib dan dicantumkan di deskripsi PR | Actions aktif di Gitea 28.4, runner belum terkonfirmasi; release-please, ghcr, environment approval, CODEOWNERS khusus GitHub | Arka (usulan Bima) |
| 2026-12-08 | GO build: fondasi (Sprint 0) + inti + semua fitur MVP wajib (CORE-01..36, tanpa uji perangkat nyata) + sistem modul dengan tepat satu contoh modul | Persetujuan user | User (via Keith) |
| 2026-12-08 | Contoh modul: `insights.daily_tally` (tabel sendiri + pelanggan `order.paid`, `order.voided`, `refund.created`, kartu `owner.home_cards`) | Modul paling sederhana yang membuktikan ruang sendiri + reaksi kejadian inti | Arka |
| 2026-12-08 | Token gaya strategi (a): nilai DESIGN.md masuk ke variabel semantik edmi-ui; DESIGN.md §2/2.8 diselaraskan di ADR gaya, dengan cek kontras otomatis | Satu sumber kebenaran, tanpa bentrok nama token | Arka |
| 2026-12-08 | Spike C13 lulus bersyarat. Penyimpanan MVP: IndexedDB di PWA dengan empat mitigasi; SQLite di Capacitor sebagai jalur pengerasan (ADR-0020, laporan `docs/research/c13-offline-sync.md`) | Tulis ±1 ms, sinkron 500 mutasi 3G 7–51 detik, atomisitas lulus; ketahanan IndexedDB saat mati paksa tidak terjamin browser | Arka |
| 2026-12-08 | Nilai bawaan spek CORE-34/35/36 dan celah spek (#62): batas diskon kasir 0% / supervisor 20% / manajer 50% / pemilik 100%; split rata dibulatkan ke bawah, sisa ke bagian terakhir; laba kotor = subtotal setelah diskon, sebelum pajak dan servis, dikurangi HPP; tautan struk 12 bulan; kunci otomatis 10 menit; QRIS mock kedaluwarsa 15 menit | Spek belum memberi angka; semua bisa diubah di konfigurasi | Arka |
| 2026-12-08 | Admin sistem (platform) masuk lingkup sebagai lapis 1 dari tiga lapis peran (admin sistem, owner, staf toko). Akun terpisah dari peran usaha, hanya metadata lintas usaha, suspend dan aktifkan, log audit platform. M3/Backlog, tidak menghalangi demo kasir. **Diasumsikan, dikonfirmasi user nanti** (#76, `docs/scope.md` I11) | Permintaan user via Keith: sistem multi-tenant dengan tiga lapis peran; lapis 1 belum ada di desain | Arka (diasumsikan; user belum mengonfirmasi) |
| 2026-12-09 | Harga pokok (`cost`) varian tidak dikirim ke perangkat; laba kotor dihitung di server (#93, spek CORE-34) | Perangkat tidak perlu angka itu, dan staf toko tidak boleh bisa membacanya dari data lokal | Arka (Fajar setuju) |
| 2026-12-10 | Membalik PRD 5.2 untuk paritas Kasir Pintar: toko online sendiri (`sales.storefront`, Q17) dan IMEI serta multi satuan (`retail.units`, `retail.imei`, Q18) dibangun sebagai modul mati bawaan, dengan penyedia tiruan. Ini keputusan **sementara** berdasarkan arahan user 10 Des 2026; konfirmasi pendiri menunggu | Arahan user: setara Kasir Pintar di staging; modul mati bawaan menjaga kasir inti tidak berubah | User (arahan), pendiri belum mengonfirmasi |

## Asumsi (perlu dikonfirmasi user)

User belum menjawab pertanyaan terbuka; tim memakai nilai di bawah ini, semuanya bisa diubah. Tabel ini satu-satunya daftar asumsi dan dipakai untuk laporan ke user. Semua baris **belum dikonfirmasi** kecuali yang tertulis lain. "Tempat diatur" adalah tempat nilai diubah; "kode" berarti nilai bawaan di kode dan belum bisa diubah lewat env atau pengaturan.

### Produk dan demo

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Nama produk | Placeholder konfigurasi; nama kerja "LunarPOS" hanya di UI | Konfigurasi | Awal proyek |
| Segmen pilot | F&B kecil (preset default) | Preset usaha | Awal proyek |
| Gaya tampilan | Tailwind v4 diterima; edmi-ui copy-in dan dipin; ikon Phosphor jika dipakai edmi-ui | Kode UI (`packages/ui`) | Awal proyek |
| Font | Hanya Latin dasar yang di-bundle (3 berkas `.woff2`, dimuat saat pertama dibuka, dicatat di samping anggaran 0,75 MB tetapi tidak dihitung di dalamnya). Nama berhuruf di luar itu (contoh "Łódź") tetap tampil lewat huruf sistem (`system-ui`, `ui-monospace`), bentuknya bisa sedikit beda. Latin-ext ditambah lagi bila pilot butuh dan anggaran cukup | Berkas font di `packages/ui` | #134, PR #140 (sudah merge) |
| Demo hanya tunai | Demo kasir #95 hanya penjualan tunai; QRIS dan metode lain di luar demo (QRIS M3). Perlu konfirmasi user apakah cukup | Lingkup demo | #95, `docs/scope.md` |
| Tanggal dan ukuran tim | Belum ditentukan | Keputusan user | Pertanyaan terbuka |
| Struk digital | WhatsApp lewat tautan `wa.me`, tanpa API WhatsApp | Kode kasir | Awal proyek |
| Token dan teks struk digital | Token 128 bit dibuat perangkat saat lunas (tautan jalan offline), server simpan hash saja; tautan `{web}/struk/{token}` berlaku 12 bulan, batas 60 buka per menit per IP; teks WhatsApp "Terima kasih sudah berbelanja di {usaha}. Struk {nomor}: {tautan}" (bukan teks hukum, docs tidak memberi templat) | Masa berlaku: `receipts.New` di `cmd/api/main.go`; teks dan format nomor: `packages/contracts/src/receipt-link.ts` | US-083, CORE-22 |
| Logo struk | Belum ada unggah gambar logo; sakelar "logo" mencetak tanda nama usaha sampai unggah logo dibangun | Pengaturan struk | US-082, CORE-21 |
| Admin sistem (platform) | Tahap pertama M3, tidak menghalangi demo; jika tidak dikonfirmasi, pindah ke tahap berikut tanpa menyentuh CORE-01..36 | Backlog M3 | #76, `docs/scope.md` I11 |
| Batas usaha per akun | Satu akun maksimal 10 usaha; bisa diatur di konfigurasi | Konfigurasi API | #19 (rancangan server Dimas, disetujui Arka) |
| Bawaan kasir per jenis usaha | Dibuat saat usaha dibuat dan tidak berubah bila preset diganti: kafe dan restoran memakai pemilih tipe pesanan dan wajib buka shift; toko retail, jasa, dan lainnya mematikan keduanya (`order_types_enabled=false`, `require_shift=false`). Pilihan paling sederhana dari tinjauan UX; diubah di Pengaturan, tab Kasir | Kode API (`tenancy/api.PresetDefaultsFor`) | `docs/qa/review-ux-flow.md` P2-5/P2-7, perlu konfirmasi user |
| Outlet pertama otomatis | Pendaftaran hanya meminta nama dan jenis usaha; outlet pertama bernama sama dengan usaha, kode 2 sampai 5 huruf diturunkan dari nama (cadangan "UTM"), zona waktu tebakan peramban terbatas WIB/WITA/WIT di form (server tetap menerima nama IANA mana pun) | Kode API dan `/mulai` | `docs/qa/review-ux-flow.md` P1-3 |
| Paket gratis | 1 outlet aktif per usaha; bisa diatur di konfigurasi | Konfigurasi API | #19, CORE-03 |
| Arsip outlet | Mengarsipkan outlet langsung mencabut semua perangkat aktifnya (data tertunda ditahan untuk ditinjau seperti cabut biasa); tidak ditolak walau ada shift terbuka. Outlet aktif terakhir tidak bisa diarsipkan. Memulihkan tunduk pada batas paket dan tidak memulihkan perangkat | Kode server (`core/tenancy`) | CORE-03, `docs/specs/tenancy.md` |
| Kode outlet tetap | Kode outlet tidak bisa diubah setelah dibuat (tablet memakainya di nomor struk offline); nama, alamat, telepon bisa | Kode server | CORE-03 |
| Ganti zona waktu | Hanya pemilik, meminta password ulang; batas hari laporan lama ikut bergeser (tidak ada riwayat zona) | Kode server (`PATCH /v1/settings/business`) | CORE-01 aturan 4 |

### Layanan pihak ketiga dan perangkat keras

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| OTP | Penyedia tiruan: kode tetap di staging, kode di log lokal; tanpa SMS/WA nyata. Penyedia asli menunggu keputusan user | Env `OTP_FIXED_CODE` (hanya di Dokploy, tanpa default di repo) | #19, `deploy/production-checklist.md` butir 6 |
| QRIS | Antarmuka penyedia + konfirmasi manual/mock kedaluwarsa 15 menit; tanpa penyedia nyata dan layanan berbayar | Konfigurasi QRIS mock | #62 |
| Perangkat | Tanpa iPad; Android lewat web/PWA, pembungkus Capacitor hanya jika murah | Keputusan user | #43 |
| Perangkat keras | Tanpa uji perangkat nyata; printer lewat ESC/POS + mock | Kode | #15 |
| Printer di PWA | Hanya printer Bluetooth Low Energy atau USB; Bluetooth Classic butuh Capacitor | Kode | #15, #43 |
| Printer simulasi di staging | Mati bawaan; `1` menyalakan printer simulasi dan pratinjau struk, tanpa menguji printer sungguhan | Env build `VITE_POS_PRINTER_SIM` (ubah lalu deploy ulang) | PR #122 |
| Penyimpanan offline PWA | IndexedDB dengan empat mitigasi. Penjualan yang belum terkirim bisa hilang bila browser membuang database setelah mati paksa; bebas risiko butuh Capacitor + SQLite | Kode (ADR-0020) | #23, #63, C13 |

### Aturan kasir dan perangkat

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Kode pasang perangkat | Kode 6 digit berlaku 10 menit, sekali pakai. Percobaan salah dibatasi 5 per 10 menit per IP (lebih dari itu 429) | Masa berlaku: konfigurasi auth API (bawaan 10 menit); batas percobaan: kode | #20, CORE-04, `docs/specs/devices.md` |
| Kunci PIN | 5 PIN salah berturut-turut mengunci staf itu 5 menit, dengan pesan sendiri | Kode tablet (`DEFAULT_POLICY` di `apps/pos`) | #21, CORE-05, #118 |
| Kunci otomatis | Terkunci setelah 10 menit tanpa aktivitas, dengan pesan berbeda dari kunci PIN | Pengaturan usaha `auto_lock_minutes` (1 sampai 240) | #21, CORE-06, #62 |
| Nominal cepat tunai | Total dibulatkan ke atas ke kelipatan Rp5.000, 10.000, 50.000, 100.000; hingga tiga nominal berbeda, naik. Contoh Rp47.500 menjadi 50.000 dan 100.000 | Kode kasir | #71, CORE-16 |
| Harga pokok di perangkat | Tidak dikirim ke perangkat; laba kotor dihitung di server (keputusan, tercatat di Keputusan) | Kode server | #93, CORE-34 |
| Antrean belum terkirim lama | Penjualan menunggu lebih dari 24 jam di tablet memunculkan peringatan (alasan: Safari boleh menghapus data situs yang tidak dibuka 7 hari) | Opsi `staleAfterMs` mesin sinkron (bawaan `STALE_QUEUE_AFTER_MS` di `packages/sync`) | #128, PR #133 |
| Perangkat diam | Perangkat tanpa push/pull lebih dari 3 hari ditandai "diam" di pos-admin; pemasangan ulang ditulis "mungkin dipasang ulang" | Env API `DEVICE_IDLE_DAYS` (1 sampai 365, bawaan 3) | #128, PR #135 |
| Perangkat belum sinkron di laporan | Ringkasan penjualan menyebut perangkat aktif yang push terakhirnya lebih dari 15 menit lalu dan sebelum akhir rentang (`devices_not_synced`, `KMG-K1`); perangkat dicabut tidak disebut | Kode (`reports/api.DefaultNotSyncedAfter`, bisa diganti lewat `SetNotSyncedAfter`; belum ada env) | CORE-32 kriteria, `docs/specs/reports.md` |
| Nilai bawaan spek | Batas diskon per peran 0% / 20% / 50% / 100%, split rata dibulatkan ke bawah, laba kotor sebelum pajak dan servis, tautan struk 12 bulan | Konfigurasi usaha | #62 |
| Persetujuan supervisor: waktu | Hak penyetuju dinilai sekarang, atau pada `approved_at` (jam perangkat) dari riwayat hak; dicabut sesudahnya: diterima `needs_review` `approver_changed`. Kedaluwarsa 60 detik dijaga tablet, server tidak menolak persetujuan lama | Kode server (`core/staff/api`) | US-043, auth-and-roles bagian 5 |
| Persetujuan supervisor: satu aksi | Satu id persetujuan untuk satu aksi; persetujuan tanpa `target_id` melayani aksi pertama izin itu dalam mutasi; paling banyak 20 per mutasi | Kode server | US-043, CORE-07 aturan 2 |
| Riwayat transaksi tablet | Tablet hanya menampilkan transaksi yang dibuatnya sendiri (lokal, offline); transaksi tablet lain di outlet yang sama menunggu pull pesanan | Kode kasir/sinkron | US-102, CORE-34 aturan 1 |

### Katalog: opsi tambahan dan impor

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Batas grup opsi | Paling banyak 50 opsi per grup, `max_select` 1 sampai 50, 20 grup per produk; `min_select` tidak boleh melebihi opsi aktif | Kode (`core/catalog/api`) | US-023, CORE-09 |
| Impor: SKU yang sudah ada | Bawaan dilewati; pilihan `update` memperbarui harga jual, harga modal, dan barcode (nama dan kategori tidak diubah) | Kolom `on_existing` di permintaan impor | US-024, CORE-10 kriteria 3 |
| Impor: kategori belum ada | Dibuat otomatis dari nama di berkas | Kode | US-024 |
| Impor: stok awal | Hanya untuk varian baru, sebagai gerakan stok `initial` di outlet pilihan (atau outlet aktif satu-satunya); ditulis oleh katalog sampai modul stok (gelombang 3) ada | Kolom `outlet_id` di permintaan impor | US-024, ADR-0008 |
| Impor: diproses langsung | Satu transaksi sinkron, bukan antrean di belakang; berkas paling besar 2 MB (batas badan API). 1.000 baris lokal sekitar 1 detik | Kode (`MaxBodyBytes`) | US-024, CORE-10 kriteria 1 |

### Shift dan kas

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Batas selisih tutup buta | Rp5.000 per bisnis, berlaku untuk semua outlet; selisih di atasnya mewajibkan catatan dari kasir. Catatan: bawaan skema saat ini 10.000 (`docs/architecture/schema.sql`), harus diselaraskan ke 5.000 saat #27 masuk | Pengaturan usaha `cash_variance_note_threshold` (oleh pemilik) | #27, CORE-27 |
| Kategori kas masuk/keluar | `belanja`, `receh`, `setoran`, `lainnya` (`lainnya` wajib catatan), divalidasi server. Label bisa diubah, daftar bisa diperluas | Konfigurasi | #27, CORE-26 |
| Catatan tutup shift | Penutupan tidak ditolak karena catatan kosong. Catatan menyusul sebagai mutasi terpisah bernama shift.note (hanya oleh penutup shift, hanya selama catatan wajib dan kosong); pemilik melihat penanda "catatan belum diisi" | Kode server | #27, CORE-27, #119 |
| Shift untuk supervisor | Supervisor (izin "shift sendiri", report.view_own_shift) melihat shift yang ia buka atau tutup dan transaksi di shift itu, tanpa kas seharusnya, selisih, atau rincian (tidak punya `shift.view_expected`) | Izin per staf (tambah `shift.view_expected` atau `report.view`) | US-093, CORE-27 |
| Angka shift tertutup | Rincian shift tertutup menampilkan kas seharusnya dan selisih yang disimpan saat tutup; pembayaran yang tiba setelah tutup hanya muncul di rincian komponen, tidak menghitung ulang selisih | Kode server (`core/reports`) | US-093, `docs/specs/cash.md` |

### Diskon, pajak, dan pembayaran (US-054..056, US-061, US-062, US-065)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Batas diskon diperiksa per diskon | Setiap diskon dibandingkan sendiri dengan batas pemberinya: diskon baris terhadap bruto baris, diskon pesanan terhadap subtotal (setelah diskon baris). Diskon baris 20% ditambah diskon pesanan 20% oleh supervisor tidak meminta persetujuan walau efektifnya 36% | Kode (`money.DiscountWithinLimit`) | US-054, CORE-12 aturan 3 |
| Ukuran diskon nominal | Nominal diubah ke basis poin dibulatkan ke atas (Rp1 dari Rp3 = 3.334 bp), sehingga tidak pernah lolos batas karena pembulatan; diskon persen memakai nilainya sendiri | Kode (`money.DiscountBP`) | US-054 |
| Diskon di atas batas tanpa persetujuan sah | Penjualan tetap disimpan (uang sudah berpindah) dan ditandai `discount_unapproved`; tanpa alasan ditandai `discount_no_reason`. Tidak ditolak | Kode server (`core/sales`) | US-054, sales.md aturan 7 |
| Satu diskon per baris dan satu per pesanan | Lebih dari itu ditolak `invalid_payload`; promo bertumpuk belum ada | Kode server | US-054, CORE-12 aturan 1 |
| Pesanan tanpa tipe | Tanpa `order_type` (tipe pesanan dimatikan, retail) tidak dikenai biaya layanan | Kode (`money.ServiceApplies`) | US-056, CORE-13 aturan 2 |
| Pajak dan biaya layanan bawaan | Mati (0) untuk usaha baru; pemilik mengisi sendiri tarifnya. Tidak ada tarif pajak yang ditulis di kode | Pengaturan usaha (`PATCH /v1/settings`) | US-055, Q9 |
| Metode bayar bawaan | Tunai, Kartu (EDC), Transfer untuk setiap usaha (juga usaha lama, lewat migrasi 0013); Kasbon (`receivable`, aktif) sejak migrasi 0020. QRIS ditambahkan saat alurnya ada | Admin `/v1/payment-methods` | US-061, US-065, CORE-18 aturan 1 |
| Metode bayar manual | Kode dibuat dari nama, tidak pernah berubah; paling banyak 20 metode; minimal satu tetap aktif; nama paling panjang 40 huruf | Kode (`core/payments/api`) | US-065 |
| Metode dimatikan saat tablet offline | Penjualan dengan metode yang sudah dimatikan tetap disimpan dan ditandai `method_disabled` | Kode server | US-065, CORE-18 kriteria |
| Nomor referensi pembayaran | Opsional, paling panjang 100 karakter, hanya disimpan (tidak dicocokkan ke bank) | Kode server | US-061, CORE-18 aturan 2 |
| Kelebihan bayar non-tunai | Kembalian hanya untuk tunai; pembayaran non-tunai dengan kembalian ditolak, non-tunai di atas total ditandai `payment_over` | Kode server, `settlePayments` di kasir | US-062, CORE-19 aturan 2 |

### Batal dan refund (US-100, US-101)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Alasan batal | `customer_cancelled`, `wrong_input`, `out_of_stock`, `other` (`other` wajib keterangan); spek hanya menyebut "dengan alasan". Rekomendasi: jadikan daftar yang bisa diatur pemilik bila pilot butuh | Kode (`core/sales/api.VoidReasons`) | US-100, CORE-23 aturan 2-3 |
| Batal baris lewat `order.void` | Batal baris dan batal pesanan satu mutasi (`line_ids` opsional); persetujuan menargetkan id pesanan untuk keduanya | Kode server | US-100 |
| Batal pesanan yang sudah menerima uang | Pesanan terbuka dengan pembayaran tidak bisa dibatalkan seluruhnya (`order_has_payments`) | Kode server | US-100, CORE-23 aturan 3 |
| Refund melebihi sisa | Ditolak (`refund_exceeds_paid`, `refund_exceeds_qty`), walau uang mungkin sudah keluar saat offline; perangkat menyimpannya di "Perlu ditinjau" | Kode server | US-101, CORE-24 aturan 7 |
| Pembulatan pada refund | Pembulatan pesanan dibagi ke baris sesuai net (sisa terbesar, seri ke baris lebih awal); setiap refund mengembalikan bagian baris yang direfund, refund semua baris = total dibayar. **Diputuskan orkestrator, menunggu konfirmasi user** (ADR-0021) | Kode (`core/sales/money/refund.go`, `packages/contracts/src/money/refund.ts`) | CORE-24 aturan 2, tinjauan independen |
| Refund hanya per baris | Refund memilih baris dan jumlah; refund nominal tanpa baris (mis. kelebihan bayar) belum ada | Kode server | US-101, CORE-24 aturan 1 |
| Refund hanya dari kasir, outlet sendiri | Tidak ada endpoint refund di admin web; perangkat hanya me-refund pesanan outletnya | Kode server | US-101 |
| Penyetuju refund | Pelaku yang memegang `order.refund` dicatat sendiri sebagai `approved_by` (kolom wajib di skema) | Kode server | US-101, CORE-24 aturan 2 |
| Refund di laporan | Dikurangkan dari penjualan bersih pada hari refund sebesar nilai baris (jumlah `refund_lines`, tanpa pajak di dalam harga); pajak, biaya layanan, total tagihan tidak dikurangi | Kode server (`queries/reports/sales.sql`) | CORE-24 kriteria 2, reports aturan 2 |
| Stok saat batal/refund | Penjualan mengurangi stok saat lunas; batal pesanan terbuka tidak mengembalikan apa pun (belum pernah dikurangi); refund dengan `restock` mengembalikan ke outlet penjualan, tanpa `restock` tidak | Kode server (`core/stock`) | CORE-23 aturan 6, CORE-24 aturan 5 |

### Tagihan terbuka dan split bill (US-070..072, US-144)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Konflik offline | Per baris; `qty`, `note`, `label` yang terakhir menurut jam perangkat (`at`) menang, perangkat yang kalah diberi tahu (`stale_line_ids`). Jam perangkat yang salah bisa memenangkan perubahan lama | Kode server (`core/sales`) | CORE-14 aturan 4 |
| Kurangi jumlah = batal sebagian | Mengurangi jumlah baris tersimpan butuh alasan dan izin `order.line.void`; batal baris penuh lewat `order.void` | Kode server | CORE-14, CORE-23 |
| Item setelah tagihan dibayar | Masuk ke tagihan lanjutan berlabel sama (nomor `<asal>~T`) dan ditandai untuk ditinjau, bukan ditolak | Kode server | CORE-14 kriteria "tidak pernah dibayar dua kali" |
| Tanda "sedang dibuka" | Nasihat, bukan kunci: 2 menit, diperpanjang tiap menit, butuh online. Pembayaran kedua tetap dicatat dan ditandai `double_payment` | Kode server, `OPEN_ORDER_CLAIM_RENEW_MS` | CORE-14 aturan 5 |
| Split per item | Harus sama persis dengan keadaan server; tanpa diskon; baris dipecah hanya dalam jumlah utuh; selisih ke semua anak (lihat baris berikut); 2–20 anak | Kode server dan `@pos/contracts` | CORE-15 |
| Selisih split per item | Selisih total induk dan jumlah anak dibagi ke semua anak berbobot total anak (sisa terbesar, seri ke anak lebih awal), tidak ada anak negatif, jumlah anak selalu = induk. **Diputuskan orkestrator, menunggu konfirmasi user** (ADR-0022) | Kode (`core/sales/money/split.go`, `packages/contracts/src/money/split.ts`) | CORE-15 kriteria 1, tinjauan independen |
| Bayar sebagian | Mutasi baru `order.add_payment` untuk bagi rata dan nominal bebas; batal baris tidak boleh membuat total di bawah yang sudah dibayar (`void_below_paid`); bayar sebagian di atas total tagihan dicatat dan ditandai `payment_over`, tidak ditolak | Kode server | CORE-15 aturan 3 |
| Baris dibatalkan lalu dibayar | Bila tablet lain membatalkan baris yang ikut dibayar, yang dibayar menang: baris aktif lagi, batal disimpan di `ext.void_overruled`, ditandai `open_bill_changed` | Kode server (`queries/sales/openbill.sql` SetPaidLine) | sales.md tagihan terbuka aturan 5, tinjauan independen |
| Stream | SSE hanya sinyal, ditutup tiap ~5 menit, ping 25 detik; sinyal lewat Postgres `LISTEN/NOTIFY`; paling banyak 3 stream per perangkat (yang terlama ditutup) dan 5.000 per instans (503 `stream_busy`); ditutup `bye shutdown` saat server berhenti | Kode server (`platform/stream`: `MaxStreamsPerDevice`, `MaxStreams`) | US-144 |

### Stok dan opname (CORE-28, CORE-29, US-120..123)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Kapan stok berkurang | Saat pesanan lunas, oleh pelanggan kejadian `order.paid` (beberapa detik sesudah sinkron, bukan di transaksi penjualan); penjualan tidak pernah ditolak karena stok | Kode server (`core/stock/events.go`) | CORE-28 aturan 2-3 |
| Produk yang dilacak | `track_stock` produk saat kejadian diproses; jasa bawaannya tidak dilacak. Penyesuaian dan opname produk tanpa lacak stok ditolak `variant_not_tracked` | Kode server, pengaturan produk | CORE-28 |
| Kode alasan penyesuaian | `received` (barang masuk, hanya tambah), `damaged` dan `lost` (hanya kurang), `correction` (keduanya); spek hanya menyebut daftarnya | Kode (`core/stock/api.AdjustReasons`) | CORE-29 aturan 1 |
| Batas minimum | Satu angka per varian untuk semua outlet (`product_variants.min_stock`), diatur lewat `PUT /v1/stock/variants/{id}/min-stock` dengan izin `stock.adjust`. Rekomendasi: batas per outlet bila pilot butuh | Admin | CORE-28 aturan 4 |
| Stok minus di beranda | Tampil walau varian tanpa batas minimum (`min_stock` dibaca 0) | Kode server (`queries/reports/standard.sql`) | CORE-28 aturan 3 |
| Opname | Satu draft per outlet; selisih terhadap gerakan bertanggal sampai waktu mulai; varian yang tidak dihitung tidak bergerak; hanya admin web (tablet belum punya layar opname) | Kode server | CORE-29 aturan 2 |
| Penjualan tersinkron setelah opname selesai | **Diputuskan, menunggu konfirmasi user:** penjualan/batal/refund bertanggal sebelum opname dimulai yang tiba setelah opname selesai dibatalkan untuk opname itu dengan gerakan `opname_late_sync` (append-only, satu per gerakan, tampil di riwayat; migrasi 0024). Penyesuaian dari perangkat belum dikoreksi. Web perlu label alasan baru di `apps/web/src/lib/messages/stock.ts` | Kode server (`core/stock/events.go`) | CORE-29 aturan 2-3, review |
| Penyesuaian dari tablet | Mutasi `stock.adjust` ada di server (izin `stock.adjust`, kasir butuh persetujuan supervisor), tetapi aplikasi kasir belum punya layarnya | Kode server | `docs/architecture/offline-sync.md` |
| Stok di tablet | Tidak dikirim ke perangkat; grid kasir tidak menampilkan sisa stok karena spek tidak memintanya. Rekomendasi: entitas pull `stock_level` per outlet bila pilot butuh | Belum dibangun | CORE-28 |
| Pecahan | Jumlah stok paling banyak tiga desimal, dikirim sebagai teks | Kode server (`core/stock/qty.go`) | ADR-0008, `numeric(14,3)` |

### Pelanggan dan kasbon (CORE-30, CORE-20, US-110..113)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Metode Kasbon | Metode `receivable` ("Kasbon") ditambahkan aktif ke semua usaha (migrasi 0020). Rekomendasi: pemilik yang tidak memberi kasbon mematikannya di `/v1/payment-methods` | Admin `/v1/payment-methods` | CORE-20 aturan 1 |
| Id kasbon | Id kasbon = id pembayaran kasbon di `order.complete`; satu kasbon per penjualan (tabel sudah unik per pesanan) | Kode server | CORE-20, data-model |
| Jatuh tempo | Wajib dari kasir, tanggal YYYY-MM-DD, tidak sebelum hari penjualan dan paling lama 2 tahun; tidak ada bawaan di server. Rekomendasi bawaan di layar: 7 hari | Kode server, layar kasir | CORE-20 aturan 1 |
| Kasbon di atas batas tanpa persetujuan | Disimpan (`over_limit`) dan ditandai `receivable_over_limit`, tidak ditolak, karena barang sudah keluar saat offline | Kode server | CORE-20 aturan 4 |
| Batas dihitung terhadap | Sisa kasbon terbuka pelanggan saat server menerapkan + kasbon baru; batas null = tanpa batas, 0 = setiap kasbon butuh persetujuan | Kode server, `customers.receivable_limit` | CORE-20 aturan 4 |
| Siapa mengatur batas | Pemegang `receivable.over_limit` (pemilik, manajer, supervisor) | Izin per staf | CORE-20 aturan 4 |
| Pelunasan dari admin | Tunai atau manual, paling banyak sisa; tunai dari admin tidak masuk laci (dipegang pemilik). Pelunasan tunai ke laci hanya dari kasir | Kode server | CORE-20 aturan 3 |
| Pelunasan berlebih dari kasir | Dicatat penuh dan ditandai `repayment_over`; `paid_amount` dibatasi nilai kasbon | Kode server | CORE-20 aturan 3 |
| Izin pelunasan di kasir | `order.create` (kasir mana pun); tanpa itu ditandai `actor_permission` | Kode server | CORE-20 aturan 3 |
| Nomor HP | Dinormalkan ke angka berawalan 0; nomor ganda dari kasir disimpan di `phone_conflict` untuk admin, tidak digabung otomatis. Gabung pelanggan belum ada | Kode server | CORE-30 aturan 1, offline-sync.md bagian 5 |
| Pelanggan di tablet | Seluruh usaha sampai 20.000 (offline-sync.md bagian 2); kasbon terbuka seluruh usaha. **Diputuskan, menunggu konfirmasi user:** di atas 20.000 tablet selalu menyimpan pelanggan dengan kasbon terbuka, lalu yang paling baru aktif (penjualan atau perubahan terakhir) sampai batas; sisanya tidak dikirim (bootstrap dan pull) dan dicari online; kasir tetap bisa membuat pelanggan baru offline | Kode (`customers/api.MaxDeviceCustomers`, `queries/customers/customers.sql`) | CORE-30, CORE-20, review |
| Kasbon untuk pelanggan diarsipkan | **Diputuskan, menunggu konfirmasi user:** ditolak `customer_archived` (penjualan tidak tersimpan; kasir memilih pelanggan lain atau metode lain) | Kode server (`core/sales/receivable.go`) | CORE-20, review |
| Kasbon lebih besar dari total | **Diputuskan, menunggu konfirmasi user:** ditolak `receivable_over_total` (sebelumnya hanya ditandai `payment_over`). Kasbon + pembayaran lain yang melebihi total tetapi kasbonnya sendiri tidak lebih dari total tetap ditandai `payment_over` | Kode server | CORE-20 aturan 2, review |
| Balapan batas kasbon | **Diputuskan, menunggu konfirmasi user:** baris pelanggan dikunci saat batas diperiksa; dua kasbon serentak diperiksa bergantian (yang kedua bisa ditandai `receivable_over_limit`) | Kode server (`customers/api.CreditOf`) | CORE-20 aturan 4, review |
| Pelunasan kasbon di laporan shift | **Diputuskan, menunggu konfirmasi user:** `GET /v1/shifts/{id}` memisahkan `receivable_repayments` per metode dari `payments` (pembayaran penjualan); tunai keduanya = `cash_sales` dan `receivable_cash` di `breakdown`. Layar web shift belum menampilkan `receivable_repayments` | Kode server, `docs/specs/cash.md` | CORE-20 aturan 3, CORE-25, review |
| Hapus buku | Hanya pemilik (`receivable.write_off`), alasan wajib, tanpa sandi ulang | Izin per staf | CORE-20 aturan 6 |

### Laporan standar (CORE-31, CORE-32, US-130..132)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Laba kotor tanpa harga modal | Baris tanpa harga modal tidak ikut laba kotor (dilaporkan sebagai jumlah baris tanpa modal); tak satu baris pun bermodal = laba kotor kosong. Modal = harga modal varian saat dijual | Kode server (`queries/reports/standard.sql`) | CORE-31 aturan 4 |
| Pajak dalam harga per produk | Pajak pesanan mode harga sudah termasuk pajak dibagi ke baris menurut nilai bersih (kumulatif, jumlahnya tepat); pajak atas biaya layanan ikut terbagi ke baris | Kode server (`queries/reports/standard.sql`) | CORE-31 kriteria 1 |
| Dasar tanggal laporan metode bayar | Pembayaran ikut hari pesanan ditutup (sama dengan ringkasan, supaya cocok); uang refund pada hari refund; pelunasan kasbon pada hari bayar | Kode server | CORE-31 kriteria 1 |
| Kasir sebuah penjualan | Yang menutup pesanan (`closed_by`), atau pembuatnya bila kosong; batal ke pelaku batal, refund ke pembuat refund | Kode server | CORE-31 "Shift dan kasir" |
| Rentang laporan kasbon | Kasbon yang dibuat dalam rentang, keadaannya hari ini; terlambat dihitung dari jatuh tempo tertua yang belum lunas | Kode server | CORE-31, customers.md CORE-20 |
| Laporan untuk supervisor | Kelima laporan, ekspor, dan ringkasan pemilik butuh `report.view`; supervisor ("shift sendiri") 403 | Izin per staf | CORE-31, auth-and-roles |
| Format ekspor | .xlsx satu sheet per tabel; .csv koma UTF-8 tanpa BOM, beberapa tabel dipisah baris kosong; teks berawalan `= + - @` diberi `'` | Kode server (`core/reports/export.go`) | US-132 |
| Ringkasan pemilik | 5 produk terlaris, 10 stok menipis; perbandingan dengan hari yang sama 7 hari sebelumnya | Kode server (`core/reports/standard.go`) | CORE-32 aturan 1 |

### Modul contoh insights.daily_tally

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Kejadian yang dihitung | Versi 1 hanya `order.paid`; `order.voided` dan `refund.created` belum punya penerbit, jadi omzet tidak turun saat void atau refund (tertulis sebagai omzet kotor) | Kode modul | #42, keputusan Arka (komentar 2480) |
| Zona waktu | Zona waktu outlet, bawaan Asia/Jakarta | Pengaturan outlet | #42 |
| Hitung ulang | Tidak ada: kejadian saat modul mati tidak dihitung ulang; tampilan "dihitung sejak" saat modul dinyalakan | Perilaku modul | #42, PR #136 dan #137, belum merge |
| Kartu | Kartu di beranda pos-admin (`owner.home_cards`), tidak ada tampilan di tablet | Saklar modul di pengaturan pos-admin | #42 |

### Log audit, ekspor data, dan akses dukungan (CORE-35, CORE-36, US-152)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Outlet entri audit | `outlet_id` di data entri, lalu outlet yang menjadi sasaran, lalu outlet perangkatnya; tanpa itu entri berlaku untuk seluruh usaha. Akun yang dibatasi ke beberapa outlet hanya melihat entri outletnya, entri seluruh usaha tidak | Kode server (`queries/platform/audit.sql`) | US-150, issue #143 |
| Saringan audit bawaan | 30 hari terakhir di zona usaha; 50 entri per halaman (maks. 200) | Kode web (`lib/data/audit.ts`), kode server | US-150 |
| Isi ekspor | Zip berisi produk, kategori, pelanggan, transaksi, item transaksi, pembayaran, refund, stok, dan pergerakan stok (.csv UTF-8 dengan BOM, waktu di zona usaha); kolom memakai nama API (Inggris) | Kode server (`core/platform/export_zip.go`) | CORE-36 aturan 1 |
| Ekspor di belakang | Dibuat di proses API segera setelah diminta; satu ekspor berjalan per usaha; yang masih `pending` setelah 15 menit (mis. server restart) dianggap gagal; zip bisa diunduh 7 hari | `platform.ExportOptions` (kode server, belum env) | CORE-36 aturan 2 |
| Pemberitahuan ekspor siap | Halaman Data & akses menanyakan keadaan tiap 2 detik dan menampilkan notifikasi; belum ada notifikasi push/email | Kode web | CORE-36 T36.1 |
| Akses dukungan | Hanya baca, 1 sampai 72 jam (pilihan 1, 4, 24, 72), satu izin aktif per usaha, berakhir sendiri, bisa dicabut; setiap pemakaian dicatat `support_access.used`. Alat dukungan (admin platform #76) belum ada | `platform.SupportOptions.MaxHours` (kode server, maks. 168 di DB) | US-152, `docs/architecture/multitenancy.md` bagian 4 |
| Masuk/keluar admin di audit | Dicatat `auth.login` / `auth.logout` di log audit setiap usaha tempat akun itu anggota aktif (masuk terjadi sebelum usaha dipilih); data hanya metode masuk, tanpa rahasia. **Diasumsikan** | Kode server (`docs/specs/platform.md` CORE-35) | CORE-35 aturan 1 |

### QRIS dinamis dan pembayaran yatim (CORE-17, US-064)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Penyedia QRIS | Hanya adaptor `mock` (simulator lokal); tidak ada nama, URL, format tanda tangan, atau biaya penyedia nyata sampai Q3 diputuskan. Production menolak `mock` dan berjalan tanpa QRIS (`none`) | `PAYMENT_PROVIDER` | Q3, ADR-0012 |
| Masa berlaku tagihan | 15 menit | `PAYMENT_INTENT_TTL` | CORE-17 aturan 3 |
| Kapan uang QRIS jadi yatim | Langsung bila dibayar setelah dibatalkan/kedaluwarsa atau nominal berbeda; selain itu setelah 30 menit tidak dipakai penjualan (memberi waktu tablet yang sempat offline mengirim penjualannya) | `PAYMENT_ORPHAN_AFTER` | US-064 |
| Metode QRIS untuk usaha | Metode `qris` ditambahkan ke setiap usaha dalam keadaan **mati**; pemilik menyalakannya di Metode bayar | Migrasi 0026, admin Metode bayar | CORE-18 |
| Penjualan QRIS yang tidak terverifikasi | Ditolak (`qris_intent_invalid`/`qris_intent_used`), bukan disimpan dengan tanda, karena uangnya belum tentu masuk. Penjualan dengan tunai/manual tetap disimpan apa adanya | Kode server (`core/sales/qris.go`) | CORE-17 |
| Siapa menyelesaikan yatim | Melihat: `report.view`; menautkan atau "sudah dikembalikan": `settings.manage`, tanpa minta kata sandi ulang. Menautkan menambah `paid_total` pesanan `open`/`paid` tanpa shift | `routepolicy.go` | US-064 |
| Kedaluwarsa tagihan | Dihitung saat dibaca (GET, batal, daftar admin), tanpa job berkala; perangkat juga punya `expires_at`. Job tanya-status penyedia (payments.md 3.6) menunggu penyedia nyata | Kode server | CORE-17 |
| Isi QR mock | Teks `MOCK-QRIS|ref|nominal|kedaluwarsa`, bukan string QRIS; tidak bisa dibayar aplikasi pembayaran sungguhan | `core/payments/provider/mock.go` | Q3 |

### Perlu ditinjau: data sinkron yang ditolak atau ditandai (US-143, CORE-33)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Isi mutasi yang ditolak | Server menyimpan ringkasan (id pesanan/shift/refund, nomor struk, total, dibayar, jumlah baris/pembayaran, metode, kode alasan, pelaku, waktu tablet) di `sync_receipts.summary`, bukan isi mentah; nama, catatan, nomor HP, dan token struk tidak disimpan. Pengganti "kirim ke admin lewat endpoint terpisah" dari tablet: tidak butuh perubahan aplikasi kasir | Kode server (`core/sync/summary.go`) | US-143, `docs/architecture/offline-sync.md` bagian 3 |
| Siapa yang meninjau | Izin `device.manage` (pemilik dan manajer), sama dengan memutuskan data yang ditahan; cakupan outlet berlaku | `routepolicy.go` | US-143 |
| Arti "sudah ditangani" | Hanya tanda + catatan opsional (maks. 500 huruf), satu kali per mutasi, tidak bisa diubah, masuk log audit `sync.review.resolve`. Koreksi data tetap lewat layarnya sendiri (refund, kas, stok). Data dari perangkat dicabut diputuskan di Perangkat (terima/tolak); yang ditolak pemilik otomatis "sudah ditangani" | Kode server | US-143 |
| Lencana di beranda | Belum: beranda tidak punya kait lencana; jumlah yang belum ditangani tampil di halaman Perlu ditinjau (`open_count`) | Kode web | US-143 |

### Modul Resep dan bahan baku (MOD-03, `fnb.recipes`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Satuan dan pecahan | Bahan memakai `g`, `ml`, `pcs`; jumlah bilangan bulat dalam satuan terkecil, tanpa konversi kg ke g (pemilik mengisi 1000 g untuk 1 kg) | Kode server, admin | `docs/specs/modules/fnb-recipes.md` |
| Harga bahan | Rupiah bulat per 1000 satuan (`cost_per_k`); HPP satu menu dijumlahkan dulu, dibulatkan setengah naik satu kali | Kode server (`modules/recipes`) | Aturan keras 2 |
| Pembulatan pengurangan | `qty_resep × qty_baris` dibulatkan setengah naik ke satuan bulat dengan hitungan per seperseribu | Kode server | Spek modul |
| Stok bahan per apa | Satu gudang per usaha (bukan per outlet); gerakan penjualan mencatat outlet asal. Rekomendasi: per outlet bila pilot butuh | Kode server | Spek modul |
| Refund dan bahan | Bahan kembali hanya bila refund memilih "kembalikan ke stok"; porsi proporsional `qty_refund / qty_baris`, tidak melebihi sisa yang belum kembali | Kode server | Spek modul, CORE-24 aturan 5 |
| Izin | Izin baru `recipes.manage` (pemilik, manajer); lihat bahan dan gerakan juga untuk `stock.adjust` tanpa harga; HPP butuh `report.view_profit` | `auth-and-roles.md` | Spek modul |
| Modifier dan resep bertingkat | Belum: resep per varian saja | Belum dibangun | Spek modul |

### Loyalti dan promo (MOD-05, `loyalty.promo`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Perolehan poin | Rp10.000 belanja = 1 poin, dilantaikan, dari total pesanan yang dibayar (termasuk pajak dan layanan) | Admin > Loyalti > Pengaturan (`earn_amount`, `earn_points`) | Spek `loyalty-promo.md` |
| Nilai tukar poin | 1 poin = Rp100; paling banyak 50% subtotal; minimum 1 poin | Admin > Loyalti > Pengaturan | Spek `loyalty-promo.md` |
| Tingkat member | Menurut poin seumur hidup; manfaat satu-satunya pengali poin (1x sampai 10x); tanpa tingkat bawaan, "Isi tingkat contoh" membuat Perunggu 0, Perak 500 (1,1x), Emas 2.000 (1,25x) | Admin > Loyalti > Tingkat | Spek `loyalty-promo.md` |
| Poin kedaluwarsa | Tidak pernah | Kode | Spek `loyalty-promo.md` |
| Promo dan poin di pesanan | Menjadi diskon biasa berawalan alasan `modul:`; bebas batas diskon kasir dan PIN hanya bila server memverifikasinya (promo dievaluasi ulang, poin dicek saldo, batas, dan nilainya); jika tidak, diskon biasa dan ditandai untuk ditinjau | Kode (`sales/api.DiscountVerifier`) | Spek `loyalty-promo.md` |
| Satu diskon pesanan | Promo cakupan pesanan dan tukar poin tidak bersamaan | Kode | Spek `loyalty-promo.md` |
| Tukar poin offline | Dibatasi saldo lokal; server menolak kelebihan dengan `insufficient_points`, penjualan tetap tersimpan, ditinjau di "Perlu ditinjau" | Kode | Spek `loyalty-promo.md` |
| Refund dan batal | Refund sebagian menarik poin sebanding (dilantaikan); refund penuh dan batal menarik semua dan mengembalikan poin yang ditukar; saldo boleh minus | Kode | Spek `loyalty-promo.md` |
| Promo berjadwal | Satu tawaran terbaik (hemat terbesar) dengan tombol "Pakai"; tidak berjalan sendiri | Kode kasir | Spek `loyalty-promo.md` |

### Layar dapur dan printer dapur (MOD-02, `fnb.kitchen`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Stasiun awal | Stasiun "Dapur" dibuat otomatis saat pesanan pertama; menerima semua kategori yang belum dipetakan. Stasiun pertama yang dibuat pemilik menjadi penerima sisanya | Kode server, Admin > Dapur | Spek `fnb-kitchen.md` |
| Batas "lama" | Kuning setelah 15 menit, merah setelah dua kali batas; batas per stasiun | Admin > Dapur (`late_after_min`) | Spek `fnb-kitchen.md` |
| "Selesai" | Manual lewat layar dapur; tiket "siap" yang tidak disentuh tersembunyi dari layar setelah 60 menit | Kode kasir | Spek `fnb-kitchen.md` |
| Siapa mencetak | Perangkat yang membuka layar dapur, otomatis bila stasiun menyalakan cetak otomatis; nama printer hanya teks bebas. Dua perangkat yang membuka layar bersamaan bisa mencetak ganda | Kode kasir, Admin > Dapur | Spek `fnb-kitchen.md` |
| Cakupan stasiun | Satu set stasiun per usaha (bukan per outlet); tiket per outlet pesanan | Kode server | Spek `fnb-kitchen.md` |
| Batal satu baris | Membatalkan satu baris tidak mengubah tiket yang sudah dibuat; pesanan batal membatalkan tiketnya | Kode server | Spek `fnb-kitchen.md` |

### Absensi dan jadwal (MOD-08, `staff.attendance`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Tanpa gaji | Modul hanya menghasilkan jam kerja, hari hadir, hari tidak hadir, dan jumlah terlambat/pulang cepat; tidak ada upah, tarif jam, lembur, atau pajak (jadi tidak ada tarif atau nilai hukum yang perlu bersumber, aturan keras 8) | Kode server | Perintah tugas MOD-08 |
| Toleransi | Terlambat atau pulang cepat baru dihitung di atas 10 menit; 0 sampai 120, terpisah untuk masuk dan pulang | Admin > Absensi > Rekap (`late_tolerance_min`, `early_tolerance_min`) | Spek `staff-attendance.md` |
| Istirahat | Mati bawaan; bila dinyalakan, jam istirahat dikurangkan dari jam kerja | Admin > Absensi > Rekap (`breaks_enabled`) | Spek `staff-attendance.md` |
| Tanpa lokasi dan foto | Absen hanya PIN pribadi staf di tablet kasir; tidak ada GPS, foto, atau wajah | Kode kasir | Perintah tugas MOD-08 |
| Jam yang dihitung | Yang lebih awal antara jam tablet dan jam terima server; jam tablet dan jam terima keduanya disimpan | Kode server | Spek `staff-attendance.md` |
| Sesi terbuka | Masuk tanpa pulang lebih dari 16 jam dianggap lupa pulang (jam kerja 0 sampai dikoreksi); masuk berikutnya membuka sesi baru | Kode server (`maxSession`) | Spek `staff-attendance.md` |
| Satu shift sehari | Satu staf paling banyak satu shift per hari; shift malam (jam selesai tidak setelah jam mulai) dihitung untuk hari ia mulai | Kode server, Admin > Absensi > Jadwal | Spek `staff-attendance.md` |
| Awal minggu | Minggu jadwal dimulai Senin | Kode server | Kebiasaan setempat |
| Koreksi | Hanya pemilik dan manajer (`attendance.manage`); alasan wajib; yang asli tetap | `auth-and-roles.md` | Spek `staff-attendance.md` |
| Rekap paling lama | 93 hari per permintaan | Kode server | Spek `staff-attendance.md` |
| Cakupan outlet pada rekap | Staf disaring menurut outlet; jam kerja staf dihitung dari semua catatannya | Kode server | Spek `staff-attendance.md` |

### Meja (MOD-01, `fnb.tables`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Meja opsional | Pesanan tanpa meja tetap normal; tanpa meja yang dibuat, kasir tidak menampilkan apa pun dari modul ini | Kode kasir | Spek `fnb-tables.md` |
| Tanpa pengaturan awal | Tambah banyak meja sekaligus ("Meja 1..10") di Admin > Meja; area boleh kosong | Admin > Meja | Spek `fnb-tables.md` |
| Satu meja, beberapa tagihan | Satu meja boleh punya lebih dari satu tagihan terbuka (tamu datang bergantian atau pisah bayar); status hanya Kosong atau Terisi | Kode server | Spek `fnb-tables.md` |
| Gabung meja | Tautan, bukan penggabungan pesanan: satu tagihan di banyak meja, meja pertama jadi utama. Maksimal 6 meja per tagihan, 200 meja per outlet | Kode server (`internal/modules/fnbtables/api`) | Spek `fnb-tables.md` |
| Tempat menyimpan | Tabel sendiri `fnb_table_bills`, bukan kolom `orders.ext`; tautan dilepas otomatis saat tagihan dibayar, dibatalkan, atau dipecah (anak split mewarisi meja) | Migrasi 0027 | Spek `fnb-tables.md` |
| Label tagihan | "Simpan" memakai nama meja sebagai label bila meja dipilih, tanpa mengetik | Kode kasir | Spek `fnb-tables.md` |
| Tanpa jejak audit | Pindah dan gabung meja tidak masuk log audit; riwayatnya cukup di tabel tautan | Kode server | Spek `fnb-tables.md` |
| Izin | `tables.manage` (pemilik, manajer), `tables.move_order` (semua peran kasir) | `auth-and-roles.md` | Spek `fnb-tables.md` |

### Pesanan online (MOD-06, `sales.online_orders`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Kanal dapat diubah pemilik | Tidak ada kanal yang wajib; tombol "Pakai kanal bawaan" membuat GoFood, GrabFood, ShopeeFood, Lainnya yang semuanya bisa diganti nama atau diarsipkan | Admin > Pesanan online | Spek `sales-online-orders.md` |
| Komisi tidak bawaan | Persentase komisi per kanal diisi pemilik, bawaan 0; hanya dipakai laporan "Penjualan per kanal" sebagai perkiraan, tidak memengaruhi total pesanan | Admin > Pesanan online | Spek `sales-online-orders.md`; aturan keras 8 |
| Harga kanal | Harga satuan baris saat barang ditambahkan; tidak mengubah hitungan uang inti, tanpa vektor baru | Kode kasir | Spek `sales-online-orders.md` |
| Tempat menyimpan | Tabel sendiri `online_order_links`, bukan `orders.ext` (pesanan append-only, perangkat tidak menulis `ext`) | Migrasi 0032 | Spek `sales-online-orders.md` |
| Penyedia | Hanya penyedia tiruan, `ONLINE_ORDERS_PROVIDER=mock` (bawaan dev; produksi menolak), rahasia `ONLINE_ORDERS_MOCK_WEBHOOK_SECRET`; pemetaan barang lewat `sku` | Variabel lingkungan | Spek `sales-online-orders.md` |
| Pesanan masuk diterima kasir | Webhook membuat pesanan masuk `pending`; kasir menerima dan menyimpannya sebagai tagihan | Kode kasir | Spek `sales-online-orders.md` |
| Laporan | Total pesanan `paid`/refund menurut hari tutup pesanan; refund memakai `refunded_total`; komisi dibulatkan setengah ke atas per pesanan | Kode server | Spek `sales-online-orders.md` |
| Izin | `online.manage` (pemilik, manajer), `online.accept` (semua peran kasir) | `auth-and-roles.md` | Spek `sales-online-orders.md` |

### Mode latihan (Tahap 2)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Tempat data | Database lokal kedua `pos-training`, disalin dari yang asli saat mulai; tanpa server sandbox, tanpa biaya, jalan offline | Kode kasir | Spek `training-mode.md` |
| Tidak dikirim | Tidak ada runner sinkron, token tidak disalin, outbox asli tidak disentuh | Kode kasir | Spek `training-mode.md` |
| Saat keluar | Data latihan dibuang, bukan disimpan; muat ulang juga kembali ke kasir asli | Kode kasir | Spek `training-mode.md` |
| Struk dan laci | Tidak dicetak dan laci tidak dibuka; pratinjau layar berkepala "LATIHAN", nomor `LAT-...` | Kode kasir | Spek `training-mode.md` |
| Pelanggan, kasbon, poin | Tidak disalin; latihan memakai pelanggan latihan yang dibuat sendiri | Kode kasir | Spek `training-mode.md` |
| Izin | `training.use`, bawaan semua peran, bisa dicabut per staf; hanya diperiksa di perangkat (server tidak melihat latihan) | `auth-and-roles.md` | Spek `training-mode.md` |
| Perangkat lama | Baris staf yang belum diperbarui belum memuat izin; menu muncul setelah bootstrap atau perubahan baris staf | Sinkron | Spek `training-mode.md` |
| Ringkasan admin | Tidak ada (tidak ada data latihan di server) | n/a | Spek `training-mode.md` |

### Langganan, masa coba, dan batas paket (Tahap 2)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Harga Tumbuh dan modul | **Belum ditetapkan (Q8)**; tidak ada angka di migrasi, seed, atau kode; kosong = "harga belum ditetapkan" dan tidak ada faktur | Tabel `billing_plans`, `billing_module_prices` (admin platform) | Spek `billing.md` |
| Batas paket Gratis | 1 outlet, 2 pengguna aktif (termasuk pemilik), 2 perangkat kasir per outlet, laporan 12 bulan (rekomendasi Q7, belum disetujui pendiri) | Tabel `billing_plans` | Spek `billing.md` |
| Penegakan | **Mati bawaan** (`BILLING_ENFORCE=false`) karena harga belum diputuskan (Q8): masa coba dan batas hanya memberi tahu, modul tetap menyala setelah coba, tidak ada penolakan. Menyala: aturan penuh (modul mati setelah 14 hari tanpa bayar, batas menolak). Diputuskan pendiri sebelum harga dipasang | Env `BILLING_ENFORCE` | Review gelombang 7 (M3) |
| Pembayaran tak cocok | Notifikasi bayar sahih untuk faktur batal/lunas atau jumlah beda disimpan (`billing_unmatched_payments`) dan ditampilkan; tidak ada pengembalian dana otomatis | Kode server | Review gelombang 7 (M4) |
| Faktur terbuka | Dipakai ulang hingga 14 hari dan selama jumlahnya sama; selebihnya dibatalkan dan diterbitkan ulang | Kode server | Review gelombang 7 |
| `FREE_PLAN_MAX_OUTLETS` | Hanya cadangan bila billing tidak dipasang; batas Gratis ada di `billing_plans` | Env lama | Review gelombang 7 |
| Sifat batas | Lunak: hanya menolak membuat yang baru dan melihat laporan lebih lama dari batas; tidak pernah menolak penjualan atau ekspor; usaha yang sudah melewati batas tetap jalan | Kode server | `pricing-and-packaging.md` bagian 5 |
| Masa coba | 14 hari untuk Tumbuh dan per modul, sekali per usaha dan modul; pemberitahuan di aplikasi 3 hari sebelum berakhir (tanpa email atau WA) | `billing_plans.trial_days`, `billing_module_prices.trial_days` | `pricing-and-packaging.md` bagian 2 |
| Periode tagihan | Satu bulan per faktur, tanpa perpanjangan otomatis dan tanpa pengingat jatuh tempo; Tumbuh ditagih per outlet aktif saat faktur dibuat | Kode server | Spek `billing.md` |
| Penyedia tagihan | Hanya mock bertanda tangan HMAC (simulator "Tandai dibayar"); tidak ada gerbang nyata sampai dipilih | `BILLING_PROVIDER` | Spek `billing.md` |
| Usaha tanpa langganan | Memakai `businesses.plan` tanpa tanggal akhir (pilot dan demo tidak rusak) | Kode server | Spek `billing.md` |
| Izin | `billing.manage`, hanya pemilik | `auth-and-roles.md` | Spek `billing.md` |

### Pesan lewat QR (MOD-04, `fnb.qr_order`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Prasyarat | Butuh modul Meja (`fnb.tables`); QR menempel di meja | Manifest modul | Spek `fnb-qr-order.md` |
| Tanpa pengaturan wajib | Token QR tiap meja dibuat saat Admin > Pesan QR dibuka pertama kali; menu pelanggan = katalog kasir; saklar terima pesanan bawaan hidup | Admin > Pesan QR | Spek `fnb-qr-order.md` |
| Pesanan menunggu bukan pesanan | Disimpan di tabel modul; tagihan dibuat perangkat kasir saat diterima (`order.save_open`), jadi nomor struk dan total tetap milik inti | Kode kasir dan server | Spek `fnb-qr-order.md` |
| Harga dari server | Peramban hanya mengirim varian, jumlah, pilihan, catatan; harga dibaca dari katalog dan dihitung `sales/money`; pajak dan biaya layanan dihitung kasir saat bayar | Kode server | Spek `fnb-qr-order.md` |
| Batas kiriman | 30 baris, 20 per baris, 60 porsi, catatan 100/200 karakter, nama 40 karakter opsional (satu-satunya data pribadi) | Kode server (`fnbqrorder/api`) | Spek `fnb-qr-order.md` |
| Batas antrean dan laju | 5 pesanan menunggu per meja (2 jam); 10 kiriman per menit per alamat, 30 per menit per meja, 60 baca per menit per alamat | Kode server | Spek `fnb-qr-order.md` |
| Pesanan basi | Menunggu lebih dari 2 jam disembunyikan kasir, tidak dihapus dan tidak otomatis ditolak | Kode kasir | Spek `fnb-qr-order.md` |
| Token tersimpan apa adanya | Agar QR yang sama bisa dicetak ulang; diganti manual (`rotate`), tidak kedaluwarsa | Migrasi 0031 | Spek `fnb-qr-order.md` |
| Tanpa cek stok | Menu yang habis ditolak kasir; ketersediaan menu belum ada | Kode server | Spek `fnb-qr-order.md` |
| QR dibuat di peramban | Pembuat QR di `packages/ui/print/qr.ts` (tanpa dependensi baru); alamat `<WEB>/pesan/<token>` | Kode web | Spek `fnb-qr-order.md` |
| Izin | `qrorder.manage` (pemilik, manajer), `qrorder.confirm` (semua peran kasir) | `auth-and-roles.md` | Spek `fnb-qr-order.md` |

### Multi-outlet (PKG-01, paket Tumbuh)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Penjaga paket | Memakai batas outlet paket (`plan_outlet_limit`); belum ada cek fitur `multi_outlet` di billing, titiknya ditandai `TODO(billing)` | `catalog/outlet_prices.go`, `stock/transfers.go` | Spek `tenancy.md` PKG-01 |
| Transfer tidak diblokir stok kurang | Kirim boleh membuat stok asal minus (sama dengan penjualan, invarian 2 stok); tampil di peringatan stok | Kode server | `docs/specs/stock.md` |
| Kekurangan penerimaan | Penerima menutup dengan `close_short`; sisa dianggap hilang di jalan, tampil sebagai `short_qty`, tanpa gerakan stok ketiga. Koreksi lain lewat penyesuaian atau opname | Kode server | `docs/specs/stock.md` |
| Transfer terkirim tidak bisa dibatalkan | Hanya draf yang bisa dibatalkan; yang terkirim diselesaikan dengan terima atau tutup kurang | Kode server | `docs/specs/stock.md` |
| Izin transfer | `stock.transfer` untuk pemilik dan manajer saja (supervisor tidak) | `auth-and-roles.md` | `docs/specs/stock.md` |
| Nomor transfer | `TRF-` + urutan per usaha, 5 digit, dari server (kunci penasihat per usaha) | Kode server | `docs/specs/stock.md` |
| Harga per outlet lewat admin saja | Impor produk (CORE-10) tidak membaca kolom harga outlet; tidak ada impor massal harga outlet | Kode server | `docs/specs/catalog.md` |
| Perbandingan outlet tanpa ekspor | `outlet-comparison` hanya JSON; belum masuk `/reports/{report}/export` | Kode server | Spek `reports.md` |
| Perbandingan dihitung per outlet | Satu panggilan laporan per outlet dalam cakupan (bukan satu kueri `group by`), supaya angkanya pasti sama dengan laporan gabungan; wajar untuk puluhan outlet | Kode server | Spek `reports.md` |

### Pembelian dan supplier (MOD-07, `inventory.purchasing`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Mati bawaan, tanpa pengaturan wajib | Modul tidak mengubah kasir dan stok sebelum dinyalakan; tanpa pengaturan: cukup satu supplier dan satu pembelian | Manifest modul | Prinsip UX fase 2-3 |
| Harga pokok (HPP) dari pembelian | Opsi per penerimaan (`update_cost`, bawaan mati di API, kotak centang di layar); bila dicentang, harga pokok varian menjadi harga beli terakhir (bukan rata-rata bergerak). Bahan baku: `cost_per_k = harga satuan x 1000` | Kode server, layar Terima barang | Spek `modules/inventory-purchasing.md` |
| Rata-rata bergerak | Tidak dibangun di v1 (butuh saldo stok per waktu dan jurnal koreksi); dicatat sebagai pengembangan | Belum dibangun | Spek modul |
| Terima lebih dari dipesan | Ditolak (`receive_exceeds_ordered`); kelebihan dicatat lewat penyesuaian stok | Kode server | Spek modul |
| Tahap pembelian | draf, dipesan, diterima sebagian, diterima semua, ditutup, dibatalkan; batal hanya sebelum ada penerimaan; tutup untuk menghentikan sisa yang tidak datang | Kode server | Spek modul |
| Hutang | Satu tagihan per penerimaan yang totalnya lebih dari 0; jatuh tempo = tanggal terima + tempo supplier (0 hari bawaan), bisa diisi per penerimaan; pembayaran per tagihan, tunai atau transfer, hanya bertambah, tanpa pembatalan di v1 | Kode server | Spek modul |
| Pembayaran tunai ke supplier | Tidak masuk kas shift kasir (admin tidak punya shift); jurnalnya urusan modul akuntansi lewat `supplier_payment.created` | Kode server | `docs/architecture/events.md` bagian 6 |
| Umur hutang | Kelompok belum jatuh tempo, 1-30, 31-60, 61-90, lebih dari 90 hari; tanggal hari ini menurut zona waktu usaha | Kode server | Spek modul |
| Bahan baku opsional | Baris `ingredient` hanya bila `fnb.recipes` aktif; jumlah bulat; penghubung dipasang di `cmd/api` (modul tidak saling impor) | `cmd/api/modules_purchasing.go` | Spek modul |
| Outlet | Pembelian punya satu outlet tujuan; stok barang jadi masuk ke outlet itu, bahan baku ke gudang usaha. Cakupan outlet pemanggil berlaku di daftar dan tulis | Kode server | Spek `tenancy.md` |
| Izin | `purchasing.manage` untuk pemilik dan manajer (semua jalur modul) | `auth-and-roles.md` | Spek modul |
| Tanpa perangkat kasir | Tidak ada entitas di sinkron kasir; harga beli tidak dikirim ke perangkat | Kode server | Spek modul |
| Satuan dan pecahan | Jumlah barang jadi desimal teks tiga angka seperti stok inti; harga satuan rupiah bulat per satuan; total baris dibulatkan setengah naik | Kode server (`purchasing/qty.go`) | Spek modul |

### Broadcast WhatsApp (MOD-10, `crm.broadcast`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Kalimat persetujuan bawaan | Hanya penanda tempat ("Saya bersedia menerima pesan promo dari {usaha} lewat WhatsApp dan boleh berhenti kapan saja."), `is_default: true` sampai pemilik menyimpan; admin menampilkan catatan agar ditinjau penasihat hukum. Bukan teks hukum | Admin > Broadcast > Pengaturan | Spek `crm-broadcast.md` |
| Baris kaki pesan | Wajib memuat `{tautan_berhenti}`; ditambahkan otomatis di akhir setiap pesan, tidak bisa dihilangkan | Admin > Broadcast > Pengaturan | Spek `crm-broadcast.md` |
| Tanpa persetujuan, tanpa pesan | Penerima, tautan `wa.me`, dan kiriman hanya untuk pelanggan `opted_in`; dicek saat penerima dibuat, saat tautan dibuat, dan saat kirim. Berhenti menghentikan semua penerima `pending` seketika | Kode | Spek `crm-broadcast.md` |
| Bukti persetujuan | Baris keadaan + riwayat hanya-bertambah (sumber, waktu, pencatat, salinan kalimat saat setuju) | Migrasi 0038 | Spek `crm-broadcast.md` |
| Tautan pelanggan | Token bertanda tangan `<id kunci>.<usaha>.<pelanggan>.<HMAC>` dengan rahasia khusus `BROADCAST_TOKEN_SECRET` (bukan `SESSION_SECRET`), tanpa penyimpanan dan tanpa kedaluwarsa; perubahan hanya lewat POST. Rotasi lewat `BROADCAST_TOKEN_KEY_ID` + `BROADCAST_TOKEN_OLD_KEYS`; kunci lama hanya untuk berhenti | Kode (`broadcast/token.go`), env | Spek `crm-broadcast.md`; perbaikan M4 tinjauan gelombang 8 |
| Persetujuan terikat nomor | `phone_digits` disimpan saat setuju; nomor berubah = perlu setuju lagi; staf tidak bisa membalik penolakan pelanggan sendiri; tautan setuju disembunyikan dari peran tanpa `broadcast.manage` | Migrasi 0038, kode | Perbaikan M2, m1, m2 tinjauan gelombang 8 |
| STOP lewat webhook | Dikaitkan ke pesan yang dibalas (`provider_ref`), bukan ke nomor HP; format tanda tangan tiruan buatan kami | Kode | Spek `crm-broadcast.md` |
| Penyedia nyata | Tidak ada; butuh kontrak BSP dan templat yang disetujui. Hanya penyedia tiruan (`BROADCAST_PROVIDER=mock`) dan mode manual `wa.me` (Q4). Tanpa harga, tarif, atau batas laju resmi | Env | Spek `crm-broadcast.md` |
| Batas laju kirim | 20 pesan per kampanye tiap putaran pekerja (10 detik); angka buatan sendiri, bukan batas penyedia | Kode (`SendPerRun`) | Spek `crm-broadcast.md` |
| Batas penerima | 5.000 per kampanye; segmen lebih besar ditolak (422) | Kode | Spek `crm-broadcast.md` |
| Segmen v1 | Kunjungan terakhir (dalam atau belum dalam N hari), belanja total minimal (bersih refund), punya kasbon. Tingkat loyalti ditunda: modul tidak boleh membaca modul lain dan loyalti belum punya API publik untuk itu | Kode | Spek `crm-broadcast.md` |
| Jadwal | Hanya mode tiruan; segmen dievaluasi saat jatuh waktu, bukan saat dijadwalkan | Kode | Spek `crm-broadcast.md` |
| Izin | `broadcast.manage` (pemilik, manajer), `broadcast.consent` (semua peran) | `auth-and-roles.md` | Spek `crm-broadcast.md` |
| Kasir belum mencatat persetujuan | Izin dan API siap; layar kasir menyusul. Sekarang dicatat di admin (rincian pelanggan) atau lewat tautan | Spek | Spek `crm-broadcast.md` |

## Risiko & blocker

- Tanpa perangkat fisik, C12 diganti riset + mock (#15); uji perangkat nyata (US-160) di luar tahap ini.
- Ketahanan IndexedDB saat browser mati paksa tidak terjamin (C13, ADR-0020). Mitigasi wajib di #23; jalur aman penuh adalah Capacitor + SQLite, menunggu konfirmasi user.
- Keputusan pendiri belum diambil (`docs/delivery/open-questions.md`); dipakai asumsi di atas.
- Runner CI ditunda (Keith, 2026-12-08: runner standar butuh socket Docker host Dokploy; runner terisolasi menyusul). Sampai ada, hasil `bun run check` lokal wajib di setiap PR dan Fajar menolak PR tanpa hasil itu.
- Toolchain: Bun, Go, dan Postgres dipasang user-level di workspace masing-masing (disetujui Keith): tanpa sudo, tanpa layanan sistem, port hanya localhost, tidak ada yang di luar workspace.

## Log progres (Arka)

- 2026-12-08: Impor awal dari `pos-platform.zip` milik user. Repo dibuat, scope Sprint 0 diminta ke Nadia, riset edmi-ui ke Raka, rencana CI ke Bima.
- 2026-12-08: GO dari user. Rencana 43 issue di POS Board: M1 Fondasi #5–#17, M2 Inti #18–#27, M3 MVP #28–#47. Perintah tugas M1 dibagikan di Lunar Axel HQ.
- 2026-12-08: Laporan C13 + ADR-0020 (#17); ADR gaya (#14, PR #65); celah spek #62 (PR #64).

### Akuntansi (MOD-09, `finance.accounting`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Akun pajak generik | Satu akun kewajiban bernama "Pajak keluaran / pajak terutang" menampung `tax_total`. Perlakuan pajak menurut hukum (jenis pajak, dasar pengenaan, pelaporan) **tidak** ditegaskan dari ingatan; perlu dikonfirmasi konsultan pajak pengguna (aturan keras 8) | Bagan akun (pemilik boleh mengganti nama) | Perintah tugas MOD-09 |
| Biaya layanan | Dicatat sebagai kewajiban "Biaya layanan terutang", bukan pendapatan, karena pembagiannya ke staf belum diatur di spek mana pun | Bagan akun | Asumsi tim |
| Mulai dari tanggal modul dinyalakan | Jurnal hanya dibuat untuk kejadian sejak `business_modules.enabled_at` pertama (disimpan di `accounting_settings.start_at`). Tombol "Susulkan" menjurnal yang belum ada sejak tanggal itu, tidak lebih awal. Riwayat sebelumnya dimasukkan pemilik lewat jurnal manual (saldo awal) | Admin > Akuntansi > Daftar akun | Keputusan tugas MOD-09 |
| Sumber jurnal | Jurnal dibaca dari baris tersimpan (pesanan, refund, kas, kasbon), bukan dari isi kejadian, jadi kejadian dan "Susulkan" menghasilkan entri yang sama | Kode server | Spek `finance-accounting.md` |
| HPP | Memakai `cost_snapshot` baris pesanan (server saja, tidak ke perangkat); baris tanpa harga pokok tidak dijurnal HPP | Kode server | Spek `finance-accounting.md` |
| Pemetaan metode bayar | tunai ke Kas; QRIS dan manual (kartu, transfer) ke Bank; kasbon ke Piutang | Kode server | Asumsi tim |
| Kas masuk dan keluar | `pay_in` kategori receh: Bank lawan Kas; lainnya: Modal pemilik. `pay_out` kategori setoran atau receh: Bank; lainnya: Beban operasional | Kode server | Asumsi tim |
| Refund | Retur penjualan memakai nilai baris (tanpa pajak bila harga sudah termasuk pajak). Barang kembali ke stok: Persediaan bertambah; tidak kembali: "Beban barang retur tidak kembali ke stok" | Kode server | Asumsi tim |
| Pembulatan | Selisih pembulatan dan selisih nominal pembayaran masuk "Pembulatan dan selisih pembayaran" supaya setiap entri seimbang | Kode server | Asumsi tim |
| Pembelian | `purchase.received` dan `supplier_payment.created` dijurnal bila modul pembelian aktif (Persediaan lawan Hutang supplier; Hutang lawan Kas atau Bank). Nama dan isi kejadian mengikuti `events.md` | Kode server | Spek `modules/inventory-purchasing.md` |
| Izin | `accounting.view` untuk pemilik dan manajer; `accounting.manage` (ubah akun, jurnal manual, balik, susulkan) hanya pemilik | `auth-and-roles.md` | Asumsi tim |
| Cakupan outlet | Laporan dan jurnal modul ini hanya untuk pemanggil dengan cakupan semua outlet | Kode server | Asumsi tim |
| Neraca sederhana | Laba berjalan menjadi penyeimbang ("laba tahun berjalan"); tidak ada penutupan buku atau periode terkunci | Kode server | Asumsi tim |
| Kunci API: bentuk dan penyimpanan | `pak_` + 256 bit acak; hanya hash SHA-256 dan awalan 12 karakter disimpan; tampil sekali | Kode server | Asumsi tim (mengikuti token perangkat) |
| Scope API publik v1 | Hanya baca: `catalog.read`, `orders.read`, `customers.read`, `stock.read`, `reports.read`. Tanpa scope tulis dan tanpa harga pokok atau laba | `docs/specs/public-api.md` | Asumsi tim (v1 sederhana, baca saja) |
| Izin integrasi | `integration.manage` hanya pemilik; membuat kunci dan endpoint meminta kata sandi baru | `docs/architecture/auth-and-roles.md` | Asumsi tim |
| Batas laju kunci | 120 permintaan per menit per kunci (10 sampai 1.200 bisa diatur), di memori per instance | Pemilik saat membuat kunci | Asumsi tim |
| Maksimal kunci dan endpoint | 20 kunci aktif dan 10 endpoint webhook per usaha | Kode server | Asumsi tim |
| Tanda tangan webhook | HMAC-SHA256 atas `timestamp.badan`, jendela anti-ulang 5 menit; format buatan kami, bukan standar penyedia mana pun | `docs/integrations/public-api.md` | Asumsi tim |
| Percobaan ulang webhook | Jeda 30 detik berlipat dua, mati pada percobaan ke-8; nonaktif otomatis setelah 20 kegagalan berturut-turut; batas waktu 10 detik, jawaban dibaca paling banyak 64 KB | Kode server | Asumsi tim |
| Rahasia webhook | Disimpan terenkripsi AES-256-GCM dengan kunci turunan `WEBHOOK_SECRET` (terpisah dari `SESSION_SECRET`), id kunci ikut tersimpan; rotasi lewat `WEBHOOK_SECRET_KEY_ID` + `WEBHOOK_SECRET_OLD_KEYS`; dev punya bawaan, di luar dev tanpa `WEBHOOK_SECRET` webhook tidak bisa dibuat | Kode server, env | Asumsi tim; perbaikan m5 tinjauan gelombang 9 |
| Kejadian webhook v1 | `order.paid`, `order.voided`, `refund.created`, `stock.low`, `receivable.created`, `shift.closed`; customer.created belum ada | `docs/specs/public-api.md` | Asumsi tim (hanya kejadian yang sudah diterbitkan inti) |
| http ke localhost | Webhook `http://` hanya ke localhost dan hanya saat `APP_ENV=dev` | Kode server | Perintah tugas |

### Gateway kedua dan rekonsiliasi (PKG-03)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Penyedia kedua | Hanya tiruan `mock2` (header, rahasia, dan bentuk notifikasi sendiri) untuk membuktikan abstraksi; tidak ada detail penyedia nyata (aturan keras 8) | `PAYMENT_MOCK2_ENABLED`, `PAYMENT_MOCK2_WEBHOOK_SECRET` | Perintah tugas PKG-03 |
| Rute | Per usaha dan metode QRIS (satu utama, satu cadangan). Rute per outlet belum dibuat meski kolom `outlet_id` ada | Admin > Rekonsiliasi > Rute penyedia | Asumsi tim (sederhana dulu) |
| Cadangan | Bawaan `failure`: hasil tidak pasti (batas waktu) tidak pernah memicu cadangan. `failure_or_timeout` hanya bila tagihan pertama bisa dibatalkan dengan pasti. Risiko dan aturan di `docs/architecture/payments.md` bagian 6 | Rute penyedia | Asumsi tim |
| Biaya penyedia | Hanya dari data penyedia (berkas atau API); server tidak menghitung biaya. Mock membawa `fee` dari simulator, kosong = 0 | Data penyedia | Aturan keras 8 |
| Tanggal cair mock | `mock` H+1, `mock2` H+2 menurut Asia/Jakarta; aturan tiruan, bukan ketentuan penyedia nyata | Kode adaptor mock | Asumsi tim |
| Cakupan impor | Rentang `paid_at` terkecil sampai terbesar di berkas (atau rentang yang diminta pada tarik API); transaksi POS di dalamnya tanpa baris pencairan = `missing_in_provider`, di luarnya = `unsettled` | Kode server | Asumsi tim |
| Izin | Baca rekonsiliasi dengan `report.view` (cakupan semua outlet); rute, impor, catatan dengan `settings.manage`. Tidak ada izin baru | `auth-and-roles.md` | Asumsi tim |
| Gerbang paket | Tumbuh, tetapi billing belum punya pemeriksaan fitur, jadi tidak digerbang (`BILLING_ENFORCE` mati bawaan) | Billing | Perintah tugas PKG-03 |

### Marketplace (MOD-11, `sales.marketplace`)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Penyedia nyata | Tidak ada; butuh kontrak mitra. Hanya penyedia tiruan (`MARKETPLACE_PROVIDER=mock`, rahasia `MARKETPLACE_MOCK_WEBHOOK_SECRET`) yang menolak produksi. Tanpa API, tarif, atau batas laju marketplace nyata | Env | Spek `sales-marketplace.md` |
| Stok yang didorong | Lantai stok di tangan outlet toko dikurangi stok cadangan pemilik, minimum 0; stok minus didorong 0 | Kode | Spek `sales-marketplace.md` |
| Waktu antrean | Debounce 5 detik, batas tunggu 60 detik, ulang 30 detik berlipat dua sampai 15 menit, menyerah setelah 8 kali, kunci kerja 60 detik, pekerja tiap 5 detik; angka buatan sendiri, bukan batas marketplace | Kode (`marketplace/service.go`) | Asumsi tim |
| Perkiraan biaya | Persentase per toko diisi pemilik (bawaan 0), disalin ke tiap pesanan, hanya untuk laporan; dibulatkan setengah naik per pesanan | Admin > Marketplace | Aturan keras 8 |
| Pesanan bukan pesanan POS | Pesanan marketplace tinggal di tabel modul dan menulis gerakan stok `marketplace_sale` (batal: `marketplace_return`); tanpa pembayaran, kas, pajak, atau struk | Kode | Spek `sales-marketplace.md` |
| Stok minus | Pesanan marketplace tidak pernah ditolak karena stok kurang (seperti penjualan kasir) | Kode | Spek `docs/specs/stock.md` |
| Kepemilikan toko | `shop_ref` hanya klaim; bukti `connect_code` turunan HMAC dengan rahasia webhook per (toko, referensi) | Kode | Pola `sales-online-orders.md` |
| Pemetaan | Manual atau SKU sama persis (tanpa beda huruf besar kecil), satu varian satu listing per toko | Kode | Perintah tugas MOD-11 |
| Izin | `marketplace.manage` (pemilik, manajer); laporan `report.view` | `auth-and-roles.md` | Asumsi tim |


### Peran perangkat (PKG-02: kios, layar pelanggan, layar antrean)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Transportasi layar pelanggan | Relai server lewat SSE yang ada (`display.state`, tidak disimpan), bukan BroadcastChannel: layar pelanggan biasanya tablet kedua, dan hanya relai yang sama untuk LAN dan cloud. Offline, layar kembali ke sambutan; penjualan tidak terganggu | `docs/specs/device-roles.md` | Asumsi tim |
| Pasangan layar-kasir | Satu layar mengikuti kasir yang terakhir menerbitkan di outletnya (bukan pasangan tetap) | `docs/specs/device-roles.md` | Asumsi tim |
| Batas isi layar pelanggan | 6.000 byte, 15 baris, kode QR 1.500 karakter, "Terima kasih" 8 detik | Kode server dan layar | Asumsi tim |
| Jendela antrean | Pesanan `open` atau `paid` dibuat dalam 4 jam terakhir, paling banyak 200; tanpa tiket dapur dan tanpa panggilan, status "sedang disiapkan" | Kode server | Asumsi tim |
| Izin panggilan antrean | `queue.call` untuk semua peran kasir | `docs/architecture/auth-and-roles.md` | Asumsi tim |
| Kios tanpa pembayaran | Pesanan kios masuk kotak masuk Pesan lewat QR (modul `fnb.qr_order` harus menyala) dan dibayar di kasir; QRIS di kios menyusul | `docs/specs/device-roles.md` | Asumsi tim |
| Batas pesanan kios | 20 pesanan menunggu per kios; batas baris dan porsi sama dengan pesanan QR; kios kembali ke sambutan setelah 20 detik tanpa sentuhan | Kode server dan kios | Asumsi tim |
| Peran tidak dihitung ke batas paket | Hanya perangkat `cashier` yang dihitung ke batas perangkat per outlet dan mendapat laci kas | `docs/specs/billing.md` | Asumsi tim |
| PIN keluar kios | Kios tidak menerima baris staf; PIN keluarnya 6 angka sendiri, dipilih pemilik saat membuat kode pasang, hash argon2id dikirim sekali ke tablet itu dan dicek lokal dengan batas salah 5 kali / 5 menit | `docs/specs/device-roles.md` | Perbaikan tinjauan PKG-02 (P1) |
| Batas perangkat non-kasir | 10 per peran per outlet (`DEVICE_ROLE_LIMIT`) | `docs/specs/device-roles.md` | Perbaikan tinjauan PKG-02 (p8) |
| Batas laju kios dan layar | Kios 5 pesanan per menit; publish layar 1 per 100 ms per perangkat; hello 1 per 10 detik per outlet (per instans API) | `docs/specs/device-roles.md` | Perbaikan tinjauan PKG-02 (p1, p2) |
| Tombol keluar kios | Tombol "Petugas" kecil di pojok; PIN keluar milik kios | `docs/specs/device-roles.md` | Asumsi tim |
| Jenis pesanan kios di kasir | Pesanan kios yang diterima menjadi tagihan terbuka bertipe "bawa pulang" tanpa meja | `docs/specs/device-roles.md` | Asumsi tim |
| Panel Antrean kasir | Daftar dari penjualan lunas hari ini di tablet itu sendiri (riwayat lokal); posisi di layar dibaca dari `GET /v1/queue` dan boleh kosong saat offline | `docs/specs/device-roles.md` | Asumsi tim |
| Nomor kios | Label `K3-005`: kode perangkat dan hitungan pesanan terkirim hari itu di perangkat | Kode kios | Asumsi tim |
| Prioritas harga tipe pelanggan | Harga tipe menang bila ada, lalu harga outlet (PKG-01), lalu harga varian; berlaku untuk satuan dasar saja | `docs/specs/modules/retail-price-types.md` | Putusan rencana PAR-07 |

### Paritas Kasir Pintar di staging (PAR-01 sampai PAR-23, atur cepat CORE-37)

| Asumsi | Nilai | Tempat diatur | Asal |
|---|---|---|---|
| Kuota penyimpanan foto dan logo | 500 MB per usaha, 2 MB per berkas; WebP ditolak sampai ada dependensi baru | `business_settings.storage_quota_bytes`, `STORAGE_MAX_BYTES` | Q20, `docs/specs/platform.md` |
| Prioritas harga tipe pelanggan | Harga tipe, lalu harga outlet, lalu harga varian; satuan dasar saja | `docs/specs/modules/retail-price-types.md` | Putusan rencana PAR-07 |
| Retensi data pembeli toko online | Nama, telepon, alamat, kota dikosongkan 90 hari setelah pesanan berakhir; pesanan tetap ada | Kode server (`storefront.anonymize`) | `docs/specs/modules/sales-storefront.md` |
| Radius absensi | 100 m bawaan (20 sampai 300), hanya di outlet yang punya koordinat | Pengaturan absensi | `docs/specs/modules/staff-attendance.md` |
| Masa aktif QR meja | Bawaan tanpa batas; pilihan 3, 6, 12, 24 jam; bayar nanti atau sekarang | Admin, Pesan QR | `docs/specs/modules/fnb-qr-order.md` |
| Penyedia di staging | Kurir, QRIS, marketplace, Jurnal.id, pembaca faktur semuanya tiruan dan ditandai **Mode uji**; penyedia nyata menunggu keputusan (Q24, Q27) | Variabel lingkungan staging | `docs/plans/active/parity-kasirpintar.md` |
| Atur cepat toko | Hanya menyarankan, tidak pernah mematikan; 16 jenis toko usulan kita (bukan salinan pesaing); data awal hanya kategori; metode bayar hanya dinyalakan; kegagalan satu butir tidak menghentikan yang lain | Spec CORE-37 | Keputusan pendiri 10 Des 2026 |
| Manajer dan diskon siap pakai | Manajer (`discount.manage`) membuka tab Diskon di Pengaturan; tab lain tetap hanya pemilik (`settings.manage`) | Rute dan menu admin | PAR-02, tinjauan atur cepat |
