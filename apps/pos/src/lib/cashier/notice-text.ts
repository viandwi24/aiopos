// Words of the short notices at the bottom of the sale screen (scanned, open bills, refunds). Pure.
import { formatIDR } from "@pos/ui";
import { fill, messages } from "#lib";
import type { Notice } from "./engine";

const m = messages.kasir;

/** Notices that report something done (green); the rest ask for attention. */
export const GOOD: ReadonlyArray<Notice["kind"]> = [
  "added",
  "bill_saved",
  "bill_split",
  "part_paid",
  "refunded",
  "bill_voided",
];

export function noticeText(n: Notice): string {
  switch (n.kind) {
    case "bill_saved":
      return fill(m.bills.saved, { name: n.label });
    case "bill_closed":
      return fill(m.bills.closed, { name: n.label });
    case "bill_held":
      return fill(m.bills.held, { device: n.device });
    case "bill_save_first":
      return m.bills.saveFirst;
    case "bill_voided":
      return fill(m.bills.voided, { name: n.label });
    case "bill_split":
      return fill(m.bills.splitDone, { count: n.count });
    case "part_paid":
      return fill(m.bills.partPaid, { amount: formatIDR(n.amount) });
    case "refunded":
      return fill(m.refund.done, { amount: formatIDR(n.amount) });
    case "added":
      return fill(m.scan.added, { name: n.name });
    case "customer_archived":
      return fill(m.customers.archived, { name: n.name });
    case "pay_blocked":
      return n.message;
    case "discount_uncovered":
      return m.discount.uncovered;
    default:
      return fill(m.scan.unknown, { code: n.code });
  }
}
