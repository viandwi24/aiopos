// Demo data for development and the browser tests, until pairing (CORE-04) and pull put the real
// thing in the store. Loaded only when the app is built with VITE_POS_DEMO=1; never in a release build.
// Made-up shop, made-up ids. The device code comes from `?device=K2` so two "devices" can be tried.

import type { LocalStore } from "@pos/sync";
import { META } from "./repository";
import { STAFF_TABLE } from "./staff";

const uuid = (n: number): string => `0193a6f2-9000-7000-8000-${String(n).padStart(12, "0")}`;

const CATEGORIES = [
  { id: uuid(1), name: "Makanan", sort: 1 },
  { id: uuid(2), name: "Minuman", sort: 2 },
];

// [number, name, category, sku, barcode, price]
const SIMPLE: ReadonlyArray<readonly [number, string, number, string, string | null, number]> = [
  [10, "Nasi Goreng", 1, "NG-01", "8990000000011", 25_000],
  [11, "Mie Ayam", 1, "MA-01", "8990000000028", 18_000],
  [12, "Roti Bakar", 1, "RB-01", null, 15_000],
  [13, "Es Teh", 2, "ET-01", "8990000000035", 5_000],
  [14, "Air Mineral", 2, "AM-01", "8990000000042", 4_000],
];

/**
 * Made-up cashiers of the made-up shop, with FAKE PINs that exist only in the demo build and the tests.
 * The hashes use cheap argon2id settings so the browser tests stay fast; real hashes come from the server.
 */
export const DEMO_STAFF = [
  {
    id: uuid(300),
    name: "Sari",
    pin: "1234",
    hash: "$argon2id$v=19$m=64,t=1,p=1$ZGVtby1zYWx0LXNhcmktMDE$2gsVqiqC0YIG3AniWSlI7F3mUU8EF0l2o63K+CTxHZ4",
  },
  {
    id: uuid(301),
    name: "Budi",
    pin: "5678",
    hash: "$argon2id$v=19$m=64,t=1,p=1$ZGVtby1zYWx0LWJ1ZGktMDE$1DP9Jgtcfn95YBrmtZGtTB+0ialOQZADZKUi4Y3cwXA",
  },
] as const;

export async function seedDemo(store: LocalStore): Promise<void> {
  if (await store.getMeta(META.device)) return; // a real or earlier demo setup stays

  const code = new URLSearchParams(globalThis.location?.search ?? "").get("device");
  const device = code && /^K\d{1,3}$/.test(code) ? code : "K1";

  await store.setMeta(META.device, {
    business_id: uuid(100),
    outlet_id: uuid(101),
    device_id: uuid(200 + Number(device.slice(1))),
    outlet_code: "KMG",
    device_code: device,
  });
  await store.setMeta(META.session, { membership_id: DEMO_STAFF[0].id, display_name: DEMO_STAFF[0].name });
  await store.setMeta(META.settings, {
    tax_rate_bp: 1100,
    tax_inclusive: false,
    service_charge_bp: 500,
    service_order_types: ["dine_in"],
  });

  const puts: Array<{ table: string; row: Record<string, unknown> & { id: string } }> = [];
  for (const p of DEMO_STAFF) {
    puts.push({
      table: STAFF_TABLE,
      row: {
        id: p.id,
        display_name: p.name,
        role: "cashier",
        pin_hash: p.hash,
        pin_length: p.pin.length,
        permissions: ["order.create"],
        discount_limit_bp: 0,
        archived_at: null,
      },
    });
  }
  for (const c of CATEGORIES) puts.push({ table: "categories", row: c });
  for (const [n, name, cat, sku, barcode, price] of SIMPLE) {
    puts.push({
      table: "products",
      row: { id: uuid(n), name, category_id: uuid(cat), kind: "item", tax_exempt: n === 14 },
    });
    puts.push({
      table: "product_variants",
      row: { id: uuid(n + 500), product_id: uuid(n), name: "", sku, barcode, price, is_default: true },
    });
  }
  // One product with two variants, to try the variant choice.
  puts.push({
    table: "products",
    row: { id: uuid(20), name: "Kopi Susu", category_id: uuid(2), kind: "item" },
  });
  puts.push({
    table: "product_variants",
    row: {
      id: uuid(520),
      product_id: uuid(20),
      name: "Panas",
      sku: "KS-P",
      barcode: "8990000000059",
      price: 20_000,
      is_default: true,
      sort: 0,
    },
  });
  puts.push({
    table: "product_variants",
    row: {
      id: uuid(521),
      product_id: uuid(20),
      name: "Dingin",
      sku: "KS-D",
      barcode: "8990000000066",
      price: 22_000,
      sort: 1,
    },
  });
  await store.write({ puts });
}
