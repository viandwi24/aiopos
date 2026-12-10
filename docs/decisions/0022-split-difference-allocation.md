# ADR-0022: Selisih split per item dibagi ke semua anak

| | |
|---|---|
| Status | Diterima untuk MVP; perlu konfirmasi user (lihat `docs/PROJECT.md` bagian Asumsi) |
| Tanggal | 2026-12-09 |
| Pengambil keputusan | Orkestrator tim (atas izin user memakai rekomendasi yang masuk akal dan mencatatnya) |

## Konteks
- CORE-15 kriteria 1: total anak split per item, bila dijumlah, sama dengan total induk. Setiap anak dihitung sendiri (`money.SplitItems` / `splitItems`, data-model bagian 4.6), jadi layanan, pajak, dan pembulatan dibulatkan per anak dan jumlahnya bisa berbeda dari induk.
- Aturan awal: seluruh selisih ke anak terakhir sebagai `rounding_adjust`, atau ke anak dengan total terbesar bila anak terakhir menjadi negatif. Satu anak tidak selalu bisa menampung selisih. Empat baris Rp300 dengan pembulatan ke atas Rp1.000: induk Rp1.200 menjadi Rp2.000, tiap anak Rp1.000, selisih Rp-2.000; anak terbesar hanya bisa turun ke Rp0, jadi jumlah anak Rp3.000. Server lalu menolak split itu (`invalid_split`), sehingga tamu tidak bisa membagi tagihan.
- Ditemukan oleh tinjauan independen; ADR-0006 (rupiah bulat) tetap berlaku.

## Keputusan
- Selisih `total induk - Σ total anak` dibagi ke semua anak dengan rutin alokasi yang sama dengan diskon pesanan (`Allocate` / `allocate`): berbobot total anak sebelum penyesuaian, sisa terbesar, seri ke anak yang lebih awal. Untuk selisih negatif, besarnya yang dibagi lalu tandanya dikembalikan. Bagian setiap anak menjadi `rounding_adjust`-nya.
- Bila semua anak bertotal Rp0 (selisih pasti positif), bobotnya sama rata.
- Bagian sebuah anak tidak pernah lebih besar dari totalnya (alokasi proporsional dari jumlah yang paling besar `Σ total anak`), jadi tidak ada anak di bawah nol, dan jumlah anak selalu sama persis dengan induk.
- Pemeriksaan server di `apps/api/internal/core/sales/split.go` (`invalid_split` bila jumlah berbeda) tetap ada sebagai jaring pengaman.
- Go (`apps/api/internal/core/sales/money/split.go`) dan TS (`packages/contracts/src/money/split.ts`) sama; kontraknya vektor V13 dan V14 (diperbarui), V18, V19.

## Alternatif yang dipertimbangkan
- Selisih ke satu anak (aturan lama): gagal pada pembulatan ke atas dengan banyak bagian kecil, seperti di atas.
- Menolak split yang tidak bisa ditampung satu anak: aman untuk uang, tetapi tamu tidak bisa membagi tagihan sama sekali.
- Membagi berdasarkan nilai sebelum pembulatan: bisa memberi bagian negatif melebihi total anak setelah pembulatan ke bawah, jadi perlu batas tambahan.

## Konsekuensi
- Split per item selalu diterima selama `checkSplit` lolos; anak bisa bertotal tidak bulat terhadap satuan pembulatan (V14: Rp846 untuk barang Rp100 dengan pembulatan ke atas Rp1.000), karena jumlahnya harus tepat sama dengan induk.
- V13 berubah: selisih Rp-1 kini ke anak pertama (bobot terbesar), bukan ke anak terakhir. V14 berubah: selisih Rp-2.000 dibagi 1.538 + 154 + 154 + 154, bukan seluruhnya ke anak pertama. Aturannya sengaja diganti lewat ADR ini; belum ada data produksi saat keputusan dibuat.
- Anak yang sudah tersimpan dengan aturan lama menyimpan `rounding_adjust`-nya sendiri dan tidak berubah.
