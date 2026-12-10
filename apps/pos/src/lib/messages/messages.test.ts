import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { product } from "@pos/config/product";
import { fill, messages, text } from "./index.js";

function sourceFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? sourceFiles(path) : [path];
  });
}

describe("messages", () => {
  test("the product name comes from config", () => {
    expect(text(messages.home.title)).toBe(`Kasir ${product.name}`);
  });

  test("the product name is not written in source files (only config has it)", () => {
    const srcDir = join(import.meta.dir, "..", "..");
    const offenders = sourceFiles(srcDir).filter(
      (f) => /\.(ts|svelte|html|css)$/.test(f) && readFileSync(f, "utf8").includes(product.name),
    );
    expect(offenders).toEqual([]);
  });
});

describe("fill", () => {
  test("fills holes and leaves unknown ones", () => {
    expect(fill("Kurangi {name} {x}", { name: "Kopi" })).toBe("Kurangi Kopi {x}");
  });

  test("every hole in the cashier text can be filled by the screen", () => {
    const holes = JSON.stringify([messages.kasir, messages.pin]).match(/\{(\w+)\}/g) ?? [];
    const known = new Set([
      "name",
      "price",
      "qty",
      "query",
      "code",
      "outlet",
      "device",
      "total",
      "amount",
      "number",
      "count",
      "remaining",
      "time",
      "filled",
      "kind",
      "total",
      "rate",
      "options",
      "value",
      "percent",
      "method",
      "reference",
      "reason",
      "date",
    ]);
    for (const h of holes) expect(known.has(h.slice(1, -1))).toBe(true);
  });
});

describe("server answer codes", () => {
  test("every rejected or needs_review code of @pos/sync has clear words (open bills, refunds, customers, kasbon)", async () => {
    const sync = await import("@pos/sync");
    const lists = [
      sync.OPEN_BILL_REJECT_CODES,
      sync.OPEN_BILL_REVIEW_CODES,
      sync.ORDER_VOID_REJECT_CODES,
      sync.REFUND_REJECT_CODES,
      sync.REFUND_REVIEW_CODES,
      sync.ORDER_COMPLETE_REVIEW_CODES,
      sync.KASBON_SALE_REJECT_CODES,
      sync.KASBON_SALE_REVIEW_CODES,
      sync.CUSTOMER_UPSERT_REJECT_CODES,
      sync.CUSTOMER_UPSERT_REVIEW_CODES,
      sync.RECEIVABLE_PAYMENT_REJECT_CODES,
      sync.RECEIVABLE_PAYMENT_REVIEW_CODES,
    ];
    const missing = lists.flat().filter((code) => !messages.kasir.bills.codes[code]);
    expect(missing).toEqual([]);
  });
});
