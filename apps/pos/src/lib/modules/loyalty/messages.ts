// The loyalty module owns its words, so they live in its chunk and not in the cashier's main bundle.
export const loyaltyMessages = {
  points: "{points} poin",
  tier: "Tingkat {name}",
  promoOffer: "Promo {name}: hemat {amount}",
  use: "Pakai",
  promoApplied: "Promo {name} dipakai",
  release: "Lepas",
  redeemTitle: "Poin {name}",
  redeemOffer: "{points} poin = potongan {amount}",
  redeemUse: "Pakai {points} poin",
  redeemApplied: "{points} poin dipakai, potongan {amount}",
  redeemRemove: "Batalkan",
  rewardTitle: "Tukar hadiah",
  rewardUse: "{name} ({points} poin)",
  rewardInCart:
    "Barang ini sudah ada di keranjang. Tukar hadiahnya sebelum menambah barangnya, atau hapus dulu barang itu dari keranjang.",
  rewardApplied: "Hadiah {name} dipakai",
  failed: "Belum bisa dipakai. Coba lagi.",
} as const;
