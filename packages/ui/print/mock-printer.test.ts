import { describe, expect, test } from "bun:test";
import { decodeEscPos } from "./decode";
import { EscPosBuilder } from "./escpos";
import { MockPrinter } from "./mock-printer";
import { PrintError } from "./transport";

// Captured 2026-12-08 from @point-of-sale/receipt-printer-encoder 4.0.1 (MIT), columns 32:
// initialize, bold title, one item row, rule, QR, drawer pulse, cut. See docs/research/c12-printing.md.
const LIB_RECEIPT_HEX =
  "1b401c2e1b4d0020202020202020202020201b45011b7400544f4b4f204d414a551b45000a0d457320746568202020322078205270352e3030300a0d" +
  "c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c4c40a0d" +
  "1d286b0400314132001d286b03003143061d286b03003145311d286b1d0031503068747470733a2f2f6578616d706c652e746573742f722f6162631d286b03003151300a0d" +
  "1b700032fa0a0d1d56000a0d";
const fromHex = (h: string): Uint8Array =>
  Uint8Array.from(h.match(/../g)?.map((x) => Number.parseInt(x, 16)) ?? []);

const sample = (columns: 32 | 48 = 32): Uint8Array =>
  new EscPosBuilder(columns)
    .init()
    .align("center")
    .bold(true)
    .line("TOKO MAJU")
    .bold(false)
    .align("left")
    .row("Es teh 2 x 5.000", "Rp10.000")
    .row("TOTAL", "Rp10.000")
    .drawer()
    .cut()
    .build();

describe("byte output (golden)", () => {
  test("sample receipt bytes do not change silently", () => {
    const p = new MockPrinter();
    p.write(sample());
    expect(p.hex).toBe(
      "1b 40 1b 61 01 1b 45 01 54 4f 4b 4f 20 4d 41 4a 55 0a 1b 45 00 1b 61 00 " +
        `45 73 20 74 65 68 20 32 20 78 20 35 2e 30 30 30 ${"20 ".repeat(8)}52 70 31 30 2e 30 30 30 0a ` +
        `54 4f 54 41 4c ${"20 ".repeat(19)}52 70 31 30 2e 30 30 30 0a ` +
        "1b 70 00 32 7d 1d 56 00",
    );
  });

  test("drawer pulse is ESC p 0 t1 t2 and decodes to pin and timings", () => {
    const events = decodeEscPos(new EscPosBuilder().drawer().build()).events;
    expect(events).toEqual([{ type: "drawer", pin: 2, onMs: 100, offMs: 250 }]);
  });
});

describe("preview", () => {
  test("58 mm and 80 mm wrap at 32 and 48 characters", () => {
    const long = "A".repeat(40);
    const b = new EscPosBuilder().line(long).build();
    expect(decodeEscPos(b, { columns: 32 }).lines).toEqual(["A".repeat(32), "A".repeat(8)]);
    expect(decodeEscPos(b, { columns: 48 }).lines).toEqual([long]);
  });

  test("center alignment and double width use the paper width", () => {
    const b = new EscPosBuilder().align("center").size(2, 1).line("AB").build();
    // two characters at double width take 4 of 32 cells, so 14 spaces of padding
    expect(decodeEscPos(b, { columns: 32 }).lines).toEqual([`${" ".repeat(14)}A B `]);
  });

  test("a full receipt reads as text with drawer and cut markers", () => {
    const p = new MockPrinter();
    p.write(sample());
    expect(p.decode().lines).toEqual([
      `${" ".repeat(11)}TOKO MAJU`,
      "Es teh 2 x 5.000        Rp10.000",
      "TOTAL                   Rp10.000",
      "[LACI TERBUKA]",
      "[POTONG]",
    ]);
    expect(p.drawerOpens).toBe(1);
  });

  test("QR data and raster size come back out", () => {
    const b = new EscPosBuilder().qr("https://example.test/r/1").raster(48, 8).build();
    expect(decodeEscPos(b).events).toEqual([
      { type: "qr", data: "https://example.test/r/1" },
      { type: "raster", widthDots: 384, heightDots: 8 },
    ]);
  });

  test("unknown commands are reported, not dropped", () => {
    const events = decodeEscPos(Uint8Array.from([0x1b, 0x7a, 0x01])).events;
    expect(events[0]).toMatchObject({ type: "unknown", offset: 0 });
  });
});

describe("encoder library output", () => {
  test("decodes what receipt-printer-encoder 4.0.1 produced", () => {
    const d = decodeEscPos(fromHex(LIB_RECEIPT_HEX), { columns: 32 });
    expect(d.lines.filter((l) => l.trim()).map((l) => l.trim())).toEqual([
      "TOKO MAJU",
      "Es teh   2 x Rp5.000",
      "─".repeat(32),
      "[QR https://example.test/r/abc]",
      "[LACI TERBUKA]",
      "[POTONG]",
    ]);
    expect(d.events.map((e) => e.type)).toEqual(["codepage", "qr", "drawer", "cut"]);
    expect(d.events.some((e) => e.type === "unknown")).toBe(false);
  });
});

describe("failure injection", () => {
  test("offline rejects with a code, then recovers", async () => {
    const p = new MockPrinter();
    p.setOffline(true);
    await expect(p.write(sample())).rejects.toMatchObject({ code: "offline" });
    expect(p.jobs).toBe(0);
    p.setOffline(false);
    await p.write(sample());
    expect(p.jobs).toBe(1);
  });

  test("failNextWrites fails exactly that many writes", async () => {
    const p = new MockPrinter();
    p.failNextWrites(2);
    await expect(p.write(sample())).rejects.toBeInstanceOf(PrintError);
    await expect(p.write(sample())).rejects.toMatchObject({ code: "io" });
    await p.write(sample());
    expect(p.jobs).toBe(1);
  });

  test("power loss mid-job keeps the first bytes; resending the whole job starts with ESC @", async () => {
    const p = new MockPrinter();
    const job = sample();
    p.dieAfterBytes(20);
    const err = await p.write(job).catch((e: unknown) => e);
    expect(err).toMatchObject({ code: "offline", bytesAccepted: 20 });
    expect(p.bytes.length).toBe(20);
    expect(p.events.some((e) => e.type === "drawer")).toBe(false); // drawer never opened on a half receipt
    p.setOffline(false);
    p.clear(); // a real printer loses its buffer on power-off; the queue resends the full job
    await p.write(job);
    expect(p.bytes[0]).toBe(0x1b);
    expect(p.bytes[1]).toBe(0x40);
    expect(p.drawerOpens).toBe(1);
  });

  test("a closed printer rejects", async () => {
    const p = new MockPrinter();
    await p.close();
    await expect(p.write(sample())).rejects.toMatchObject({ code: "io" });
  });
});
