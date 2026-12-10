// The units module owns its words, so they live in its chunk and not in the cashier's main bundle.
export const unitsMessages = {
  title: "Pilih satuan {name}",
  description: "Barang ini dijual dalam beberapa satuan.",
  base: "{name} (satuan dasar)",
  holds: "isi {factor} {base}",
  cancel: "Batal",
} as const;
