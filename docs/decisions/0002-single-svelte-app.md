# ADR-0002: Satu aplikasi SvelteKit untuk semua permukaan

| | |
|---|---|
| Status | Digantikan ADR-0015 (2026-12-07) |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Produk punya banyak permukaan: kasir, admin, ringkasan HP, struk publik, lalu kiosk, layar dapur, dan layar pelanggan. Tablet sasaran berada di kelas bawah.

## Keputusan
Satu aplikasi SvelteKit (Svelte 5, TypeScript ketat) dengan grup rute per permukaan: `(cashier)`, `(admin)`, `(owner)`, `(public)`. Permukaan kasir dibangun sebagai aplikasi sisi klien yang bisa offline; admin dan publik boleh memakai render server. Komponen dan token desain bersama di `packages/ui`. Gaya memakai CSS variables dan komponen sendiri, tanpa kerangka CSS besar.

## Alternatif yang dipertimbangkan
- **Aplikasi terpisah per permukaan.** Duplikasi komponen, logika uang, dan sinkron.
- **React.** Bundel lebih besar; tidak ada keunggulan yang menentukan untuk kasus ini.

## Konsekuensi
- Logika uang dan sinkron ditulis sekali di TypeScript.
- Ukuran bundel kasir harus dijaga dengan anggaran di CI, karena admin dan kasir berbagi kode.
- Modul memuat komponennya secara malas agar tidak membebani kasir.
