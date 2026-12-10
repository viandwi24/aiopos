// The bundles module owns its words, so they live in its chunk and not in the cashier's main bundle.
export const bundlesMessages = {
  /** "isi: 2× Kopi Susu, 1× Roti Bakar" under the cart line and on the receipt. */
  contents: "isi: {items}",
} as const;
