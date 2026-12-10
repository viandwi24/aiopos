import { describe, expect, test } from "bun:test";
import { conditionOf, FIT_TABLE, fitOf } from "./fit.js";
import { MODULE_SETUPS } from "./modules/index.js";
import { SUBTYPES } from "./subtypes.js";
import type { BusinessSubtype } from "./types.js";

const key = (e: string | { key: string }) => (typeof e === "string" ? e : e.key);

// The rows of "Peta jenis toko ke modul" as the spec states them (short names expanded). Written out again here on
// purpose: the test compares fit.ts with the spec, not with itself.
const SPEC: Record<BusinessSubtype, { pre: string[]; offer: string[] }> = {
  warung_makan: {
    pre: ["fnb.tables"],
    offer: [
      "sales.online_orders",
      "fnb.recipes",
      "inventory.purchasing",
      "loyalty.promo",
      "fnb.kitchen",
      "staff.attendance",
      "sales.storefront",
    ],
  },
  kafe: {
    pre: ["fnb.tables"],
    offer: [
      "fnb.kitchen",
      "fnb.qr_order",
      "fnb.recipes",
      "loyalty.promo",
      "sales.online_orders",
      "staff.attendance",
      "inventory.purchasing",
      "crm.broadcast",
    ],
  },
  restoran: {
    pre: ["fnb.tables", "fnb.kitchen"],
    offer: [
      "fnb.qr_order",
      "fnb.recipes",
      "inventory.purchasing",
      "finance.accounting",
      "loyalty.promo",
      "staff.attendance",
      "sales.online_orders",
      "crm.broadcast",
    ],
  },
  jajanan: {
    pre: [],
    offer: ["sales.online_orders", "loyalty.promo", "retail.bundles", "fnb.recipes", "fnb.tables"],
  },
  kue_roti: {
    pre: [],
    offer: [
      "retail.bundles",
      "fnb.recipes",
      "inventory.purchasing",
      "sales.storefront",
      "loyalty.promo",
      "retail.price_types",
      "retail.units",
    ],
  },
  kelontong: {
    pre: ["retail.units"],
    offer: [
      "loyalty.promo",
      "inventory.purchasing",
      "retail.bundles",
      "retail.price_types",
      "staff.attendance",
      "sales.online_orders",
    ],
  },
  grosir: {
    pre: ["retail.units", "retail.price_types"],
    offer: [
      "inventory.purchasing",
      "finance.accounting",
      "sales.storefront",
      "sales.marketplace",
      "staff.attendance",
      "retail.bundles",
    ],
  },
  fashion: {
    pre: [],
    offer: [
      "loyalty.promo",
      "retail.bundles",
      "sales.storefront",
      "sales.marketplace",
      "staff.commission",
      "staff.attendance",
      "retail.price_types",
      "crm.broadcast",
    ],
  },
  elektronik: {
    pre: ["retail.imei"],
    offer: [
      "retail.bundles",
      "inventory.purchasing",
      "sales.marketplace",
      "sales.storefront",
      "staff.commission",
      "loyalty.promo",
      "finance.accounting",
    ],
  },
  kecantikan: {
    pre: [],
    offer: [
      "loyalty.promo",
      "crm.broadcast",
      "retail.bundles",
      "sales.storefront",
      "sales.marketplace",
      "staff.commission",
      "staff.attendance",
    ],
  },
  toko_online: {
    pre: ["sales.storefront"],
    offer: [
      "sales.marketplace",
      "retail.bundles",
      "crm.broadcast",
      "loyalty.promo",
      "inventory.purchasing",
      "retail.units",
    ],
  },
  salon: {
    pre: [],
    offer: ["staff.commission", "staff.attendance", "loyalty.promo", "crm.broadcast", "retail.bundles"],
  },
  laundry: {
    pre: [],
    offer: [
      "loyalty.promo",
      "crm.broadcast",
      "staff.attendance",
      "inventory.purchasing",
      "retail.price_types",
      "finance.accounting",
    ],
  },
  bengkel: {
    pre: [],
    offer: [
      "inventory.purchasing",
      "staff.commission",
      "staff.attendance",
      "loyalty.promo",
      "finance.accounting",
    ],
  },
  jasa_lain: {
    pre: [],
    offer: ["staff.attendance", "loyalty.promo", "crm.broadcast", "staff.commission", "finance.accounting"],
  },
  lainnya: {
    pre: [],
    offer: [
      "loyalty.promo",
      "inventory.purchasing",
      "staff.attendance",
      "finance.accounting",
      "sales.storefront",
    ],
  },
};

describe("fit table", () => {
  for (const { key: subtype } of SUBTYPES) {
    test(`${subtype}: preselected, offered and hidden equal the spec row`, () => {
      const row = FIT_TABLE[subtype];
      expect(row.preselect.map(key).sort()).toEqual([...SPEC[subtype].pre].sort());
      expect(row.offer.map(key).sort()).toEqual([...SPEC[subtype].offer].sort());
      for (const m of Object.keys(MODULE_SETUPS)) {
        const expected = SPEC[subtype].pre.includes(m)
          ? "preselect"
          : SPEC[subtype].offer.includes(m)
            ? "offer"
            : "hide";
        expect(fitOf(subtype, m)).toBe(expected);
        expect(MODULE_SETUPS[m]?.fit[subtype] ?? "hide").toBe(expected);
      }
    });

    test(`${subtype}: hidden list is disjoint and only names real modules`, () => {
      const row = FIT_TABLE[subtype];
      const shown = new Set([...row.preselect, ...row.offer].map(key));
      for (const h of row.hidden) {
        expect(MODULE_SETUPS[h]).toBeDefined();
        expect(shown.has(h)).toBe(false);
      }
      expect(new Set(row.hidden).size).toBe(row.hidden.length);
    });
  }

  test("insights.daily_tally is hidden everywhere (founder decision)", () => {
    for (const s of SUBTYPES) expect(fitOf(s.key, "insights.daily_tally")).toBe("hide");
  });

  test("conditions of the spec rows", () => {
    expect(conditionOf("kafe", "fnb.tables")).toEqual({ selling: ["dine_in"] });
    expect(conditionOf("warung_makan", "fnb.kitchen")).toEqual({
      selling: ["dine_in"],
      team: ["small", "large"],
    });
    expect(conditionOf("kafe", "staff.attendance")).toBeUndefined();
    expect(conditionOf("warung_makan", "staff.attendance")).toEqual({ team: ["small", "large"] });
    expect(conditionOf("kelontong", "retail.units")).toEqual({ selling: ["wholesale"] });
    expect(conditionOf("restoran", "fnb.tables")).toBeUndefined();
  });
});
