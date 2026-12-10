import { describe, expect, test } from "bun:test";
import { messages } from "#lib";
import {
  channelText,
  discountLabel,
  lineTitle,
  modifiersOf,
  type OrderDetail,
  orderTypeText,
  qtyText,
  refundReason,
  totalRows,
  voidReason,
} from "./detail.js";
import { defaultFilter, filterFromUrl, filterToUrl, isFiltered, statusTone, toQuery } from "./filters.js";

const today = "2026-12-09";
const SHIFT = "0193a1b2-0000-7000-8000-000000000001";

describe("order filters", () => {
  test("the default is the last seven days and makes an empty URL", () => {
    const f = defaultFilter(today);
    expect([f.from, f.to]).toEqual(["2026-12-03", today]);
    expect(filterToUrl(f, today)).toBe("");
    expect(isFiltered(f, today)).toBe(false);
  });

  test("a URL round-trips, and broken values fall back", () => {
    const f = {
      ...defaultFilter(today),
      status: "voided" as const,
      searchKind: "customer" as const,
      search: "Budi",
    };
    const url = filterToUrl(f, today);
    expect(filterFromUrl(new URLSearchParams(url), today)).toEqual(f);
    const broken = filterFromUrl(
      new URLSearchParams("status=lost&outlet=x&by=zzz&from=2026-13-01&to=2026-12-01"),
      today,
    );
    expect(broken.status).toBe("");
    expect(broken.outlet).toBe("");
    expect(broken.searchKind).toBe("number");
    expect(broken.from).toBe("");
  });

  test("a link to one shift shows every day of it", () => {
    const f = filterFromUrl(new URLSearchParams(`shift=${SHIFT}`), today);
    expect(f.shift).toBe(SHIFT);
    expect([f.from, f.to]).toEqual(["", ""]);
    expect(filterToUrl(f, today)).toBe(`?shift=${SHIFT}`);
  });

  test("a link from a customer asks for that customer on every day", () => {
    const CUSTOMER = "0190a000-0000-7000-8000-00000000c001";
    const f = filterFromUrl(new URLSearchParams(`customer=${CUSTOMER}`), today);
    expect(f.customerId).toBe(CUSTOMER);
    expect([f.from, f.to]).toEqual(["", ""]);
    expect(filterToUrl(f, today)).toBe(`?customer=${CUSTOMER}`);
    expect(toQuery(f)).toEqual({ ok: true, query: { customer_id: CUSTOMER } });
    expect(filterFromUrl(new URLSearchParams("customer=nope"), today).customerId).toBe("");
  });

  test("query: totals are rupiah without floats, numbers lose a leading #", () => {
    const base = defaultFilter(today);
    const total = toQuery({ ...base, searchKind: "total", search: "25.000" });
    expect(total).toEqual({ ok: true, query: { from: "2026-12-03", to: today, total: 25000 } });
    expect(toQuery({ ...base, searchKind: "total", search: "25,5" }).ok).toBe(false);
    const number = toQuery({ ...base, searchKind: "number", search: "#0087" });
    expect(number.ok && number.query.number).toBe("0087");
  });

  test("from after to is refused before calling the server", () => {
    const r = toQuery({ ...defaultFilter(today), from: "2026-12-10", to: "2026-12-01" });
    expect(r.ok).toBe(false);
  });

  test("status tones", () => {
    expect(statusTone("paid")).toBe("success");
    expect(statusTone("voided")).toBe("destructive");
  });
});

function order(over: Partial<OrderDetail> = {}): OrderDetail {
  return {
    id: "o",
    number: "K1-0087",
    outlet_id: "x",
    outlet_name: "Pusat",
    device_id: "d",
    device_code: "K1",
    status: "paid",
    total: 33000,
    paid_total: 33000,
    refunded_total: 0,
    created_by: { id: "p", name: "Sari" },
    created_at: "2026-12-09T03:00:00Z",
    line_count: 1,
    device_name: "Kasir depan",
    channel: "pos",
    subtotal: 30000,
    discount_total: 0,
    service_charge_total: 0,
    tax_total: 3000,
    tax_rate_bp: 1000,
    tax_inclusive: false,
    rounding: 0,
    lines: [],
    discounts: [],
    payments: [],
    refunds: [],
    ...over,
  };
}

describe("order detail", () => {
  test("options are read defensively from the snapshot", () => {
    const mods = modifiersOf({
      modifiers: [
        { group_name: "Gula", name: "Less", price_delta: 0 },
        { name: "Keju", price_delta: 3000 },
        { name: "", price_delta: 500 },
        { name: "Rusak", price_delta: 1.5 },
        null as never,
      ],
    });
    expect(mods).toEqual([
      { name: "Less", group: "Gula", price: 0 },
      { name: "Keju", group: "", price: 3000 },
      { name: "Rusak", group: "", price: 0 },
    ]);
  });

  test("titles and quantities", () => {
    expect(lineTitle({ product_name: "Kopi", variant_name: "Default" })).toBe("Kopi");
    expect(lineTitle({ product_name: "Kopi", variant_name: "Large" })).toBe("Kopi · Large");
    expect(qtyText("2")).toBe("2");
    expect(qtyText("0.500")).toBe("0,5");
    expect(qtyText("1.000")).toBe("1");
  });

  test("discount labels: percent is basis points", () => {
    const line = { id: "l1", product_name: "Kopi", variant_name: "" } as OrderDetail["lines"][number];
    const disc = {
      id: "x",
      order_line_id: "l1",
      kind: "percent" as const,
      value: 1250,
      amount: 1000,
      created_by: { id: "p", name: "Sari" },
      created_at: "",
    };
    expect(discountLabel(disc, [line])).toEqual({ title: "Diskon Kopi", rule: "12,5%" });
    expect(discountLabel({ ...disc, order_line_id: null, kind: "amount" }, [line]).title).toBe(
      "Diskon pesanan",
    );
  });

  test("totals leave out zero lines and label the tax rate from the order", () => {
    const ids = totalRows(order()).map((r) => r.id);
    expect(ids).toEqual(["subtotal", "tax", "total", "paid"]);
    expect(totalRows(order()).find((r) => r.id === "tax")?.label).toBe("Pajak (10%)");
    const rounded = totalRows(order({ rounding: -200, refunded_total: 5000 }));
    expect(rounded.find((r) => r.id === "rounding")).toMatchObject({ amount: 200, minus: true });
    expect(rounded.map((r) => r.id)).toContain("refunded");
  });

  test("refund and void reasons in words, a newer code shows as itself", () => {
    expect(refundReason("wrong_order")).toBe("Salah pesanan");
    expect(refundReason("zzz" as never)).toBe("zzz");
    expect(voidReason("out_of_stock")).toBe("Barang habis");
    expect(voidReason("customer_cancelled")).toBe("Pelanggan batal");
    expect(voidReason("zzz" as never)).toBe("zzz");
  });
});

describe("order meta words", () => {
  test("channel and order type codes get Indonesian words, unknown codes pass through", () => {
    expect(channelText("pos")).toBe("Kasir");
    expect(channelText("weird")).toBe("weird");
    expect(orderTypeText("dine_in")).toBe("Makan di sini");
    expect(orderTypeText(null)).toBe("");
  });
});

describe("split parent status", () => {
  test("has a word and a tone", () => {
    expect(messages.orders.status.split).toBe("Dipecah");
    expect(statusTone("split")).toBe("secondary");
  });
});
