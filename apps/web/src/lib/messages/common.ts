// Words every screen shares for a refused or failed call, when the screen has no better sentence of its own.
export const common = {
  errors: {
    network: "Tidak tersambung ke server. Periksa jaringan lalu coba lagi.",
    unauthenticated: "Sesi habis. Masuk lagi untuk melanjutkan.",
    forbidden: "Akun ini tidak punya izin untuk ini.",
    notFound: "Data tidak ditemukan. Muat ulang halaman.",
    outlet_out_of_scope: "Outlet itu di luar cakupan akun Anda.",
    rateLimited: "Terlalu banyak permintaan. Tunggu sebentar lalu coba lagi.",
    validation: "Isian belum benar: {detail}",
    unknown: "Terjadi kesalahan di server. Coba lagi sebentar lagi.",
  },
  retry: "Coba lagi",
  loadMore: "Muat lagi",
  close: "Tutup",
  cancel: "Batal",
  save: "Simpan",
  saving: "Menyimpan…",
  back: "Kembali",
  moveUp: "Naikkan {name}",
  moveDown: "Turunkan {name}",
  remove: "Lepas {name}",
  none: "–",
} as const;
