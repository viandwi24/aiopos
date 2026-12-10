// All user-facing text of the cashier app, in Indonesian. Screens import from here, never write words
// in markup. `{name}` is filled with the product name from @pos/config (see index.ts).
export const id = {
  home: {
    title: "Kasir {name}",
    lead: "Menyiapkan perangkat…",
  },
  lazy: {
    failed: "Layar ini belum bisa dimuat. Periksa koneksi, lalu ketuk lagi.",
  },
  update: {
    ready: "Versi baru siap, muat ulang",
    reload: "Muat ulang",
    later: "Nanti",
  },
  example: {
    title: "Contoh komponen",
    back: "Kembali",
    slots: {
      title: "Slot modul",
      lead: "Slot ini kosong sampai sebuah modul dinyalakan untuk usaha.",
      enable: "Nyalakan modul contoh",
      disable: "Matikan modul contoh",
    },
  },
} as const;
