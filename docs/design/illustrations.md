# Ilustrasi

Daftar lengkap gambar yang dibutuhkan panduan "Atur cepat toko" (`docs/specs/onboarding-quick-setup.md`), halaman Modul, dan keadaan kosong, beserta perintah (prompt) pembuat gambar yang siap ditempel. Tujuannya satu keluarga gambar: ramah, datar, hangat, dan serasi dengan `DESIGN.md`.

Status: **usulan**. Gambar belum dibuat; sampai ada, aplikasi memakai ikon Phosphor (bagian 6). Ilustrasi belum diatur di `DESIGN.md`; bagian 3.16 di sana menunjuk ke berkas ini.

Ringkasan jumlah: **49 gambar** = 19 modul (18 modul terdaftar + 1 cadangan umum), 16 jenis toko, 9 langkah panduan, 5 keadaan kosong. Format 16:9 ada 28, format 1:1 ada 21.

## 1. Format dan penempatan

| Kode | Rasio | Master | Diekspor | Dipakai di |
|---|---|---|---|---|
| `H` | 16:9 | 1920 x 1080 PNG | WebP 1280 lebar dan 640 lebar | Kartu modul di panduan (tampil sekitar 480 px lebar), kepala langkah panduan |
| `H` dipotong tengah | 1:1 | dari master `H` | WebP 512 dan 256 | Gambar kecil modul di `/admin/modul`, ringkasan, dan daftar "Modul lain" (tampil 56 sampai 160 px) |
| `S` | 1:1 | 1024 x 1024 PNG | WebP 512 dan 256 | Kartu jenis toko (tampil 96 sampai 160 px), keadaan kosong, spanduk lanjutkan |

Aturan komposisi `H`: subjek utama berada di **kotak tengah 1:1 (tinggi 60 persen)** supaya potongan tengah 1:1 tetap lengkap; sisi kiri dan kanan hanya perpanjangan latar dan benda pendukung kecil. Dengan begitu satu gambar modul melayani kartu lebar dan gambar kecil; tidak perlu dua gambar per modul.

Berkas di `apps/web/src/lib/assets/illustrations/<jenis>/<kunci>.webp` (ukuran besar) dan `<kunci>-sm.webp` (ukuran kecil; lihat README di folder itu) dengan `<jenis>` = `modules`, `types`, `steps`, `empty`. Anggaran: `H` paling besar 70 KB, `S` paling besar 35 KB, seluruh set di bawah 2,5 MB. Gambar dimuat malas (`loading="lazy"`, `decoding="async"`), kecuali kartu pertama yang terlihat. Semua gambar dekoratif: `alt=""`, makna ada di teks. Panduan hanya ada di admin web, jadi gambar tidak masuk cache kasir offline.

## 2. Pembuka gaya bersama (tempel di awal setiap prompt)

Pakai tepat sama untuk semua gambar. Prompt akhir = **PEMBUKA** + **SUBJEK** (dari tabel) + **PENUTUP FORMAT** + **NEGATIF**.

**PEMBUKA**

```text
Flat vector illustration, friendly warm editorial style, for a point-of-sale app used by small businesses in Indonesia. Simple geometric shapes with soft rounded corners, no outlines, strictly flat solid colors: no gradients, no shadows, no textures, no 3D, no glossy highlights. Use only this palette: plain solid background #FFF4EC (very light peach); surfaces white #FFFFFF and warm off-white #F5F4F0; one accent family of brand orange #F2701E and deep orange #CE4508; details in warm charcoal #20201E and warm grey #6B6962; light sand #E4E2DA for soft shapes; tiny touches of leaf green #2F7D3F and calm blue #2F55C8 (at most 10 percent of the picture). One clear subject, centered, with generous empty space around it, nothing cropped at the edges. People are Indonesian and diverse: varied skin tones and ages, some women wearing a hijab and some not, simple friendly faces (dot eyes, small smile), no caricature. Recurring characters, keep them identical across images: Sari, a woman in a pale orange hijab and a dark brown apron; Budi, a man with short black hair, round glasses and a grey shirt; Dewi, a young woman with shoulder-length black hair and a green top; Pak Made, an older man with grey hair, a small moustache and a plain blue shirt. Screens, papers and signs show only abstract colored bars and blocks. Absolutely no text, letters, digits, words, price numbers, watermarks, real brand logos, trademarks or flags.
```

**PENUTUP FORMAT**

- `H`: `Wide 16:9 composition. Keep the main subject inside the central square area (about 60 percent of the image height) so it still reads when cropped to 1:1; extend the plain background to all edges.`
- `S`: `Square 1:1 composition. The subject fills about 70 percent of the frame, centered, with even margins.`

**NEGATIF** (bila alatnya punya kolom negative prompt; bila tidak, tambahkan sebagai kalimat "Avoid: ...")

