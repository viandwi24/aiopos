# ADR-0009: Pembungkus Android dengan Capacitor

| | |
|---|---|
| Status | Usulan, menunggu spike C12 |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Aplikasi web murni tidak bisa menjangkau printer Bluetooth, laci kas, dan SQLite secara andal di Android. Tim tidak sanggup memelihara aplikasi native terpisah.

## Keputusan
Aplikasi kasir SvelteKit dibungkus Capacitor untuk Android. Plugin native menangani: koneksi printer (Bluetooth, USB, LAN), pengiriman byte ESC/POS, SQLite, penyimpanan aman token, dan pemindai. Plugin yang tidak cukup andal ditulis sendiri dalam Kotlin.

## Alternatif yang dipertimbangkan
- **Aplikasi native Kotlin penuh.** Basis kode kedua untuk antarmuka kasir.
- **PWA murni.** Tidak bisa mencetak Bluetooth di semua perangkat.
- **React Native atau Flutter.** Basis kode antarmuka kedua di samping Svelte.

## Konsekuensi
- Rilis Android lewat Google Play, dengan versi minimum yang diatur server.
- Satu engineer harus menguasai Android native untuk plugin.
- Jika spike C12 gagal, rencana pengganti ada di `docs/architecture/tech-stack.md` bagian 4.
