# Definisi selesai

## Cerita pengguna selesai jika

- [ ] Semua kriteria terima di spec modul (`docs/specs/`) terpenuhi dan punya tes yang menyebut ID fitur.
- [ ] `bun run check` hijau, dan buktinya ditempel di PR (output, tangkapan layar, atau rekaman).
- [ ] Spec diperbarui di PR yang sama jika perilaku berubah; ADR baru jika arsitektur berubah.
- [ ] Bekerja offline, atau ketidaktersediaannya saat offline dijelaskan di layar (prinsip UX 5).
- [ ] Teks layar dalam bahasa Indonesia, dari berkas pesan, sesuai `docs/ux/ux-principles.md` bagian 7.
- [ ] Izin diperiksa di perangkat dan di server.
- [ ] Aksi yang mengubah uang atau stok tercatat dengan pelaku, penyetuju (jika ada), dan muncul di log audit jika termasuk daftar CORE-35.
- [ ] Kontrak OpenAPI diperbarui jika ada endpoint baru atau berubah.
- [ ] Tabel baru punya RLS, kunci asing komposit, dan tes isolasi.
- [ ] Kinerja di perangkat acuan tidak melanggar NFR.
- [ ] Ditinjau sesuai `docs/engineering/coding-standards.md` bagian 5; area uang, sinkron, RLS, dan pembayaran juga ditinjau agent terpisah (skill `review`).
- [ ] Rencana di `docs/plans/active/` dipindah ke `docs/plans/done/` jika ada.
- [ ] Kesalahan yang ditemukan saat mengerjakan dicatat sebagai gotcha di spec modul atau `AGENTS.md`.
- [ ] Didemokan di staging kepada pemilik produk dan disetujui.
- [ ] Dokumen di `docs/` diperbarui jika aturannya berubah.

## Sprint selesai jika

- [ ] Semua cerita yang dijanjikan selesai menurut daftar di atas, atau dipindahkan dengan alasan tertulis.
- [ ] Staging berjalan dengan build terakhir dan seed demo.
- [ ] Tidak ada bug kritis terbuka di area uang, sinkron, atau isolasi tenant.
- [ ] Demo sprint dilakukan dengan alur nyata di perangkat acuan.

## Rilis selesai jika

- [ ] Daftar uji perangkat nyata (printer, laci, offline) lulus di semua perangkat uji.
- [ ] Simulasi sinkron panjang lulus.
- [ ] Catatan rilis dalam bahasa Indonesia untuk usaha pilot.
- [ ] Rencana rollback ditulis.
