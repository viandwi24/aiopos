// The password prompt for sensitive actions: asked again when the password was last typed over 15 minutes ago.
export const reauth = {
  title: "Masukkan password lagi",
  lead: "Mengubah staf adalah aksi sensitif. Masukkan password akun Anda untuk melanjutkan.",
  password: "Password",
  confirm: "Lanjutkan",
  checking: "Memeriksa…",
  cancel: "Batal",
  required: "Password wajib diisi.",
  wrong: "Password salah.",
  tooMany: "Terlalu banyak percobaan. Tunggu sebentar lalu coba lagi.",
  network: "Tidak tersambung ke server. Periksa jaringan lalu coba lagi.",
  unknown: "Password belum bisa diperiksa. Coba lagi sebentar lagi.",
  cancelled: "Dibatalkan: password belum dimasukkan.",
} as const;
