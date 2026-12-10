# Review gelombang 8 (inventory.purchasing, staff.attendance, finance.accounting, crm.broadcast)

Reviewer independen (tidak menulis kode). Cakupan: perubahan working tree yang belum di-commit untuk migrasi 0035-0038,
`internal/modules/{purchasing,attendance,accounting,broadcast}`, `core/stock/purchase.go` + `queries/stock/purchase.sql`,
penghubung `cmd/api/modules_purchasing.go`, `modules_broadcast.go`, handler HTTP terkait (`purchasing_*`, `attendance_*`,
`accounting_*`, `broadcast_*`), `routepolicy.go`, halaman publik `/promo/[token]`, modul kasir `attendance`, dan spek keempat modul.
Modul 0039-0042 (marketplace, peran perangkat, routing pembayaran, API publik) diabaikan. Tidak ada kode yang diubah dan tidak ada
tes yang dijalankan; semua temuan dari membaca kode, spek, dan migrasi.

Tidak ada blocker. Buku stok pembelian, balapan terima berlebih, balapan bayar berlebih, jurnal seimbang, dan idempotensi jurnal
tahan serangan yang saya coba. Ada 4 major (dua di broadcast yang menyentuh aturan "tidak pernah mengirim ke yang tidak setuju",
satu di absensi yang bertentangan dengan klaim spek, satu soal kunci tautan berhenti) dan beberapa minor.

## Ringkasan

| # | Tingkat | Ringkas |
|---|---|---|
| M1 | major | Absensi: server memercayai `actor_id` yang diklaim perangkat dan waktu lampau tanpa batas; spek bilang "tidak ada cara mengabsenkan orang lain" |
| M2 | major | Broadcast: persetujuan menempel pada pelanggan, bukan pada nomor; mengganti atau memindahkan nomor membawa persetujuan ke orang lain |
| M3 | major | Broadcast: pelanggan yang diarsipkan tetap dikirimi pesan `pending` dan tidak bisa berhenti (tautan 404, webhook STOP 404 dan hilang) |
| M4 | major | Broadcast: kunci tautan berhenti = `SESSION_SECRET`; memutar rahasia sesi mematikan semua tautan berhenti yang sudah terkirim, dan tautan tidak bisa dicabut |
| m1 | minor | Broadcast: tautan setuju terlihat oleh semua peran staf, jadi kasir bisa membuat catatan persetujuan bersumber `link` yang palsu |
| m2 | minor | Broadcast: staf mana pun bisa membalik `opted_out` (termasuk STOP dari pelanggan) menjadi `opted_in` tanpa penjaga |
| m3 | minor | Broadcast mode manual: tautan `wa.me` di layar pemilik tidak dicek ulang saat diketuk; penerima `pending` pelanggan yang berhenti tidak membuat kampanye selesai |
| m4 | minor | Akuntansi: selisih "pembulatan" menutup apa pun tanpa batas atau peringatan, jadi salah petakan tidak pernah terlihat sebagai jurnal tak seimbang |
| m5 | minor | Akuntansi: CHECK satu sisi dihapus; DB mengizinkan baris debit dan kredit sekaligus dan baris tambahan ke entri lama |
| m6 | minor | Akuntansi: backfill bisa macet bila satu halaman penuh berisi sumber yang tidak menulis entri; refund atas penjualan sebelum mulai dicatat menghasilkan HPP negatif |
| m7 | minor | Akuntansi/pembelian: `paid_at` pembayaran supplier dari klien tanpa batas; sebelum `start_at` tidak dijurnal, masa depan menggeser laporan |
| m8 | minor | Akuntansi: pembalikan manual dan peristiwa `order.voided` pada entri yang sama bisa berpacu (23505 tidak ditangani) |
| m9 | minor | Pembelian: harga pokok baru dari `update_cost` ikut menilai penjualan offline yang tersinkron sesudahnya (snapshot HPP diambil saat sinkron) |
| m10 | minor | Pembelian: urutan kunci saldo stok mengikuti urutan baris permintaan, dua penerimaan bersamaan bisa saling buntu (deadlock) |
| m11 | minor | Pembelian: kiriman ulang `receipt_id` dengan isi berbeda dijawab 200 tanpa peringatan; baris barang yang diarsipkan membuat seluruh penerimaan gagal 404 |
| m12 | minor | Absensi: koreksi yang dikirim ulang dijawab 409, bukan hasil yang sama (idempotensi rusak); jadwal masa lalu bisa diubah dan menulis ulang terlambat/absen |
| m13 | minor | Absensi: ekspor CSV tidak memberi awalan pada sel berawalan tab atau CR (beda dari `csvSafe` laporan inti) |
| m14 | minor | Absensi dan stok: penerimaan barang saat opname berjalan bisa terhapus oleh opname yang selesai kemudian |

## Major

### M1. Absensi dari kasir: pelaku dan jam dipercaya dari perangkat
- `apps/api/internal/modules/attendance/sync.go:38-79` (handler `clock`), `apps/api/queries/attendance/attendance.sql:60-64`
  (`InsertDeviceEvent`: `effective_at = least(device_time, now())`), `docs/specs/modules/staff-attendance.md:42` dan `:75`.
