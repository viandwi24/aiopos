// Shared contract for the quick-setup wizard (CORE-37). Copied from docs/specs/onboarding-quick-setup.md; change the spec first.
export type BusinessSubtype =
  | "warung_makan"
  | "kafe"
  | "restoran"
  | "jajanan"
  | "kue_roti"
  | "kelontong"
  | "grosir"
  | "fashion"
  | "elektronik"
  | "kecantikan"
  | "toko_online"
  | "salon"
  | "laundry"
  | "bengkel"
  | "jasa_lain"
  | "lainnya";
export type SellingWay =
  | "dine_in"
  | "takeaway"
  | "delivery_own"
  | "delivery_apps"
  | "online_store"
  | "marketplace"
  | "wholesale";
export type TeamSize = "solo" | "small" | "large";
export type Fit = "preselect" | "offer" | "hide"; // per jenis toko

export interface ModuleSetup {
  key: string; // kunci modul, mis. "fnb.tables"
  group: "fnb" | "stock" | "customers" | "online" | "team" | "other"; // sama dengan GROUP_OF di summary.ts
  questionKey: string; // kunci pesan, teks: tabel "Contoh teks kartu modul"
  descriptionKey: string;
  illustration: string; // kunci di docs/design/illustrations.md, mis. "module-fnb-tables"
  weight: number; // urutan antar kartu yang sama pantasnya (kecil = lebih dulu)
  fit: Partial<Record<BusinessSubtype, Fit>>; // tanpa entri = "hide"
  fitByPreset?: Partial<Record<"fnb" | "retail" | "service" | "other", Fit>>; // cadangan bila jenis toko tak disebut
  triggers?: {
    // jawaban yang mengangkat hide menjadi offer
    selling?: SellingWay[];
    team?: TeamSize[];
    multiOutlet?: boolean;
  };
  onlyIf?: { selling?: SellingWay[]; team?: TeamSize[] }; // tanpa jawaban ini kartu ditahan (syarat "(jika ...)" di peta)
  dependsOn: string[]; // cermin depends_on server; tes membandingkan
  worksBetterWith?: string[]; // sekadar petunjuk, mis. inventory.purchasing -> fnb.recipes
  honesty?: "mock"; // menambah label "Mode uji" (marketplace)
  inline?: InlineInput[]; // isian kecil di kartu
  effects: Effect[]; // yang terjadi saat "Ya" diterapkan, selain menyalakan modul
  starter?: string; // id kumpulan data awal
  nextSteps?: { labelKey: string; href: string }[]; // untuk layar Selesai
}

export type InlineInput =
  | { kind: "count"; id: string; labelKey: string; min: number; max: number; default: number }
  | { kind: "text"; id: string; labelKey: string; maxLength: number; derive?: "slug_from_business_name" }
  | { kind: "checkbox"; id: string; labelKey: string; default: boolean }
  | { kind: "multi"; id: string; labelKey: string; options: string[]; defaults: string[] };

export type Effect =
  | { kind: "enable_module" } // selalu ada, urut menurut dependsOn
  | { kind: "setting"; field: string; value: unknown } // PATCH /v1/settings, hanya kolom yang tertulis
  | { kind: "call"; op: string; from: string[] }; // satu operasi modul, dari id isian
