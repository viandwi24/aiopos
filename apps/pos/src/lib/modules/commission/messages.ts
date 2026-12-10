// The module owns its words, so they live in its chunk and not in the cashier's main bundle.
export const commissionMessages = {
  open: "Staf: pilih",
  openLabel: "Pilih staf yang mengerjakan {name}",
  chosen: "Staf: {staff}",
  title: "Staf untuk {name}",
  description: "Pilih staf yang mengerjakan jasa ini. Komisi baris ini menjadi miliknya, bukan kasir.",
  none: "Tanpa staf khusus (kasir)",
  empty: "Belum ada staf lain di perangkat ini.",
  done: "Selesai",
} as const;