- Pelaku adalah `m.ActorID`, yaitu isian amplop mutasi yang dibuat klien (`apps/pos/src/lib/modules/attendance/actions.ts:32`). Server
  hanya memeriksa bahwa id itu staf aktif yang boleh bekerja di outlet perangkat (`IsMemberAt`). PIN hanya diperiksa di tablet.
  Spek menulis "tidak ada cara mengabsenkan orang lain dari kasir" dan "titip absen dicegah oleh PIN pribadi"; di sisi server itu tidak benar.
- Skenario 1: kasir A mengirim `POST /v1/sync/push` (token perangkat sama, atau klien yang diubah) dengan `actor_id` = B, `kind: clock_in`.
  Server menulis baris untuk B tanpa PIN B. Sama untuk `clock_out` ("pulang" untuk teman yang sudah pergi).
- Skenario 2: `created_at` mutasi bebas di masa lampau (hanya masa depan yang ditandai `clock_skew`, `sync.go` core baris 207). Tablet yang jamnya
  dimundurkan, atau mutasi yang dibuat tangan, menulis `effective_at` tiga hari lalu tanpa tinjauan manajer. Rekap jam kerja (bahan gaji) ikut berubah.
- Catatan: model kepercayaan yang sama berlaku untuk pelaku di mutasi lain (kasir pada pesanan), tetapi di sana ada persetujuan supervisor
  dan tinjauan. Absensi satu-satunya fitur yang pelakunya adalah objek yang dinilai.
- Perbaikan: (a) minta bukti PIN per mutasi (misalnya `pin_proof` = HMAC PIN-hash lokal atas `event_id`, diverifikasi server dari hash staf, atau
  token sesi staf pendek yang diberikan saat PIN benar); atau, bila itu di luar lingkup, ubah spek menjadi jujur ("kepercayaan pada perangkat")
  dan beri `NeedsReview` bila `actor_id` bukan staf yang terakhir masuk dengan PIN di perangkat itu menurut `change_log`/sesi.
  (b) Tandai `needs_review` (`device_clock_old`) bila `created_at` lebih tua dari `received_at` lebih dari batas offline wajar (mis. 36 jam),
  dan jangan biarkan `effective_at` lebih awal dari `received_at - batas` tanpa persetujuan manajer. Tambahkan tes: mutasi dengan `actor_id` staf lain
  tanpa bukti PIN ditolak; mutasi bertanggal 3 hari lalu masuk tinjauan.

### M2. Persetujuan promo menempel pada pelanggan, bukan nomor
- `apps/api/queries/broadcast/broadcast.sql` (`SegmentMembers` baris 77, `ClaimPending` baris 192 membaca `c.phone` terkini),
  `apps/api/internal/modules/broadcast/consent.go:42-64` (persetujuan hanya menyimpan `customer_id`),
  `apps/api/internal/core/customers/service.go:354` dan `phone_take.go` (nomor bisa diganti atau dipindah antar pelanggan).
- Skenario: pelanggan A setuju (`opted_in`) dengan nomor 0812-xxx. Kasir salah ketik lalu memperbaiki nomor A menjadi nomor B yang bukan miliknya,
  atau nomor lama A dialihkan ke pelanggan baru lewat `phone_take`. Kampanye berikutnya memakai nomor sekarang dan mengirim ke pemilik nomor yang tidak
  pernah setuju. Tiga jalur (segmen, pekerja mock, tautan `wa.me`) memeriksa hanya `opted_in` milik pelanggan. `wording_snapshot` membuktikan persetujuan
  untuk nomor yang lama.
- Perbaikan: simpan nomor (hasil normalisasi `waPhone`) pada `broadcast_consents` (`phone_digits`) saat opt_in dan wajibkan cocok dengan nomor pelanggan
  sekarang di `SegmentCounts`, `SegmentMembers`, `ClaimPending`, dan `ListRecipients` (`opted_in` hanya benar bila cocok). Ganti nomor = status "perlu
  persetujuan ulang". Tambahkan tes: ubah nomor setelah opt_in, kampanye tidak menjangkau pelanggan itu.

### M3. Pelanggan yang diarsipkan: tetap dikirimi, tidak bisa berhenti
- `apps/api/queries/broadcast/broadcast.sql:192-203` (`ClaimPending` tanpa `c.archived_at is null`),
  `apps/api/internal/modules/broadcast/consent.go:28-31` (`changeConsent` menolak pelanggan arsip dengan `ErrNotFound`, juga untuk `opt_out`),
  `consent.go:178-180` (diubah jadi `ErrLinkInvalid`), `webhook.go:51-67` (STOP untuk pelanggan arsip menjawab 404 dan peristiwanya hilang).
- Skenario: pelanggan meminta datanya dihapus atau berhenti; pemilik mengarsipkannya. Penerima `pending` dari kampanye yang sudah disiapkan tetap
  dikirim (pekerja mock) karena hanya `consent = opted_in` yang dicek. Pelanggan menekan "Berhenti" pada tautan lama: 404 "tautan tidak berlaku".
  Membalas STOP: webhook 404, penyedia mengulang atau membuangnya, persetujuan tetap `opted_in`.
- Perbaikan: `opt_out` harus selalu diterima, termasuk untuk pelanggan arsip (lewati cek `Archived` di cabang opt_out); `ClaimPending` dan `ListRecipients`
  menolak pelanggan arsip (skip `no_consent`/`archived`); arsip pelanggan sekaligus melewati penerima `pending`-nya. Tambahkan tes untuk ketiganya.

