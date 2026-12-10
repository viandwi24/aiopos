// Words of the devices admin screen (CORE-04): pairing codes, the list, and revoking a tablet.
export const devices = {
  title: "Perangkat",
  lead: "Pasang tablet kasir dengan kode 6 digit, lihat status tiap tablet, dan cabut yang hilang atau tidak dipakai.",
  newCode: "Buat kode pasang",
  retry: "Coba lagi",
  loading: "Memuat perangkat…",
  emptyTitle: "Belum ada tablet terpasang",
  empty: "Buat kode pasang, lalu masukkan di aplikasi kasir pada tablet. Tablet pertama menjadi K1.",
  allOutlets: "Semua outlet",
  outlet: "Outlet",
  noOutlets: "Belum ada outlet yang bisa dipakai akun ini.",
  roles: {
    cashier: "Kasir",
    customer_display: "Layar pelanggan",
    queue_display: "Layar antrean",
    kiosk: "Kios pesan sendiri",
    kitchen_display: "Layar dapur",
  },
  table: {
    code: "Kode",
    name: "Nama",
    outlet: "Outlet",
    lastSeen: "Terakhir terlihat",
    pending: "Belum tersinkron",
    status: "Status",
    actions: "Aksi",
    active: "Aktif",
    revoked: "Dicabut",
    revoke: "Cabut",
    pendingNone: "Tidak ada",
    pendingSome: "{n} data",
  },
  // A tablet that has not synced for a while (#128): its local data can be lost, so the screen says it plainly.
  idle: {
    badge: "Diam",
    notice:
      "Tidak sinkron lebih dari {days} hari (terakhir sinkron {last}). Minta kasir membuka aplikasinya sampai sinkron selesai: di iPad, data lokal yang lama tidak dibuka bisa hilang.",
    neverSynced: "belum pernah",
    summaryOne: "1 tablet diam. Minta kasirnya membuka aplikasi kasir dan menunggu sinkron selesai.",
    summaryMany: "{n} tablet diam. Minta kasirnya membuka aplikasi kasir dan menunggu sinkron selesai.",
  },
  // The server only guesses a re-pair (same outlet, name, role and platform), so the words say "mungkin".
  reinstalled: {
    badge: "Mungkin dipasang ulang",
    notice:
      "Mungkin dipasang ulang: ada tablet {code} yang lebih baru dengan nama yang sama di outlet ini. Data lokal di tablet ini mungkin sudah hilang, jadi periksa dulu bila ada data yang belum tersinkron. Cabut tablet ini bila memang tidak dipakai lagi.",
    noticeNoCode:
      "Mungkin dipasang ulang: ada tablet yang lebih baru dengan nama yang sama di outlet ini. Data lokal di tablet ini mungkin sudah hilang. Cabut tablet ini bila memang tidak dipakai lagi.",
  },
  lastSeen: {
    never: "Belum pernah",
    justNow: "Baru saja",
    minutes: "{n} menit lalu",
    hours: "{n} jam lalu",
    days: "{n} hari lalu",
  },
  pairing: {
    title: "Kode pasang tablet",
    intro: "Pilih outlet, lalu buat kodenya. Tablet akan dipasang sebagai kasir.",
    moreOptions: "Opsi lain (jenis tablet)",
    role: "Peran",
    exitPin: "PIN keluar kios",
    exitPinHint:
      "6 angka. Dipakai petugas untuk keluar dari mode kios di tablet ini. Tidak bisa dilihat lagi sesudah kode dibuat; untuk menggantinya, pasang ulang kios.",
    roleHint: "Peran tidak bisa diubah sesudah dipasang. Untuk mengganti, cabut tablet dan pasang lagi.",
    create: "Buat kode",
    creating: "Membuat…",
    again: "Buat kode baru",
    done: "Selesai",
    cancel: "Batal",
    yourCode: "Kode pasang",
    howTo:
      "Di tablet kasir, pilih Pasang tablet lalu masukkan kode ini. Kode hanya tampil sekali dan dipakai sekali.",
    validFor: "Berlaku {time} lagi",
    expired: "Kode ini sudah kedaluwarsa. Buat kode baru.",
    validUntil: "Sampai pukul {clock}",
  },
  revokeDialog: {
    title: "Cabut {name} ({code})?",
    body: "Tablet ini langsung tidak bisa membuat transaksi baru. Data yang belum tersinkron tetap dikirim dan menunggu tinjauan Anda.",
    confirm: "Cabut tablet",
    cancel: "Batal",
    done: "Tablet dicabut.",
  },
  errors: {
    unauthenticated: "Sesi habis. Masuk lagi untuk melanjutkan.",
    forbidden: "Akun ini tidak boleh mengatur perangkat.",
    network: "Tidak tersambung ke server. Periksa jaringan lalu coba lagi.",
    unknown: "Terjadi kesalahan di server. Coba lagi sebentar lagi.",
    notFound: "Perangkat atau outlet tidak ditemukan.",
    outlets: "Daftar outlet belum bisa dimuat.",
  },
} as const;
