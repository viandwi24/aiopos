# Roadmap

Status: **usulan**. Durasi adalah perkiraan kasar dengan asumsi tim di bagian 1, dan akan diperbarui setelah Sprint 0 berdasarkan kecepatan nyata.

## 1. Asumsi tim

| Peran | Jumlah |
|---|---|
| CTO (juga menulis kode di area kritis) | 1 |
| Engineer backend Go | 2 |
| Engineer frontend Svelte | 2 |
| Engineer Android / fullstack | 1 |
| Desainer produk | 1 |
| QA | 1 |

Jika tim lebih kecil, lingkup MVP dipertahankan dan jadwal mundur, bukan sebaliknya. Lihat Q5.

## 2. Garis waktu

```
Minggu   0    2    4    6    8   10   12   14   16   18   20   22   24   26
         │Pra │ S0 │ S1 │ S2 │ S3 │ S4 │ S5 │ S6 │ S7 │ S8 │ S9 │ Pilot (4–6 mgg) │
         └────┴────┴────┴────┴────┴────┴────┴────┴────┴────┴────┴─────────────────┘
                   ▲         ▲              ▲         ▲         ▲                  ▲
                   M0        M1             M2        M3        M4                 M5
```

Satu sprint = 2 minggu. Perkiraan total sampai pilot dimulai: sekitar 22 minggu dari persetujuan dokumen ini.

## 3. Tonggak

| Tonggak | Kapan | Bukti selesai |
|---|---|---|
| **M0 · Gerbang Sprint 1** | Akhir Sprint 0 | Semua syarat di `docs/pre-sprint-checklist.md` bagian "Gerbang"; spike C12 dan C13 lulus |
| **M1 · Jual tunai offline** | Akhir Sprint 2 | Di tablet acuan: daftar, tambah produk, buka shift, jual tunai offline, cetak struk, sinkron ke server |
| **M2 · Kasir inti tanpa QRIS** | Akhir Sprint 5 | Staf dan PIN, persetujuan, diskon, pajak, layanan, pembulatan, opsi, tagihan terbuka, split, pembayaran campuran, batal, refund, shift buta |
| **M3 · Siap fitur** | Akhir Sprint 7 | QRIS dengan penyedia terpilih, kasbon, stok, impor, lima laporan, ringkasan HP |
| **M4 · Siap pilot** | Akhir Sprint 9 | Struk digital, audit, ekspor, pengerasan offline, uji perangkat nyata, tinjauan keamanan, siaga, materi bantuan |
| **M5 · Keputusan peluncuran** | Akhir pilot | Ukuran keberhasilan di `docs/product/PRD.md` bagian 8 dievaluasi; keputusan lanjut, perbaiki, atau ubah arah |
| **MP · Setara Kasir Pintar di staging** | Sesudah M4, sebelum pilot memakai fitur tambahan (arahan user 10 Des 2026) | Fitur paritas PAR-01 sampai PAR-23 dan atur cepat toko (CORE-37) berjalan di staging dengan penyedia tiruan; tes otomatis hijau; uji tangan lewat `docs/demo/staging-parity-checklist.md`; panduan di `docs/help/`. Tidak mengubah kriteria M5; modul tambahan mati bawaan. Penyedia nyata belum |

## 4. Isi sprint

| Sprint | Fokus | Epik (`docs/delivery/backlog-mvp.md`) |
|---|---|---|
| S0 | Fondasi dan spike | E0 |
| S1 | Akun, usaha, katalog dasar, pemasangan, kerangka sinkron | E1, E2, E3, E14 (dasar) |
| S2 | Keranjang, perhitungan uang, tunai, struk cetak, push dan pull | E5 (dasar), E6 (tunai), E8, E14 |
| S3 | Staf, PIN, persetujuan, shift, laci, kas masuk dan keluar | E4, E9 |
| S4 | Diskon, pajak, layanan, pembulatan, opsi tambahan, tagihan terbuka | E5, E2 (opsi), E7 |
| S5 | Split, pembayaran campuran, metode manual, batal, refund | E7, E6, E10 |
| S6 | Pelanggan, kasbon, stok, opname, impor Excel | E11, E12, E2 (impor) |
| S7 | QRIS, laporan, ringkasan HP | E6 (QRIS), E13 |
| S8 | Admin pengaturan, struk digital, audit, ekspor, pengerasan offline | E15, E8, E14 |
| S9 | Kesiapan pilot | E16 |

QRIS sengaja di Sprint 7 karena bergantung pada pemilihan penyedia (Q3), yang butuh waktu kontrak. Jika penyedia siap lebih awal, QRIS bisa naik ke Sprint 5.

## 5. Pilot

- [JUMLAH] usaha, disarankan 5–10, dari segmen pertama (Q1).
- Usaha dipasang langsung oleh tim, dengan perangkat mereka sendiri jika memenuhi syarat.
- Perjanjian pilot tertulis: gratis selama pilot, data tetap milik usaha, dukungan langsung.
- Wawancara mingguan, pengamatan langsung di hari pertama, data kejadian onboarding.

## 6. Tahap 2 (setelah M5)

Perkiraan 3–4 bulan. Fokus pada segmen F&B:

- Modul: Meja, Layar dapur dan printer dapur, Resep dan bahan baku, Pesan lewat QR, Loyalti dan promo.
- Penagihan langganan dan masa coba modul.
- Mode latihan untuk kasir baru (data terpisah).

## 7. Tahap 3

- Paket Tumbuh: multi-outlet, harga per outlet, transfer stok.
- Peran perangkat: kiosk, layar pelanggan, layar antrean; jembatan cetak untuk iPad dan laptop.
- Modul: Pembelian, Absensi, Akuntansi, Broadcast WhatsApp, Marketplace.
- Gateway pembayaran kedua dan rekonsiliasi.
- API publik dan webhook untuk pihak ketiga.
- Pertimbangan aplikasi iOS terbungkus.