### M4. Kunci tautan = `SESSION_SECRET`: berhenti bisa mati, tidak bisa dicabut
- `apps/api/internal/modules/broadcast/token.go:15-21`, `apps/api/cmd/api/modules_broadcast.go:17` (`LinkSecret: []byte(cfg.SessionSecret)`),
  spek baris 43 ("tanpa kedaluwarsa" karena tautan berhenti harus terus bekerja).
- Skenario: rotasi rutin atau karena bocor `SESSION_SECRET` (praktik keamanan wajar) membuat setiap tautan berhenti yang sudah ada di ribuan pesan
  WhatsApp menjadi 404. Pelanggan tidak punya jalan lain berhenti selain membalas STOP (yang tidak ada untuk mode manual). Sebaliknya tidak ada cara
  mencabut satu tautan yang bocor (selain memutar rahasia yang mematikan semuanya). Label HMAC memisahkan domain, jadi bocornya tautan tidak membocorkan
  sesi; masalahnya hanya siklus hidup kunci.
- Perbaikan: rahasia khusus (`BROADCAST_LINK_SECRET`) dengan id kunci (`kid`) di token dan daftar kunci lama yang masih diterima untuk `opt_out`; jangan
  pernah menolak `opt_out` karena kunci lama. Tambahkan tes rotasi: token lama tetap bisa berhenti.

## Minor

### m1. Tautan setuju terlihat oleh kasir, jadi bukti `link` bisa dipalsukan
- `consent.go:139` (`OptInLink` di `consentView`), `routepolicy.go:341-342` (`broadcast.consent` untuk semua peran), `consent.go:216-218`.
- Skenario: kasir membaca `opt_in_link` pelanggan dari `GET /v1/broadcast/customers/{id}/consent`, membukanya, dan menekan "Saya setuju". Riwayat
  mencatat `source = link` (bukti paling kuat) padahal staf yang melakukannya. Staf memang boleh mencatat `staff`, jadi nilai tambahnya adalah bukti palsu.
- Perbaikan: jangan kembalikan `opt_in_link` mentah ke peran di bawah manajer (kirim hanya `wa_opt_in_link` atau tombol "kirim ke pelanggan"), atau
  tandatangani tautan dengan nonce sekali pakai yang dibuat saat dikirim dan dicatat.

### m2. Staf membalik penolakan pelanggan tanpa penjaga
- `consent.go:42-48` (`opt_in` hanya diam bila sudah `opted_in`), spek baris 42 (membolehkan "staf mencatatnya").
- Skenario: pelanggan membalas STOP atau menekan "Berhenti"; kasir yang membuka layar pelanggan menekan "Catat setuju" dan pelanggan menerima lagi.
  Sesuai spek, tetapi tidak ada penjaga: tanpa peran manajer, tanpa konfirmasi, riwayat tidak menandai bahwa ini membalik penolakan.
- Perbaikan: bila status sekarang `opted_out` dengan sumber `stop_reply` atau `unsubscribe_link`, `opt_in` dari staf butuh izin `broadcast.manage`
  dan alasan; atau hanya jalur `link` (pelanggan sendiri) yang boleh membalik penolakan yang diminta pelanggan.

### m3. Mode manual: tautan `wa.me` bisa basi, kampanye bisa menggantung
- `campaigns.go:Recipients` (tautan dibuat hanya bila `OptedIn` saat daftar dibaca), `campaigns.go:MarkSent`.
- Skenario: pemilik membuka daftar, pelanggan lalu berhenti, tautan di layar tetap bisa diketuk. Server tidak bisa menghalangi `wa.me`; tanpa
  baca ulang, pesan sampai ke yang sudah berhenti. Selain itu `Send` yang berpacu dengan opt_out (segmen dibaca sebelum opt_out commit, sisip sesudahnya)
  menyisakan penerima `pending` untuk pelanggan `opted_out`; mode mock aman (dicek ulang saat kirim), mode manual tidak punya pekerja yang melewatinya,
  jadi kampanye tidak pernah `done`.
- Perbaikan: halaman hasil membaca ulang daftar tepat sebelum membuka tautan (atau `mark-sent` yang menolak 409 `opted_out` dan UI memanggilnya lebih
  dulu); `FinishDoneCampaigns` menghitung `pending` milik pelanggan `opted_out` sebagai selesai, atau `Send` mengunci baris persetujuan (`for share`) saat menyiapkan penerima.

### m4. "Pembulatan dan selisih" menutup apa saja
- `apps/api/internal/modules/accounting/journal.go:90`, `:277`, `:166` (`l.plug`), `post.go:51-56`.
- Pemetaan tiap entri otomatis diseimbangkan oleh `plug`, jadi pemicu DB dan cek Go tidak pernah bisa menangkap salah petakan (mis. `tax_includes_service`,
  pembayaran yang belum tercatat pada pesanan `total_mismatch`, metode bayar dengan `kind` tak dikenal). Selisihnya hanya muncul sebagai angka besar di akun
  pembulatan dan ikut laba rugi tanpa tanda.
- Verifikasi saya: untuk pesanan harga-sudah-pajak tanpa pembulatan, kredit = debit tanpa plug (benar); jadi plug yang besar selalu berarti ada yang salah.
- Perbaikan: batasi plug (misalnya `abs(plug) <= rounding_unit + total_mismatch` atau `<= max(rounding_unit, 1)` per pesanan) dan di atasnya tulis ke
  `audit_log`/metrik `accounting_plug_large` atau tandai entri; tambahkan tes pemetaan `tax_includes_service` dan pembayaran kurang.

