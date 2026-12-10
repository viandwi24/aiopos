// Pure helpers of the invoice-from-photo screen (PAR-22). The server decides everything again (type from the first
// bytes, sizes, quota, mapping, totals); these only save a round trip and say it in Indonesian, and prepare the review
// body from what the person typed.
import type { InvoiceLine, InvoiceReviewBody } from "./api.js";
import { lineTotal, parseQuantity, parseRupiah } from "./format.js";

export const INVOICE_TYPES = ["image/jpeg", "image/png", "application/pdf"] as const;

export type InvoiceFileProblem = "type" | "tooLarge";

/** null when the file may be sent. The declared type is a hint: the server reads the bytes. */
export function checkInvoiceFile(
  file: { type: string; size: number },
  limits: { max_image_bytes: number; max_pdf_bytes: number },
): InvoiceFileProblem | null {
  if (!(INVOICE_TYPES as readonly string[]).includes(file.type)) return "type";
  const max = file.type === "application/pdf" ? limits.max_pdf_bytes : limits.max_image_bytes;
  return file.size > max ? "tooLarge" : null;
}

/** One line as typed in the review table. Text fields stay text until saved. */
export interface DraftLine {
  id: string;
  name: string;
  qty: string;
  unit: string;
  cost: string;
  itemId: string;
  suggested: boolean;
  skip: boolean;
}

export function toDraft(l: InvoiceLine): DraftLine {
  return {
    id: l.id,
    name: l.name,
    qty: l.qty.replace(".", ","),
    unit: l.unit ?? "",
    cost: String(l.unit_cost),
    itemId: l.item_id ?? "",
    suggested: l.suggested,
    skip: l.skip,
  };
}

/** The preview total of a typed line; null while the quantity or the cost is not valid. */
export function lineSum(l: Pick<DraftLine, "qty" | "cost">): number | null {
  const q = parseQuantity(l.qty, "variant");
  const c = parseRupiah(l.cost);
  return q === null || c === null ? null : lineTotal(c, q);
}

/** Lines that still need an item: not skipped and no item chosen. */
export function unmappedCount(lines: Pick<DraftLine, "skip" | "itemId">[]): number {
  return lines.filter((l) => !l.skip && l.itemId === "").length;
}

/** Sum of the lines that count (not skipped, valid); a preview of the server's total. */
export function draftTotal(lines: DraftLine[]): number {
  return lines.reduce((sum, l) => sum + (l.skip ? 0 : (lineSum(l) ?? 0)), 0);
}

/** The first line that cannot be sent (1-based), or null. A skipped line is checked too: the server checks them all. */
export function firstBadLine(lines: DraftLine[]): number | null {
  const i = lines.findIndex((l) => l.name.trim() === "" || lineSum(l) === null);
  return i < 0 ? null : i + 1;
}

export interface ReviewHeader {
  supplierId: string;
  supplierText: string;
  invoiceNo: string;
  invoiceDate: string;
}

/** The body of PUT /purchasing/invoice-scans/{id}. Call only when `firstBadLine` is null. */
export function reviewBody(head: ReviewHeader, lines: DraftLine[]): InvoiceReviewBody {
  return {
    supplier_id: head.supplierId === "" ? null : head.supplierId,
    supplier_text: head.supplierText.trim() === "" ? null : head.supplierText.trim(),
    invoice_no: head.invoiceNo.trim() === "" ? null : head.invoiceNo.trim(),
    invoice_date: head.invoiceDate === "" ? null : head.invoiceDate,
    lines: lines.map((l) => ({
      id: l.id,
      name: l.name.trim(),
      qty: l.qty.trim().replace(",", "."),
      unit: l.unit.trim() === "" ? null : l.unit.trim(),
      unit_cost: parseRupiah(l.cost) ?? 0,
      kind: l.itemId === "" ? null : "variant",
      item_id: l.itemId === "" ? null : l.itemId,
      skip: l.skip,
    })),
  };
}
