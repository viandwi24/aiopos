// Text of the hidden PIN speed page (/bench/pin). It is not linked from the app; testers open the address.
export const bench = {
  title: "Uji kecepatan PIN",
  lead: "Mengukur berapa lama satu pemeriksaan PIN di perangkat ini. Hanya data tiruan: tidak memakai PIN, staf, atau jaringan, dan tidak menyimpan apa pun.",
  steps:
    "Biarkan layar menyala dan jangan pindah tab sampai selesai. Jalankan dua kali: sekali baru dibuka, sekali setelah beberapa menit. Foto atau tulis hasilnya.",
  start: "Mulai ukur",
  again: "Ukur lagi",
  running: "Mengukur… {done} dari {total}",
  noWorker: "Peramban ini tidak bisa menjalankan Web Worker, jadi uji tidak bisa dijalankan di sini.",
  failed: "Uji gagal: {reason}",
  result: {
    title: "Hasil",
    median: "Median",
    p95: "p95 (hampir yang terlambat)",
    min: "Tercepat",
    max: "Terlambat",
    warmup: "Panggilan pemanasan",
    runs: "Jumlah ukuran",
    ms: "{value} ms",
    ok: "Hasil hitung konsisten.",
    mismatch: "Hasil hitung tidak konsisten (hubungi tim).",
    verdict: {
      fine: "Di bawah 200 ms: sesuai target.",
      slow: "Di atas 200 ms tetapi di bawah 1 detik: layar PIN perlu penanda 'memeriksa'.",
      tooSlow: "Di atas 1 detik: lapor ke tim, parameter perlu ditinjau.",
    },
  },
  device: {
    title: "Perangkat",
    agent: "Peramban",
    cores: "Inti CPU",
    memory: "Memori (perkiraan peramban, GB)",
    build: "Versi aplikasi",
    unknown: "tidak diketahui",
    params: "Parameter: argon2id, memori {m} KiB, putaran {t}, jalur {p}",
  },
} as const;
