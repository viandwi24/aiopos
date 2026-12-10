import { afterEach, describe, expect, test } from "bun:test";
import type { ReceiptData } from "../../../print/receipt";
import { flushSync, render } from "../../../test/mount";
import AmountPad from "./amount-pad.svelte";
import QtyStepper from "./qty-stepper.svelte";
import ReceiptPreview from "./receipt-preview.svelte";
import SegmentedControl from "./segmented-control.svelte";
import StatusDot from "./status-dot.svelte";

const cleanups: Array<() => void> = [];
afterEach(() => {
  for (const c of cleanups.splice(0)) c();
});
function mountIt(component: unknown, props: Record<string, unknown>) {
  const r = render(component, props);
  cleanups.push(r.cleanup);
  return r.target;
}

describe("SegmentedControl", () => {
  const options = [
    { value: "dine_in", label: "Makan di sini" },
    { value: "takeaway", label: "Bawa pulang" },
    { value: "delivery", label: "Antar", disabled: true },
  ];

  test("a radiogroup with one checked radio in the tab order", () => {
    const t = mountIt(SegmentedControl, { options, value: "takeaway", label: "Jenis pesanan", testid: "ot" });
    const group = t.querySelector('[role="radiogroup"]') as HTMLElement;
    expect(group.getAttribute("aria-label")).toBe("Jenis pesanan");
    const radios = [...t.querySelectorAll('[role="radio"]')] as HTMLButtonElement[];
    expect(radios.map((r) => r.getAttribute("aria-checked"))).toEqual(["false", "true", "false"]);
    expect(radios.map((r) => r.tabIndex)).toEqual([-1, 0, -1]);
    expect(radios[1].dataset.testid).toBe("ot-takeaway");
    expect(radios[0].className).toContain("h-[44px]");
  });

  test("tap and arrow keys call onchange; disabled options are skipped", () => {
    const picked: string[] = [];
    const t = mountIt(SegmentedControl, {
      options,
      value: "dine_in",
      label: "Jenis pesanan",
      onchange: (v: string) => picked.push(v),
    });
    const radios = [...t.querySelectorAll('[role="radio"]')] as HTMLButtonElement[];
    radios[1].click();
    radios[0].click(); // already chosen: no call
    radios[0].dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }));
    expect(picked).toEqual(["takeaway", "takeaway"]);
  });
});

describe("QtyStepper", () => {
  test("less, more and edit call back; labels are read out", () => {
    const calls: string[] = [];
    const t = mountIt(QtyStepper, {
      value: "2",
      onless: () => calls.push("less"),
      onmore: () => calls.push("more"),
      onedit: () => calls.push("edit"),
      labels: { less: "Kurangi Kopi", more: "Tambah Kopi" },
    });
    const less = t.querySelector('[data-step="less"]') as HTMLButtonElement;
    const more = t.querySelector('[data-step="more"]') as HTMLButtonElement;
    const value = t.querySelector('[data-step="value"]') as HTMLButtonElement;
    expect(less.getAttribute("aria-label")).toBe("Kurangi Kopi");
    expect(more.getAttribute("aria-label")).toBe("Tambah Kopi");
    expect(value.getAttribute("aria-label")).toBe("Ubah jumlah");
    expect(value.textContent).toBe("2");
    expect(less.className).toContain("size-[48px]");
    less.click();
    more.click();
    value.click();
    expect(calls).toEqual(["less", "more", "edit"]);
  });

  test("without onedit the value is plain text", () => {
    const t = mountIt(QtyStepper, { value: "1", onless: () => {}, onmore: () => {} });
    expect(t.querySelector('[data-step="value"]')?.tagName).toBe("SPAN");
  });
});

describe("StatusDot", () => {
  test("always a word next to the dot, tone on the element", () => {
    const t = mountIt(StatusDot, { tone: "success", label: "Tersinkron", live: true, "data-testid": "s" });
    const el = t.querySelector('[data-slot="status-dot"]') as HTMLElement;
    expect(el.dataset.tone).toBe("success");
    expect(el.textContent?.trim()).toBe("Tersinkron");
    expect(el.getAttribute("role")).toBe("status");
    expect(el.dataset.testid).toBe("s");
  });
});

describe("AmountPad", () => {
  test("digits show as rupiah and submit gives the amount", () => {
    const state = { value: "", sent: [] as number[] };
    const t = mountIt(AmountPad, {
      label: "Uang awal di laci",
      amountTestId: "amount",
      get value() {
        return state.value;
      },
      set value(v: string) {
        state.value = v;
      },
      onsubmit: (n: number) => state.sent.push(n),
    });
    const key = (k: string) => t.querySelector(`[data-key="${k}"]`) as HTMLButtonElement;
    key("5").click();
    key("00").click();
    key("00").click();
    flushSync();
    expect(state.value).toBe("50000");
    expect(t.querySelector('[role="group"]')?.getAttribute("aria-label")).toBe("Uang awal di laci");
    key("submit").click();
    expect(state.sent).toEqual([50000]);
  });
});

test("AmountPad shows the starting digits as rupiah", () => {
  const t = mountIt(AmountPad, { label: "Uang dihitung", value: "125000", amountTestId: "amount" });
  expect(t.querySelector('[data-testid="amount"]')?.textContent?.trim()).toBe("Rp125.000");
});

describe("ReceiptPreview", () => {
  const data: ReceiptData = {
    businessName: "Warung Sore",
    receiptNo: "KMG-K1-261209-0001",
    issuedAt: "2026-12-09 10.00",
    cashier: "Sari",
    lines: [{ name: "Kopi susu", qty: 2, unitPrice: 18000, total: 36000, options: ["es sedikit"] }],
    subtotal: 36000,
    tax: 3600,
    total: 39600,
    payments: [{ method: "Tunai", amount: 50000 }],
    change: 10400,
  };

  test("shows lines, totals and change with formatIDR", () => {
    const t = mountIt(ReceiptPreview, { data });
    const text = t.textContent ?? "";
    expect(text).toContain("Warung Sore");
    expect(text).toContain("2 x Rp18.000");
    expect(text).toContain("es sedikit");
    expect(text).toContain("Rp39.600");
    expect(text).toContain("Rp10.400");
    expect(text).not.toContain("Diskon");
    expect(t.querySelector("figure")?.getAttribute("aria-label")).toBe("Pratinjau struk");
  });
});