### m5. CHECK satu sisi dihapus
- `db/migrations/0037_accounting.sql` (`check (debit + credit > 0)`, tanpa larangan dua sisi), `post.go:121-125`, `service.go:CreateManual`.
- DB kini menerima baris dengan debit dan kredit sekaligus, dan (karena pemicu hanya `after insert` dan `forbid_change` hanya `update or delete`)
  `INSERT` baris seimbang tambahan ke entri lama pada transaksi lain. Dari API tidak bisa dieksploitasi (Go memaksa satu sisi dan satu entri per
  transaksi), jadi ini perisai tipis terhadap bug atau akses SQL langsung: `Total` jurnal (`totals += Debit`) dan kolom debit/kredit buku besar
  menggembung, dan sejarah entri yang sudah diposting dapat ditambah.
- Perbaikan: kembalikan `check ((debit = 0) <> (credit = 0))` (Go sudah menulis satu sisi per baris) dan pemicu `before insert` pada `accounting_lines`
  yang menolak bila entrinya dibuat di transaksi lain (`xmin` entri <> `txid_current()`).

### m6. Backfill macet; refund sebelum mulai
- `service.go:372-440`, `queries/accounting/accounting.sql:PendingOrders`, `journal.go:233-283`.
- Sumber yang tidak menghasilkan entri (`len(lines) == 0`) tetap dicantumkan `Pending*` pada setiap panggilan, urut tertua, dibatasi `max_rows`.
  Jika `BackfillBatchSize` sumber tak-tertulis berkumpul di depan antrean, `left` habis, `More = true` selamanya, `MarkBackfilled` tak pernah jalan,
  sumber setelahnya tak tersentuh. Peluangnya kecil (pesanan nol rupiah dengan semua nilai nol), komentar kode mengakuinya.
- `journalRefund` hanya mengecek waktu refund terhadap `start_at`, bukan apakah penjualannya sudah dijurnal. Refund sesudah `start_at` atas pesanan sebelum
  `start_at` menulis HPP dan retur tanpa penjualannya (HPP negatif, retur tanpa pendapatan) sampai pemilik membuat jurnal pembuka.
- Perbaikan: pilih sumber dengan `exists`-nya bernilai (hasilkan entri) atau simpan penanda "tidak ada yang dibukukan" pada tabel tanda; untuk refund,
  lewati bila pesanan ditutup sebelum `start_at` dan tulis di spek.

### m7. `paid_at` pembayaran supplier tanpa batas
- `purchasing/bills.go:147-150`, `accounting/journal.go:471`.
- `paid_at` dari klien bebas: tahun 1900 atau 2099. Sebelum `start_at` pembayaran tidak dijurnal padahal tagihannya (setelah `start_at`) dijurnal, sehingga hutang di
  buku tetap tinggi selamanya; di masa depan, jurnal bertanggal masa depan menggeser laporan (jurnal manual melarang masa depan, ini tidak).
- Perbaikan: batasi `paid_at` antara tanggal terima tagihan dan sekarang + 5 menit; tolak 422 di luar itu.

### m8. Pembalikan ganda
- `journal.go:177-201`, indeks `accounting_entries_reversed_once` di `0037`.
- `ReversalOf` lalu `InsertEntry` bukan atomik terhadap pembalikan lain dengan kunci sumber berbeda (`entry` vs `order`): keduanya lolos pengecekan,
  yang kedua melanggar indeks unik `reverses_entry_id` (23505, bukan `ON CONFLICT` yang dipakai) dan menjadi 500 atau percobaan ulang peristiwa. Datanya tetap benar.
- Perbaikan: kunci entri asal (`select ... for update`) sebelum `ReversalOf`, atau tangkap 23505 pada `reverseEntry` dan jawab "sudah dibalik".

### m9. Harga pokok baru menilai penjualan offline yang tersinkron
- `core/sales/complete.go:327` (`CostSnapshot: costs[...]` diambil saat sinkron), `core/stock/purchase.go:44-50` (`SetVariantCost`).
- Penjualan dibuat offline pukul 10, penerimaan dengan `update_cost` pukul 11, perangkat tersinkron pukul 12: snapshot HPP memakai harga pukul 11. Laba
  penjualan pukul 10 dan jurnal HPP-nya salah sebesar selisih harga. Sudah berlaku bagi perubahan harga pokok manual; `update_cost` membuatnya lebih sering.
- Perbaikan: simpan riwayat harga pokok (`variant_cost_history`) dan ambil snapshot menurut `created_at` mutasi; atau catat batasan ini di spek pembelian.

### m10. Urutan kunci saldo stok
- `purchasing/receive.go:107-117`, `core/stock/purchase.go:33-50`, `core/stock/ledger.go:80` (`ApplyBalance`).
- Dua penerimaan bersamaan (dua pembelian berbeda yang memuat varian A dan B dalam urutan berlawanan) mengunci baris saldo bergantian; PostgreSQL membatalkan
  satu dengan 40P01. Penguncian pesanan tidak membantu karena pesanannya berbeda. Hasilnya 500 sesekali, bukan data rusak.
- Perbaikan: urutkan baris `variants` menurut `VariantID` sebelum `ReceivePurchase`; atau ulangi transaksi pada 40P01.

