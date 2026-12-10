# Spec modul: Broadcast WhatsApp (`crm.broadcast`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/broadcast` (API publik di `broadcast/api`, antarmuka penyedia di `broadcast/provider`); admin `apps/web/src/lib/broadcast` |
| Fitur | MOD-10 (`docs/product/feature-catalog.md` bagian 2) |
| Kunci modul | `crm.broadcast` |
| Migrasi | `db/migrations/0038_broadcast.sql` |
| Rujukan | `docs/architecture/module-system.md`, `docs/specs/customers.md`, `docs/specs/receipts.md` (tautan `wa.me`, Q4), `docs/delivery/open-questions.md` (Q4), `docs/architecture/payments.md` (pola penyedia tiruan) |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Pemilik mengirim promo ke pelanggan yang **sudah setuju** menerimanya, ke segmen sederhana (misalnya "yang belum datang 30 hari"), semudah Qasir atau Kasir Pintar: pilih siapa, tulis pesan, kirim. Tanpa kontrak WhatsApp Business API (butuh penyedia resmi dan templat yang disetujui, belum ada), modul bekerja dengan dua cara: **manual** (tautan `wa.me` per penerima, dikirim pemilik satu per satu, tanpa biaya, sesuai Q4) dan **tiruan** (penyedia simulasi untuk mencoba alur dan menguji).

## Prinsip

1. **Tanpa persetujuan, tanpa pesan.** Tidak ada pesan, tautan `wa.me`, atau baris penerima yang dibuat untuk pelanggan yang belum `opted_in`. Pemeriksaan dilakukan tiga kali: saat segmen diubah menjadi penerima, saat pesan dikirim (atau tautan dibuat), dan saat kiriman tertunda diambil pekerja.
2. **Berhenti berlaku seketika.** Begitu pelanggan berhenti, semua penerima `pending` miliknya di semua kampanye menjadi `skipped` (`opted_out`) dalam transaksi yang sama.
3. **Tidak ada teks hukum dari ingatan.** Kalimat persetujuan yang ditampilkan ke pelanggan diisi pemilik. Bawaannya hanya kalimat netral penanda tempat dan ditandai belum ditinjau (lihat asumsi di `docs/PROJECT.md`).
4. **Tanpa tarif atau rincian penyedia dari ingatan.** Tidak ada harga pesan, batas laju resmi, atau format API WhatsApp. Format tanda tangan tiruan buatan kami, bukan milik penyedia mana pun.
5. **Mati secara bawaan, nol langkah tambahan.** Selama modul mati tidak ada menu dan semua API menjawab 409 `module_not_active`. Data tidak dihapus saat modul dimatikan.
6. **Tanpa pengaturan wajib.** Pesan bisa dikirim tanpa menyentuh Pengaturan; hanya kalimat persetujuan yang perlu ditinjau pemilik sebelum dipakai meminta persetujuan.

## Persetujuan (consent)

Satu baris `broadcast_consents` per pelanggan (keadaan sekarang) dan satu baris `broadcast_consent_events` per perubahan (riwayat hanya bertambah, aturan keras 3).

| Kolom | Arti |
|---|---|
| `status` | `opted_in` atau `opted_out`. Tidak ada baris = belum pernah ditanya = tidak boleh dikirimi. |
| `source` | `staff` (staf mencatat atas persetujuan lisan atau tertulis pelanggan di kasir atau admin), `link` (pelanggan menekan tautan persetujuan), `stop_reply` (balasan STOP lewat webhook penyedia), `unsubscribe_link` (tautan berhenti di pesan), `owner` (pemilik mencatat berhenti karena permintaan di luar aplikasi). |
| `consented_at`, `opted_out_at` | Waktu persetujuan terakhir dan waktu berhenti terakhir. |
| `wording_snapshot` | Salinan kalimat persetujuan yang berlaku saat `opted_in` (bukti apa yang disetujui). |
| `recorded_by` | Anggota staf yang mencatat (kosong bila dari pelanggan sendiri). |

Aturan:

