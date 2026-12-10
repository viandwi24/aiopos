// Words of the quick-setup wizard engine (CORE-37): shop kinds, step names, module cards. The module texts are copied
// word for word from docs/specs/onboarding-quick-setup.md ("Contoh teks kartu modul"). No tax, fee or commission number
// appears here (hard rule 8). Keys of `modules` are the module key with dots turned into underscores.
export const setup = {
  steps: {
    type: "Jenis toko",
    scale: "Skala",
    selling: "Cara berjualan",
    payments: "Pembayaran",
    staff: "Staf",
    modules: "Modul",
    summary: "Ringkasan",
  },
  subtypes: {
    warung_makan: "Warung makan atau depot",
    kafe: "Kafe atau kedai kopi",
    restoran: "Restoran",
    jajanan: "Jajanan dan minuman (gerobak, kios)",
    kue_roti: "Kue dan roti",
    kelontong: "Toko kelontong atau minimarket",
    grosir: "Grosir",
    fashion: "Pakaian dan aksesori",
    elektronik: "Ponsel dan elektronik",
    kecantikan: "Kosmetik dan perawatan",
    toko_online: "Jualan online",
    salon: "Salon dan barbershop",
    laundry: "Laundry",
    bengkel: "Bengkel",
    jasa_lain: "Jasa lainnya",
    lainnya: "Lainnya",
  },
  selling: {
    dine_in: "Makan di tempat",
    takeaway: "Bawa pulang",
    delivery_own: "Antar sendiri",
    delivery_apps: "Lewat aplikasi ojek online",
    online_store: "Toko online sendiri",
    marketplace: "Marketplace",
    wholesale: "Grosir atau reseller",
  },
  generic: {
    question: "Mau menyalakan modul ini?",
    description: "Modul tambahan. Buka halaman Modul untuk keterangan lengkapnya.",
  },
  inputs: {
    tableCount: "Jumlah meja",
    defaultChannels: "Pakai kanal bawaan",
    storeAddress: "Alamat toko",
    priceTypeNames: "Nama tipe pelanggan",
  },
  next: {
    printQr: "Cetak QR meja",
    commission: "Atur persen komisi",
  },
  modules: {
    fnb_tables: {
      question: "Toko Anda mau ada meja?",
      description:
        "Lihat denah meja, tahu mana yang terisi, pindah atau gabung meja. Menyimpan dan membayar tetap secepat biasa.",
    },
    fnb_kitchen: {
      question: "Pesanan perlu sampai ke dapur atau bar?",
      description: "Pesanan muncul sebagai tiket di layar dapur lengkap dengan lama menunggu; bisa dicetak.",
    },
    fnb_qr_order: {
      question: "Pelanggan boleh memesan sendiri lewat HP?",
      description: "Pelanggan memindai QR di meja, memilih menu, lalu mengirim. Kasir tinggal menerima.",
    },
    fnb_recipes: {
      question: "Mau tahu modal tiap menu?",
      description: "Catat bahan dan resep; stok bahan berkurang otomatis dan harga pokok menu terhitung.",
    },
    inventory_purchasing: {
      question: "Anda membeli barang dari supplier?",
      description: "Catat pesanan, barang datang, dan hutang ke supplier. Stok bertambah otomatis.",
    },
    finance_accounting: {
      question: "Perlu pembukuan yang rapi?",
      description:
        "Jurnal terbentuk otomatis dari penjualan dan kas; ada laba rugi dan neraca sederhana. Tidak perlu paham akuntansi.",
    },
    loyalty_promo: {
      question: "Mau memberi poin dan promo untuk pelanggan setia?",
      description:
        "Pelanggan mengumpulkan poin dan naik tingkat; promo berjadwal seperti happy hour. Kasir tidak bertambah langkah.",
    },
    crm_broadcast: {
      question: "Mau kirim promo ke pelanggan lewat WhatsApp?",
      description: "Pilih siapa, tulis pesan, kirim. Hanya ke pelanggan yang sudah setuju.",
    },
    sales_online_orders: {
      question: "Berjualan lewat GoFood, GrabFood, atau ShopeeFood?",
      description:
        "Catat pesanan aplikasi di kasir yang sama dengan harga online, lihat perkiraan komisi dan sisa bersih per aplikasi.",
    },
    sales_marketplace: {
      question: "Berjualan di marketplace juga?",
      description:
        "Stok di marketplace mengikuti stok kasir. Saat ini mode uji: belum tersambung ke marketplace sungguhan.",
    },
    sales_storefront: {
      question: "Mau punya halaman toko online?",
      description: "Halaman toko dengan katalog, keranjang, dan checkout tanpa akun. Pesanan masuk ke kasir.",
    },
    staff_attendance: {
      question: "Mau mencatat absensi tim?",
      description:
        "Staf absen dengan PIN di kasir; Anda melihat jam kerja dan lembur. Tidak menghitung gaji.",
    },
    staff_commission: {
      question: "Staf mendapat komisi penjualan?",
      description:
        "Atur persen komisi per grup staf dan lihat laporannya. Pembayaran komisi Anda lakukan sendiri.",
    },
    retail_price_types: {
      question: "Harga berbeda untuk reseller atau grosir?",
      description: "Buat tipe pelanggan dan harga per tipe. Pilih pelanggan di kasir, harga ikut tipenya.",
    },
    retail_units: {
      question: "Barang dijual dalam satuan berbeda (pcs, dus, karung)?",
      description: "Satu barang, beberapa satuan dengan harga masing-masing, plus harga grosir bertingkat.",
    },
    retail_imei: {
      question: "Menjual ponsel atau barang bernomor seri?",
      description:
        "Setiap unit tercatat per IMEI atau nomor seri, tidak bisa terjual dua kali, riwayatnya jelas.",
    },
    retail_bundles: {
      question: "Mau menjual paket hemat?",
      description:
        "Gabungkan beberapa produk menjadi satu paket berharga sendiri. Di kasir dijual seperti produk biasa.",
    },
    insights_daily_tally: {
      question: "Ingin ringkasan penjualan harian?",
      description: "Kartu ringkas jumlah pesanan dan omzet kotor per hari.",
    },
  },
} as const;