```text
photorealistic, photo, 3D render, gradient, drop shadow, glossy, outline stroke, text, letters, numbers, signage words, watermark, logo, brand names, extra fingers, distorted hands, creepy faces, busy background, dark background
```

Tips supaya satu keluarga: (1) buat dulu empat jangkar gaya (`module-fnb-tables`, `type-warung-makan`, `step-welcome`, `module-generic`), pilih yang paling pas, lalu pakai sebagai gambar rujukan gaya (style reference) atau seed yang sama untuk sisanya; (2) pertahankan empat tokoh berulang di atas; (3) latar sengaja `#FFF4EC` (token `accent-soft`, `--brand-soft`) agar menyatu dengan kartu; transparansi tidak diperlukan, tetapi bila alatnya menghasilkan latar lain, ganti ke warna itu atau hapus latar lalu isi `#FFF4EC`; (4) jangan memakai warna jaket kurir yang menyerupai perusahaan antar mana pun, gunakan abu-abu kebiruan netral; (5) periksa lisensi pemakaian komersial alat pembuat gambar yang dipakai sebelum gambar masuk ke repo (belum diverifikasi di sini).

## 3. Modul (19 gambar, format `H`)

Kunci berkas: `modules/module-<kunci modul dengan titik menjadi strip>.webp`. Ikon cadangan diambil dari `apps/web/src/lib/platform/module-icons.ts` (`MODULE_ICONS`).

| Kunci | Dipakai di | Ikon cadangan | SUBJEK (tempel setelah PEMBUKA) |
|---|---|---|---|
| `module-fnb-tables` | Kartu "Toko Anda mau ada meja?", Modul | `Table` | A bird's-eye floor plan of a cozy eatery with five tables of different shapes (round and square) and chairs; two tables have plates and cups, three are empty; one small orange pin marks a table; Sari stands at the edge holding a tray. |
| `module-fnb-kitchen` | Kartu dapur | `CookingPot` | A kitchen pass counter: a wall-mounted screen showing three order tickets as colored cards (one highlighted orange), a service bell, and Budi in a chef hat plating a dish. |
| `module-fnb-qr-order` | Kartu Pesan QR | `QrCode` | Dewi at a cafe table pointing her phone at a small square stand showing an abstract black and white block pattern (not a real code); her phone shows a menu as colored bars; a plate of food on the table. |
| `module-fnb-recipes` | Kartu resep | `Carrot` | A wooden cutting board with tomato, chili, onion, carrot and a small rice sack, an open recipe notebook with abstract lines, and a small kitchen scale. |
| `module-inventory-purchasing` | Kartu pembelian | `ShoppingCart` | Pak Made handing a stack of cardboard boxes and a crate of vegetables to Sari at a shop counter, a clipboard with green check marks (no text), a small hand truck. |
| `module-finance-accounting` | Kartu akuntansi | `Books` | An open ledger book, a calculator, a pen, a stack of coins, and a simple rising bar chart and pie chart made of abstract shapes; calm and tidy. |
| `module-loyalty-promo` | Kartu loyalti | `Medal` | A loyalty stamp card filled with stars, a medal with a ribbon, a ticket-shaped coupon with abstract stripes (no digits), and Dewi smiling while receiving a small gift box. |
| `module-crm-broadcast` | Kartu broadcast | `Megaphone` | A smartphone with chat bubbles made of abstract bars (one green bubble) and a megaphone sending small envelopes and hearts toward three small customer avatars. |
| `module-sales-online-orders` | Kartu pesanan online | `Motorcycle` | A motorbike courier in a neutral blue-grey jacket and plain helmet (no brand colors) with an insulated delivery box, handing a paper food bag to Sari at a shop window; a small phone with a bell notification. |
| `module-sales-marketplace` | Kartu marketplace (tandai "Mode uji") | `Storefront` | A small shop front with an awning on the left connected by dashed lines to a smartphone and a laptop, each showing a grid of product tiles; two-way sync arrows; the phone has a dashed outline as if it were a preview. |
| `module-sales-storefront` | Kartu toko online | `ShoppingBag` | A laptop and a phone showing an online shop page of product tiles, a shopping bag, a small parcel box with a heart, and a chain-link symbol. |
| `module-staff-attendance` | Kartu absensi | `CalendarCheck` | A wall clock, a calendar with abstract check marks, a tablet with a row of four dots (a PIN pad), and Budi and Dewi smiling beside a green check circle. |
| `module-staff-commission` | Kartu komisi | `HandCoins` | Sari handing Dewi a small stack of coins and a bonus envelope, with an abstract percent-style symbol made of two circles and a slash shape (a symbol, not text). |
| `module-retail-price-types` | Kartu tipe harga | `Tag` | Three price tags of different colors hanging from one product on a shelf, and three customer avatars (a regular customer, a reseller carrying a box, a member with a star badge) each linked to a tag by a thin line. |
| `module-retail-units` | Kartu satuan | `Ruler` | One product shown three times in growing size from left to right: a single pack, a carton box, and a big sack, with small arrows between them and a balance scale. |
| `module-retail-imei` | Kartu IMEI | `Barcode` | A smartphone next to its box with a strip of abstract barcode stripes, a magnifying glass over a small serial plate, and a green verified check badge. |
| `module-retail-bundles` | Kartu paket | `Package` | Three different products (a bottle, a snack pack, a jar) tied together with an orange ribbon into one bundle with a single blank price tag shape. |
| `module-insights-daily-tally` | Kartu ringkasan harian | `ChartBar` | A phone showing a simple daily summary card: a sun rising over a small bar chart, and a torn calendar page beside it. |
| `module-generic` | Cadangan: modul tanpa gambar sendiri, modul masa depan, `example.note` | `PuzzlePiece` | A friendly puzzle piece clicking into a rounded square slot, with a few small sparkles. |

