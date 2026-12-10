// The HTML of a label run (PAR-15): used by the on-screen preview and, as a full document, by the print dialog.
// A hidden frame prints it, so the admin page's own styles can never leak into the sheet or add blank pages.

import { formatIDR } from "@pos/ui";
import { barcodeSvg } from "@pos/ui/barcode";
import { type Fields, type Label, type Paper, pages } from "./labels.js";

const escapeHtml = (s: string): string =>
  s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

/** Styles of the sheet; classes start with `lb-` so they do not meet the page's own. */
export function labelCss(paper: Paper): string {
  return `
.lb-page{display:grid;grid-template-columns:repeat(${paper.columns},${paper.labelWidthMm}mm);grid-auto-rows:${paper.labelHeightMm}mm;break-after:page;page-break-after:always;background:#fff}
.lb-page:last-child{break-after:auto;page-break-after:auto}
.lb-cell{box-sizing:border-box;width:${paper.labelWidthMm}mm;height:${paper.labelHeightMm}mm;padding:1mm 1.5mm;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:.4mm;overflow:hidden;font:${paper.fontPt}pt/1.15 -apple-system,"Segoe UI",Roboto,Arial,sans-serif;color:#000;text-align:center}
.lb-name{max-width:100%;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;font-weight:600}
.lb-price{font-weight:700}
.lb-code{flex:1 1 0;min-height:0;width:100%;display:flex;align-items:center;justify-content:center}
.lb-code svg{width:100%;height:100%}
.lb-problem{font-size:${Math.max(paper.fontPt - 1, 4)}pt;border:.2mm dashed #000;padding:.5mm}
`;
}

function cell(label: Label, fields: Fields): string {
  let out = '<div class="lb-cell">';
  if (fields.name) out += `<div class="lb-name">${escapeHtml(label.title)}</div>`;
  if (fields.barcode) {
    const drawn =
      label.problem === null ? barcodeSvg(label.format, label.value, { text: label.format !== "qr" }) : null;
    out += drawn?.ok
      ? `<div class="lb-code">${drawn.drawing.svg}</div>`
      : `<div class="lb-code"><span class="lb-problem">${escapeHtml(label.value || "-")}</span></div>`;
  }
  if (fields.price) out += `<div class="lb-price">${escapeHtml(formatIDR(label.price))}</div>`;
  return `${out}</div>`;
}

/** The pages of the run as markup (no <html>). */
export function labelsHtml(labels: readonly Label[], paper: Paper, fields: Fields): string {
  return pages(labels, paper)
    .map((sheet) => `<div class="lb-page">${sheet.map((l) => cell(l, fields)).join("")}</div>`)
    .join("");
}

/** A whole document for the print frame; `@page` has no margin, the template's own sizes do the layout. */
export function printDocument(labels: readonly Label[], paper: Paper, fields: Fields, title: string): string {
  return `<!doctype html><html lang="id"><head><meta charset="utf-8"><title>${escapeHtml(title)}</title><style>@page{size:${paper.pageSize};margin:0}html,body{margin:0;padding:0;background:#fff}${labelCss(paper)}</style></head><body>${labelsHtml(labels, paper, fields)}</body></html>`;
}

/** Prints through a hidden frame and removes it afterwards. Browser only. */
export function printLabels(html: string): void {
  const frame = document.createElement("iframe");
  frame.setAttribute("aria-hidden", "true");
  frame.style.cssText = "position:fixed;right:0;bottom:0;width:0;height:0;border:0;visibility:hidden";
  frame.srcdoc = html;
  frame.onload = () => {
    const win = frame.contentWindow;
    if (!win) return;
    win.onafterprint = () => frame.remove();
    win.focus();
    win.print();
    // Browsers without afterprint support: drop the frame after a minute.
    setTimeout(() => frame.remove(), 60_000);
  };
  document.body.appendChild(frame);
}
