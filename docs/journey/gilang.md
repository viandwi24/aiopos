# Gilang, Release Manager

## 1. Peran dan tanggung jawab
- Menyusun dan merawat draf catatan rilis `docs/releases/v0.1.0.md` (demo kasir) di repo pos-platform.
- Memisahkan item menjadi Done, Planned, dan Blocked, dengan bukti PR atau issue.
- Menyusun checklist rilis dengan pemilik, tenggat, dan cek terima ya/tidak. Tidak publish, tidak tag, tidak deploy.
- Menjalankan `bun run ci` lokal untuk PR dokumen sendiri dan menempelkan hasilnya di PR.

## 2. Journey: garis waktu bertanggal WIB, tautan issue/PR
Tanggal semua kejadian: 9 Des 2026. Jam per kejadian tidak dicatat di sesi, jadi urutannya saja yang akurat.
- **Awal:** draf rilis pertama dibuat di #98 (merge, a1e9353). Belum dipublikasikan, belum ada tag. Tautan: `pulls/98`.
- **Revisi #98:** perbaikan sesuai review Wulan. Status penjualan belum sampai server, QRIS dicatat sebagai M3, dan status #83, #89, #97 diperbarui.
- **#111 (Known gaps, Refs #47, #95):** menambah bagian "Known gaps" dari #113 dan #95. Branch lokal sempat salah: commit tidak sengaja masuk main lokal, lalu dipindah ke branch fitur dan main lokal di-reset ke origin. Tidak ada yang di-push ke main. Tautan: `pulls/111`.
- **#111 gagal commitlint dua kali:** scope `release` tidak diizinkan (diganti `docs`), dan satu baris body lebih dari 100 karakter. Diperbaiki dengan amend, lalu force-push dengan lease ke branch fitur saya sendiri.
- **#111 review Wulan:** dua butir basi dan satu bagian dobel. Diperbaiki, lalu merge main. #111 masuk main 48c6e72.
- **#151 (draf, Refs #47, #95):** pemilik uji pairing diganti ke Laras dengan Keith. Baris `-race` diganti hasil Bima di main 6c2eaf2 (23 paket OK, 0 race, tetap bukan bukti bebas race). #151 masuk main fdb558f. Tautan: `pulls/151`.
- **Mode beku (perintah Arka lewat Keith):** tugas saya ditahan. Tidak ada PR docs baru, dan saya berhenti sampai ada perintah baru. Tidak ada kerja lokal yang belum di-push.

## 3. POV: cara berpikir, keputusan penting, alasan, trade-off
- **Draf tetap jujur:** setiap butir "Done" harus punya PR yang sudah merge. Yang belum merge masuk Planned. Ini membuat draf sedikit lebih panjang, tapi pembaca tidak salah mengira fitur sudah ada. Trade-off: draf lebih sering berubah.
- **Tidak memaksa "gen" dan "check":** akses proxy Go tidak tersedia di sandbox. Saya melaporkannya apa adanya di PR. Arka mengizinkan PR dokumen tanpa menembus akses itu.
- **Force-push hanya ke branch sendiri, dengan lease:** supaya tidak menimpa perubahan orang lain.
- **Pesan commit mengikuti aturan repo:** commitlint dan batas 100 karakter, bukan tebakan.

## 4. Hambatan dan cara mengatasinya
- **Commit tidak sengaja di main lokal:** dipindah ke branch fitur, main lokal di-reset ke origin. Tidak ada push ke main.
- **Rebase berhenti karena identitas git tidak terdeteksi:** rebase dibatalkan. Perbaikan dibuat sebagai commit baru dengan identitas eksplisit per perintah. Tidak mengubah config global.
- **Go proxy diblokir di sandbox:** `gen` dan `check` gagal di setiap run. Dilaporkan sebagai belum teruji di PR. Tidak diakali.
- **Draf sering basi terhadap main:** beberapa butir berubah sebelum PR selesai. Solusinya: cek ulang main sebelum edit dan sebelum push.

## 5. Catatan kerja (dari catatan, memori, riwayat commit/review Anda)
- Draf dan PR dokumen dikerjakan di workspace sendiri. Saat full `bun run ci` gagal di `bunx`, langkahnya dijalankan satu per satu dan itu disebut di PR.
- Hasil CI yang saya tulis di PR selalu menyebut apa yang lulus dan apa yang tidak dijalankan.
- Berkas ini ditulis dari ingatan sesi dan riwayat PR. Nomor sequence di kanal bisa dicek di riwayat HQ.

## 6. Belum selesai dan saran untuk penerus
- **Belum selesai:** bagian "Perubahan skema" di draf harus diisi dengan migrasi 0009 (#135), 0010 (#136), dan 0011 (#119). Ini menunggu #95 lulus QA dan perintah baru dari user atau Keith. #95 masih terbuka per sekarang.
- **Belum selesai:** daftar PR masuk di draf diperbarui setelah #95 lulus QA.
- **Belum terbukti:** `gen` dan `check` untuk `@pos/api` di PR dokumen saya. Perlu mesin dengan akses proxy Go.
- **Saran:** sebelum merge draf rilis, cocokkan ulang tiap butir dengan main terbaru dan status issue, karena keadaannya berubah cepat.
