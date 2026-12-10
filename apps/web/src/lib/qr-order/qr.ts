// The QR of a table as an SVG, made in the browser from `@pos/ui/print` (no dependency, no server round trip: the
// token never leaves the admin and the page that prints it). Pure: the same address gives the same picture.
import { qrMatrix, qrPath } from "@pos/ui/print";

export interface QrPicture {
  /** The `d` of the one path; the picture is `size` x `size` units including a 4-module quiet zone. */
  path: string;
  size: number;
}

/** Null when the address does not fit the largest QR the encoder makes (the page then shows the address). */
export function qrPicture(text: string): QrPicture | null {
  const matrix = qrMatrix(text);
  if (!matrix) return null;
  return { path: qrPath(matrix), size: matrix.length + 8 };
}

/** A standalone SVG file for download or printing elsewhere: white background, black modules. */
export function qrSvgFile(text: string, label: string): string | null {
  const pic = qrPicture(text);
  if (!pic) return null;
  const safe = label.replace(/[<>&"']/g, "");
  return `<?xml version="1.0" encoding="UTF-8"?>\n<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${pic.size} ${pic.size}" width="512" height="512" shape-rendering="crispEdges" role="img" aria-label="${safe}"><rect width="${pic.size}" height="${pic.size}" fill="#fff"/><path d="${pic.path}" fill="#000"/></svg>\n`;
}

/** A file name for the download: `qr-meja-3.svg`. */
export function qrFileName(tableName: string): string {
  const slug = tableName
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return `qr-${slug || "meja"}.svg`;
}