1. `opt_in` hanya lewat `POST /v1/broadcast/customers/{id}/consent` (izin `broadcast.consent`, `source` selalu `staff`, server yang menetapkan) atau lewat tautan persetujuan pelanggan. Pelanggan tanpa nomor HP tidak bisa `opted_in` (422 `broadcast_customer_phone_missing`), karena tidak ada yang bisa dikirimi; pelanggan yang diarsipkan tidak bisa `opted_in` (404).
   **Persetujuan terikat pada nomor.** `broadcast_consents.phone_digits` menyimpan nomor ternormalisasi (`broadcast_wa_phone`, aturan `wa.me`) saat `opt_in`. `opted_in` hanya berlaku selama nomor pelanggan sekarang sama; nomor diganti (salah ketik diperbaiki, nomor dipindah ke orang lain) berarti belum setuju sampai pelanggan setuju lagi. Segmen, pratinjau, ringkasan, pekerja, daftar penerima dan tautan `wa.me` memakai aturan yang sama; penerima `pending` yang persetujuannya gugur dilewati (`no_consent`). Nomor yang sama dengan format lain (spasi, tanda hubung, `+62`) tetap sama.
2. `opt_out` selalu diterima, dari staf, tautan berhenti, atau balasan STOP, juga untuk pelanggan yang diarsipkan atau yang belum pernah ditanya, dan berlaku seketika (prinsip 2). `opted_out` yang diulang tidak menulis riwayat baru, kecuali STOP atau tautan berhenti dari pelanggan yang menggantikan penolakan yang dicatat staf (sumbernya jadi milik pelanggan).
3. Berhenti tidak pernah dibalik otomatis: tidak ada pesan, webhook, atau pekerja yang bisa mengubah `opted_out` menjadi `opted_in`. Kembali ke `opted_in` hanya dengan tindakan eksplisit baru (staf mencatatnya, atau pelanggan membuka tautan persetujuan dan menekan "Saya setuju"). **Staf tidak bisa membalik penolakan yang dibuat pelanggan sendiri** (sumber `stop_reply` atau `unsubscribe_link`): 409 `broadcast_customer_opted_out`; hanya tautan pelanggan yang bisa. Penolakan yang dicatat staf (`owner`/`staff`) boleh dibalik staf.
4. **Tautan pelanggan.** `<WEB>/promo/<token>` (halaman publik tanpa masuk). Token = `<id kunci>.<id usaha>.<id pelanggan>.<HMAC-SHA256 hex>` dengan kunci turunan rahasia khusus modul `BROADCAST_TOKEN_SECRET` (label `broadcast-consent-link`), bukan `SESSION_SECRET`: memutar rahasia sesi tidak menyentuh tautan. `BROADCAST_TOKEN_KEY_ID` (bawaan `k1`) menamai kunci di dalam tautan. Rotasi: isi rahasia dan id baru, daftarkan pasangan lama di `BROADCAST_TOKEN_OLD_KEYS="id:rahasia,id:rahasia"`; tautan kunci lama tetap bisa dipakai untuk berhenti dan melihat halaman, tidak pernah untuk setuju (404 "tautan tidak berlaku"), dan menghapus pasangan itu mencabut semua tautannya. Tanpa penyimpanan, tanpa kedaluwarsa, tidak bisa ditebak. Tanpa rahasia (dan tanpa pengaturan broadcast lain) di luar dev, modul menjawab 409 `broadcast_not_configured`. Halaman menampilkan nama usaha, kalimat persetujuan, status sekarang, dan satu tombol ("Saya setuju" bila belum `opted_in`, "Berhenti menerima promo" bila sudah). Perubahan terjadi hanya lewat `POST` (bukan `GET`) supaya pemindai tautan tidak ikut menyetujui atau berhenti. Usaha diambil dari token yang ditandatangani, bukan dari isi permintaan. Dibatasi laju per alamat; token rusak dijawab 404 tanpa membedakan sebabnya.
5. **STOP lewat webhook.** Penyedia mengirim peristiwa `stop` untuk pesan yang dibalas (rujukan pesan `provider_ref`); usaha dan pelanggan ditemukan dari penerima itu, tidak pernah dari nomor atau id usaha di isi.

