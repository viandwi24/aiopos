import { describe, expect, test } from "bun:test";
import { decodeEscPos } from "./decode";
import { toAscii } from "./escpos";
import { sampleReceipt } from "./fixtures";
import { displayReceiptNo, idr, receiptSequence, renderReceipt, taxPercentText, wrap } from "./receipt";

const hex = (b: Uint8Array): string => [...b].map((x) => x.toString(16).padStart(2, "0")).join(" ");

describe("receipt snapshots", () => {
  for (const paper of [58, 80] as const) {
    test(`${paper} mm bytes and preview do not change silently`, () => {
      const bytes = renderReceipt(sampleReceipt, { paper });
      const d = decodeEscPos(bytes, { columns: paper === 58 ? 32 : 48 });
      expect(d.preview).toMatchSnapshot();
      expect(hex(bytes)).toMatchSnapshot();
    });
  }

  test("a reprint is marked SALINAN, an original is not", () => {
    const copy = decodeEscPos(renderReceipt(sampleReceipt, { paper: 58, copy: true }), {
      columns: 32,
    }).preview;
    const orig = decodeEscPos(renderReceipt(sampleReceipt, { paper: 58 }), { columns: 32 }).preview;
    expect(copy).toContain("*** SALINAN ***");
    expect(orig).not.toContain("SALINAN");
  });
});

describe("receipt content", () => {
  const lines = (paper: 58 | 80): string[] =>
    decodeEscPos(renderReceipt(sampleReceipt, { paper }), { columns: paper === 58 ? 32 : 48 }).lines;

  test("starts with ESC @, ends with a cut", () => {
    const b = renderReceipt(sampleReceipt, { paper: 58 });
    expect([...b.slice(0, 2)]).toEqual([0x1b, 0x40]);
    expect([...b.slice(-3)]).toEqual([0x1d, 0x56, 0x00]);
  });

  test("no line is wider than the paper", () => {
    for (const paper of [58, 80] as const) {
      const w = paper === 58 ? 32 : 48;
      for (const l of lines(paper).filter((x) => !x.startsWith("["))) expect(l.length).toBeLessThanOrEqual(w);
    }
  });

  test("totals appear with the rupiah format", () => {
    const text = lines(58).join("\n");
    expect(text).toContain("Rp66.600");
    expect(text).toContain("-Rp2.500");
    expect(text).toContain("Rp3.400");
  });

  test("zero discount, fee and rounding rows are left out", () => {
    const text = lines(58).join("\n");
    expect(text).not.toContain("Biaya layanan");
    expect(text).not.toContain("Pembulatan");
  });

  test("QR as text for printers without the QR command", () => {
    const b = renderReceipt(sampleReceipt, { paper: 58, qr: "text" });
    const d = decodeEscPos(b, { columns: 32 });
    expect(d.events.some((e) => e.type === "qr")).toBe(false);
    expect(d.lines.join("\n")).toContain("example.test");
  });

  test("cut can be turned off", () => {
    const d = decodeEscPos(renderReceipt(sampleReceipt, { paper: 58, cut: false }), { columns: 32 });
    expect(d.events.some((e) => e.type === "cut")).toBe(false);
  });

  test("logo is sent as a raster image before the business name", () => {
    const logo = { widthBytes: 2, rows: 3, data: Uint8Array.from([1, 2, 3, 4, 5, 6]) };
    const d = decodeEscPos(renderReceipt({ ...sampleReceipt, logo }, { paper: 58 }), { columns: 32 });
    expect(d.events[0]?.type).toBe("raster");
    expect(() => renderReceipt({ ...sampleReceipt, logo: { ...logo, rows: 9 } }, { paper: 58 })).toThrow(
      RangeError,
    );
  });

  test("a receipt never opens the drawer", () => {
    const d = decodeEscPos(renderReceipt(sampleReceipt, { paper: 80 }), { columns: 48 });
    expect(d.events.some((e) => e.type === "drawer")).toBe(false);
  });
});

describe("helpers", () => {
  test("idr", () => {
    expect(idr(0)).toBe("Rp0");
    expect(idr(12500)).toBe("Rp12.500");
    expect(idr(1234567)).toBe("Rp1.234.567");
    expect(idr(-1000)).toBe("-Rp1.000");
    expect(() => idr(10.5)).toThrow(RangeError);
  });

  test("wrap splits at spaces and cuts long words", () => {
    expect(wrap("roti bakar cokelat keju", 10)).toEqual(["roti bakar", "cokelat", "keju"]);
    expect(wrap("abcdefghij", 4)).toEqual(["abcd", "efgh", "ij"]);
    expect(wrap("", 10)).toEqual([""]);
  });

  test("toAscii strips accents and replaces what it cannot print", () => {
    expect(toAscii("Café Crème")).toBe("Cafe Creme");
    expect(toAscii("Kopi ☕")).toBe("Kopi ?");
  });
});

