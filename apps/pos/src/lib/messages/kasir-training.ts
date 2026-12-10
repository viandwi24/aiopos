// Text of training mode ("Mode latihan", docs/specs/training-mode.md). Merged into `messages.kasir` (index.ts).
export const kasirTraining = {
  training: {
    menu: "Mode latihan",
    banner: "MODE LATIHAN — transaksi tidak tercatat",
    bannerLead: "Data latihan terpisah dari data asli dan dihapus saat keluar.",
    exit: "Keluar latihan",
    exiting: "Keluar…",
    starting: "Menyiapkan latihan…",
    startTitle: "Mulai mode latihan?",
    startBody:
      "Anda berlatih di data terpisah: tidak ada penjualan, stok, kas, struk, kasbon, atau poin asli yang berubah. Penjualan yang sedang Anda kerjakan tetap aman dan kembali saat Anda keluar dari latihan.",
    start: "Mulai latihan",
    cancel: "Batal",
    busy: "Selesaikan atau batalkan pembayaran dulu.",
    failed: "Mode latihan belum bisa dibuka. Coba lagi.",
  },
} as const;
