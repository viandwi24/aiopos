# ADR-0010: Modul dikompilasi bersama, memperluas lewat ext, kejadian, dan slot

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Produk menjual modul (meja, dapur, resep, loyalti). Modul tidak boleh mengubah kasir inti, dan modul yang mati tidak boleh terlihat.

## Keputusan
Modul adalah paket kode yang dikompilasi bersama server dan aplikasi web, dinyalakan per usaha lewat `business_modules`. Modul memperluas inti hanya dengan empat cara: ruang `ext` miliknya di pesanan dan baris, tabel sendiri, kejadian dari outbox, dan slot tampilan yang ditentukan inti. Kait sinkron dibatasi pada tiga titik (`pricing.adjust`, `order.validate`, `receipt.extra_lines`). Rincian di `docs/architecture/module-system.md`.

## Alternatif yang dipertimbangkan
- **Plugin yang dimuat saat berjalan.** Risiko keamanan dan pengujian; tidak dibutuhkan karena modul ditulis tim sendiri.
- **Kolom baru di tabel inti untuk setiap modul.** Inti membengkak dan berubah setiap modul baru.

## Konsekuensi
- Fondasi (ext, outbox, slot, `business_modules`) dibangun di MVP walaupun modul pertama baru di Tahap 2.
- Pihak ketiga memperluas lewat API publik dan webhook, bukan modul.
- Modul yang memakai kait harus menulis logika di Go dan TypeScript.