describe("customer and notes (CORE-20, CORE-30)", () => {
  test("the customer name under the cashier and the notes after the payments", () => {
    const d = decodeEscPos(
      renderReceipt(
        { ...sampleReceipt, customer: "Bu Rina", notes: [{ label: "Jatuh tempo", value: "2026-12-13" }] },
        { paper: 58 },
      ),
      { columns: 32 },
    );
    const at = (text: string) => d.lines.findIndex((l) => l.includes(text));
    expect(at("Pelanggan")).toBeGreaterThan(at("No"));
    expect(d.lines[at("Pelanggan")]).toContain("Bu Rina");
    expect(at("Jatuh tempo")).toBeGreaterThan(at("TOTAL"));
    expect(d.lines[at("Jatuh tempo")]).toContain("2026-12-13");
  });
});

describe("advanced options (PAR-19)", () => {
  const text = (data = sampleReceipt, paper: 58 | 80 = 58): string =>
    decodeEscPos(renderReceipt(data, { paper }), { columns: paper === 58 ? 32 : 48 }).lines.join("\n");

  test("every option off leaves the receipt byte for byte as before", () => {
    const off = { ...sampleReceipt, signature: false };
    expect(hex(renderReceipt(off, { paper: 58 }))).toBe(hex(renderReceipt(sampleReceipt, { paper: 58 })));
  });

  test("total quantity is printed before the subtotal", () => {
    const t = text({ ...sampleReceipt, totalQty: 3 });
    expect(t).toContain("Total qty");
    expect(t.indexOf("Total qty")).toBeLessThan(t.indexOf("Subtotal"));
    expect(text({ ...sampleReceipt, totalQty: 3 }, 80)).toMatchSnapshot();
  });

  test("the tax row carries the percent, or only the word when it is hidden", () => {
    expect(text({ ...sampleReceipt, taxPercent: "11" })).toContain("Pajak (11%)");
    expect(text({ ...sampleReceipt, taxPercent: "5.5" })).toContain("Pajak (5.5%)");
    expect(text()).not.toContain("(11%)");
    expect(text()).toContain("Pajak");
  });

  test("the customer address sits under the name and wraps to the paper", () => {
    const data = {
      ...sampleReceipt,
      customer: "Bu Sari",
      customerAddress: "Jl. Melati Raya No. 17 RT 03 RW 04, Bandung",
    };
    const t = text(data);
    expect(t).toMatchSnapshot();
    const lines = t.split("\n");
    const at = lines.findIndex((l) => l.includes("Bu Sari"));
    expect(lines[at + 1].startsWith("  Jl. Melati")).toBe(true);
    for (const l of lines.filter((x) => !x.startsWith("["))) expect(l.length).toBeLessThanOrEqual(32);
    // No customer, no address.
    expect(text({ ...sampleReceipt, customerAddress: "Jl. Melati" })).not.toContain("Melati");
  });

  test("the signature box follows the notes", () => {
    const data = {
      ...sampleReceipt,
      notes: [{ label: "Jatuh tempo", value: "2026-12-17" }],
      signature: true,
    };
    const t = text(data);
    expect(t).toMatchSnapshot();
    expect(t.indexOf("Jatuh tempo")).toBeLessThan(t.indexOf("Tanda tangan"));
  });

  test("the sequence row, and a prefix that changes only the shown number", () => {
    expect(receiptSequence("KMG-K1-261206-0042")).toBe("42");
    expect(receiptSequence("KMG-K1-261206-0000")).toBe("0");
    expect(receiptSequence("KMG-K1-261206-0042~ab12cd34")).toBe("");
    expect(receiptSequence("ABC")).toBe("");
    const data = {
      ...sampleReceipt,
      receiptNo: displayReceiptNo("KMG-K1-261206-0042", "TK-"),
      sequence: "42",
    };
    const t = text(data);
    expect(t).toContain("TK-KMG-K1-261206-0042");
    expect(t).toContain("No. urut");
    expect(displayReceiptNo("S-1")).toBe("S-1");
  });

  test("tax percent text from basis points", () => {
    expect(taxPercentText(1100)).toBe("11");
    expect(taxPercentText(550)).toBe("5.5");
    expect(taxPercentText(1125)).toBe("11.25");
    expect(taxPercentText(5)).toBe("0.05");
  });

  test("the points line rides the notes", () => {
    expect(text({ ...sampleReceipt, notes: [{ label: "Sisa poin", value: "120" }] })).toContain("Sisa poin");
  });
});
