// Kitchen ticket (module fnb.kitchen, MOD-02): what the kitchen or bar printer prints for one ticket.
// Same rules as the receipt (ADR-0019): pure bytes from local data, ASCII only, every job starts with ESC @.
// No prices: the kitchen needs what to make, how many, and for whom.

import { EscPosBuilder } from "./escpos";
import { COLUMNS, type PaperWidth, wrap } from "./receipt";

export interface KitchenTicketLine {
  name: string;
  /** Decimal as the server sends it ("2.000", "1.5"): shown without trailing zeros. */
  qty: string;
  /** Chosen options, for example "Less sugar, Extra shot". */
  options?: string;
  note?: string;
}

export interface KitchenTicketData {
  /** "Dapur", "Bar": the heading of the ticket. */
  station: string;
  /** Receipt number of the order. */
  orderNo: string;
  /** Table or customer label of an open bill. */
  label?: string;
  /** Already in words: "Makan di tempat", "Bawa pulang". */
  orderType?: string;
  /** When the order was sent, local time, already formatted: "14:05". */
  at: string;
  lines: ReadonlyArray<KitchenTicketLine>;
  /** "TAMBAHAN" for lines added to an open bill, "KIRIM ULANG" for a resend. */
  banner?: string;
}

export interface KitchenRenderOptions {
  paper: PaperWidth;
  /** Cut after the ticket. Default true. */
  cut?: boolean;
}

/** "2.000" is "2", "1.500" is "1.5": a cook reads a count, not a column of decimals. */
export function kitchenQty(qty: string): string {
  const n = qty.trim();
  if (!/^\d+(\.\d+)?$/.test(n)) return n;
  return n.includes(".") ? n.replace(/0+$/, "").replace(/\.$/, "") : n;
}

export function renderKitchenTicket(data: KitchenTicketData, opts: KitchenRenderOptions): Uint8Array {
  const cols = COLUMNS[opts.paper];
  const b = new EscPosBuilder(cols).init();
  const rule = "-".repeat(cols);
  const center = (text: string, bold = false): void => {
    b.align("center");
    if (bold) b.bold(true);
    for (const l of wrap(text, cols)) b.line(l);
    if (bold) b.bold(false);
    b.align("left");
  };

  b.align("center").bold(true).size(1, 2);
  for (const l of wrap(data.station.toUpperCase(), cols)) b.line(l);
  b.size(1, 1).bold(false).align("left");
  if (data.banner) center(`*** ${data.banner} ***`, true);
  b.line(rule);
  b.row("No", data.orderNo);
  if (data.label) b.row("Meja/Nama", data.label.slice(0, Math.max(1, cols - 11)));
  if (data.orderType) b.row("Jenis", data.orderType);
  b.row("Jam", data.at);
  b.line(rule);

  for (const l of data.lines) {
    const head = `${kitchenQty(l.qty)}x `;
    b.bold(true);
    const parts = wrap(l.name, cols - head.length);
    parts.forEach((p, i) => {
      b.line((i === 0 ? head : " ".repeat(head.length)) + p);
    });
    b.bold(false);
    if (l.options) for (const p of wrap(`+ ${l.options}`, cols - 2)) b.line(`  ${p}`);
    if (l.note) for (const p of wrap(`Catatan: ${l.note}`, cols - 2)) b.line(`  ${p}`);
  }
  b.line(rule);
  b.feed(opts.cut === false ? 1 : 3);
  if (opts.cut !== false) b.cut();
  return b.build();
}
