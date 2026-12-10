# Vektor uji perhitungan uang

Setiap berkas berisi `input` dan `expected` untuk aturan di `docs/architecture/data-model.md` bagian 4. Implementasi Go (`apps/api/internal/core/sales/money`) dan TypeScript (`packages/contracts/money`) wajib menghasilkan `expected` yang sama persis.

| Berkas | Menguji |
|---|---|
| `packages/contracts/test-vectors/money/v1.json` | Pajak belum termasuk, tanpa diskon |
| `packages/contracts/test-vectors/money/v2.json` | Diskon pesanan, biaya layanan, pajak mencakup layanan, pembulatan terdekat |
| `packages/contracts/test-vectors/money/v3.json` | Pajak sudah termasuk |
| `packages/contracts/test-vectors/money/v4.json` | Opsi tambahan, jumlah desimal, diskon baris nominal, produk bebas pajak, pembulatan setengah ke atas |
| `packages/contracts/test-vectors/money/v5.json` | Alokasi diskon dengan sisa yang sama besar (aturan seri) |
| `packages/contracts/test-vectors/money/v6.json` | Diskon baris persen dan nominal, diskon pesanan nominal dengan sisa alokasi, layanan, bebas pajak, pembulatan ke bawah Rp500 |
| `packages/contracts/test-vectors/money/v7.json` | Pajak sudah termasuk dan mencakup layanan, diskon baris dan pesanan persen, opsi dan jumlah desimal, pembulatan ke atas Rp1.000 |
| `packages/contracts/test-vectors/money/v8.json` | Pembayaran campuran tunai lalu non-tunai (kriteria CORE-19) |
| `packages/contracts/test-vectors/money/v9.json` | Pembayaran campuran non-tunai lalu tunai dengan kembalian |
| `packages/contracts/test-vectors/money/v10.json` | Diskon tidak membuat baris negatif, dan batas diskon per peran (`DiscountBP`, `DiscountWithinLimit`) |
| `packages/contracts/test-vectors/money/v11.json` | Refund sebagian tiga kali sampai penuh: diskon pesanan, layanan, pajak di atas harga, baris bebas pajak, pembulatan dibagi ke baris (ADR 0021), pembagian ke pembayaran campuran |
| `packages/contracts/test-vectors/money/v12.json` | Refund jumlah desimal dengan pajak sudah termasuk; refund terakhir mengambil sisa |
| `packages/contracts/test-vectors/money/v13.json` | Split per item dengan layanan dan pajak mencakup layanan; selisih Rp-1 dibagi berbobot total anak (ADR 0022, diperbarui); bagi rata termasuk sisa |
| `packages/contracts/test-vectors/money/v14.json` | Split per item dengan pembulatan ke atas Rp1.000: selisih Rp-2.000 dibagi ke semua anak berbobot totalnya (ADR 0022, diperbarui); pemeriksaan split yang ditolak |
| `packages/contracts/test-vectors/money/v15.json` | Refund dengan pembulatan negatif dibagi ke baris: baris besar sendirian tidak melebihi yang dibayar (ADR 0021) |
| `packages/contracts/test-vectors/money/v16.json` | Refund dengan pembulatan negatif: baris kecil terakhir tetap bernilai, pesanan bisa direfund penuh |
| `packages/contracts/test-vectors/money/v17.json` | Refund dengan pembulatan positif: bagian per baris dibagi lagi per jumlah, sebagian lalu penuh |
| `packages/contracts/test-vectors/money/v18.json` | Split per item empat baris Rp300, pembulatan ke atas Rp1.000: selisih Rp-2.000 dibagi rata, jumlah anak tepat Rp2.000 (ADR 0022) |
| `packages/contracts/test-vectors/money/v19.json` | Split per item tiga baris Rp400, pembulatan ke bawah Rp1.000: semua anak Rp0, selisih +Rp1.000 dibagi sama rata (ADR 0022) |
| `packages/contracts/test-vectors/money/v20.json` | Dua pajak bernama tanpa majemuk (contoh 10% dan 5%) dari dasar yang sama, harga belum termasuk pajak (PAR-16) |
| `packages/contracts/test-vectors/money/v21.json` | Pajak majemuk: pajak kedua dari dasar ditambah pajak pertama, pembulatan terdekat Rp100 (PAR-16) |
| `packages/contracts/test-vectors/money/v22.json` | Diskon pesanan, layanan kena pajak, biaya persen kena pajak dan biaya tetap tidak kena pajak, dua pajak, baris bebas pajak, pembulatan ke atas; tiga refund sampai penuh (PAR-16) |
| `packages/contracts/test-vectors/money/v23.json` | Harga sudah termasuk dua pajak: pajak dipisah dari dasar kena pajak dan dibagi menurut tarif (PAR-16) |
| `packages/contracts/test-vectors/money/v24.json` | Split per item dengan biaya persen 3%: jumlah anak dan biaya anak sama dengan induk (PAR-16) |
| `packages/contracts/test-vectors/money/v25.json` | Harga termasuk pajak 11% dengan biaya persen kena pajak, tiga refund sampai penuh (PAR-16) |
| `packages/contracts/test-vectors/money/v26.json` | Harga termasuk pajak dengan pajak kedua bertanda majemuk: bendera diabaikan (PAR-16) |
| `packages/contracts/test-vectors/money/v27.json` | Biaya `after_rounding` (ongkir toko online): barang dibulatkan, ongkir bukan kelipatan satuan ditambahkan sesudahnya dan tidak kena pajak (PAR-18) |
| `packages/contracts/test-vectors/money/v28.json` | Biaya persen khusus barang bertanda (`flag_only`): dasar hanya baris bertanda, tiga refund sebagian sampai penuh, jumlahnya tepat (PAR-16) |
| `packages/contracts/test-vectors/money/v29.json` | Biaya khusus barang bertanda tanpa satu pun baris bertanda: biaya 0, baik persen maupun tetap (PAR-16) |
| `packages/contracts/test-vectors/money/v30.json` | Harga sudah termasuk pajak dengan biaya khusus barang bertanda: biaya dihitung dari baris bertanda saja dan ditambahkan di atas harga (PAR-16) |
| `packages/contracts/test-vectors/money/v31.json` | Refund sebagian dengan ongkir `after_rounding` dan biaya bertanda kena pajak bersamaan: ongkir proporsional nilai baris, biaya bertanda sebanding baris bertanda, tiga refund menjumlah tepat total (review akhir, temuan 4) |

