import { describe, expect, test } from "bun:test";
import { decodeEscPos } from "./decode";
import { type KitchenTicketData, kitchenQty, renderKitchenTicket } from "./kitchen";

const ticket: KitchenTicketData = {
  station: "Dapur",
  orderNo: "KMG-K1-261209-0042",
  label: "Meja 7",
  orderType: "Makan di tempat",
  at: "14:05",
  lines: [
    { name: "Nasi goreng spesial dengan telur mata sapi dan kerupuk", qty: "2.000", note: "tanpa pedas" },
    { name: "Es teh", qty: "1.500", options: "Less sugar, Extra ice" },
  ],
};

const lines = (t: KitchenTicketData, paper: 58 | 80): string[] =>
  decodeEscPos(renderKitchenTicket(t, { paper }), { columns: paper === 58 ? 32 : 48 }).lines;

describe("kitchen ticket", () => {
  test("starts with ESC @ and ends with a cut", () => {
    const b = renderKitchenTicket(ticket, { paper: 58 });
    expect([...b.slice(0, 2)]).toEqual([0x1b, 0x40]);
    expect([...b.slice(-3)]).toEqual([0x1d, 0x56, 0x00]);
    const noCut = renderKitchenTicket(ticket, { paper: 58, cut: false });
    expect([...noCut.slice(-3)]).not.toEqual([0x1d, 0x56, 0x00]);
  });

  test("shows the station, the order, what to make and the notes, and no price", () => {
    const text = lines(ticket, 58).join("\n");
    expect(text).toContain("DAPUR");
    expect(text).toContain("KMG-K1-261209-0042");
    expect(text).toContain("Meja 7");
    expect(text).toContain("2x Nasi goreng");
    expect(text).toContain("1.5x Es teh");
    expect(text).toContain("+ Less sugar, Extra ice");
    expect(text).toContain("Catatan: tanpa pedas");
    expect(text).not.toContain("Rp");
  });

  test("no line is wider than the paper, and long names wrap under the count", () => {
    for (const paper of [58, 80] as const) {
      const cols = paper === 58 ? 32 : 48;
      for (const l of lines(ticket, paper)) expect(l.length).toBeLessThanOrEqual(cols);
    }
    const wrapped = lines(ticket, 58);
    const i = wrapped.findIndex((l) => l.startsWith("2x Nasi goreng"));
    expect(wrapped[i + 1]?.startsWith("   ")).toBe(true);
  });

  test("a resend or an addition is marked", () => {
    expect(lines({ ...ticket, banner: "KIRIM ULANG" }, 58).join("\n")).toContain("*** KIRIM ULANG ***");
    expect(lines({ ...ticket, banner: "TAMBAHAN" }, 58).join("\n")).toContain("*** TAMBAHAN ***");
    expect(lines(ticket, 58).join("\n")).not.toContain("***");
  });

  test("accents are stripped like on the receipt", () => {
    const t = { ...ticket, lines: [{ name: "Café crème", qty: "1" }] };
    expect(lines(t, 58).join("\n")).toContain("1x Cafe creme");
  });

  test("quantity is a count without trailing zeros", () => {
    expect(kitchenQty("2.000")).toBe("2");
    expect(kitchenQty("0.250")).toBe("0.25");
    expect(kitchenQty("3")).toBe("3");
    expect(kitchenQty("abc")).toBe("abc");
  });
});