Kalimat persetujuan (`broadcast_settings.consent_wording`) dan baris kaki pesan (`footer`) bisa diubah pemilik; placeholder: `{usaha}` dan `{tautan_berhenti}`. Bawaan kalimat persetujuan: "Saya bersedia menerima pesan promo dari {usaha} lewat WhatsApp dan boleh berhenti kapan saja." Bawaan kaki: "Berhenti menerima promo: {tautan_berhenti}". Keduanya **penanda tempat, belum ditinjau** (`is_default: true` sampai pemilik menyimpan); admin menampilkan catatan agar teks ditinjau penasihat hukum sebelum dipakai.

## Segmen

Filter sederhana yang digabung dengan DAN, selalu ditambah syarat bawaan: pelanggan tidak diarsipkan, `opted_in`, dan punya nomor HP yang bisa dipakai `wa.me` (9 sampai 15 angka setelah dinormalkan).

| Filter | Arti |
|---|---|
| `visited_within_days` | Punya pesanan lunas yang ditutup dalam N hari terakhir (1 sampai 3650). |
| `not_visited_within_days` | Tidak punya pesanan lunas dalam N hari terakhir (termasuk yang belum pernah beli). |
| `min_spend` | Jumlah `orders.total` pesanan lunas (status `paid`, `partially_refunded`, `refunded`; dikurangi `refunded_total`) sama atau di atas X rupiah (bilangan bulat). |
| `has_kasbon` | Punya kasbon yang masih `open`. |

`visited_within_days` dan `not_visited_within_days` tidak boleh bersamaan (422 `broadcast_invalid`). Tingkat loyalti (`loyalty.promo`) **tidak** ada di v1: modul tidak boleh membaca modul lain selain lewat API inti dan loyalti belum menyediakan API publik untuk itu (asumsi).

`POST /v1/broadcast/segments/preview` menjawab `eligible` (cocok dan boleh dikirimi) dan `matching` (cocok filter, termasuk yang belum setuju), supaya pemilik melihat berapa yang tidak terjangkau karena belum setuju. Pratinjau tidak membuat apa pun.

## Kampanye

| Kolom | Arti |
|---|---|
| `id` | UUIDv7 dari klien. |
| `name` | 1 sampai 80 karakter. |
| `body` | Teks pesan 1 sampai 1000 karakter. Placeholder: `{nama}` (nama pelanggan, tanpa nomor), `{usaha}`. Baris kaki (opt-out) selalu ditambahkan pada pesan akhir dan tidak bisa dihilangkan. |
| `segment` | JSON filter di atas, disimpan apa adanya. |
| `mode` | `manual` (tautan `wa.me`) atau `mock` (penyedia tiruan; hanya bila `BROADCAST_PROVIDER=mock`, kalau tidak 409 `broadcast_provider_off`). |
| `status` | `draft` > `scheduled` > `sending` > `done`; `cancelled` dari `draft`, `scheduled`, atau `sending` (sisa `pending` menjadi `skipped` `cancelled`). |
| `scheduled_at` | Opsional, hanya untuk mode `mock` (mode manual dikirim sendiri oleh pemilik, 422 `broadcast_invalid`), harus di masa depan saat dibuat. |

Alur:

