## Apa dan kenapa

<!-- Satu atau dua kalimat. Sebut ID: CORE-xx / US-xxx / ADR-xxxx -->

## Bukti

<!-- Wajib. Tempel output, tangkapan layar, atau rekaman. "Sudah dites" tanpa bukti tidak diterima. -->
- [ ] `bun run check` hijau (tempel baris ringkasan)
- [ ] Perilaku baru terlihat: tangkapan layar, rekaman, atau respons API

## Dampak

- [ ] Spec di `docs/specs/` ikut diubah jika perilaku berubah
- [ ] Migrasi hanya menambah (expand); yang menghapus dipisah ke rilis berikutnya
- [ ] Perubahan uang: vektor baru di `packages/contracts/test-vectors/money`, Go dan TS sama-sama lulus
- [ ] Mutasi sinkron baru: `docs/architecture/offline-sync.md` dan `docs/architecture/openapi.yaml` diperbarui
- [ ] Tidak ada rahasia, data pelanggan asli, atau nilai produksi

## Dibuat dengan agent AI?

- [ ] Ya. Sudah saya baca baris per baris dan saya bertanggung jawab atasnya.
- [ ] Ditinjau agent terpisah yang tidak menulis kodenya (wajib untuk uang, sinkron, RLS, pembayaran)
