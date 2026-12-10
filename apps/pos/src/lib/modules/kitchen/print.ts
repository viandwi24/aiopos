// Kitchen ticket to paper: data of a ticket to bytes (packages/ui/print) and to the live printer. A missing or
// failing printer never throws: the answer says what happened, the ticket stays on the screen.

import {
  type KitchenTicketData,
  type PaperWidth,
  type PrintTransport,
  renderKitchenTicket,
} from "@pos/ui/print";
import type { StationRow, TicketRow } from "./rows.js";

export type PrintOutcome = "printed" | "no_printer" | "failed";

const ORDER_TYPES: Record<string, string> = {
  dine_in: "Makan di tempat",
  takeaway: "Bawa pulang",
  delivery: "Antar",
};

/** `14:05` in the business time zone. */
export function clock(iso: string, timeZone: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit", hour12: false, timeZone })
    .format(d)
    .replace(".", ":");
}

export function ticketData(
  t: TicketRow,
  station: Pick<StationRow, "name"> | undefined,
  timeZone: string,
  addition = false,
): KitchenTicketData {
  return {
    station: station?.name ?? "Dapur",
    orderNo: t.order_number,
    ...(t.label ? { label: t.label } : {}),
    ...(ORDER_TYPES[t.order_type] ? { orderType: ORDER_TYPES[t.order_type] } : {}),
    at: clock(t.created_at, timeZone),
    lines: t.lines.map((l) => ({
      name: l.name,
      qty: l.qty,
      ...(l.options ? { options: l.options } : {}),
      ...(l.note ? { note: l.note } : {}),
    })),
    ...(t.resend ? { banner: "KIRIM ULANG" } : addition ? { banner: "TAMBAHAN" } : {}),
  };
}

export async function printTicket(
  transport: () => PrintTransport | undefined,
  data: KitchenTicketData,
  paper: PaperWidth = 58,
): Promise<PrintOutcome> {
  const printer = transport();
  if (!printer) return "no_printer";
  try {
    await printer.write(renderKitchenTicket(data, { paper }));
    return "printed";
  } catch {
    return "failed";
  }
}
