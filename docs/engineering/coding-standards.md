# Standar kode

Aturan yang bisa diperiksa mesin diperiksa oleh `bun run check` dan CI. Aturan di bawah adalah yang tidak bisa, atau yang alasannya perlu dipahami. Jika satu aturan di sini terus dilanggar, jadikan cek atau hook (`docs/decisions/0013-repo-playbook-adoption.md`).

## 1. Umum

1. Kode, nama, dan komentar dalam bahasa Inggris. Teks yang dilihat pengguna dalam bahasa Indonesia, dari berkas pesan, tidak ditulis langsung di komponen.
2. Komentar menjelaskan **mengapa**, bukan apa.
3. Tidak ada angka ajaib untuk aturan bisnis. Batas seperti "5 kali PIN salah" berada di konstanta bernama atau pengaturan.
4. Setiap perubahan pada perhitungan uang, izin, sinkron, atau pembayaran ditinjau dua orang, atau satu orang dan satu agent peninjau terpisah (skill `review`).
5. **Ukuran berkas**: peringatan di atas 400 baris, gagal di atas 800 (tes: 800 dan 1200). Berkas yang terlalu besar dipecah per tanggung jawab, bukan per jumlah baris. Dicek `scripts/check-size.ts`.
6. **Nilai sensitif tidak ditulis dari ingatan**: tarif pajak, MDR penyedia pembayaran, teks hukum, dan detail API penyedia diambil dari sumber tertulis yang dirujuk di dokumen.

## 2. Go

1. Format dengan `gofmt`; `go vet` wajib lulus. golangci-lint dengan konfigurasi bersama ditambahkan di Sprint 0.
2. Kesalahan dibungkus dengan konteks: `fmt.Errorf("close shift %s: %w", id, err)`. Kesalahan domain memakai tipe dengan `Code()` yang dipetakan ke kode API.
3. `context.Context` adalah parameter pertama setiap fungsi yang melakukan I/O.
4. Semua akses DB usaha lewat `tenant.Tx`. Pemakaian pool langsung di paket domain ditolak linter.
5. Tidak ada variabel global yang bisa diubah.
6. Uang memakai tipe `money.IDR` (`int64` di dalamnya), bukan `int64` telanjang, agar tidak tertukar dengan jumlah barang.
7. Waktu selalu `time.Time` dalam UTC di dalam sistem; konversi ke zona usaha hanya di lapisan laporan dan tampilan.
8. Handler HTTP tidak berisi logika bisnis (lihat `docs/architecture/overview.md` bagian 4).

## 3. TypeScript dan Svelte

1. `strict: true` lewat `packages/config/tsconfig.base.json`. `any` ditolak Biome; di batas dengan pustaka luar pakai `unknown` lalu validasi.
2. Format dan lint dengan Biome (`biome.json`); tidak ada ESLint atau Prettier. Jika Biome belum menangani `.svelte` dengan baik, `svelte-check` tetap wajib dan Prettier boleh dipakai khusus untuk `.svelte` (diputuskan di Sprint 0).
3. Nama berkas kebab-case. Fungsi yang diekspor punya tipe kembalian eksplisit.
4. Kesalahan yang diharapkan (validasi, stok kurang, PIN salah) dikembalikan sebagai nilai (`{ ok: false, code }`), bukan dilempar. `throw` hanya untuk yang benar-benar tak terduga.
5. Impor tipe memakai `import type`.
6. Svelte 5 dengan runes. Status bersama memakai modul `.svelte.ts`, bukan store global ad hoc.
7. Komponen kasir tidak memanggil `fetch` langsung (dicek). Semua data lewat `packages/sync` agar bekerja offline.
8. Uang di TypeScript adalah `number` bulat yang divalidasi `Number.isSafeInteger`. Nilai pesanan maksimum (Rp10^12) aman di bawah batas itu.
9. Format angka hanya lewat fungsi `formatIDR` di `packages/ui`.
10. Tidak ada `{@html}` tanpa sanitasi yang ditinjau.
11. Anggaran ukuran bundel kasir diperiksa di CI.
12. JS/TS hanya dijalankan dan diinstal dengan Bun (`docs/decisions/0014-bun-package-manager-and-runtime.md`).

## 4. SQL

1. Kata kunci huruf kecil, nama `snake_case`.
2. Setiap tabel usaha: `business_id`, `unique (business_id, id)`, kunci asing komposit, kebijakan RLS.
3. Setiap indeks pada tabel usaha diawali `business_id`.
4. Migrasi satu arah. Perubahan yang memutus memakai pola **tambah lalu hapus**: tambah kolom baru, isi, pindahkan kode, baru hapus kolom lama di rilis berikutnya.
5. Migrasi tidak mengunci tabel besar lama. Indeks dibuat `concurrently` di luar transaksi migrasi biasa.
6. Query laporan diuji dengan `explain` pada data contoh ukuran pilot.

## 5. Ulasan kode

| Wajib ada | Untuk |
|---|---|
| Deskripsi: apa, mengapa, bukti (output `bun run check`, tangkapan layar) | Semua PR |
| ID fitur atau tiket | Semua PR fitur |
| Tangkapan layar atau rekaman | PR yang mengubah tampilan |
| Peninjau kedua | Uang, izin, sinkron, pembayaran, migrasi, keamanan |
| Pembaruan spec atau dokumen | PR yang mengubah perilaku (`docs/specs/`) atau aturan (`docs/`) |

PR sebaiknya kecil: di bawah 400 baris perubahan di luar berkas hasil generate. Alur cabang dan rilis: `docs/engineering/git-workflow.md`.