## 4. Jenis toko (16 gambar, format `S`)

Kunci berkas: `types/type-<kunci dengan garis bawah menjadi strip>.webp`. Dipakai di langkah 1 panduan (kartu jenis toko), ringkasan, dan spanduk. Ikon cadangan Phosphor: nama diperiksa pengembang terhadap `phosphor-svelte` terpasang (belum diverifikasi di sini); bila tidak ada, `PuzzlePiece`.

| Kunci | Ikon cadangan | SUBJEK |
|---|---|---|
| `type-warung-makan` | `BowlFood` | A small Indonesian warung stall with a front counter, a steaming rice pot, a glass display case of side dishes, two stools, and Sari behind the counter. |
| `type-kafe` | `Coffee` | A modern small cafe corner with an espresso machine, two cups, a hanging pendant lamp, a small plant, and Budi making coffee. |
| `type-restoran` | `ForkKnife` | A restaurant table set with plates and glasses under pendant lights, and Pak Made as a waiter carrying a dish under a cloche. |
| `type-jajanan` | `IceCream` | A street-food cart with an umbrella, a stack of snack boxes and cold drink cups, and Budi smiling behind it. |
| `type-kue-roti` | `Cake` | A bakery counter with a tray of bread loaves, a decorated round cake under a glass dome, a rolling pin, and Sari in a baker's hat. |
| `type-kelontong` | `Basket` | A neighborhood minimart shelf with colorful boxes and bottles, a shopping basket, a hand scanner, and Pak Made at the counter. |
| `type-grosir` | `Package` | A stack of sacks and cartons on pallets with a hand pallet truck and a clipboard, and Budi checking the goods. |
| `type-fashion` | `TShirt` | A clothing rack with shirts, a dress and a hijab in different colors, a folded pile of clothes, a mannequin, and a shopping bag. |
| `type-elektronik` | `DeviceMobile` | A neat table of smartphones, a laptop, earbuds and a charger, with Dewi holding a phone. |
| `type-kecantikan` | `Sparkle` | Skincare bottles, a lipstick, a small round mirror and a makeup brush on a pastel shelf with leaf accents, and Dewi holding a bottle. |
| `type-toko-online` | `ShoppingBag` | Dewi packing a parcel at a desk with a laptop and phone, a pile of taped boxes, and a small courier motorbike by the door. |
| `type-salon` | `Scissors` | A salon chair with a round mirror, scissors, comb and hair dryer, and Sari trimming a customer's hair. |
| `type-laundry` | `Drop` | A front-loading washing machine, a basket of folded clothes, clothes hanging on a line, and Budi folding a shirt. |
| `type-bengkel` | `Wrench` | A motorbike on a stand beside a toolbox, a wrench and an oil can, with Pak Made in coveralls tightening a bolt. |
| `type-jasa-lain` | `Briefcase` | A briefcase, a toolbox and a calendar, with two people shaking hands, to represent general services. |
| `type-lainnya` | `DotsThreeOutline` | A friendly small shop with a striped awning, a blank open-sign shape (no words), and a few mixed boxes. |

## 5. Langkah panduan dan keadaan kosong

### Langkah panduan (9 gambar, format `H`)

Kunci berkas: `steps/<kunci>.webp`. Dipakai sebagai kepala setiap langkah.

