// Starter categories per shop kind (spec "Data awal"): names only, no products, no prices.
import type { BusinessSubtype } from "./types.js";

const STARTER: Record<BusinessSubtype, readonly string[]> = {
  warung_makan: ["Makanan", "Lauk", "Minuman", "Tambahan"],
  kafe: ["Kopi", "Non-kopi", "Makanan", "Camilan"],
  restoran: ["Hidangan utama", "Pembuka", "Penutup", "Minuman"],
  jajanan: ["Jajanan", "Minuman", "Tambahan"],
  kue_roti: ["Roti", "Kue", "Kue kering", "Minuman"],
  kelontong: ["Sembako", "Makanan ringan", "Minuman", "Kebutuhan rumah"],
  grosir: ["Sembako", "Minuman", "Makanan ringan", "Kebutuhan rumah"],
  fashion: ["Atasan", "Bawahan", "Aksesori"],
  elektronik: ["Ponsel", "Aksesori", "Perangkat lain"],
  kecantikan: ["Perawatan wajah", "Perawatan tubuh", "Rambut", "Rias"],
  toko_online: [],
  salon: ["Potong rambut", "Perawatan rambut", "Perawatan lain"],
  laundry: ["Cuci", "Setrika", "Paket"],
  bengkel: ["Jasa servis", "Suku cadang", "Oli dan cairan"],
  jasa_lain: ["Jasa"],
  lainnya: [],
};

export function starterCategories(subtype: BusinessSubtype | null): string[] {
  return subtype ? [...STARTER[subtype]] : [];
}
