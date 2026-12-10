# ADR-0006: Uang sebagai bilangan bulat rupiah

| | |
|---|---|
| Status | Diterima |
| Tanggal | 2026-12-06 |
| Pengambil keputusan | CTO |

## Konteks
Total harus sama persis di perangkat dan server. Selisih Rp1 antara struk dan laporan merusak kepercayaan.

## Keputusan
Semua nominal disimpan dan dihitung sebagai `int64` rupiah bulat. Persen dalam basis poin. Setiap langkah perhitungan memakai pembulatan setengah ke atas yang ditetapkan di `docs/architecture/data-model.md` bagian 4. Logika ditulis di Go dan TypeScript dengan vektor uji JSON yang sama. Di JSON, uang dikirim sebagai bilangan bulat.

## Alternatif yang dipertimbangkan
- **Float.** Galat pembulatan biner.
- **Decimal dengan sen.** Rupiah praktis tidak memakai sen; menambah kerumitan tanpa manfaat.

## Konsekuensi
- Mata uang lain dengan pecahan butuh perubahan; tidak direncanakan.
- Nilai maksimum pesanan dibatasi Rp10^12 agar perkalian tidak melimpah.
