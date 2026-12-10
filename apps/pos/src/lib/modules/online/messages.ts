// The online-orders module owns its words, so they live in its chunk and not in the cashier's main bundle.
export const onlineMessages = {
  chooseChannel: "Kanal",
  chip: "Kanal: {name}",
  pickTitle: "Kanal pesanan",
  pickLead: "Pesanan dari aplikasi ojek online memakai harga kanalnya. Pilih kanal sebelum menambah barang.",
  noChannel: "Tanpa kanal",
  refLabel: "Nomor pesanan di aplikasi (opsional)",
  refPlaceholder: "Contoh: F-1234",
  done: "Selesai",
  cancel: "Batal",
  close: "Tutup",
  failed: "Kanal belum tersimpan. Coba lagi.",
  priceNote:
    "Harga kanal berlaku untuk barang yang ditambah sesudah memilih. Barang di tagihan yang sudah tersimpan tidak berubah.",
  payWith: "Bayar dengan {method}",
  inbox: "Pesanan online",
  inboxTitle: "Pesanan online masuk",
  inboxLead:
    "Pesanan dari penyedia menunggu diterima. Terima akan mengisi keranjang dengan barang dan harganya.",
  inboxEmpty: "Belum ada pesanan masuk.",
  accept: "Terima",
  reject: "Tolak",
  lines: "{count} barang",
  from: "dari {name}",
  unknownItem: "Ada barang yang belum ada di katalog (cocokkan SKU di Admin).",
  ambiguousPrice:
    "Pesanan ini memuat satu barang dengan dua harga berbeda. Tolak dan minta pelanggan memesan ulang.",
  cartBusy: "Simpan atau kosongkan keranjang di layar dulu.",
  accepted: "Pesanan dimasukkan ke keranjang. Simpan atau bayar seperti biasa.",
  rejected: "Pesanan ditolak.",
  decideFailed: "Belum berhasil. Coba lagi.",
} as const;
