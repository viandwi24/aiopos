import { afterEach, describe, expect, test } from "bun:test";
import { flushSync, render } from "../../../test/mount";
import OptionGroup from "./option-group.svelte";
import ReceiptPreview from "./receipt-preview.svelte";

const cleanups: Array<() => void> = [];
afterEach(() => {
  for (const c of cleanups.splice(0)) c();
});
function mountIt(component: unknown, props: Record<string, unknown>) {
  const r = render(component, props);
  cleanups.push(r.cleanup);
  return r.target;
}

const options = [
  { id: "a", name: "Normal", priceDelta: 0 },
  { id: "b", name: "Extra shot", priceDelta: 5_000 },
  { id: "c", name: "Oat milk", priceDelta: 7_500 },
];

describe("OptionGroup", () => {
  test("a required group of one is a radiogroup with the hint and price deltas", () => {
    const t = mountIt(OptionGroup, {
      name: "Ukuran",
      min: 1,
      max: 1,
      options,
      selected: ["b"],
      testid: "opt",
    });
    expect(t.querySelector('[role="radiogroup"]')?.getAttribute("aria-label")).toBe("Ukuran");
    expect(t.textContent).toContain("Wajib, pilih 1");
    const radios = [...t.querySelectorAll('[role="radio"]')] as HTMLButtonElement[];
    expect(radios.map((r) => r.getAttribute("aria-checked"))).toEqual(["false", "true", "false"]);
    expect(radios[0].textContent).toContain("Gratis");
    expect(radios[1].textContent).toContain("+Rp5.000");
    expect(radios[2].dataset.testid).toBe("opt-2");
  });

  test("an optional group of more is checkboxes; at the maximum the others are disabled", () => {
    const taps: string[] = [];
    const t = mountIt(OptionGroup, {
      name: "Tambahan",
      min: 0,
      max: 2,
      options,
      selected: ["a", "b"],
      ontoggle: (id: string) => taps.push(id),
    });
    expect(t.textContent).toContain("Opsional, sampai 2");
    const boxes = [...t.querySelectorAll('[role="checkbox"]')] as HTMLButtonElement[];
    expect(boxes.map((b) => b.disabled)).toEqual([false, false, true]);
    boxes[0].click();
    boxes[2].click(); // disabled: no call
    flushSync();
    expect(taps).toEqual(["a"]);
  });

  test("a range hint and an error", () => {
    const t = mountIt(OptionGroup, {
      name: "Topping",
      min: 1,
      max: 3,
      options,
      selected: [],
      error: "Pilih dulu",
    });
    expect(t.textContent).toContain("Wajib, pilih 1 sampai 3");
    expect(t.querySelector('[role="alert"]')?.textContent).toBe("Pilih dulu");
  });
});

describe("ReceiptPreview copy", () => {
  test("a reprint is marked SALINAN; the original is not", () => {
    const data = {
      businessName: "Warung",
      receiptNo: "KMG-K1-261206-0001",
      issuedAt: "2026-12-06 10:00",
      lines: [{ name: "Kopi", qty: 1, unitPrice: 10_000, total: 10_000, options: ["Extra shot"] }],
      subtotal: 10_000,
      total: 10_000,
      payments: [{ method: "Tunai", amount: 10_000 }],
    };
    expect(
      mountIt(ReceiptPreview, { data, copy: true }).querySelector('[data-testid="receipt-copy"]')
        ?.textContent,
    ).toBe("*** SALINAN ***");
    expect(mountIt(ReceiptPreview, { data }).querySelector('[data-testid="receipt-copy"]')).toBeNull();
  });
});
