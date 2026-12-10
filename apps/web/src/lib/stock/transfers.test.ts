import { describe, expect, test } from "bun:test";
import type { StockTransfer } from "./api.js";
import {
  actionsOf,
  dueText,
  remainingMilli,
  shortLines,
  toReceiveLines,
  toRequestLines,
} from "./transfers.js";

const transfer = (over: Partial<StockTransfer> = {}): StockTransfer =>
  ({
    id: "t1",
    number: "TRF-00001",
    from_outlet_id: "a",
    from_outlet_name: "Pusat",
    to_outlet_id: "b",
    to_outlet_name: "Cabang",
    status: "sent",
    note: "",
    created_by: null,
    created_by_name: "Sari",
    created_at: "2026-12-09T01:00:00Z",
    sent_at: "2026-12-09T02:00:00Z",
    closed_at: null,
    line_count: 2,
    receipts: [],
    lines: [
      {
        variant_id: "v1",
        product_name: "Kopi",
        variant_name: "Biasa",
        sku: "K1",
        qty: "10",
        received_qty: "4",
        short_qty: null,
      },
      {
        variant_id: "v2",
        product_name: "Teh",
        variant_name: "Biasa",
        sku: "T1",
        qty: "5.5",
        received_qty: "0",
        short_qty: null,
      },
    ],
    ...over,
  }) as StockTransfer;

describe("transfer request lines", () => {
  test("typed quantities become the API's decimal text", () => {
    const r = toRequestLines([
      { variant_id: "v1", qty: "10" },
      { variant_id: "v2", qty: "5,5" },
    ]);
    expect(r).toEqual({
      ok: true,
      lines: [
        { variant_id: "v1", qty: "10" },
        { variant_id: "v2", qty: "5.5" },
      ],
    });
  });

  test("a draft needs a line, and every line above zero", () => {
    expect(toRequestLines([])).toEqual({ ok: false, reason: "empty" });
    expect(toRequestLines([{ variant_id: "v1", qty: "0" }])).toEqual({
      ok: false,
      reason: "invalid",
      variantId: "v1",
    });
    expect(toRequestLines([{ variant_id: "v1", qty: "1,2345" }])).toEqual({
      ok: false,
      reason: "invalid",
      variantId: "v1",
    });
    expect(toRequestLines([{ variant_id: "v1", qty: "-1" }])).toEqual({
      ok: false,
      reason: "invalid",
      variantId: "v1",
    });
  });
});

describe("receiving", () => {
  test("what is left is sent minus received, in thousandths", () => {
    expect(remainingMilli({ qty: "10", received_qty: "4" })).toBe(6000);
    expect(remainingMilli({ qty: "5.5", received_qty: "5.5" })).toBe(0);
  });

  test("empty rows receive nothing; more than due is refused", () => {
    const t = transfer();
    expect(toReceiveLines(t, { v1: "6" })).toEqual({ ok: true, lines: [{ variant_id: "v1", qty: "6" }] });
    expect(toReceiveLines(t, { v1: "", v2: "  " })).toEqual({ ok: true, lines: [] });
    expect(toReceiveLines(t, { v1: "6,001" })).toEqual({ ok: false, reason: "exceeds", variantId: "v1" });
    expect(toReceiveLines(t, { v2: "abc" })).toEqual({ ok: false, reason: "invalid", variantId: "v2" });
  });

  test("'receive everything' starts from what is still due", () => {
    expect(dueText(transfer())).toEqual({ v1: "6", v2: "5,5" });
  });

  test("short lines are the ones that were sent and never came", () => {
    const closed = transfer({
      status: "received",
      lines: [
        {
          variant_id: "v1",
          product_name: "Kopi",
          variant_name: "",
          sku: "",
          qty: "10",
          received_qty: "10",
          short_qty: "0",
        },
        {
          variant_id: "v2",
          product_name: "Teh",
          variant_name: "",
          sku: "",
          qty: "5",
          received_qty: "3",
          short_qty: "2",
        },
      ],
    });
    expect(shortLines(closed).map((l) => l.variant_id)).toEqual(["v2"]);
  });
});

describe("buttons follow the state", () => {
  test("draft can edit, send and cancel; sent can be received; closed has none", () => {
    expect(actionsOf({ status: "draft" }, true)).toEqual({
      edit: true,
      send: true,
      cancel: true,
      receive: false,
    });
    expect(actionsOf({ status: "sent" }, true)).toEqual({
      edit: false,
      send: false,
      cancel: false,
      receive: true,
    });
    expect(actionsOf({ status: "received" }, true)).toEqual({
      edit: false,
      send: false,
      cancel: false,
      receive: false,
    });
    expect(actionsOf({ status: "cancelled" }, true)).toEqual({
      edit: false,
      send: false,
      cancel: false,
      receive: false,
    });
  });

  test("without the permission nothing is offered", () => {
    expect(actionsOf({ status: "draft" }, false)).toEqual({
      edit: false,
      send: false,
      cancel: false,
      receive: false,
    });
  });
});