### m11. Kiriman ulang berbeda isi dan item yang diarsipkan
- `receive.go:67-75` (isi `in.Lines` tidak dibandingkan dengan penerimaan tersimpan), `core/stock/purchase.go:31-33` (`trackedVariant` menolak varian arsip dengan 404).
- `receipt_id` sama dengan baris atau harga lain dijawab 200 dengan pesanan apa adanya: klien mengira baris barunya tercatat. Varian yang diarsipkan sesudah
  dipesan membuat penerimaan seluruh pesanan 404 "Varian tidak ada" (pesan menyesatkan; satu-satunya jalan keluar adalah Tutup).
- Perbaikan: simpan hash isi penerimaan dan jawab 409 `receipt_id_taken` bila beda; izinkan menerima varian arsip (hanya produk yang masih melacak stok), atau beri pesan jelas.

### m12. Koreksi absensi: ulang kirim dan jadwal masa lalu
- `attendance/correct.go:63-75` dan `:104-113`: pemeriksaan `t.Superseded` terjadi sebelum jalur idempoten `n == 0`. Setelah koreksi pertama berhasil,
  pengiriman ulang permintaan yang sama menemukan aslinya sudah `Superseded` (oleh baris itu sendiri) dan menjawab 409 `already_corrected`, bukan hasil yang sama.
  Datanya benar; klien dengan jaringan buruk melihat galat.
- `SetWeek` / `CopyWeek` menghapus dan menulis ulang jadwal tanpa batas tanggal (`DeleteSchedules`): mengubah jadwal kemarin mengubah "terlambat" dan "absen"
  hari lalu tanpa jejak, padahal catatan absen sendiri append-only.
- Perbaikan: cek `GetEvent(in.ID)` lebih dulu; tolak ubah jadwal sebelum hari ini (atau simpan riwayat jadwal).

### m13. Ekspor CSV absensi
- `attendance/export.go:106-117` memberi awalan hanya pada `= + - @`; `core/reports/export.go:190` juga memakai tab dan CR. Nama staf yang diawali tab lolos.
  XLSX aman (`SetCellValue` dengan string menjadi sel teks). Jam kerja ditulis `%.2f` dari float untuk CSV (tampilan saja, bukan uang).
- Perbaikan: pakai satu `csvSafe` bersama (idealnya di `platform`), dan tulis jam sebagai bilangan bulat menit atau `menit/60` desimal bulat.

### m14. Penerimaan saat opname berjalan
- `core/stock/purchase.go:36` memakai `record` biasa, bukan `recordSalesMovement` yang menangani opname; `counts.go:FinishCount` menghitung selisih terhadap saldo
  hidup lalu menulis gerakan `opname` bertanggal `StartedAt`.
- Barang tiba lalu dimasukkan ke rak setelah opname dimulai tetapi sebelum selesai: bila dihitung fisik tanpa barang baru, opname menghapusnya. Perilaku sama dengan
  penyesuaian dan transfer yang sudah ada, tetapi pembelian adalah sumber terbesar. Tulis di spek stok, atau perlakukan seperti penjualan (gerakan bertanggal
  setelah `StartedAt` dibatalkan oleh `opname_late_sync`) bila itu yang diinginkan.

## Diperiksa dan tidak bermasalah

### Pembelian (MOD-07)
- Terima berlebih berpacu: `GetOrderForUpdate` mengunci pesanan, lalu `AddReceived` memakai `received + qty <= qty` dalam satu `UPDATE`; dua penerimaan
  bersamaan menunggu kunci, yang kedua gagal `receive_exceeds_ordered`. Buku stok tidak bisa melewati yang dipesan.
- Idempotensi: `receipt_id` dijaga `GetReceipt` setelah kunci pesanan, id baris penerimaan dan id tagihan diturunkan (`uuid.NewSHA1`), `record` memakai
  `ref_line_id` unik; `receipt_id` milik usaha lain tidak terlihat (RLS), `InsertReceipt on conflict do nothing` memberi `receipt_id_taken` dan transaksi
  dibatalkan, tidak ada baris yatim. Bahan baku: id gerakan = id baris, `on conflict do nothing` sebelum `AddOnHand`.
- Bayar berlebih berpacu: `GetBillForUpdate` mengunci tagihan; `AddPaid` memakai `paid + amount <= amount` dan DB punya `check (paid <= amount)`;
  pembayaran dengan id yang sama dijawab apa adanya. Hutang = `amount - paid` dalam `bigint`, ringkasan umur hutang semuanya `sum` integer.
- Hitungan bilangan bulat: `lineTotal` = `(cost*qty+500)/1000`, batas `MaxUnitCost` x `MaxQtyMilli` = 1e18 < 9.2e18; total pesanan 200 baris < 2e17; tidak ada float
  uang.
- Cakupan outlet: `lockOrder`, `loadOrder`, `ListBills`, `GetBillForUpdate` (outlet dari penerimaan), `checkHeader` (403 di luar cakupan) semuanya memakai `inScope`; pembelian di luar cakupan 404.
- `update_cost`: default mati; `SetVariantCost` hanya `product_variants.cost`; `catalog/sync.go` tidak mengirim `cost`; entitas pembelian tidak ada di
  `change_log`. Bahan baku: `UpdateIngredient` memakai `coalesce`, nama dan minimum tidak tertimpa; `k > MaxCostPerK` dilewati (sesuai spek).
- Append-only: trigger `forbid_change` pada penerimaan, baris penerimaan, pembayaran; `received` dan `paid` memang kolom berjalan yang diubah dalam transaksi yang sama.
- RLS: semua tabel `enable` + `force` + kebijakan `tenant_isolation`, FK komposit `(business_id, ...)`; semua query lewat `tenant.Runner`.

