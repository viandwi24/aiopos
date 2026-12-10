# Spec: Pesanan, diskon, pajak, batal, refund

| | |
|---|---|
| Kode | `apps/api/internal/core/sales` |
| Fitur | CORE-11, CORE-12, CORE-13, CORE-14, CORE-15, CORE-23, CORE-24, CORE-34 |
| Rujukan | `docs/architecture/data-model.md` · `docs/architecture/offline-sync.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama. Format setiap fitur dijelaskan di `docs/product/feature-catalog.md`.

## Tujuan

Penjualan umum selesai dalam tiga ketukan, dan totalnya identik di perangkat dan server.

## Invarian

1. Uang adalah bilangan bulat rupiah; urutan perhitungan di `docs/architecture/data-model.md` bagian 4, diuji dengan `packages/contracts/test-vectors/money`.
2. Pesanan, baris, pembayaran, dan refund tidak pernah dihapus (ADR-0007).
3. Batal hanya untuk yang belum dibayar; refund hanya untuk yang sudah dibayar.
4. Nomor struk dibuat di perangkat dan mengandung kode perangkat.

## Penjualan dari push: `order.complete`

Kode: `apps/api/internal/core/sales` (`complete.go`, `payload.go`), didaftarkan di `apps/api/cmd/api/main.go`. Ini satu-satunya cara server menerima penjualan; kasir tidak pernah mengirim pesanan setengah jadi (lihat `apps/pos/src/lib/cashier/checkout.ts`).

**Payload** `{ order, lines, discounts, payments }`, nama kolom mengikuti tabel `orders`, `order_lines`, `order_discounts`, `payments` (skema `OrderCompletePayload` di `docs/architecture/openapi.yaml`, tipe TS di `@pos/sync`):
- `order`: `id`, `number`, `channel`, `order_type`, `shift_id` (boleh kosong), tarif yang disalin (`tax_rate_bp`, `tax_inclusive`, `tax_includes_service`, `service_charge_bp`, `rounding_mode`, `rounding_unit`), total yang diklaim perangkat, `created_by`, `created_at`, `closed_at`. Opsional: `service_order_types` (tipe pesanan yang dikenai biaya layanan di keranjang itu; tanpanya server memakai pengaturan usaha saat ini).
- `lines`: hanya baris aktif. `id`, `variant_id`, `product_name`, `variant_name`, `category_id`, `qty` (desimal, paling banyak tiga angka di belakang koma), `unit_price`, `tax_exempt`, `note`, `created_at`, dan opsional `modifiers`, `modifiers_total`, `line_discount`, `order_discount_alloc`.
- `discounts` (CORE-12): baris `order_discounts` yang dibuat kasir: `id`, `order_line_id` (kosong = diskon pesanan), `kind` (`percent` dalam basis poin 1–10.000, atau `amount` dalam rupiah), `value`, `amount` (klaim), `reason`, `created_by` (pemberi; kosong = pembuat pesanan), `created_at`. Paling banyak satu per baris dan satu untuk pesanan. Jika `discounts` dikirim (walau kosong) inilah sumber kebenaran dan `line_discount`/`order_discount_alloc` di baris hanya klaim; aplikasi lama tanpa `discounts` diproses seperti sebelum CORE-12 (aturan 7).
- `payments` (CORE-18, CORE-19): satu atau lebih, `method_code` = kode metode usaha (entitas sinkron `payment_method`). Tunai (`cash`) wajib `tendered` dan `change_due`; metode manual (kartu, transfer, metode buatan pemilik) hanya `amount` dan `reference` opsional (paling panjang 100), tanpa kembalian. Kasbon (metode jenis `receivable`, CORE-20) hanya `amount` dan `due_date` (YYYY-MM-DD) dan mewajibkan `customer_id` di `order`; id pembayaran kasbon menjadi id kasbon (aturan lengkap `docs/specs/customers.md`). QRIS (metode jenis `qris`) hanya `amount`, `intent_id` (tagihan yang server lihat sudah dibayar) dan `reference` opsional; tanpa intent yang `captured` dengan nominal sama dan belum dipakai, penjualan ditolak `qris_intent_invalid` atau `qris_intent_used` (`docs/specs/payments.md` CORE-17 aturan server 7). Berlaku juga untuk `order.add_payment`.
- `customer_id` di `order` (opsional, CORE-30): pelanggan penjualan. Pelanggan yang tidak dikenal server tanpa kasbon: disimpan tanpa tautan, ditandai `customer_unknown`.
- Persetujuan supervisor untuk diskon di atas batas tidak ada di payload, tetapi di amplop mutasi (`approvals`, izin `order.discount`, `target_id` = id diskon; kontraknya di `docs/specs/staff.md`).

**Aturan server**
1. Usaha, outlet, dan perangkat selalu dari token perangkat. Payload yang menyebut yang lain ditolak `wrong_scope`.
2. Server menghitung ulang semua total dengan `core/sales/money` dari tarif yang disalin di pesanan. Angka server yang disimpan; selisih dengan klaim perangkat menandai `orders.total_mismatch` dan jawaban `needs_review`.
3. Tepat sekali: `sync_receipts` menjawab `duplicate` untuk mutasi yang sama; penjualan yang sama dalam mutasi lain (id pesanan sudah ada) tidak menulis apa pun lagi dan tidak menerbitkan kejadian lagi. Dua mutasi serentak untuk satu pesanan menghasilkan satu pesanan.
4. Nomor struk dari perangkat dipakai apa adanya. Nomor yang tidak diawali `{kode outlet}-{kode perangkat}-` ditandai `number_foreign`. Nomor yang sudah dipakai pesanan lain disimpan dengan akhiran `~{8 huruf id}` dan ditandai `number_conflict`; nomor asli ada di `ext.claimed_number`.
5. Pelaku (`actor_id`) harus anggota usaha, kalau tidak ditolak `unknown_actor`. Uang sudah berpindah, jadi kasir yang sudah dinonaktifkan (`actor_disabled`), tidak boleh bekerja di outlet itu (`actor_outlet`), atau tidak punya izin `order.create` (`actor_permission`) tetap diterima dan ditandai.
6. Shift: jika `shift_id` dikenal server (milik perangkat ini), pesanan dan pembayaran terhubung ke shift itu. Jika belum (mutasi `shift.open` belum diterapkan), penjualan tetap diterima tanpa tautan dan `ext.claimed_shift_id` menyimpan klaimnya.
7. Diskon (CORE-12): setiap baris `discounts` dihitung ulang dengan `core/sales/money` (persen atau nominal, seperti dibuat kasir) dan disimpan di `order_discounts` dengan nominal hitungan server. Batas: pemberi boleh sampai `memberships.discount_limit_bp` miliknya (`money.DiscountWithinLimit`; dasar diskon baris = bruto baris, dasar diskon pesanan = subtotal). Di atas batas: mutasi harus membawa persetujuan `order.discount` untuk diskon itu dari anggota yang batasnya sendiri paling sedikit `money.DiscountBP` (diperiksa `core/staff/api.Require`, dicatat di `approvals`, `order_discounts.approved_by` dan `approval_id`). Tanpa persetujuan sah penjualan tetap disimpan dan ditandai `discount_unapproved`; tanpa alasan `discount_no_reason`; penyetuju yang sudah kehilangan haknya `approver_changed`. Payload tanpa `discounts` (aplikasi lama): nominal di baris diambil sebagai klaim dan ditandai `discount_unverified`.
8. Pembayaran kurang dari total ditandai `payment_short`, lebih dari total `payment_over` (hanya tunai yang boleh lebih, sebagai kembalian, dan kembalian tidak masuk `amount`). Tunai dengan `tendered - change_due` yang tidak sama dengan `amount` ditandai `cash_inconsistent`. Metode yang sudah dimatikan pemilik tetap diterima dan ditandai `method_disabled`. Metode yang tidak dimiliki usaha ditolak `unsupported_payment`; metode non-tunai dengan `change_due` selain 0 ditolak `invalid_payload`.
9. Setelah tersimpan, server menerbitkan `order.paid` (satu) dan `payment.captured` (satu per pembayaran) ke outbox dalam transaksi yang sama.
10. `cost_snapshot` baris diambil dari `product_variants.cost` saat penjualan diterapkan.

**Ditolak** (`rejected`, tidak ada yang tertulis, perangkat menyimpannya di "Perlu ditinjau"): `invalid_payload` (juga diskon yang menunjuk baris lain, lebih dari satu diskon per baris atau pesanan, nilai di luar batas), `no_lines`, `no_payments`, `invalid_quantity`, `amount_too_large` (subtotal di atas Rp2 miliar), `unsupported_payment`, `wrong_scope`, `unknown_actor`, `unknown_variant`, `order_id_taken`, `line_id_taken`, `discount_id_taken`, `payment_id_taken`, `payment_wrong_order`; untuk kasbon: `customer_required`, `unknown_customer`, `due_date_required`, `receivable_multiple`, `receivable_id_taken`, `customer_archived` (pelanggan diarsipkan), `receivable_over_total` (kasbon lebih besar dari total pesanan).

**Perlu ditinjau** (`needs_review`, tersimpan; kode pertama menurut urutan ini menjadi jawaban, semuanya di `orders.ext.review`): `total_mismatch`, `payment_short`, `payment_over`, `actor_disabled`, `actor_outlet`, `actor_permission`, `discount_unapproved`, `discount_no_reason`, `approver_changed`, `discount_unverified`, `fee_flag_mismatch`, `method_disabled`, `creator_unknown`, `number_conflict`, `number_foreign`, `cash_inconsistent`, `receivable_over_limit` (kasbon di atas batas tanpa persetujuan sah), `customer_unknown`.

**Belum ada di server (dicatat, bukan kelalaian):** pesanan belum punya `Reader` untuk pull (perangkat lain belum melihat penjualan ini), dan `shift.open` dikerjakan di #27.

## Batal dari push: `order.void` (CORE-23)

Kode: `apps/api/internal/core/sales/void.go`, didaftarkan di `apps/api/cmd/api/main.go`.

**Payload** (skema `OrderVoidPayload`, tipe TS `OrderVoidPayload` di `@pos/sync`): `{ order_id, line_ids?, reason_code, reason_note?, voided_at? }`.
- Tanpa `line_ids`: seluruh pesanan terbuka dibatalkan (izin `order.void`). Dengan `line_ids` (1–500): hanya baris itu (izin `order.line.void`). Item keranjang yang belum disimpan tidak pernah sampai ke server (aturan 1).
- `reason_code`: `customer_cancelled` (pelanggan batal), `wrong_input` (salah input), `out_of_stock` (barang habis), `other` (lainnya, wajib `reason_note`). `reason_note` paling panjang 200. Daftar ini asumsi (`docs/PROJECT.md`).
- Persetujuan supervisor di amplop mutasi (`approvals`, izin `order.void` atau `order.line.void`, `target_id` = id pesanan, juga untuk batal baris) atau bentuk lama `approved_by`; diperiksa `core/staff/api.Authorize`.

**Aturan server**
1. Pesanan dicari di usaha token dan dikunci (`for update`); pesanan outlet lain ditolak `wrong_scope`, yang tidak ada `unknown_order`.
2. Pesanan `paid`, `partially_refunded`, `refunded` ditolak `order_paid` (aturan 4: refund). Pesanan terbuka yang sudah menerima pembayaran (`paid_total` > 0) tidak bisa dibatalkan seluruhnya (`order_has_payments`). Batal baris yang membuat total di bawah `paid_total` ditolak `void_below_paid`. Pesanan yang tidak terbuka (misalnya induk split berstatus `split`) ditolak `order_not_open`.
3. Tepat sekali: pesanan atau baris yang sudah `voided` dijawab `applied` tanpa menulis apa pun dan tanpa kejadian kedua.
4. Batal tidak menghapus: pesanan dan semua baris aktifnya (atau baris yang diminta) menjadi `voided` dengan `voided_by` (pelaku), `void_approved_by` (penyetuju, kosong bila pelaku sendiri memegang izin), `void_reason`, `void_reason_note`, `voided_at` (migrasi 0016). Batal baris menghitung ulang tagihan terbuka dari baris aktif yang tersisa dengan `core/sales/money` dan tarif yang disalin (diskon pesanan dibagi ulang; `order_discounts.amount` tidak diubah).
5. Ditulis ke `audit_log` (`order.voided` / `order.line_voided`) dan diterbitkan kejadian `order.voided` / `order.line_voided` (`docs/architecture/events.md`).
6. Stok (`docs/specs/stock.md`): penjualan mengurangi stok saat lunas (`order.paid`), jadi pesanan terbuka yang dibatalkan belum mengurangi apa pun. Pelanggan stok tetap membaca `order.voided` / `order.line_voided` dan menulis gerakan `void` baru untuk baris batal yang pernah mengurangi stok (ADR-0008), tidak mengubah yang lama.

**Ditolak**: `invalid_payload`, `wrong_scope`, `unknown_actor`, `unknown_order`, `unknown_line`, `order_paid`, `order_has_payments`, `order_not_open`, `void_below_paid`, dan dari persetujuan `approval_required`, `approver_invalid`, `approval_mismatch`, `approval_reused`. **Perlu ditinjau**: `actor_disabled`, `actor_outlet`, `approver_changed`.

## Refund dari push: `refund.create` (CORE-24)

Kode: `apps/api/internal/core/sales/refund.go`, hitungan `apps/api/internal/core/sales/money/refund.go` (kembar `refundOrder`/`splitRefund` di `@pos/contracts`, vektor V11, V12, V15 sampai V17).

**Payload** (skema `RefundCreatePayload`, tipe TS di `@pos/sync`): `{ refund, lines, payments }`.
- `refund`: `id` (UUIDv7 perangkat), `order_id`, `shift_id` (shift yang sedang terbuka di perangkat; wajib bila ada uang tunai keluar), `reason_code` (`returned`, `wrong_order`, `overpaid`, `other` + `reason_note` wajib), `restock` (bawaan benar), `total` (klaim), `created_at`.
- `lines` (1–500): `id`, `order_line_id`, `qty` (desimal, tiga angka di belakang koma). Satu baris pesanan paling banyak sekali per refund.
- `payments` (1–10): `id`, `method_code` (metode usaha; tunai `cash`, metode manual, QRIS dicatat sebagai pengembalian manual), `amount`, `reference` opsional. Bawaannya di perangkat `splitRefund(total, dibayar per pembayaran)`: proporsional ke pembayaran asal; kasir boleh memilih lain (aturan 3).
- Persetujuan: izin `order.refund`, `target_id` = id refund. Pelaku yang memegang izin itu sendiri dicatat sebagai `approved_by`.

**Aturan server**
1. Hanya pesanan `paid` atau `partially_refunded` di outlet perangkat (`order_not_paid`, `order_refunded`, `wrong_scope`, `unknown_order`). Pesanan dikunci selama transaksi, jadi dua refund serentak dihitung berurutan.
2. Nilai dihitung server (`money.Refund`, data-model bagian 4.3) dari `order_lines.net` dan refund sebelumnya: nilai baris kumulatif `rhu(net, qty_kumulatif, qty)`, biaya layanan dan pajak proporsional kumulatif, pembulatan pesanan dibagi ke baris sesuai net (sisa terbesar, seri ke baris lebih awal) dan setiap refund mengembalikan bagian baris yang direfund (ADR 0021), sehingga refund sebagian tidak melebihi sisa yang dibayar dan refund semua baris sama persis dengan total yang dibayar. Jumlah melebihi sisa baris ditolak `refund_exceeds_qty`; nilai Rp0 ditolak `nothing_to_refund`.
3. Nilai hitungan server dan uang yang dikembalikan perangkat (jumlah `payments`) tidak boleh melebihi `paid_total - refunded_total` (`refund_exceeds_paid`; batasan `orders_refund_within_paid` juga di database). Klaim `total` yang berbeda ditandai `total_mismatch`; uang keluar yang tidak sama dengan nilai server ditandai `payment_mismatch` (refund tetap disimpan dengan nilai server, pembayaran keluar apa adanya).
4. Tunai keluar dari laci shift yang terbuka di perangkat saat refund (aturan 6): `shift_id` harus shift perangkat ini (`unknown_shift`), belum ditutup bila ada tunai (`shift_closed`), dan wajib bila ada tunai (`no_shift`). `refund_payments` tunai mengurangi kas seharusnya shift itu (`docs/specs/cash.md`).
5. Metode harus milik usaha (`unsupported_payment`; kasbon ditolak); metode yang sudah dimatikan ditandai `method_disabled`. Semua `refund_payments.manual = true` di MVP.
6. Tersimpan: `refunds` (dengan `lines_amount`, `service_charge`, `tax`, `rounding`, `approval_id`, `ext.claimed_total`), `refund_lines` (jumlah, nilai, pajak per baris), `refund_payments`; ketiganya hanya bertambah (pemicu `forbid_change`). Pesanan hanya mendapat `refunded_total` baru dan status `partially_refunded` atau `refunded` (semua baris habis direfund).
7. Tepat sekali: refund dengan id yang sudah ada untuk pesanan yang sama dijawab `applied` tanpa menulis; untuk pesanan lain `refund_id_taken`. Jawaban membawa `refund_total` dan `order_status`.
8. Ditulis ke `audit_log` (`refund.created`) dan kejadian `refund.created`. Dengan `restock` benar, pelanggan stok menulis satu gerakan `refund` per baris refund yang penjualannya mengurangi stok (`docs/specs/stock.md`); `restock` salah (barang rusak) tidak mengembalikan stok.
9. Laporan penjualan menghitung refund pada tanggal refund di outlet yang me-refund (`docs/specs/reports.md`). Admin melihat refund di `GET /v1/orders/{order_id}` (baris, pembayaran keluar, pelaku, penyetuju, rincian). Refund dari admin web belum ada: refund selalu dari kasir (asumsi di `docs/PROJECT.md`).

**Ditolak**: `invalid_payload`, `invalid_quantity`, `wrong_scope`, `unknown_actor`, `unknown_order`, `unknown_line`, `order_not_paid`, `order_refunded`, `refund_id_taken`, `line_id_taken`, `payment_id_taken`, `refund_exceeds_qty`, `refund_exceeds_paid`, `nothing_to_refund`, `unsupported_payment`, `no_shift`, `unknown_shift`, `shift_closed`, dan kode persetujuan. **Perlu ditinjau** (urutan jawaban): `actor_disabled`, `actor_outlet`, `approver_changed`, `method_disabled`, `total_mismatch`, `payment_mismatch`.

## Tagihan terbuka lewat sinkron (CORE-14, CORE-15, US-144)

Kode: `apps/api/internal/core/sales/openbill*.go`, `split.go`, `add_payment.go`, `claims.go`; hitungan split `apps/api/internal/core/sales/money/split.go` (kembar `splitItems`/`checkSplit`/`splitEqual` di `@pos/contracts`, vektor V13, V14, V18, V19; ADR-0022); stream `apps/api/internal/platform/stream`. Migrasi 0015. Tipe TS di `@pos/sync` (`openbills.ts`).

**Mutasi**
- `order.save_open` `{ order, lines }` (skema `OrderSaveOpenPayload`): `order` memakai kolom `order.complete` (total diabaikan) dan `label` wajib (aturan 1). Pesanan baru: disimpan `open` dengan nomor struk perangkat (pemeriksaan nomor sama dengan `order.complete`) dan tarif yang disalin. Pesanan yang sudah ada: hanya baris dengan id baru yang ditambahkan; label menurut yang terakhir (`created_at` mutasi). Kirim ulang tidak menggandakan apa pun.
- `order.lines_changed` `{ order_id, ops }` (skema `OrderLinesChangedPayload`, 1–200 operasi): `add` (`line`), `qty` (`line_id`, `qty`, `reason`), `note` (`line_id`, `note`), `label` (`label`), masing-masing dengan `at` (waktu di perangkat; kosong = `created_at` mutasi).
- `order.split` `{ order_id, children[] }` (skema `OrderSplitPayload`): split per item (aturan CORE-15 nomor 2).
- `order.add_payment` `{ order_id, shift_id?, payment }` (skema `OrderAddPaymentPayload`): satu pembayaran sebagian (bagi rata atau nominal bebas, CORE-15 aturan 3).
- Membayar tagihan terbuka tetap `order.complete` dengan id pesanan yang sama.

**Aturan server**
1. Penggabungan per baris (offline-sync.md bagian 5): baris dengan id baru selalu ditambahkan. `qty`, `note`, dan `label` dibandingkan dengan waktu perubahan terakhir yang tersimpan (`order_lines.qty_at`, `note_at`, `orders.label_at`); yang lebih tua tidak diterapkan dan id barisnya dikembalikan di jawaban `stale_line_ids` (mutasi tetap `applied`). Setiap operasi dicatat di `order_line_changes` (hanya bertambah, `outcome` `applied`/`stale`/`ignored`).
2. Mengurangi jumlah baris yang tersimpan adalah batal sebagian: wajib `reason` (`reason_required`) dan izin `order.line.void` (atau persetujuan di amplop, `target_id` = id baris). Menambah jumlah tidak butuh izin. Membatalkan baris seluruhnya **tidak** lewat `order.lines_changed`, tetapi `order.void` dengan `line_ids` (CORE-23); perubahan pada baris yang sudah dibatalkan diabaikan dan ditandai `line_voided`.
3. Setiap perubahan menghitung ulang tagihan dengan `core/sales/money` dari baris aktif dan tarif yang disalin (termasuk `rounding_adjust` anak split).
4. Baris yang tiba setelah tagihan dibayar, dibagi, atau dibatalkan tidak hilang: masuk ke tagihan lanjutan berlabel sama (id turunan dari tagihan asal, nomor `<nomor asal>~T`, `ext.carried_from`), ditandai `added_after_paid` (tagihan dibayar) atau `added_after_close`; jawaban membawa `moved_to_order_id`. Perubahan `qty`/`note`/`label` pada tagihan tertutup diabaikan dan ditandai `order_closed`.
5. `order.complete` untuk tagihan terbuka: baris yang dilihat pembayar dibayar dengan jumlah dan harga yang ia kirim; baris yang dibatalkan di tablet lain sementara itu ikut dibayar dan menjadi `active` lagi (kolom batal dikosongkan, batal yang dikalahkan disimpan di `order_lines.ext.void_overruled` dan tetap di log audit), ditandai `open_bill_changed`; baris yang ada di server tetapi tidak di payload pindah ke tagihan lanjutan (`added_after_paid`). Pembayaran sebagian yang sudah tercatat boleh dicantumkan lagi (dihitung sekali). Pesanan yang sudah ditutup dan dibayar lagi: uang dicatat dan ditandai `double_payment` (atau `paid_after_close` bila tagihan dibagi atau dibatalkan); kode ini di `orders.ext.late_review`.
6. `order.add_payment`: masuk ke shift perangkat pembayar (`shift_id`, aturan "pembayaran milik shift saat dibayar"). Tagihan tetap terbuka; jumlah dibayar tidak menutup tagihan (pakai `order.complete`). Pembayaran yang membuat `paid_total` melebihi total tagihan tidak ditolak (uang sudah diterima, mungkin offline atau dua tablet bersamaan): dicatat dan ditandai `payment_over` (kode yang sama dengan penjualan yang dibayar lebih), disimpan di `orders.ext.late_review`.
7. Split per item: `checkSplit` harus lolos (`invalid_split`), baris dan jumlah harus sama dengan keadaan server (`open_bill_changed`), tagihan belum menerima pembayaran (`order_partially_paid`, CORE-15 aturan 5), tanpa diskon. Anak menjadi tagihan terbuka dengan `parent_order_id`, label `<label> (i/n)` bila kosong, dan `rounding_adjust` sehingga jumlah total anak sama persis dengan induk: selisih dibagi ke semua anak berbobot total anak, sisa terbesar, seri ke anak lebih awal, tidak ada anak di bawah nol (ADR-0022). Pemeriksaan jumlah tetap ada sebagai jaring pengaman (`invalid_split` bila tetap berbeda). Induk berstatus `split` dan tidak dihitung laporan. Jawaban `children[]` `{order_id, number, total, rounding_adjust}`.
8. Batal baris (`order.void` dengan `line_ids`) atau mengurangi jumlah (`order.lines_changed` op `qty`) pada tagihan yang sudah menerima pembayaran sebagian tidak boleh membuat total di bawah yang sudah dibayar: ditolak `void_below_paid`. Uang yang sudah masuk dikembalikan lewat refund setelah tagihan dibayar.
9. Tanda "sedang dibuka" (aturan 5): `POST /v1/open-orders/{order_id}/claim` (perpanjang setiap menit, habis 2 menit) dan `DELETE` untuk melepas; disimpan di `open_order_claims`. Dua perangkat yang mengambil bersamaan: yang kalah menerima `device_id`/`device_code` pemenang (tanda dibaca lagi setelah sisipan menunggu pemenang commit). Tanda bersifat nasihat: server tidak menolak pembayaran dari perangkat lain (offline tidak bisa memeriksa), tetapi menandai pembayaran ganda.
10. Pull: entitas `open_order` (skema `OpenOrder`) untuk tagihan terbuka outlet perangkat, termasuk pemegang tanda. Pemicu `orders_open_change_log` menulis `change_log` setiap tagihan terbuka berubah; tagihan yang meninggalkan `open` dikirim sebagai `archive`.
11. SSE `GET /v1/stream` (US-144): token perangkat, hanya usaha dan outlet perangkat. Setiap baris `change_log` mengirim `change {entity}` lewat `pg_notify` setelah commit; tanda mengirim `open_order.claim`. Bentuk kejadian di OpenAPI `/stream`. Batas: paling banyak 3 stream per perangkat (stream ke-4 menutup yang terlama dengan `bye {reason: "replaced"}`) dan 5.000 per instans API (di atasnya 503 `stream_busy`), konstanta `stream.MaxStreamsPerDevice` dan `stream.MaxStreams`. Saat server berhenti, semua stream ditutup dengan `bye {reason: "shutdown"}` sebelum `http.Server.Shutdown`, supaya penghentian tidak menunggu batas waktu.

**Ditolak**: `invalid_payload`, `wrong_scope`, `unknown_actor`, `unknown_order`, `unknown_line`, `unknown_variant`, `order_not_open`, `reason_required`, `void_below_paid`, `invalid_split`, `open_bill_changed`, `order_partially_paid`, `order_id_taken`, `line_id_taken`, `payment_id_taken`, `payment_wrong_order`, `unsupported_payment`, `invalid_quantity`, `no_lines`, `amount_too_large`, kode persetujuan (daftar lengkap `OPEN_BILL_REJECT_CODES` di `@pos/sync`, diuji terhadap kode Go). **Perlu ditinjau** (urutan jawaban, mendahului kode `order.complete`): `added_after_paid`, `added_after_close`, `order_closed`, `line_voided`, `double_payment`, `paid_after_close`, `open_bill_changed`, `payment_over`, lalu kode pelaku dan nomor.

## Gotcha

_Belum ada. Tambahkan satu baris setiap kali agent atau orang salah di modul ini; jika terulang, ganti dengan tes atau lint lalu hapus barisnya._

## Fitur

### CORE-11 · Keranjang dan transaksi

**Tujuan.** Penjualan umum selesai dalam tiga ketukan.

**Aturan bisnis**
1. Grid produk per kategori, kolom cari, dan pindai barcode lewat kamera atau pemindai eksternal.
2. Ketuk produk menambah satu. Ketuk lagi menambah jumlah. Jumlah bisa desimal untuk produk timbang (tiga angka di belakang koma).
3. Setiap baris punya catatan bebas, misalnya "es terpisah".
4. Pesanan dibuat saat item pertama masuk, disimpan lokal seketika, dan bertahan jika aplikasi tertutup.
5. Nomor struk dibuat di perangkat dengan format `{kode outlet}-{kode perangkat}-{YYMMDD}-{urut}`, misalnya `KMG-K1-261206-0042`. Urutan direset tiap hari per perangkat.
6. Tipe pesanan (di tempat, bawa pulang, antar) dan kanal (kasir) dicatat. Pemilih tipe pesanan (`order_types_enabled`) bawaannya mati untuk usaha retail, jasa, dan lainnya, dan menyala untuk kafe dan restoran, mengikuti jenis usaha saat usaha dibuat (`docs/specs/tenancy.md` CORE-02). Pemilik bisa mengubahnya di Pengaturan.

**Kriteria terima**
- [ ] Menjual satu produk tanpa opsi dengan pembayaran uang pas membutuhkan tiga ketukan: produk, Bayar, Uang pas.
- [ ] Menutup paksa aplikasi lalu membukanya lagi mengembalikan keranjang yang sedang dibuat.
- [ ] Dua perangkat di outlet yang sama tidak pernah menghasilkan nomor struk yang sama, termasuk saat offline.
- [ ] Pemindai keyboard yang mengirim kode + Enter menambahkan produk dengan SKU atau barcode itu ke keranjang; kode yang tidak dikenal menampilkan pesan dan tidak menambah apa pun.
- [ ] Pindai lewat kamera diuji manual saja (tanpa perangkat nyata).

### CORE-12 · Diskon

**Tujuan.** Diskon tercatat, terbatas, dan bisa dilacak.

**Aturan bisnis**
1. Diskon per baris atau per pesanan, dalam persen atau nominal.
2. Diskon pesanan dibagi ke setiap baris secara proporsional untuk keperluan laporan per produk.
3. Batas diskon tanpa persetujuan diatur per peran. Bawaan: kasir 0%, supervisor 20%, manajer 50%, pemilik 100%; pemilik bisa mengubahnya (`memberships.discount_limit_bp`). Di atas batas memerlukan persetujuan supervisor (CORE-07). Penyetuju harus punya batas diskon sama dengan atau di atas diskon yang diminta.
4. Diskon wajib punya alasan jika memerlukan persetujuan.
5. Diskon tidak boleh membuat total baris negatif.

**Server** (US-054): diskon tiba sebagai baris `discounts` di `order.complete` dan diperiksa seperti aturan 7 di atas. Perangkat memakai `computeOrder`, `discountWithinLimit`, dan `discountBp` dari `@pos/contracts` (kembar `core/sales/money`, vektor V6, V7, V10) untuk menentukan kapan meminta PIN supervisor dan berapa batas minimal penyetuju.

**Kriteria terima**
- [ ] Diskon pesanan 10% atas dua baris Rp20.000 dan Rp30.000 tercatat sebagai Rp2.000 dan Rp3.000 per baris.
- [ ] Laporan diskon menampilkan pelaku, penyetuju, dan alasan.
- [ ] Batas bawaan berlaku: diskon 5% oleh kasir meminta persetujuan supervisor; diskon 20% oleh supervisor tidak; 21% oleh supervisor meminta persetujuan. Batas yang diubah pemilik langsung berlaku.

**Diskon siap pakai (PAR-02).** Pemilik atau manajer (`discount.manage`) menyiapkan daftar diskon bernama, misalnya "Member 10%" atau "Potongan Rp5.000", dan kasir memilihnya dengan satu ketukan di dialog diskon. Preset hanya mengisi diskon biasa; tidak mengubah cara satu rupiah pun dihitung (tidak ada vektor uang baru).
1. Tabel `discount_presets` (migrasi 0044): `id` (UUIDv7), `business_id`, `name` (1 sampai 60 karakter, unik per usaha tanpa membedakan huruf besar kecil di antara yang belum diarsipkan), `kind` (`percent` atau `amount`), `value` (persen dalam basis poin 1 sampai 10.000, atau rupiah bulat paling sedikit 1, satuan yang sama dengan `order_discounts.value`), `scope` (`order`, `line`, atau `both`), `enabled`, `sort`, `archived_at`. RLS per usaha. Tidak pernah dihapus: pemicu menolak `delete`; "arsipkan" mengisi `archived_at` dan membebaskan namanya.
2. Admin (`/v1/discount-presets`, izin `discount.manage`: pemilik dan manajer): daftar, tambah, ubah (nama, jenis, nilai, cakupan, `enabled`), urutkan (`PUT /order` memuat semua preset yang belum diarsipkan tepat sekali), arsipkan (`POST /{id}/archive`). Paling banyak 50 (409 `discount_preset_limit`); nama kembar 409 `discount_preset_name_taken`; urutan salah 422 `discount_preset_order_mismatch`; tidak ditemukan 404 `discount_preset_not_found`. Nilai yang tidak akan diterima CORE-12 (persen di atas 100, nol) 422. Setiap perubahan menulis audit `discount.preset_created`, `discount.preset_updated`, `discount.preset_archived` (dan `discount.preset_reordered`) dan `change_log` entitas `discount_preset` di transaksi yang sama. Halaman admin: `/admin/pengaturan`, tab "Diskon" (tampil untuk pemilik, seperti tab lain di halaman itu).
3. Sinkron: entitas `discount_preset` (`DeviceDiscountPreset`: `id`, `name`, `kind`, `value`, `scope`, `sort`), hanya yang `enabled` dan belum diarsipkan; yang dimatikan atau diarsipkan tiba sebagai `archive`. Perangkat menyimpannya di tabel lokal `discount_presets` (versi basis data lokal 13). Tidak ada mutasi baru: preset tidak pernah dikirim balik.
4. Kasir: dialog diskon (baris atau pesanan) menampilkan daftar preset yang cocok dengan cakupan di atas ketikan manual. Mengetuk preset mengisi jenis, nilai, dan alasan `preset:<nama>` (dipotong 200 karakter); kasir lalu mengetuk "Pasang diskon" (dua ketukan dari dialog). Mengubah jenis atau nilai sesudahnya membuatnya diskon manual biasa dan alasan otomatis dibuang. Batas diskon pemberi dan PIN supervisor berjalan persis seperti diskon yang diketik (aturan 3 dan 4 CORE-12); alasan `preset:` sudah terisi, jadi syarat "alasan wajib" terpenuhi tanpa mengetik. Bila belum ada preset aktif, dialog identik dengan sebelumnya.
5. Server tidak membaca `discount_presets` saat memeriksa penjualan. Diskon tiba sebagai baris `discounts` biasa dan diperiksa seperti aturan 7 `order.complete`; awalan `preset:` tidak memberi kewenangan apa pun (berbeda dari `modul:` yang diverifikasi server). Preset yang kemudian diubah, dimatikan, atau diarsipkan tidak mengubah penjualan lama (nilai dan alasan sudah tercatat di `order_discounts`). Laporan dan rincian pesanan menampilkan alasan `preset:<nama>` seperti alasan lain.

**Data demo (untuk PAR-25).** Usaha demo punya 4 preset aktif: "Member 10%" (`percent`, 1000, cakupan `both`), "Promo Akhir Pekan 15%" (`percent`, 1500, `order`), "Potongan Rp5.000" (`amount`, 5000, `order`), "Voucher Rp10.000" (`amount`, 10000, `both`), berurutan seperti itu.

**Kriteria terima PAR-02**
- [ ] Kasir memilih "Member 10%" dalam dua ketukan dari dialog diskon; totalnya sama dengan diskon 10% yang diketik.
- [ ] Diskon preset di atas batas kasir tetap meminta PIN supervisor; alasan `preset:Member 10%` tercatat di `order_discounts` dan tampil di rincian pesanan.
- [ ] Tanpa preset aktif, dialog diskon tidak berubah. Preset yang dimatikan atau diarsipkan hilang dari dialog pada sinkron berikutnya.
- [ ] Usaha lain tidak bisa membaca atau mengubah preset usaha ini (RLS); tidak ada vektor uang yang berubah.

### CORE-13 · Pajak, biaya layanan, dan pembulatan

**Tujuan.** Total sesuai aturan usaha, dan sama persis di perangkat dan di server.

**Aturan bisnis**
1. Satu tarif pajak per usaha, dalam basis poin (1.100 = 11%). Mode harga sudah termasuk pajak atau belum, diatur per usaha.
2. Biaya layanan dalam persen, bisa dinyalakan per usaha, dan bisa dimatikan per tipe pesanan (misalnya tidak untuk bawa pulang).
3. Pengaturan "pajak dihitung dari subtotal plus biaya layanan" tersedia karena praktiknya berbeda antar daerah.
4. Pembulatan total: mati, ke bawah, ke atas, atau terdekat, dengan satuan Rp100, Rp500, atau Rp1.000. Selisih pembulatan dicatat sebagai baris terpisah.
5. Urutan perhitungan, dan aturan pembulatan rupiah di setiap langkah, ditetapkan di `docs/architecture/data-model.md` bagian 4. Server dan perangkat memakai vektor uji yang sama.
6. Tarif pajak dan biaya layanan disalin ke pesanan saat pesanan dibuat. Perubahan pengaturan tidak mengubah pesanan yang sudah ada.

**Kriteria terima**
- [ ] Seluruh vektor uji perhitungan menghasilkan angka yang sama di Go dan di TypeScript.
- [ ] Usaha dengan dua pajak dan satu biaya mendapat total yang sama di kasir dan di server, dan refund mengembalikan pajak dan biaya proporsional (PAR-16).
- [ ] Struk menampilkan subtotal, diskon, biaya layanan, pajak, pembulatan, dan total dalam urutan itu.
- [ ] Produk bebas pajak tidak dikenai pajak, baik dalam mode termasuk maupun belum termasuk pajak.

**Server** (US-055, US-056): pengaturan ada di `GET/PATCH /v1/settings` (`tax_rate_bp`, `tax_inclusive`, `tax_includes_service`, `service_charge_bp`, `service_order_types`, `rounding_mode`, `rounding_unit`, `order_types_enabled`) dan sampai ke tablet lewat entitas sinkron `settings`. Bawaan usaha baru: pajak 0, biaya layanan 0, pembulatan mati (Q9); tidak ada tarif pajak di kode. Biaya layanan berlaku hanya bila pesanan punya `order_type` yang ada di `service_order_types` (`money.ServiceApplies`; pesanan tanpa tipe tidak dikenai). Urutan langkah: diskon baris, diskon pesanan, biaya layanan, pajak, pembulatan (`docs/architecture/data-model.md` bagian 4).

**Pajak ganda dan biaya tambahan (PAR-16).** Usaha yang memungut lebih dari satu pajak, atau biaya bernama di luar harga barang, mengaturnya di Pengaturan > Uang. Tanpa pengaturan itu semuanya persis seperti aturan 1 sampai 6 di atas (semua vektor lama tetap lulus tanpa diubah).
7. **Pajak tambahan.** Daftar pajak bernama (paling banyak 5 selain pajak bawaan; pajak bawaan tetap `tax_rate_bp` dan kini punya nama, bawaan "Pajak"). Tiap pajak dihitung dari dasar kena pajak yang sama. Pajak bertanda `compound` dihitung dari dasar ditambah semua pajak yang tertulis sebelumnya. `compound` ditolak (server) dan diabaikan (hitungan) bila harga sudah termasuk pajak. Tidak ada tarif bawaan; pemilik mengisinya sendiri (aturan keras 8).
8. **Biaya tambahan.** Daftar biaya bernama (paling banyak 10): `kind` `percent` (basis poin dari dasar `S − D`, dibulatkan setengah ke atas) atau `amount` (rupiah tetap per pesanan), `taxable` (ikut dasar kena pajak) dan `order_types` (kosong = semua pesanan, termasuk yang tanpa tipe). Dihitung setelah biaya layanan dan sebelum pajak; pesanan tanpa baris aktif tidak dikenai biaya.
9. **Salinan di pesanan.** Pesanan menyalin daftar pajak dan biaya yang dipakai (aturan 6): kasir mengirim `taxes` dan `fees` pada pesanan, tagihan terbuka menyimpannya di `orders.ext`, struk dan refund memakai salinan itu, bukan pengaturan saat ini. Jumlah per pajak dan per biaya tersimpan di `orders.charges` (jsonb), jumlah biaya di `orders.fee_total`, dan `orders.tax_total` tetap jumlah semua pajak. Bayar sekarang lewat QR (PAR-11) memakai blok tarif yang dipakai saat total dikutip, jadi tagihan di kasir sama dengan yang dibayar tamu walau pengaturan berubah sesudahnya.
10. **Refund.** Tiap pajak dan tiap biaya dikembalikan proporsional terhadap nilai baris yang direfund, kumulatif dengan aturan sisa yang sama dengan pajak tunggal; refund penuh selalu mengembalikan tepat yang dibayar. Rinciannya di `refunds.fee_total` dan `refunds.charges`.
11b. **Biaya khusus barang bertanda (`applies_to` `product_flag`).** Biaya boleh dibatasi untuk produk yang ditandai "Kena biaya tambahan bertanda" di sheet produk (`products.fee_flag`; baris pesanan menyalin tandanya saat terjual, jadi mengubah tanda produk tidak mengubah pesanan lama). Biaya persen dihitung dari jumlah neto baris bertanda saja; biaya tetap dikenakan sekali bila ada baris bertanda yang aktif, selain itu 0. Refund mengembalikan biaya itu proporsional terhadap baris bertanda yang direfund (V28 sampai V30). Contoh: biaya kemasan 5% `product_flag`, 2 kopi bertanda (30.000) dan 1 teh (20.000): biaya 1.500; refund satu kopi mengembalikan 750, refund teh mengembalikan 0, kopi kedua mengembalikan sisanya sehingga jumlahnya tepat 1.500. Batas: pesanan QR dan toko online tidak punya tanda per baris, sehingga biaya jenis ini 0 di sana. Pesanan lama tanpa `fee_flag` dibaca tidak bertanda.

**Tanda dari kasir tidak dipercaya begitu saja.** Selama pesanan punya biaya `product_flag`, server membandingkan `fee_flag` tiap baris dengan `products.fee_flag` katalog saat penjualan diterapkan. Uang mengikuti yang sudah ditagih kasir (kasir offline mungkin memakai katalog lama, dan uang yang sudah diterima tidak dihitung ulang diam-diam; sama seperti harga baris yang dipakai apa adanya dan selisihnya hanya menandai `total_mismatch`): tanda kasir yang dipakai dan disimpan di baris. Bila beda dengan katalog, penjualan diterapkan dan ditandai `fee_flag_mismatch` (`needs_review`) supaya klien yang dimodifikasi tidak bisa membuang biaya tanpa jejak. Tanpa biaya `product_flag` pengecekan ini dilewati karena tanda tidak mengubah uang. Batas: tagihan terbuka belum dicek saat disimpan, hanya penjualan langsung (`order.complete` dengan baris di payload).

**Refund sebagian atas pesanan dengan ongkir dan biaya bertanda kena pajak (V31).** Ongkir (`after_rounding`, tidak kena pajak) kembali **proporsional** terhadap nilai baris yang direfund, seperti biaya layanan dan biaya biasa, bukan hanya pada refund penuh; refund terakhir mengambil sisa. Biaya bertanda kembali sebanding nilai baris bertanda yang direfund. Pajak dari biaya yang kena pajak ikut pajak pesanan: kembali menurut porsi nilai baris kena pajak, bukan porsi biaya itu sendiri, jadi pada satu refund parsial pajak dan biaya bisa selisih beberapa rupiah dari porsi "murni"; selisih itu menutup di refund terakhir, dan jumlah semua refund tepat sama dengan total yang dibayar (V31: Rp101.845 dalam tiga refund).
11. **Split per item** ditolak bila pesanan punya biaya tetap (biaya itu akan terkena dua kali di tiap anak); bagi rata tetap boleh.
12. **Struk** (kertas, digital, riwayat) menampilkan satu baris per biaya dan satu baris per pajak bernama bila ada lebih dari satu pajak atau ada biaya; usaha satu pajak tanpa biaya melihat struk yang sama seperti sebelumnya. Jurnal akuntansi mencatat biaya tambahan sebagai pendapatan penjualan.

Contoh angka (semua dalam rupiah; tarif hanya contoh, bukan anjuran). Subtotal 50.000, tanpa diskon dan layanan, harga belum termasuk pajak:
- Dua pajak 10% dan 5%, tanpa biaya: pajak 5.000 + 2.500 = 7.500, total 57.500 (V20).
- Sama, pajak kedua majemuk: 5.000 dan 5% dari 55.000 = 2.750, pajak 7.750, total 57.750 (V21).
- Dua pajak dan biaya kemasan tetap 1.000 tidak kena pajak: pajak 7.500, biaya 1.000, total 58.500. Satu kopi (15.000 dari 2 kopi dan 1 teh) direfund: pajak 1.500 + 750, biaya `rhu(1.000, 15.000, 50.000)` = 300, total refund 17.550.
- Harga sudah termasuk pajak, 115.000 dengan pajak 10% dan 5%: pajak total `115.000 − rhu(115.000, 10.000, 11.500)` = 15.000, dibagi menurut tarif 10.000 dan 5.000; dasar 100.000 (V23).
- Biaya persen 2% dari dasar 50.000 = 1.000; bila `taxable`, dasar pajak jadi 51.000.

**Data demo.** Usaha demo kedua (outlet bawaan) dengan pajak bawaan bernama "PPN" 10%, satu pajak tambahan "Pajak daerah" 5%, dan satu biaya "Kemasan" Rp1.000 untuk tipe bawa pulang dan antar. Seed (`apps/api/cmd/seed`) bukan bagian tugas ini; admin dan kasir menampilkannya dari pengaturan itu.

Catatan: tarif dan aturan pajak daerah (misalnya PB1) bisa berbeda dan bisa berubah. Produk menyediakan pengaturannya; menentukan tarif yang benar adalah tanggung jawab pemilik usaha. Nilai bawaan perlu ditinjau konsultan pajak (Q9).

### CORE-14 · Tagihan terbuka

**Tujuan.** Pesanan bisa disimpan dan dibayar belakangan, misalnya di kafe atau salon.

**Aturan bisnis**
1. Pesanan yang belum dibayar bisa disimpan dengan label bebas ("Meja 7", "Bu Rina"). Kolom nama di kasir sudah terisi "Tagihan N" (satu di atas nomor tertinggi di antara tagihan terbuka outlet), jadi menyimpan cukup satu ketukan; kasir boleh menggantinya.
2. Daftar tagihan terbuka bisa dilihat semua perangkat di outlet yang sama setelah sinkron.
3. Item bisa ditambah ke tagihan terbuka dari perangkat mana pun di outlet itu.
4. Jika dua perangkat mengubah tagihan yang sama saat offline, perubahan digabung per baris. Aturannya di `docs/architecture/offline-sync.md` bagian 5.
5. Saat online, tagihan yang sedang dibuka di perangkat lain ditandai "sedang dibuka di K2". Perangkat lain tetap bisa menambah item, tetapi tidak bisa membayar sampai tagihan dilepas atau 2 menit tanpa aktivitas.

**Kriteria terima**
- [ ] Tagihan yang disimpan di K1 muncul di K2 dalam 5 detik saat keduanya online.
- [ ] Tagihan yang ditambah item di dua perangkat saat offline berisi semua item setelah keduanya tersinkron.
- [ ] Satu tagihan tidak pernah dibayar dua kali.

### CORE-15 · Split bill

**Tujuan.** Satu meja bisa membayar terpisah.

**Aturan bisnis**
1. Tiga cara: per item, bagi rata ke N orang, atau nominal bebas.
2. Per item menghasilkan pesanan anak yang merujuk pesanan induk. Setiap anak punya nomor struk sendiri.
3. Bagi rata dan nominal bebas tidak memecah pesanan; keduanya mencatat beberapa pembayaran pada satu pesanan (lihat CORE-19).
4. Sisa pembagian rata (misalnya Rp1) dibebankan ke bagian terakhir. Metode: setiap bagian dibulatkan ke bawah ke rupiah penuh; sisanya ditambahkan ke bagian terakhir.
5. Pesanan yang sudah dibayar sebagian tidak bisa di-split per item.

**Kriteria terima**
- [ ] Split per item menghasilkan pesanan anak dengan total yang jika dijumlah sama dengan total induk.
- [ ] Laporan penjualan tidak menghitung ganda pesanan induk dan anak.
- [ ] Bagi rata Rp100.000 ke 3 orang menghasilkan Rp33.333, Rp33.333, dan Rp33.334; jumlahnya sama dengan total.

### CORE-23 · Batal (void)

**Aturan bisnis**
1. Item di keranjang yang belum disimpan atau dicetak bisa dihapus bebas.
2. Item yang sudah tersimpan di tagihan terbuka atau sudah dicetak hanya bisa dibatalkan dengan alasan; memerlukan izin `order.line.void`.
3. Pesanan yang belum dibayar bisa dibatalkan seluruhnya dengan alasan dan izin `order.void`.
4. Pesanan yang sudah dibayar tidak bisa dibatalkan; gunakan refund (CORE-24).
5. Batal tidak menghapus apa pun. Baris dan pesanan berubah status menjadi `voided` dan tetap tampil di laporan batal.
6. Batal mengembalikan stok yang sudah dikurangi.

**Kriteria terima**
- [ ] Laporan batal menampilkan item, nilai, pelaku, penyetuju, dan alasan.
- [ ] Pesanan lunas tidak menampilkan tombol batal.

### CORE-24 · Refund

**Aturan bisnis**
1. Refund untuk pesanan yang sudah dibayar, sebagian (pilih baris dan jumlah) atau penuh.
2. Selalu memerlukan izin `order.refund` dan alasan dari daftar: barang dikembalikan, salah pesanan, kelebihan bayar, lainnya (wajib keterangan).
3. Uang kembali per metode. Bawaan: ke metode asal secara proporsional. Kasir bisa memilih metode lain, misalnya tunai.
4. Refund QRIS di MVP dicatat sebagai pengembalian manual (tunai atau transfer), kecuali penyedia QRIS mendukung refund lewat API. Ini harus terlihat jelas di layar.
5. Pilihan "kembalikan ke stok" bisa dimatikan untuk barang rusak.
6. Refund tunai mengurangi kas seharusnya di shift yang sedang terbuka, bukan shift asal pesanan.
7. Jumlah refund tidak boleh melebihi yang sudah dibayar dikurangi refund sebelumnya.
8. Berbeda dengan Qasir, refund tetap bisa dilakukan untuk pesanan dengan pembayaran campuran.

**Kriteria terima**
- [ ] Refund sebagian menghasilkan status pesanan `partially_refunded`, dan refund berikutnya bisa dilakukan sampai `refunded`.
- [ ] Laporan penjualan bersih dikurangi refund pada tanggal refund, bukan tanggal pesanan.
- [ ] Bisa dilakukan saat offline untuk metode selain QRIS.

### CORE-34 · Riwayat transaksi dan cetak ulang

**Aturan bisnis**
1. Riwayat di perangkat menampilkan transaksi outlet itu, bisa dicari dengan nomor struk, nama pelanggan, atau nominal.
2. Detail transaksi menampilkan baris, pembayaran, refund, pelaku, dan penyetuju.
3. Cetak ulang struk ditandai "SALINAN".

**Kriteria terima**
- [ ] Riwayat menampilkan hanya transaksi outlet itu, dan pencarian dengan nomor struk, nama pelanggan, atau nominal mengembalikan hasil yang tepat (T34.1).
- [ ] Detail transaksi menampilkan baris, pembayaran, refund, pelaku, dan penyetuju (T34.2).
- [ ] Cetak ulang struk ditandai "SALINAN" (T34.3).
- [ ] Tanpa internet, transaksi yang tersimpan di perangkat tetap bisa dicari (T34.4).

**Server (US-102).** Riwayat di tablet tetap lokal (data di perangkat, bisa dicari offline, cetak ulang dari salinan lokal ditandai "SALINAN"); server belum mengirim pesanan ke perangkat lewat pull, jadi tablet hanya melihat transaksi yang dibuatnya sendiri (tablet lain di outlet yang sama menunggu `Reader` pesanan di `core/sales`). Untuk admin web:
- `GET /v1/orders?outlet_id&device_id&shift_id&created_by&status&number&customer&customer_id&total&from&to&cursor&limit`: terbaru dulu (`created_at`, lalu `id`). `customer_id` hanya transaksi satu pelanggan (tautan "Semua transaksi" di halaman pelanggan). `number` bagian nomor struk dan `customer` bagian nama pelanggan (tanpa beda huruf besar kecil; `%` dan `_` dicari apa adanya), `total` nominal tepat. `from`/`to` hari lokal usaha atas `created_at`.
- `GET /v1/orders/{order_id}`: kode alasan memakai enum kontrak (`VoidReasonCode` untuk `void_reason`, `RefundReasonCode` untuk `refunds[].reason_code`) dan `lines[].modifiers` berbentuk `OrderLineModifier` (`group_id`, `group_name`, `modifier_id`, `name`, `price_delta`; salinan dari kasir, data lama bisa tanpa id). Baris (termasuk yang dibatalkan, dengan pembatal dan penyetuju), diskon (pemberi dan penyetuju), pembayaran, refund (pelaku, penyetuju, pembayaran keluar), pelaku, penutup, pembatal dan penyetuju batal.
- Izin `report.view`, atau izin "shift sendiri" (report.view_own_shift, supervisor: hanya transaksi di shift yang ia buka atau tutup; lainnya 404). Cakupan outlet seperti `GET /v1/shifts` (`docs/specs/cash.md`). Kode: `apps/api/internal/core/reports/history.go`.
