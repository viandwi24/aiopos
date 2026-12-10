// Text about keeping the sales on the tablet safe (issue #128): open from the Home Screen on iPad/iPhone,
// the storage state, and the warning for sales that wait too long. Words follow docs/ux/ux-principles.md section 7.
export const perangkat = {
  homeScreen: {
    title: "Buka dari Layar Utama dulu",
    lead: "Di iPad dan iPhone, aplikasi kasir harus dibuka dari ikon di Layar Utama, bukan dari tab Safari. Pasang perangkat setelah itu.",
    why: "Safari boleh menghapus semua data situs yang tidak dibuka selama 7 hari, termasuk penjualan yang belum terkirim. Dari Layar Utama data jauh lebih terjaga.",
    stepsTitle: "Caranya",
    steps: [
      "Di Safari, ketuk tombol Bagikan (kotak dengan panah ke atas).",
      "Pilih “Tambahkan ke Layar Utama”, lalu ketuk Tambah.",
      "Tutup tab ini. Buka kasir dari ikon baru di Layar Utama, lalu pasang perangkat di sana.",
    ],
  },
  info: {
    title: "Info perangkat",
    storage: {
      label: "Penyimpanan data",
      persistent: "Tetap: browser berjanji tidak menghapus data penjualan.",
      best_effort:
        "Bisa dihapus browser kalau ruang habis atau lama tidak dibuka. Kirim penjualan ke server tiap hari.",
      unsupported: "Browser ini tidak bisa menjamin penyimpanan. Kirim penjualan ke server tiap hari.",
      checking: "Memeriksa…",
    },
    opened: {
      label: "Dibuka dari",
      homeScreen: "Layar Utama atau aplikasi terpasang",
      browser: "Tab browser",
    },
    device: {
      label: "Perangkat",
      paired: "{outlet} · {device}",
      unpaired: "Belum dipasang",
    },
    qrisSound: {
      label: "Bunyi pembayaran QRIS",
      hint: "Bunyi pendek di tablet ini saat pembayaran QRIS masuk. Hanya berlaku di tablet ini.",
    },
  },
  staleQueue: {
    title: "Ada perubahan data yang belum terkirim lebih dari 24 jam",
    body: "{count} perubahan data belum sampai ke server, yang tertua {age}. Hubungkan tablet ke internet agar terkirim. Data di tablet bisa hilang kalau browser membersihkannya.",
    ageHours: "{hours} jam lalu",
    ageDays: "{days} hari lalu",
  },
} as const;
