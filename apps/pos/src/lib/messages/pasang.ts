// Text of the pairing screen (CORE-04). Words follow docs/ux/ux-principles.md section 7:
// say what happened and what to do next.
import { kasir } from "./kasir.js";

export const pasang = {
  title: kasir.pairLink,
  lead: "Minta pemilik atau manajer membuat kode pasang di admin (menu Perangkat), lalu masukkan 6 angkanya di sini. Kode berlaku 10 menit dan hanya sekali pakai.",
  code: {
    label: "Kode pasang",
    digits: "{filled} dari {total} angka terisi",
    pad: "Papan angka kode pasang",
  },
  name: { label: "Nama perangkat", fallback: "Tablet kasir", hint: "Muncul di daftar perangkat di admin." },
  submit: "Pasang",
  busy: "Memasang…",
  loading: "Menyiapkan…",
  revoked: {
    title: "Perangkat ini dicabut",
    body: "Pemilik mencabut perangkat ini dari admin. Penjualan yang belum terkirim tetap aman di tablet. Pasang lagi dengan kode baru untuk memakainya.",
  },
  paired: {
    title: "Perangkat ini sudah terpasang",
    body: "Terpasang sebagai {outlet} · {device}. Untuk memasang ulang, cabut perangkat ini di admin dulu.",
    toKasir: "Ke kasir",
  },
  owner: {
    switch: "Tablet pemilik? Masuk tanpa kode",
    back: "Pakai kode pasang",
    title: "Pasang sebagai kasir pertama",
    lead: "Untuk tablet tempat pemilik mendaftar: masuk dengan akun pemilik, pilih outlet, dan tablet ini menjadi kasir pertama (K1) tanpa kode. Akun pemilik tidak disimpan di tablet.",
    login: "Nomor HP atau email",
    password: "Password",
    signIn: "Masuk",
    signingIn: "Memeriksa…",
    business: "Usaha",
    outlet: "Outlet",
    enroll: "Pasang tablet ini",
    enrolling: "Memasang…",
    pin: {
      title: "Buat PIN Anda",
      lead: "6 angka. PIN ini dipakai Anda untuk masuk ke kasir di tablet ini.",
      label: "PIN (6 angka)",
      again: "Ulangi PIN",
      mismatch: "PIN belum sama. Ketik ulang.",
      unknown: "Belum bisa memeriksa apakah PIN Anda sudah ada. Periksa internet, lalu coba lagi.",
      retry: "Coba lagi",
      known: "PIN Anda sudah ada. Masuk ke kasir dengan PIN itu.",
    },
    noBusiness: "Akun ini belum punya usaha. Buat usaha dulu di admin, lalu kembali ke sini.",
    noOutlet: "Usaha ini belum punya outlet yang boleh Anda pasangi perangkat.",
    errors: {
      wrong: "Nomor HP, email, atau password salah.",
      too_many: "Terlalu banyak percobaan masuk. Tunggu beberapa menit, lalu coba lagi.",
      blocked: "Akun ini belum bisa masuk. Selesaikan verifikasi di admin dulu.",
      not_first:
        "Outlet ini sudah punya perangkat kasir. Tablet berikutnya dipasang dengan kode 6 digit dari admin (menu Perangkat).",
      forbidden: "Akun ini tidak boleh memasang perangkat di usaha atau outlet ini.",
      not_found: "Outlet tidak ditemukan. Muat ulang lalu pilih lagi.",
      limit: "Perangkat di outlet ini sudah mencapai batas.",
      pin_length: "PIN pemilik harus tepat 6 angka.",
      pin_taken: "PIN ini sudah dipakai staf lain. Pilih PIN yang lain.",
      reauth: "Sesi masuk sudah terlalu lama. Muat ulang halaman, lalu masuk lagi.",
      offline: "Tidak ada internet. Memasang perangkat butuh internet satu kali.",
      server: "Server sedang sibuk. Coba lagi sebentar lagi.",
      unexpected: "Pemasangan belum berhasil. Coba lagi; kalau terulang, pasang dengan kode dari admin.",
    },
  },
  errors: {
    invalid: "Kode tidak dikenal. Periksa angkanya, atau minta kode baru di admin.",
    expired: "Kode sudah lewat 10 menit. Minta kode baru di admin.",
    used: "Kode ini sudah dipakai perangkat lain. Minta kode baru di admin.",
    limit:
      "Perangkat di outlet ini sudah mencapai batas. Cabut perangkat yang tidak dipakai di admin, lalu coba lagi.",
    tooMany: "Terlalu banyak kode salah. Tunggu beberapa menit, lalu coba lagi.",
    tooManyIn: "Terlalu banyak kode salah. Coba lagi dalam {minutes} menit.",
    offline:
      "Tidak ada internet. Memasang perangkat butuh internet satu kali; sambungkan dulu, lalu coba lagi.",
    server: "Server sedang sibuk. Coba lagi sebentar lagi.",
    unexpected:
      "Pemasangan belum berhasil dan jawaban server tidak dikenal. Coba lagi; kalau terulang, hubungi pemilik.",
    save: "Kode sudah terpakai, tetapi tablet gagal menyimpannya. Minta kode baru di admin dan coba lagi.",
  },
} as const;
