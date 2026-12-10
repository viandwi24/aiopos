// Words of the sign-in screen and the account menu of the admin web (CORE-01).
export const auth = {
  login: {
    title: "Masuk",
    lead: "Masuk dengan nomor HP atau email pemilik.",
    identity: "Nomor HP atau email",
    identityHint: "Contoh: +6281234567890 atau nama@usaha.id",
    password: "Password",
    submit: "Masuk",
    submitting: "Memeriksa...",
    identityRequired: "Isi nomor HP atau email.",
    passwordRequired: "Isi password.",
    forgot: "Lupa password?",
    noAccount: "Belum punya akun?",
    register: "Daftar",
    verifyNow: "Kirim kode verifikasi",
    sendingCode: "Mengirim kode…",
    resetDone: "Password sudah diganti. Masuk dengan password baru.",
  },
  errors: {
    invalid_credentials: "Nomor, email, atau password salah.",
    account_not_verified: "Akun ini belum diverifikasi. Selesaikan verifikasi OTP dulu.",
    tooMany: "Terlalu banyak percobaan. Coba lagi dalam {wait}.",
    tooManyNoWait: "Terlalu banyak percobaan. Tunggu sebentar lalu coba lagi.",
    network: "Tidak tersambung ke server. Periksa jaringan lalu coba lagi.",
    unknown: "Terjadi kesalahan di server. Coba lagi sebentar lagi.",
  },
  wait: { seconds: "{n} detik", minutes: "{n} menit" },
  menu: {
    business: "Usaha",
    signOut: "Keluar",
    signedInAs: "Masuk sebagai {name}",
    roles: { owner: "Pemilik", manager: "Manajer", supervisor: "Supervisor", cashier: "Kasir" },
  },
  gate: {
    checking: "Memeriksa sesi...",
    failed: "Sesi belum bisa diperiksa.",
    retry: "Coba lagi",
  },
  noBusiness: {
    title: "Belum ada usaha",
    lead: "Akun ini belum punya usaha. Buat usaha pertama untuk mulai.",
  },
} as const;