Arti kolom keluaran per baris: `gross` (bruto), `line_discount`, `order_discount_alloc`, `net` (setelah kedua diskon; sama dengan `order_lines.net`).

Bagian opsional (sejak V8): `settlement` (`tenders` berisi `{kind: "cash" | "other", tendered}` dan `expected` hasil `Settle(expected.total, tenders)`), dan `discount_checks` (setiap entri `discount`, `base`, `limit_bp`, `bp` = `DiscountBP`, `within` = `DiscountWithinLimit`). Aturannya di `docs/architecture/data-model.md` bagian 4.4.

Bagian opsional `split_items`, `split_equal`, `split_checks` (sejak V13): bagian per anak (`{line, qty_milli}`) dan hasil `SplitItems` / `splitItems` (total dan `rounding_adjust` tiap anak), `SplitEqual(total, n)`, dan kode `CheckSplit`. Aturannya di `docs/architecture/data-model.md` bagian 4.6.

Bagian opsional `refunds` (sejak V11): refund berurutan atas pesanan vektor itu; setiap langkah `lines` (`{line, qty_milli}`), `expected` (hasil `Refund` / `refundOrder`: per baris `amount` dan `tax`, `lines_amount`, `service_charge`, `tax`, `rounding`, `total`, `full`) dan opsional `split` (`paid`, `expected` = `SplitRefund(total, paid)`). Aturannya di bagian 4.3.

Aturan menambah vektor:

1. Setiap perubahan aturan perhitungan menambah vektor baru; vektor lama tidak diubah kecuali aturannya sengaja diganti lewat ADR.
2. Setiap bug uang yang ditemukan menjadi vektor baru sebelum diperbaiki.
3. Nilai `expected` dihitung tangan atau dengan implementasi rujukan, lalu diperiksa orang kedua.
