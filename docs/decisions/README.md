# Catatan keputusan arsitektur

| ADR | Keputusan | Status |
|---|---|---|
| 0001 | Server Go sebagai modular monolith | Diterima |
| 0002 | Satu aplikasi SvelteKit untuk semua permukaan | Digantikan ADR-0015 |
| 0003 | Satu skema PostgreSQL dengan Row Level Security | Diterima |
| 0004 | ID UUIDv7 dibuat di klien | Diterima |
| 0005 | Kasir offline-first dengan kotak keluar mutasi | Diterima; penyimpanan di ADR-0020 |
| 0006 | Uang sebagai bilangan bulat rupiah | Diterima |
| 0007 | Transaksi tidak bisa dihapus | Diterima |
| 0008 | Stok sebagai buku gerakan | Diterima |
| 0009 | Pembungkus Android dengan Capacitor | Usulan; menunggu spike C12 |
| 0010 | Modul dikompilasi bersama, memperluas lewat ext, kejadian, dan slot | Diterima |
| 0011 | Staf masuk dengan PIN di perangkat yang sudah dipasangkan | Diterima |
| 0012 | Metode dan penyedia pembayaran dipisah; satu pembayaran per catatan | Diterima |
| 0013 | Mengadopsi Repo Playbook, disesuaikan untuk Go + SvelteKit + Bun | Diterima |
| 0014 | Bun sebagai package manager dan runtime JS/TS | Diterima |
| 0015 | Kasir (`apps/pos`) dipisah dari admin dan halaman publik (`apps/web`) | Diterima |
| 0016 | Trunk + PR, Conventional Commits, dan release-please | Diterima |
| 0017 | OpenAPI sebagai kontrak, kode dihasilkan untuk Go dan TypeScript | Diterima |
| 0018 | Tailwind v4 + edmi-ui, nilai DESIGN.md di variabel semantik edmi | Diterima |
| 0019 | Jalur cetak: satu generator byte ESC/POS, banyak pipa (nomor 0018 dicadangkan untuk #14) | Usulan |
| 0020 | Penyimpanan lokal MVP: IndexedDB di PWA dengan mitigasi, SQLite sebagai jalur pengerasan | Diterima untuk MVP; perlu konfirmasi user |
| 0021 | Pembulatan pesanan dibagi ke baris saat refund | Diterima untuk MVP; perlu konfirmasi user |
| 0022 | Selisih split per item dibagi ke semua anak | Diterima untuk MVP; perlu konfirmasi user |
| 0023 | Piti sebagai gateway bawaan; modul Piti milik sendiri | Diterima |

Membuat ADR baru: salin `docs/decisions/0000-template.md`, beri nomor berikutnya, ajukan lewat PR, dan bahas di tinjauan arsitektur.

ADR tidak dihapus atau ditulis ulang. Keputusan yang berubah ditulis sebagai ADR baru, dan status ADR lama diubah menjadi "Digantikan ADR-xxxx".