### Absensi (MOD-08)
- Rantai koreksi: indeks unik `staff_attendance_events_once` memastikan satu baris dikoreksi sekali (23505 dipetakan 409), `check` pada `source`, `voided`, dan
  `corrects_id`; pembatalan mewarisi `kind` dan `effective_at`; baris asli tidak pernah berubah (trigger `forbid_change`); `effective()` membuang baris
  `superseded` dan `voided` sehingga rantai A→B→C menghitung satu baris.
- Rekap lewat tengah malam dan zona waktu: sesi dihitung pada hari masuk; `loadPeriod` membaca jendela satu hari lebih awal dan lebih akhir; tanggal di zona
  usaha lewat `localStart` dan `In(loc)`; `shiftSpan` menggeser akhir ke esok bila `end <= start`; `maxSession` 16 jam menandai lupa pulang.
- Cakupan: `ListStaff` dan `MemberVisible` mengikuti cakupan outlet; `Correct` memeriksa `scope.Check` untuk outlet asli dan baru; izin `attendance.manage` untuk
  semua rute admin; RLS paksa pada tiga tabel; pemicu `change_log` memberi tahu perangkat.
- XLSX ekspor memakai `SetCellValue` dengan tipe string, bukan rumus.

### Akuntansi (MOD-09)
- Seimbang: cek Go (`post.go`) dan dua pemicu konstrain `deferrable initially deferred` (entri tanpa baris dan debit != kredit menggagalkan commit); `legs` menjumlah
  per akun bertanda sehingga satu baris satu sisi.
- Idempotensi: id entri diturunkan dari sumber, `unique (business_id, source_type, source_id, kind)` dan `on conflict do nothing`; baris punya id turunan dan
  `line_no`; pembalikan sekali (`accounting_entries_reversed_once`).
- Penghitungan ganda `order.paid` dan `payment.captured`: `order.paid` membaca pembayaran tersimpan yang belum bertanda (`accounting_payment_marks`) dan menandainya;
  `payment.captured` hanya menulis bila entri penjualan sudah ada dan pembayaran itu belum bertanda; pembayaran yang datang sebelum entri penjualan ditangkap oleh
  `journalOrder` (membaca baris, bukan payload); pembayaran kasbon memakai `receivable_id`, bukan `order_id`, jadi tidak lewat `journalLatePayment`.
- Pemetaan: penjualan harga-sudah-pajak seimbang tanpa plug (pendapatan = gross - pajak, diskon di debit); campuran metode bayar per `payment_methods.kind`
  (kas, piutang kasbon, bank untuk lainnya); refund sebagian memakai `lines_amount` bersih diskon dan alokasi pajak refund, HPP dari `cost_snapshot x qty`
  baris refund, masuk persediaan atau beban retur menurut `restock`; void atas pesanan berbayar tidak mungkin (`order_has_payments`), jalur pembalikan hanya bila
  entri ada; pembelian: Persediaan/Hutang saat terima, Hutang/Kas atau Bank saat bayar; sumber HPP `cost_snapshot` di server saja.
- Backfill tidak menggandakan: semua `Pending*` memakai `not exists` entri sumber dan tanda pembayaran, penulisnya fungsi yang sama dengan peristiwa.
- Izin: `accounting.manage` hanya pemilik (matriks), `accounting.view` pemilik dan manajer (sama dengan `report.view_profit`); pemanggil dengan cakupan outlet ditolak 403
  (`accountingCaller`) karena buku bersifat satu usaha; RLS paksa semua tabel; ekspor CSV dan XLSX aman terhadap rumus (`SetCellStr`, awalan `'`).
- Penerima peristiwa hanya dijalankan untuk usaha dengan modul menyala (dispatcher), `start_at` = waktu modul dinyalakan.

### Broadcast (MOD-10)
- Tidak mengirim ke yang tidak setuju, semua jalur: segmen hanya `opted_in` (`SegmentMembers`), pekerja memeriksa ulang saat kirim (`ClaimPending` + `r.Consent`),
  tautan `wa.me` dibuat hanya bila `OptedIn` saat daftar dibaca, jadwal menyiapkan penerima pada waktunya (bukan saat dijadwalkan), `opt_out` melewati semua `pending`
  dalam satu transaksi dan menunggu kunci baris dari pekerja (`for update skip locked`) tanpa kebuntuan. Kecuali yang tercatat di M2 sampai M3 dan m3.
- Token: HMAC-SHA256 atas `business.customer` dengan kunci turunan berlabel, dibandingkan `hmac.Equal`, 256 bit tidak bisa ditebak; usaha berasal dari token bukan isi
  permintaan; token rusak, modul mati, dan pelanggan tidak ada dijawab sama (404); perubahan hanya lewat `POST`; halaman memakai `no-referrer`, `noindex`, `no-store`.
  Bentuk UUID alternatif tidak membuka apa pun (MAC dihitung atas bentuk kanonik).
- Log: `AccessLog` mencatat pola rute, bukan path mentah; tidak ada nomor telepon atau token di log, `audit_log`, atau galat; daftar penerima tidak mengandung nomor
  (hanya `wa_link` bagi pemanggil admin).
