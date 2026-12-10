# Daftar risiko

Ditinjau setiap tinjauan arsitektur (dua sprint sekali). Kemungkinan dan dampak: Rendah, Sedang, Tinggi.

| ID | Risiko | Kemungkinan | Dampak | Pemilik | Mitigasi | Tanda bahaya |
|---|---|---|---|---|---|---|
| R1 | Pencetakan Bluetooth dari Capacitor tidak andal di printer murah | Sedang | Tinggi | Engineer Android | Spike C12 di Sprint 0; plugin Kotlin sendiri; daftar printer yang diuji dan direkomendasikan | Keberhasilan cetak < 99% di spike |
| R2 | Sinkron offline kehilangan atau menggandakan transaksi | Sedang | Tinggi | CTO | Data hanya bertambah; ID dari klien; idempotensi; simulasi di CI; spike C13 | Satu kasus kehilangan data di uji mana pun |
| R3 | Kontrak dan integrasi penyedia QRIS lebih lama dari perkiraan | Tinggi | Sedang | Pendiri + CTO | Mulai pemilihan penyedia sekarang (Q3); QRIS dijadwalkan Sprint 7; adaptor palsu untuk pengembangan | Belum ada daftar pendek di akhir Sprint 0 |
| R4 | Klaim "kasir di perangkat apa pun" tidak terpenuhi untuk struk cetak di iPad dan laptop | Tinggi | Sedang | CTO | Nyatakan batasan sejak sekarang (`docs/architecture/devices-and-printing.md` bagian 2); struk digital; jembatan cetak di Tahap 3 | Pilot meminta iPad dengan printer |
| R5 | Kinerja buruk di tablet kelas bawah | Sedang | Tinggi | Frontend lead | Anggaran bundel; uji di perangkat acuan setiap rilis; virtualisasi grid produk | NFR-01 atau NFR-03 gagal |
| R6 | Lingkup melebar karena 12 modul sudah dirancang | Tinggi | Tinggi | CTO + pemilik produk | Lingkup MVP tertulis di PRD; perubahan lingkup harus mengganti, bukan menambah | Cerita baru masuk sprint tanpa yang lain keluar |
| R7 | Sulit mendapat usaha pilot | Sedang | Tinggi | Pendiri | Mulai rekrut sekarang (Q6); pemasangan langsung; perjanjian pilot sederhana | Kurang dari 5 usaha bersedia pada Sprint 6 |
| R8 | Kewajiban perlindungan data pribadi belum dipahami | Sedang | Tinggi | Pendiri | Konsultan hukum sebelum pilot; minimisasi data sejak MVP (`docs/architecture/security.md` bagian 5) | Belum ada tinjauan hukum pada Sprint 7 |
| R9 | Kompetitor menurunkan harga atau membuka fitur gratis | Sedang | Sedang | Pendiri | Bersaing pada pengalaman, bukan hanya harga; paket gratis yang lengkap | Pengumuman harga kompetitor |
| R10 | Rekrutmen engineer Go dan Svelte lambat | Sedang | Tinggi | CTO | Mulai rekrut sekarang; dokumentasi ini mempercepat orientasi; pertimbangkan kontraktor untuk Android | Posisi kosong lebih dari 6 minggu |
| R11 | Perhitungan pajak tidak sesuai praktik daerah | Sedang | Sedang | Pemilik produk | Pengaturan fleksibel (CORE-13); tinjauan konsultan pajak (Q9) | Keluhan pilot tentang total |
| R12 | Jam perangkat salah merusak laporan harian | Tinggi | Rendah | Backend lead | Koreksi selisih jam (`docs/architecture/offline-sync.md` bagian 7); `recorded_at` di server | Median selisih jam > 10 menit |
| R13 | Hash PIN di perangkat dibongkar | Rendah | Sedang | CTO | Risiko diterima dan dicatat; cabut perangkat; audit | Laporan perangkat dicuri |
| R14 | Satu engineer Android menjadi titik tunggal | Tinggi | Sedang | CTO | Dokumentasi plugin; pasangkan dengan engineer lain; tinjauan kode wajib | Engineer Android tidak tersedia > 1 minggu |
