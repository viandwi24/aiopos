// Text of the PIN screen and the switch-cashier screen (CORE-05, CORE-06). Words follow docs/ux/ux-principles.md
// section 7: say what happened and what to do next. The two lock messages are different on purpose: one is
// about wrong PINs, the other about an idle screen.
export const pin = {
  title: "Siapa yang bertugas?",
  lead: "Ketuk nama, lalu masukkan PIN.",
  list: "Daftar kasir",
  pinTitle: "PIN {name}",
  pinLabel: "PIN",
  digits: "{filled} dari {total} angka terisi",
  pad: { group: "Papan angka PIN", clear: "Hapus", back: "Hapus satu angka" },
  back: "Ganti nama",
  checking: "Memeriksa PIN…",
  locked: "Terkunci",
  lockedFor: "Terkunci {time}",
  reasons: {
    idle: "Layar terkunci karena tidak dipakai. Masukkan PIN.",
    removed: "Akun kasir ini sudah tidak aktif di outlet ini. Pilih nama lain, atau hubungi pemilik.",
    manual: "Layar dikunci. Pesanan yang sedang dibuat tetap tersimpan. Masukkan PIN untuk lanjut.",
  },
  errors: {
    wrong: "PIN salah. Sisa {remaining} kali coba.",
    wrongLast: "PIN salah. Sisa 1 kali coba sebelum terkunci.",
    lockedNow: "PIN salah 5 kali. Coba lagi dalam 5 menit.",
    lockedStill: "{name} masih terkunci di perangkat ini. Coba lagi dalam {time}.",
    unknown: "Nama ini sudah tidak ada di daftar perangkat. Pilih nama lain.",
    unusable: "PIN orang ini belum bisa diperiksa di perangkat. Minta pemilik mengatur ulang PIN di admin.",
    unavailable: "PIN belum bisa diperiksa. Coba lagi.",
    notAllowed: "Orang ini tidak punya izin untuk menyetujui aksi ini. Pilih nama lain.",
  },
  empty: {
    title: "Belum ada data kasir di perangkat ini",
    offline:
      "Sambungkan tablet ke internet sekali supaya daftar kasir terunduh. Setelah itu kasir bisa dipakai tanpa internet.",
    waiting: "Daftar kasir sedang diunduh. Tunggu sebentar.",
    none: "Belum ada kasir dengan PIN untuk outlet ini. Minta pemilik membuat PIN di admin: menu Staf, pilih nama, lalu Atur PIN.",
  },
  switch: {
    open: "Ganti kasir",
    title: "Ganti kasir",
    lead: "Pesanan yang sedang dibuat tetap ada. Ketuk nama, lalu masukkan PIN.",
    cancel: "Batal",
  },
} as const;