1. `POST /v1/broadcast/campaigns` membuat `draft`.
2. `POST /v1/broadcast/campaigns/{id}/send`: tanpa jadwal, **menyiapkan penerima** sekarang (segmen dievaluasi saat ini, hanya `opted_in`) dan status `sending`; dengan `scheduled_at`, status `scheduled` dan penerima disiapkan oleh pekerja pada waktunya (segmen dievaluasi saat itu, bukan saat dijadwalkan, supaya yang berhenti di antaranya tidak ikut).
3. Satu penerima per (kampanye, pelanggan): `unique (business_id, campaign_id, customer_id)` dan `on conflict do nothing`, jadi mengirim dua kali (klik ganda, ulang jaringan, pekerja ganda) tidak membuat penerima atau pesan ganda. `send` pada kampanye yang bukan `draft` yang sama dijawab dengan keadaannya sekarang tanpa efek; selain itu 409 `broadcast_not_draft`.
4. **Mode manual**: penerima `pending`; `GET /v1/broadcast/campaigns/{id}/recipients` mengisi `wa_link` (`https://wa.me/<nomor>?text=<teks>`, aturan nomor dan encode sama dengan `docs/specs/receipts.md` bagian Tautan WhatsApp) hanya untuk penerima `pending` yang pelanggannya masih `opted_in` untuk nomornya sekarang dan belum diarsipkan; tautan itu dicek ulang saat diketuk (`GET .../recipients/{rid}` membuat tautan dari persetujuan saat itu; bila sudah berhenti, `wa_link` null dan layar tidak membuka WhatsApp); pemilik membuka tautan lalu menekan "Tandai terkirim" (`POST .../recipients/{rid}/mark-sent`, `pending` menjadi `sent`). Tidak ada kirim otomatis dan tidak ada biaya.
5. **Mode tiruan**: pekerja (`broadcast.send`, tiap 10 detik, lewat `internal/platform/jobs`) mengerjakan kampanye `scheduled` yang jatuh waktu dan `sending`. Tiap putaran mengirim paling banyak `20` penerima per kampanye (batas laju buatan sendiri, bukan batas penyedia; konstanta `SendPerRun`), mengunci barisnya (`for update skip locked`), memeriksa persetujuan lagi, memanggil `Provider.Send`, dan menulis `sent` + `provider_ref`. Gagal sementara menjadi `failed` (`error_code`), tidak diulang otomatis. Kampanye menjadi `done` saat tidak ada `pending`.
6. **Webhook status** `POST /v1/webhooks/broadcast/{provider}` (publik, tanda tangan): peristiwa `delivered`, `read`, `failed`, `stop` untuk satu `provider_ref`. Status hanya maju (`pending` < `sent` < `delivered` < `read`; `failed` hanya dari `pending` atau `sent`); peristiwa mundur atau ulangan dijawab 200 tanpa efek. `stop` = berhenti (aturan Persetujuan 5).
7. Statistik kampanye: jumlah per status (`pending`, `sent`, `delivered`, `read`, `failed`, `skipped`) dari `broadcast_recipients`.

## Penyedia tiruan

`Provider` (Go): `Code()`, `Send(ctx, Message) (providerRef, error)`, `ParseWebhook(header, body) (Event, error)`. Hanya `Mock` yang ada. Tanda tangan webhook: `X-Mock-Signature: t=<detik>,v1=<HMAC-SHA256 hex atas "<t>.<badan>">`, rahasia `BROADCAST_MOCK_WEBHOOK_SECRET`, toleransi 5 menit (format buatan kami, mengikuti pola tiruan QRIS; bukan format penyedia nyata). Tanda tangan salah atau kedaluwarsa: 401 `invalid_signature`, tidak ada yang disimpan. Penyedia mati: 404 `provider_off`; rujukan tidak dikenal atau modul mati: 404 `unknown_message`. Isi: `{"event_id","type":"delivered|read|failed|stop","provider_ref","error_code?","occurred_at"}`.

Simulator admin `POST /v1/broadcast/mock/simulate {recipient_id, type}` (izin `broadcast.manage`, hanya bila penyedia tiruan) menandatangani dan memproses peristiwa itu lewat jalur webhook yang sama, supaya alurnya bisa dicoba tanpa penyedia.

Penyedia nyata menunggu kontrak BSP dan templat yang disetujui; `Send` nyata tidak boleh dipanggil di dalam transaksi basis data seperti tiruan, jadi mengganti penyedia berarti memecah putaran menjadi klaim, kirim, dan catat (catatan di kode).

## Data

| Tabel | Isi |
|---|---|
| `broadcast_settings` | Satu baris per usaha: `consent_wording`, `footer`, `updated_at`. Tanpa baris = bawaan (`is_default`). |
| `broadcast_consents` | Persetujuan sekarang per pelanggan (kunci `(business_id, customer_id)`). |
| `broadcast_consent_events` | Riwayat persetujuan, hanya bertambah. |
| `broadcast_campaigns` | Kampanye. Tidak dihapus; dibatalkan. |
| `broadcast_recipients` | Satu baris per (kampanye, pelanggan) dengan status, waktu, `provider_ref`, `skip_reason`, `error_code`. Tanpa salinan nomor HP atau teks pesan: keduanya dibaca dan dirakit saat dikirim. |