| Kunci | Dipakai di | Ikon cadangan | SUBJEK |
|---|---|---|---|
| `step-welcome` | Pembuka panduan dan layar sambutan setelah daftar | `Storefront` | Sari opening the glass door of her shop in the morning with the sun rising, a tablet on the counter, a welcoming mood. |
| `step-type` | Langkah 1, jenis toko | `Storefront` | Four small simple storefronts in a row on a street (a cafe, a minimart, a salon, a workshop), one highlighted with an orange outline. |
| `step-scale` | Langkah 2, skala | `UsersThree` | Growth in three steps from left to right: one person alone, a group of three people, and five people next to a second small storefront. |
| `step-selling` | Langkah 3, cara berjualan | `ShoppingBag` | A shop counter in the center with a dining table, a paper takeaway bag, a courier motorbike, and a laptop showing a shop page arranged around it. |
| `step-payments` | Langkah 4, pembayaran | `Wallet` | A cash box with plain banknote shapes (no digits), a payment card, a phone showing an abstract square code, a transfer arrow between two small buildings, and Dewi paying. |
| `step-staff` | Langkah 5, staf | `UsersThree` | A cashier tablet with a row of four PIN dots, avatars of Budi and Dewi, and a small key. |
| `step-modules` | Langkah 6, pengantar kartu modul | `PuzzlePiece` | A shelf of colorful rounded building blocks and puzzle pieces, with one piece being placed by a hand. |
| `step-summary` | Langkah 7, ringkasan | `ClipboardText` | A tidy clipboard with five checked boxes shown as abstract lines, a green check circle, and a small paper plane. |
| `step-done` | Layar Selesai | `CheckCircle` | Sari and Budi cheering in front of a decorated shop with confetti, an open-sign shape (no words), and a tablet showing a green check. |

### Keadaan kosong dan penunjang (5 gambar, format `S`)

Kunci berkas: `empty/<kunci>.webp`.

| Kunci | Dipakai di | Ikon cadangan | SUBJEK |
|---|---|---|---|
| `empty-products` | Katalog kosong ("Tambah produk pertama") | `Package` | An empty product shelf with one open cardboard box and a plus-shaped sticker. |
| `empty-tables` | Denah meja kosong | `Table` | An empty floor plan with dotted outlines where tables could go, and one chair waiting. |
| `empty-modules` | Halaman Modul saat belum ada modul menyala | `PuzzlePiece` | An open toolbox with a few empty slots and one puzzle piece resting on the lid. |
| `device-pair` | Layar "Pasang tablet kasir" di langkah selesai | `DeviceTablet` | A tablet and a phone linked by a chain-link symbol, with a small green check badge. |
| `setup-resume` | Spanduk "Selesaikan pengaturan toko" di beranda | `ClipboardText` | A half-checked clipboard with a bookmark ribbon and a small arrow pointing forward. |

## 6. Cadangan sampai gambar ada

Komponen `SetupArt` (`apps/web/src/lib/onboarding/setup/art.svelte`, dibangun di tugas ONB-4) menerima `art` (kunci di atas), `shape` (`h` atau `s`), dan `fallbackIcon`.

1. Mencari berkas lewat `import.meta.glob("./illustrations/**/*.webp")` pada saat build. Ada: `<img>` dengan `srcset` (dua lebar), `alt=""`, rasio tetap lewat `aspect-ratio`.
2. Tidak ada: kotak berlatar `bg-brand-soft` dengan ikon Phosphor `text-brand-text` di tengah (ukuran 48 px untuk `h`, 40 px untuk `s`; 24 px bila tampil sebagai gambar kecil), memakai `aspect-ratio` yang sama supaya tata letak tidak bergeser saat gambar datang.
3. Ikon modul memakai `moduleIconName(key)` yang sudah ada; ikon jenis toko dan langkah dari kolom "Ikon cadangan" di atas (pemetaan disimpan di `apps/web/src/lib/onboarding/setup/art-keys.ts`). Kunci yang tidak dikenal memakai `PuzzlePiece`.
4. Tes `art-keys.test.ts` memastikan setiap kunci di berkas ini ada di `art-keys.ts` dan sebaliknya, setiap modul terdaftar punya gambar atau memakai `module-generic`, dan ukuran berkas gambar memenuhi anggaran di bagian 1.
5. Memasukkan gambar tidak butuh perubahan kode: simpan berkas dengan nama kunci di folder yang benar.

## 7. Urutan pengerjaan yang disarankan

1. Empat jangkar gaya: `module-fnb-tables`, `type-warung-makan`, `step-welcome`, `module-generic`. Tinjau bersama sebelum lanjut.
2. Modul yang paling sering tampil: `module-fnb-tables`, `module-fnb-kitchen`, `module-fnb-qr-order`, `module-loyalty-promo`, `module-sales-online-orders`, `module-retail-units`, `module-retail-imei`.
3. Enam belas jenis toko, lalu langkah panduan, lalu sisanya.
4. Setiap gambar baru: ekspor, taruh di folder, jalankan tes `art-keys` dan lihat tangkapan layar di ukuran tampil sebenarnya (56 px, 160 px, 480 px).