- Webhook: tanda tangan HMAC dengan jendela 5 menit dan `hmac.Equal`, dicek sebelum pencarian; pembatas laju per alamat sebelum tanda tangan; status hanya maju
  (`AdvanceRecipient`), ulangan tidak berefek (STOP berulang juga); usaha dari penerima, bukan isi.
- `broadcast_recipient_lookup`: `SECURITY DEFINER`, `search_path = pg_catalog, public` dengan referensi `public.broadcast_recipients` penuh dan `pg_catalog` lebih dulu,
  kebijakan SELECT hanya untuk peran pemilik migrasi (`to current_user`), saklar `app.broadcast_lookup` bersifat transaksi-lokal dan dipulihkan, `revoke ... from public` lalu
  `grant` ke `pos_app` saja; `pos_app` tidak bisa memakai kebijakan itu sendiri. Rekomendasi kecil: ganti `search_path` menjadi `pg_catalog` saja karena fungsi tidak butuh `public`.
- Batas laju: publik 60/menit per alamat (jendela tetap, memori dibersihkan tiap jendela); lihat catatan di review gelombang 7 M1 soal Wi-Fi bersama, berlaku sama di sini.
- Segmen terhitung ulang saat jatuh waktu, kampanye yang melebihi `MaxRecipients` dibatalkan, bukan diulang tiap putaran; pengiriman ganda dicegah `unique (campaign, customer)` dan
  `LockCampaign`.

## Status perbaikan (absensi)

Diperbaiki pada migrasi 0036 yang belum digabung (diubah di tempat) dan modul `attendance`.

| ID | Status | Perbaikan |
|---|---|---|
| M1 | diperbaiki sebagian, sisanya dicatat | Bukti PIN per mutasi **tidak** ditambahkan: perangkat memegang hash PIN semua staf (ADR-0011), jadi HMAC atas hash itu tidak menahan pemegang token perangkat dan hanya memberi rasa aman. Gantinya: tiap catatan tablet menyimpan `device_id` dan nama perangkat tampil di daftar harian; jam tablet lebih tua dari `max_offline_hours` (bawaan 12 jam, 1 sampai 168, diatur di Rekap) diterima dengan `needs_review` / `device_clock_old`, disimpan di kolom `flag` dan tampil bertanda di daftar harian untuk dibiarkan, dikoreksi, atau dibatalkan manajer; spek ditulis ulang dengan model kepercayaan yang jujur (tidak lagi mengklaim mustahil mengabsenkan orang lain). Sisa risiko: pemegang token perangkat dapat mengabsenkan staf lain dengan jam wajar; terlihat lewat nama perangkat dan jejak, tidak dicegah. |
| m12 | diperbaiki | Koreksi dikirim ulang (id sama) dicek lebih dulu dan menjawab hasil yang sama, bukan 409; id sama dengan isi lain tetap 409 `correction_id_taken`. Jadwal hari sebelum hari ini membeku (422 `schedule_in_past`): simpan dan salin hanya menulis hari ini dan sesudahnya, menyimpan ulang tanpa perubahan boleh. Dipilih membekukan, bukan riwayat jadwal. |
| m13 | diperbaiki | Sel CSV diawali apostrof untuk `= + - @` serta tab dan CR. Modul tidak boleh mengimpor `core/reports` (batas modul), jadi himpunan awalan yang sama disalin di `cell()`; jam di CSV tetap angka desimal tampilan. |

Tes (`apps/api/cmd/api/attendance_integration_test.go`): `TestAttendanceOldDeviceClockIsFlaggedAndDeviceIsRecorded`, `TestAttendancePastScheduleIsFrozenAndCorrectionResendIsIdempotent`, `TestAttendanceCSVGuardsTabAndCR`; yang lama disesuaikan (hari uji kemarin, jadwal lampau ditanam langsung ke tabel).

## Status perbaikan (broadcast)

Semua temuan broadcast sudah diperbaiki (migrasi `0038_broadcast.sql` diubah di tempat karena belum digabung). Tes: `apps/api/cmd/api/broadcast_review_integration_test.go`, `internal/modules/broadcast/message_test.go` (rotasi kunci), `internal/http/broadcast_consent_json_test.go`, `internal/platform/config/config_test.go`.

