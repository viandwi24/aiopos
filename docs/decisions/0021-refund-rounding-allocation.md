# ADR-0021: Pembulatan pesanan dibagi ke baris saat refund

| | |
|---|---|
| Status | Diterima untuk MVP; perlu konfirmasi user (lihat `docs/PROJECT.md` bagian Asumsi) |
| Tanggal | 2026-12-09 |
| Pengambil keputusan | Orkestrator tim (atas izin user memakai rekomendasi yang masuk akal dan mencatatnya) |

## Konteks
- CORE-24 menghitung refund kumulatif (`money.Refund` / `refundOrder`, data-model bagian 4.3). Aturan awal: pembulatan pesanan (`orders.rounding`) hanya dikembalikan oleh refund yang melunasi seluruh pesanan.
- Dengan pembulatan negatif, aturan itu salah. Satuan Rp1.000, baris A Rp10.300 dan B Rp100, total Rp10.400 dibulatkan menjadi Rp10.000 (pembulatan Rp-400): refund A saja bernilai Rp10.300, lebih besar dari yang dibayar, dan ditolak `refund_exceeds_paid`. Dengan A Rp10.000 dan B Rp400: refund A lolos, lalu B bernilai Rp400 - Rp400 = Rp0, ditolak `nothing_to_refund`, dan pesanan tertahan `partially_refunded` selamanya.
- Ditemukan oleh tinjauan independen; ADR-0006 (rupiah bulat) dan ADR-0007 (refund adalah baris baru) tetap berlaku.

## Keputusan
- Pembulatan pesanan dibagi ke baris aktif proporsional terhadap `net` baris, dengan rutin alokasi yang sama dengan diskon pesanan: rupiah bulat, sisa terbesar, seri ke baris yang lebih awal. Untuk pembulatan negatif, besarnya yang dibagi lalu tandanya dikembalikan.
- Bagian sebuah baris dibagi lagi per jumlah secara kumulatif: `r` bila seluruh jumlah sudah direfund, selain itu `rhu(|r|, jumlah_kumulatif, jumlah)` dengan tanda `r`. Setiap refund mengembalikan selisih kumulatif itu untuk baris yang direfund sekarang.
- Bagian yang sudah dikembalikan dihitung dari jumlah yang sudah direfund, jadi tidak perlu kolom atau kueri baru; `refunds.rounding` tetap menyimpan jumlah per refund.
- Bila Σ net = 0 (tidak ada nilai baris untuk dibagi), pembulatan dikembalikan pada refund yang melunasi pesanan, seperti aturan lama.
- Go (`apps/api/internal/core/sales/money/refund.go`) dan TS (`packages/contracts/src/money/refund.ts`) sama; kontraknya vektor V11 (diperbarui), V15, V16, V17.

## Alternatif yang dipertimbangkan
- Pembulatan hanya di refund terakhir (aturan lama): gagal pada pembulatan negatif seperti di atas.
- Pembulatan dibagi proporsional terhadap total refund kumulatif (termasuk layanan dan pajak) di tingkat pesanan: hasilnya mirip, tetapi perlu menyimpan pembulatan yang sudah direfund dan tidak sejalan dengan alokasi diskon per baris.
- Mengabaikan pembulatan pada refund sebagian lalu menolak kelebihan: membuat kasus kedua di atas tetap tertahan.

## Konsekuensi
- Refund sebagian tidak pernah melebihi sisa yang dibayar karena pembulatan, dan refund semua baris sama persis dengan total yang dibayar (diperiksa di harness vektor Go dan TS).
- Refund sebagian kini bisa membawa pembulatan bukan nol (positif atau negatif), dan pembagian ke pembayaran ikut berubah (V11: refund pertama Rp22.963, bukan Rp22.968).
- Refund yang dibuat dengan aturan lama (pembulatan 0 pada refund sebagian) tidak diperbaiki otomatis; belum ada data produksi saat keputusan ini dibuat.