Semua tabel punya `business_id`, kunci komposit, dan RLS, dicakup tes isolasi seluruh tabel. Satu fungsi `SECURITY DEFINER` (`broadcast_recipient_lookup`) menjawab (usaha, penerima) untuk pasangan penyedia dan `provider_ref`, hanya untuk webhook yang tanda tangannya sah (pola `0025` dan `0032`). Nomor HP tidak pernah ditulis ke log (`logx.MaskPhone` bila perlu) dan tidak masuk muatan kejadian.

## Izin

| Izin | Isi | Peran |
|---|---|---|
| `broadcast.manage` | Pengaturan, kampanye, simulator | pemilik, manajer |
| `broadcast.consent` | Mencatat atau mencabut persetujuan pelanggan atas permintaannya, melihat statusnya | pemilik, manajer, supervisor, kasir |

Daftar di `docs/architecture/auth-and-roles.md` bagian 4. UI kasir untuk mencatat persetujuan di meja belum dibangun (izin dan API sudah ada; lihat "Belum").

## API (ringkas; kontrak di `docs/architecture/openapi.yaml`)

`GET/PUT /v1/broadcast/settings` · `GET /v1/broadcast/summary` · `POST /v1/broadcast/segments/preview` · `GET/POST /v1/broadcast/campaigns` · `GET /v1/broadcast/campaigns/{id}` · `POST .../send` · `POST .../cancel` · `GET .../recipients` · `POST .../recipients/{rid}/mark-sent` · `GET/POST /v1/broadcast/customers/{id}/consent` · `POST /v1/broadcast/mock/simulate` · `POST /v1/webhooks/broadcast/{provider}` (publik) · `GET/POST /v1/public/broadcast/consent` (publik, token).

Kode masalah: `module_not_active`, `broadcast_invalid`, `broadcast_not_found`, `broadcast_not_draft`, `broadcast_provider_off`, `broadcast_customer_phone_missing`, `broadcast_no_recipients`, `invalid_signature`, `provider_off`, `unknown_message`.

## Admin (Indonesia)

Menu "Broadcast" (hanya bila modul menyala). Halaman: daftar kampanye + ringkasan ("N pelanggan setuju, M berhenti"), tombol "Kampanye baru"; **pembuat kampanye** tiga langkah (Segmen > Pesan > Kirim atau jadwalkan) dengan hitungan penerima langsung; **hasil** (hitungan per status, daftar penerima, tautan `wa.me` untuk mode manual, simulator di mode tiruan); **Pengaturan** (kalimat persetujuan dan kaki pesan dengan catatan tinjauan). Pada rincian pelanggan: kotak "Persetujuan promo" (status, sumber, waktu, tombol catat setuju atau berhenti, tautan persetujuan untuk dikirim ke pelanggan).

## Kriteria terima

- [ ] Pelanggan tanpa `opted_in` tidak pernah menjadi penerima, tidak pernah diberi tautan `wa.me`, dan tidak pernah dikirimi (mode tiruan), termasuk bila berhenti setelah penerima dibuat.
- [ ] Berhenti mengubah semua penerima `pending` pelanggan itu menjadi `skipped` seketika. Penerima `pending` yang tidak boleh dikirimi lagi (berhenti, nomor berubah, diarsipkan) tidak pernah menahan kampanye: dilewati, lalu kampanye selesai.
- [ ] Nomor diganti setelah setuju: pelanggan tidak terjangkau sampai setuju lagi. Pelanggan diarsipkan tidak dikirimi, tetapi tautan berhenti dan STOP-nya tetap diterima. Tautan berhenti dari kunci lama tetap bisa berhenti setelah rotasi.
- [ ] Peran di bawah `broadcast.manage` tidak menerima `opt_in_link`/`wa_opt_in_link` (tidak bisa membuat catatan `link` palsu).
- [ ] `send` dua kali dan pekerja yang berjalan dua kali tidak membuat penerima atau pengiriman ganda.
- [ ] Webhook dengan tanda tangan salah atau kedaluwarsa ditolak 401 tanpa efek; status tidak mundur.
- [ ] Usaha lain tidak melihat atau mengubah data modul ini (tes isolasi sebagai `pos_app`).

## Belum (v1)

Penyedia WhatsApp nyata dan templat; segmen tingkat loyalti; UI kasir untuk mencatat persetujuan; pengulangan otomatis pesan gagal; ekspor hasil kampanye; kuota atau biaya per pesan.
