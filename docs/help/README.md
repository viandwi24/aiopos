# Materi bantuan

Panduan untuk pemilik dan kasir usaha pilot, dalam bahasa sehari-hari. Ditulis untuk US-165.

| Berkas | Isi | Untuk siapa |
|---|---|---|
| [kasir.md](kasir.md) | Panduan per layar aplikasi kasir (tablet), K-01 sampai K-21 | Kasir, supervisor |
| [admin.md](admin.md) | Panduan per layar admin web, ringkasan pemilik di HP, dan struk digital | Pemilik, manajer |
| [naskah-video.md](naskah-video.md) | Naskah video pendek (teks saja) untuk alur utama | Tim yang merekam video |

## Cara memakai

- Nomor layar (K-04, A-07, dan seterusnya) sama dengan `docs/ux/screen-inventory.md`. Alur lengkap beserta kasus gagalnya ada di `docs/ux/flows.md`.
- Setiap panduan menjawab empat hal: untuk apa layar ini, langkahnya, yang sering salah, dan apa yang dilakukan kalau macet.
- Tulisan di layar ditulis **tebal**. Kalau tulisan di aplikasi berubah, ubah juga di sini. Sumber kata-kata aplikasi ada di `apps/pos/src/lib/messages` (kasir) dan `apps/web/src/lib/messages` (admin).
- Panduan ini hanya menjelaskan yang sudah ada di aplikasi pada 9 Desember 2026. Fitur modul (meja, dapur, resep, loyalti) punya halamannya sendiri; menyalakannya lewat `/admin/modul` (dibahas di admin.md, A-19). Halaman jarang pakai ada di menu **Lainnya**.

## Prinsip bahasa

1. Pakai kata yang dipakai pemilik warung: "uang pas", "kembalian", "laci", "shift". Hindari istilah teknis.
2. Satu langkah, satu kalimat. Tombol disebut persis seperti tulisannya.
3. Selalu bilang apa yang aman: penjualan yang belum terkirim **tetap aman di tablet**.
4. Tidak menjanjikan hal di luar aplikasi: tarif, pajak, dan aturan hukum tidak dijelaskan di sini.

## Kalau bantuan ini tidak cukup

Hubungi tim lewat nomor siaga yang diberikan saat pilot (lihat `docs/engineering/incident-runbook.md`, bagian "Memberi tahu usaha pilot"). Sebutkan nama usaha, nama perangkat (misalnya K1), jam kejadian, dan apa yang tampak di layar. Jangan kirim PIN atau password.