| Temuan | Status | Perbaikan |
|---|---|---|
| M2 persetujuan per nomor | Selesai | `broadcast_consents.phone_digits` (nomor ternormalisasi, fungsi SQL `broadcast_wa_phone` sama dengan `waPhone`). `opted_in` hanya berlaku bila sama dengan nomor pelanggan sekarang di segmen, pratinjau, ringkasan, `ClaimPending`, daftar penerima, dan tautan `wa.me`; status tampil `none` sampai setuju lagi; penerima `pending` yang gugur dilewati (`no_consent`). Tes `TestBroadcastConsentIsBoundToThePhone` (format nomor lain tetap sama). |
| M3 pelanggan diarsipkan | Selesai | `ClaimPending` mengembalikan `archived` dan pekerja melewati dengan alasan baru `archived` (ditambahkan ke cek migrasi dan OpenAPI); `opt_out` diterima untuk pelanggan arsip (tautan berhenti dan webhook STOP); `opt_in` untuk arsip 404. Tes `TestBroadcastArchivedCustomers` (pekerja, tautan, staf, STOP). Arsip pelanggan di domain customers tidak diubah (di luar domain ini): penerima `pending`-nya dilewati pekerja saat kirim dan oleh `SkipIneligiblePending`. |
| M4 kunci tautan | Selesai | Rahasia khusus `BROADCAST_TOKEN_SECRET` (min 32 byte, wajib berbeda dari `SESSION_SECRET`, bawaan dev), id kunci `BROADCAST_TOKEN_KEY_ID` (bawaan `k1`) di dalam token, kunci lama `BROADCAST_TOKEN_OLD_KEYS="id:rahasia,..."`. Tautan kunci lama tidak pernah ditolak untuk berhenti; untuk setuju ditolak. Menghapus pasangan mencabut. Rahasia wajib hanya bila modul dikonfigurasi (penyedia, `BROADCAST_WEB_BASE_URL`, atau rahasia); tanpa itu modul menjawab 409 `broadcast_not_configured`. Tes `TestBroadcastLinkKeyRotation`, `TestTokenRotation`, `TestLoadBroadcastToken*`. |
| m1 tautan setuju terlihat kasir | Selesai | `opt_in_link` dan `wa_opt_in_link` hanya untuk `broadcast.manage` (handler, nullable di OpenAPI); kasir tetap bisa mencatat `staff`. UI menyembunyikan tombol kirim/salin tautan. Tes `TestBroadcastConsentLinksAreForManagersOnly`. |
| m2 staf membalik penolakan pelanggan | Selesai | `opt_in` staf ditolak 409 `broadcast_customer_opted_out` bila penolakan bersumber `stop_reply`/`unsubscribe_link`; STOP pelanggan menggantikan penolakan staf; hanya tautan pelanggan yang bisa membalik. Tes `TestBroadcastStaffCannotUndoCustomerStop`. |
| m3 mode manual | Selesai | Endpoint baru `GET /v1/broadcast/campaigns/{id}/recipients/{rid}` membuat tautan dari persetujuan saat diketuk; UI memanggilnya sebelum membuka WhatsApp dan tidak membukanya bila tautan null. `SkipIneligiblePending` dijalankan sebelum `FinishDoneCampaigns` (opt_out, mark-sent, pekerja, Send) sehingga penerima `pending` yang tidak boleh dikirimi tidak menahan kampanye. Tes `TestBroadcastManualLinkRecheckAndFinish`. |

Sisa risiko: `Send` yang berpacu dengan `opt_out` di dua transaksi bisa menyisakan baris `pending` sesaat; ia dilewati pada pemeriksaan berikutnya (pekerja, ketukan tautan, mark-sent) dan tidak pernah dikirim. Pesan `wa.me` yang sudah terlanjur dibuka tidak bisa ditarik server.

## Status perbaikan (akuntansi & pembelian)

Migrasi 0037 (belum digabung) diubah di tempat; 0035 tidak diubah.

| ID | Status | Perbaikan |
|---|---|---|
| m4 | diperbaiki | `legs.plug` mengukur selisihnya; di atas `MaxPlug` (Rp1.000) entri tetap seimbang tetapi keterangannya diawali "[Selisih pembulatan besar RpN]" dan server menulis peringatan `accounting_plug_large` (hanya bila entri benar-benar ditulis). Dipilih menandai, bukan menolak, supaya satu salah petakan tidak menghentikan antrean peristiwa. Tes: `TestPlugIsMeasured`. |
| m5 | diperbaiki | `check ((debit = 0) <> (credit = 0))` dikembalikan; pemicu `accounting_lines_same_tx` menolak baris untuk entri yang bukan dibuat di transaksi yang sama (`xmin = pg_current_xact_id()`). Pembangkit baris uji (`rowgen`) mengisi baris debit lalu `Seed` menambah baris kreditnya di transaksi yang sama. Tes: `TestAccountingLineRules`, isolasi tenant. |
| m6 | diperbaiki | Susulkan mengingat sumber yang tidak menulis entri dalam satu panggilan dan meminta baris lebih banyak, jadi tidak macet. Refund atas pesanan yang tidak punya entri penjualan (sebelum `start_at`) dilewati. Tes: `TestAccountingRefundOfAPreStartSaleIsLeftOut`. Tes macet sungguhan (300 sumber tak-tertulis) tidak ditulis; logikanya diperiksa lewat bacaan kode. |
| m7 | diperbaiki | `paid_at` dibatasi (hari tagihan dibuat sampai sekarang + 5 menit, 422 `invalid_payment`); dengan batas itu tidak ada pembayaran sebelum `start_at` untuk tagihan sesudahnya. Tes: `TestPurchasingReceiptGuards`. |
| m8 | diperbaiki | `reverseEntry` mengambil kunci penasihat per entri asal sebelum `ReversalOf`; yang kedua menunggu lalu melihat pembalikan pertama. Tes: `TestAccountingReversalRace`. |
| m9 | dicatat | Batasan diketahui, tertulis di spek pembelian; riwayat harga pokok tidak dibuat. |
| m10 | diperbaiki | Baris varian diurutkan menurut id sebelum `ReceivePurchase`. Tidak ada tes buntu otomatis. |
| m11 | diperbaiki | Kiriman ulang berbeda isi dijawab 409 `receipt_id_taken`; varian arsip boleh menerima barang pesanan. Tes: `TestPurchasingReceiptGuards`. |
| m14 | diperbaiki dengan cara lain | Bukan seperti `opname_late_sync` (itu untuk gerakan bertanggal sebelum opname yang tiba terlambat): penerimaan ditolak 409 `count_in_progress` selama ada opname draf di outlet itu. Tes: `TestPurchasingReceiptGuards`. |
