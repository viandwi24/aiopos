# Spec modul: Piti milik sendiri (`payments.piti_own`)

| | |
|---|---|
| Kode | `apps/api/internal/modules/pitiown` (hanya saklar); logika di `apps/api/internal/core/payments` (`accounts_own.go`, `accounts_bind.go`) dan `apps/api/internal/http/payment_piti_handlers.go` |
| Fitur | CORE-38 (`docs/plans/active/CORE-38-piti-gateway.md`) |
| Kunci modul | `payments.piti_own`, nama "Piti milik sendiri", mati bawaan |
| Izin | Tidak ada izin baru; semua endpoint memakai `settings.manage` |
| Migrasi | `db/migrations/0071_piti_gateway.sql` |
| Rujukan | `docs/decisions/0023-piti-default-gateway-and-own-keys.md`, `docs/specs/payments.md` (bagian CORE-38), `docs/architecture/payments.md`, `docs/research/piti-gateway.md` |

Spec adalah kontrak perilaku. Mengubah perilaku modul ini berarti mengubah spec ini di PR yang sama.

## Tujuan

Usaha yang sudah punya akun Piti memakai akunnya sendiri (kunci API dan rahasia webhook sendiri) alih-alih sub-merchant di bawah akun platform. Uang dan kontrak tetap antara usaha dan Piti.

## Aturan

1. Modul mati bawaan; kuncinya dinyalakan per usaha lewat sistem modul (`docs/architecture/module-system.md`). Modul hanya saklar: kunci, uji koneksi, dan penyedia `piti_own` ada di inti pembayaran supaya memakai registry dan alur tagihan yang sama dengan penyedia lain.
2. Server harus punya `PAYMENT_CREDENTIALS_KEY` dan `PAYMENT_PITI_OWN_ENABLED` bukan false. Tanpa itu endpoint menjawab 503 `piti_not_available`.
3. Modul mati: endpoint own menjawab 409 `module_not_active`, dan rute QRIS ke `piti_own` ditolak dengan pesan akun belum siap.
4. Alur: `POST /v1/payments/piti/own` menyiapkan akun dan alamat webhook `/v1/webhooks/payments/piti/{account_id}` (ditempel pemilik di dasbor Piti); `PUT /v1/payments/piti/own/keys` menyimpan kunci (`lbp_test_` atau `lbp_live_`, rahasia `whsec_`), menyegelnya, dan menguji koneksi; `POST /v1/payments/piti/own/test` mengulang uji; `DELETE /v1/payments/piti/own` menghapus kunci.
5. Kunci tersegel AES-256-GCM; hanya 4 karakter terakhir kunci API yang dibaca balik. Mode (uji atau live) dibaca dari awalan kunci.
6. Akun `active` hanya bila kunci diterima Piti, alamat webhook di Piti sama dengan alamat akun, rahasia webhook tersimpan, dan uji kirim Piti dijawab 2xx oleh endpoint kami (rahasia cocok); kunci hanya-baca terbaca dari uji itu; selain itu `pending` dengan pesan per alasan. Rahasia tersegel dengan data tambahan bisnis, akun, dan kolom. Setelah dihapus akun `suspended`.
7. Usaha A tidak bisa memakai, membaca, atau memverifikasi webhook dengan akun usaha B (RLS ditambah pemeriksaan pemilik akun di jalur webhook).

## Kriteria terima
- [x] Kunci tidak pernah muncul di kolom lain, log, audit, atau jawaban API.
- [x] Notifikasi di alamat akun diverifikasi dengan rahasia akun itu saja.
- [x] Menghapus kunci menghentikan penerimaan notifikasi dan pembuatan tagihan lewat akun itu.
