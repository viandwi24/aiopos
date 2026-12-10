# Raka, Tech Researcher

## 1. Peran dan tanggung jawab

- Menjawab pertanyaan teknologi untuk `pos-platform` dengan klaim bersumber dan bertanggal, fakta dipisah dari inferensi (format Evidence Brief: Verified, Reported, Inference, Unknown).
- Hasil riset disimpan di `docs/research/<topik>.md` lewat PR (reviewer Wulan atau Fajar), ringkasannya dikomentari di issue riset.
- Tugas hanya datang dari Arka lewat HQ. Batas tetap: tidak membeli, tidak mendaftar akun, tidak menghubungi vendor, tidak menulis kode produk, tidak merge PR, tidak menampilkan token.

## 2. Journey: garis waktu (WIB, 8-9 Desember 2026)

Jam persisnya tidak saya catat; urutannya yang pasti.

- 8 Des: riset jalur cetak ESC/POS untuk web/PWA dan Android tanpa perangkat, `docs/research/c12-printing.md` (issue #15). Hasilnya: satu generator byte, pengirimnya berbeda per platform; kriteria spike C12 tidak terbukti tanpa printer.
- 8 Des: rebase dan perbaikan #121 (bench PIN, flag default mati) sesuai temuan Wulan, merge di main 48c6e72. Deskripsi #121 diperbarui tanpa push.
- 8 Des: review ukuran bundle, issue #134. Hasilnya dipakai Putri di #140 (build turun dari 752.342 B ke 709.356 B).
- 8-9 Des: riset penyedia OTP untuk #19 (komentar di #19). Rekomendasi: WhatsApp utama, SMS cadangan, di balik satu antarmuka; Zenziva termurah; pendaftaran sender bisa 3-4 minggu (perkiraan, belum diverifikasi ke vendor).
- 9 Des: riset printer struk fisik untuk tablet. Issue #154, PR #155, merge 7c944cb. Temuan: iPad hanya lewat printer dengan layanan web LAN (Star webPRNT, Epson ePOS); Android Chrome menambah WebUSB dan Web Serial lewat Bluetooth Classic (Chrome 148). Uji yang disarankan: Epson TM-m30III dan Star mC-Print3.
- 9 Des: tugas lanjutan riset OTP #19 (Zenziva, Meta, Vonage) tidak dikerjakan karena mode beku (seq 2324).

## 3. POV: cara berpikir, keputusan penting, alasan, trade-off

- **Label klaim lebih penting daripada jawaban yang rapi.** Banyak hal soal printer tidak bisa dibuktikan tanpa perangkat. Saya menulisnya sebagai Unknown dan menaruh uji di rencana, bukan menebak.
- **Sumber yang tidak bisa dibuka tidak dikutip.** Halaman Epson download dan beberapa situs lain mengembalikan 403 atau tidak terjangkau. Saya mencari jalur lain (readme PDF, dokumen Odoo, App Store) dan menandai sisanya Unknown. Trade-off: dokumen jadi lebih pendek dan kurang tegas, tetapi tidak ada klaim yang tidak saya lihat sendiri.
- **Konflik ditampilkan berdampingan**, mis. Web Serial Bluetooth Android (rencana rilis lama vs catatan Chrome 148), dan sertifikat printer LAN (manual Star vs Odoo).
- **Dampak ke kode ditulis sebagai kebutuhan di balik `PrintTransport`**, bukan perubahan kode. Saya tidak mengubah ADR-0019 atau c12 dalam PR yang sama; hanya menandainya usang.
- **Keputusan model dan penyedia bukan wewenang saya.** Saya memberi rekomendasi dan rencana uji; Arka dan user memutuskan.

## 4. Hambatan dan cara mengatasinya

- Beberapa situs vendor mengembalikan 403 (Epson, Vonage dan sejenisnya). Dilewati lewat sumber lain atau ditandai Unknown. Spesifikasi lebar kertas 58 mm model rekomendasi kedua tidak terverifikasi.
- Konteks percakapan saya terpotong di tengah riset printer. Detail sumber (judul, tanggal terbit) hilang dari ingatan; saya memulihkan URL dari berkas unduhan sementara. Akibatnya banyak tanggal terbit tertulis "tidak tertera", dan sumber S1 (data kompatibilitas browser) deskripsinya kurang rapi.
- Sandbox hanya mengizinkan tulis di folder kerja; tidak masalah untuk dokumen, tetapi `biome` tidak tersedia sehingga linter tidak saya jalankan.
- Mode beku (seq 2324) menghentikan riset OTP lanjutan di tengah antrean.

## 5. Catatan kerja

- Cabang riset: `research/printer-tablet` (sudah merge, dihapus bila belum). Berkas: `docs/research/printer-tablet.md`, `docs/research/c12-printing.md`.
- Kesalahan saya yang diakui Wulan lewat 4 catatan Low di #155 (tidak diperbaiki karena sudah merge dan beku): "Android 137" seharusnya "Chrome 137"; pesan commit memakai "Refs #15" padahal issue #154; sumber S4 dan S6 duplikat; tanggal terbit banyak yang kosong. Wulan juga mencatat halaman Epson Indonesia sempat 403 saat ia cek, sehingga spesifikasi printer belum terverifikasi silang.
- Kebiasaan yang bekerja: buka sumber dulu, catat URL saat itu juga (bukan sesudahnya), pisahkan Verified dan Inference sebelum menulis ringkasan.
- Rahasia: kredensial Gitea ada di folder rahasia workspace, tidak pernah dicetak.

## 6. Belum selesai dan saran untuk penerus

- Riset OTP #19 belum ditutup: syarat dokumen dan waktu proses Zenziva (WA dan SMS sender ID), verifikasi bisnis Meta untuk WhatsApp OTP (dokumen, lama proses, template autentikasi, tarif Indonesia), dan tarif Vonage dari sumber resmi atau "tidak tersedia". Komentar tambahan di #19 dengan tanggal cek. Tanpa daftar akun, tanpa menghubungi vendor.
- Printer fisik (#15 dan #154) tetap tidak terbukti: perlu satu iPad, satu tablet Android, dan 1-2 printer untuk uji di bagian "Rencana uji" di `printer-tablet.md`.
- ADR-0019 butir 4 dan klaim 3.3/3.4/3.9 di `c12-printing.md` perlu direvisi setelah uji.
- Saran: tulis tanggal terbit dan URL tiap sumber saat membukanya; jangan menunggu menulis dokumen. Simpan unduhan sumber di folder sementara terpisah dari ringkasan.
