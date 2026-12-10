// The storefront module owns its words, so they live in its chunk and not in the cashier's main bundle.
export const storefrontMessages = {
  listTitle: "Pesanan toko online",
  empty: "Tidak ada pesanan toko online yang menunggu.",
  makeBill: "Buat tagihan",
  made: "Tagihan untuk {label} dibuat.",
  madePaid: "Tagihan {label} dibuat dan sudah lunas lewat QRIS. Tekan Bayar untuk menyelesaikan.",
  failed: "Belum berhasil. Coba lagi.",
  paid: "Sudah dibayar QRIS",
  unpaid: "Belum dibayar",
  pickup: "Ambil di toko",
  delivery: "Dikirim",
} as const;
