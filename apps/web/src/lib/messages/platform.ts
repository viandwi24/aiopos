// Words of the admin home, the module switches and the daily-sales card (#42).
export const platform = {
  home: {
    lead: "Ringkasan usaha Anda hari ini. Kartu di sini datang dari modul yang dinyalakan.",
    cardsLabel: "Kartu ringkasan",
    noCards: "Belum ada kartu. Nyalakan modul di halaman Modul, kartunya muncul di sini.",
    toModules: "Buka halaman Modul",
    loadingCards: "Memuat kartu…",
  },
  modules: {
    title: "Modul",
    lead: "Fitur tambahan, hanya yang Anda butuhkan. Yang mati tidak muncul di kasir. Data modul tetap ada saat dimatikan.",
    // Where a module is switched on: this page is the one place (Langganan only links here).
    pilotFree: "Selama masa uji coba aplikasi ini, semua modul gratis. Tidak ada tagihan.",
    trialRule:
      "Menyalakan modul pertama kali memulai masa coba gratis {days} hari. Setelah itu modul perlu diaktifkan dengan berlangganan; modul bisa dimatikan kapan saja.",
    trialRuleUnknown:
      "Menyalakan modul pertama kali memulai masa coba gratis. Setelah itu modul perlu diaktifkan dengan berlangganan; modul bisa dimatikan kapan saja.",
    toBilling: "Lihat Langganan",
    turnOnTrial: "Coba gratis {days} hari",
    thenPrice: "Setelah itu {price}",
    example: "Contoh",
    groups: {
      fnb: "Restoran dan kafe",
      stock: "Stok dan keuangan",
      customers: "Pelanggan",
      online: "Penjualan online",
      team: "Tim",
      example: "Contoh",
      other: "Lainnya",
    },
    loading: "Memuat modul…",
    retry: "Coba lagi",
    empty: "Server ini belum punya modul yang bisa dinyalakan.",
    on: "Nyala",
    off: "Mati",
    trial: "Uji coba",
    trialUntil: "Uji coba sampai {date}",
    turnOn: "Nyalakan",
    turnOff: "Matikan",
    open: "Buka",
    turningOn: "Menyalakan…",
    turningOff: "Mematikan…",
    switchedOn: "Modul dinyalakan.",
    switchedOff: "Modul dimatikan.",
    unknownModule: "Modul tanpa nama",
    // Names and one-line descriptions by module key. A key the app does not know shows its key.
    known: {
      "payments.piti_own": {
        name: "Piti milik sendiri",
        about:
          "Pakai akun Piti Anda sendiri untuk QRIS: tempel kunci API dan rahasia webhook, uang masuk ke akun Piti Anda.",
      },
      "insights.daily_tally": {
        name: "Penjualan harian per jam",
        about: "Kartu di Ringkasan: jumlah transaksi dan omzet hari ini, per jam.",
      },
      "fnb.tables": {
        name: "Meja",
        about:
          "Denah meja per area. Kasir memilih meja untuk tiap pesanan, pindah atau gabung meja, status meja terlihat.",
      },
      "fnb.kitchen": {
        name: "Layar dapur dan printer dapur",
        about:
          "Pesanan masuk ke layar atau printer dapur per stasiun. Butuh satu tablet berperan Layar dapur (dipasang di menu Perangkat).",
      },
      "sales.online_orders": {
        name: "Pesanan online",
        about:
          "Catat pesanan GoFood, GrabFood, ShopeeFood, dan kanal lain di kasir yang sama, dengan harga dan komisi per kanal.",
      },
      "fnb.qr_order": {
        name: "Pesan lewat QR",
        about:
          "Pelanggan memindai QR di meja, memilih menu, dan pesanan masuk ke kasir untuk diterima. Butuh modul Meja.",
      },
      "finance.accounting": {
        name: "Akuntansi",
        about:
          "Jurnal otomatis dari penjualan, kas, kasbon, dan pembelian. Laba rugi, buku besar, neraca sederhana, ekspor Excel.",
      },
      "fnb.recipes": {
        name: "Resep dan bahan baku",
        about: "Catat bahan dan resep menu. Bahan berkurang sendiri tiap penjualan, HPP tiap menu terhitung.",
      },
      "inventory.purchasing": {
        name: "Pembelian dan supplier",
        about:
          "Catat pembelian dari supplier, terima barang (stok bertambah sendiri), dan pantau hutang supplier beserta jatuh temponya.",
      },
      "loyalty.promo": {
        name: "Loyalti dan promo",
        about:
          "Poin dan tingkat member, promo berjadwal. Kasir memakai promo dan menukar poin dengan satu ketukan.",
      },
      "retail.price_types": {
        name: "Tipe pelanggan dan harga",
        about:
          "Tipe pelanggan (Umum, Reseller, Grosir) dengan harga khusus per produk. Kasir memakai harga tipe otomatis saat pelanggan dipilih.",
      },
      "retail.units": {
        name: "Satuan dan grosir",
        about:
          "Jual satu barang dalam beberapa satuan (pcs, dus, karung) dengan harga sendiri, plus harga grosir menurut jumlah. Stok tetap dalam satuan dasar.",
      },
      "retail.bundles": {
        name: "Paket",
        about:
          "Jual beberapa barang sebagai satu paket dengan harga sendiri (misalnya Paket Hemat). Kasir menjualnya seperti satu produk; stok tiap isi berkurang sendiri.",
      },
      "retail.imei": {
        name: "IMEI dan nomor seri",
        about:
          "Jual barang satu unit per nomor IMEI atau seri. Satu nomor hanya bisa terjual sekali, dan riwayat tiap nomor (terima, jual, refund) tercatat.",
      },
      "staff.attendance": {
        name: "Absensi dan jadwal",
        about:
          "Jadwal shift mingguan, absen masuk dan pulang dari kasir dengan PIN (bisa offline), penanda terlambat, dan rekap jam kerja untuk penggajian.",
      },
      "staff.commission": {
        name: "Komisi staf",
        about:
          "Komisi per staf lewat grup (persen dari penjualan bersih, bisa berbeda per kategori atau produk) dan laporan komisi per periode. Hanya laporan, tidak membayar.",
      },
      "crm.broadcast": {
        name: "Broadcast WhatsApp",
        about:
          "Kirim promo ke pelanggan yang sudah setuju, per segmen. Cara manual lewat tautan WhatsApp, tanpa biaya.",
      },
      "sales.marketplace": {
        name: "Marketplace",
        about:
          "Jaga stok di toko marketplace tetap sama dengan stok kasir, dan catat pesanan marketplace ke stok yang sama.",
      },
    },
    errors: {
      network: "Tidak bisa menghubungi server. Periksa koneksi lalu coba lagi.",
      unauthenticated: "Sesi Anda berakhir. Masuk lagi untuk melanjutkan.",
      forbidden: "Hanya pemilik atau admin yang boleh mengubah modul.",
      unavailable: "Pengaturan modul belum tersedia di server ini.",
      module_dependency_missing: "Nyalakan modul prasyaratnya lebih dulu.",
      module_unknown: "Modul ini tidak dikenal server. Muat ulang halaman Modul.",
      module_has_dependents: "Matikan modul yang bergantung padanya lebih dulu.",
      module_payment_required:
        "Masa coba modul sudah habis. Buka menu Lainnya, lalu Langganan, untuk membuat tagihan.",
      module_price_not_set:
        "Masa coba modul sudah habis dan harga belum ditetapkan, jadi belum bisa diaktifkan lagi. Data modul tetap aman.",
      unknown: "Terjadi masalah di server. Coba lagi sebentar lagi.",
    },
  },
  tally: {
    title: "Penjualan hari ini",
    outlet: "Outlet",
    allOutlets: "Semua outlet",
    retry: "Coba lagi",
    loading: "Memuat penjualan…",
    transactions: "Transaksi",
    revenue: "Omzet kotor",
    grossNote: "Omzet kotor, belum dikurangi void/refund.",
    since: "Dihitung sejak modul aktif {date}.",
    byHour: "Per jam",
    hourRow: "{hour}: {count} transaksi, {revenue}",
    empty: "Belum ada penjualan hari ini.",
    errors: {
      network: "Tidak bisa memuat penjualan. Periksa koneksi.",
      unavailable: "Penjualan harian belum tersedia di server ini.",
      inactive: "Modul penjualan harian sedang mati. Nyalakan di halaman Modul.",
      forbidden: "Akun ini tidak boleh melihat penjualan.",
      unknown: "Penjualan belum bisa dimuat. Coba lagi sebentar lagi.",
    },
  },
} as const;
