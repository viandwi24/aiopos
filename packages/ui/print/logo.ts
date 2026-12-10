// Logo for the receipt printer (PAR-01): pixels in, the 1-bit bitmap `ReceiptData.logo` wants out. Pure: the caller
// decodes the thumbnail (canvas on the device) and hands over RGBA; no I/O here, so the output is pinned by tests.
// Transparent pixels print as white paper, the rest by luminance against a threshold.

export interface Rgba {
  width: number;
  height: number;
  /** width * height * 4 bytes, RGBA order (ImageData). */
  data: ArrayLike<number>;
}

export interface LogoBitmap {
  /** Bytes per row; the image is `widthBytes * 8` dots wide. */
  widthBytes: number;
  rows: number;
  /** 1 = black dot. */
  data: Uint8Array;
}

/** Dots a logo may be wide: about 60% of a 58 mm (384 dots) or 80 mm (576 dots) line, in whole bytes. */
export const LOGO_MAX_DOTS: Record<58 | 80, number> = { 58: 192, 80: 288 };

/** Tallest logo, in dots: a logo must not eat the roll. */
export const LOGO_MAX_ROWS = 160;

export function rasterizeLogo(src: Rgba, maxDots: number, threshold = 160): LogoBitmap | null {
  if (src.width < 1 || src.height < 1 || src.data.length < src.width * src.height * 4) return null;
  const scale = Math.min(1, maxDots / src.width, LOGO_MAX_ROWS / src.height);
  const w = Math.max(1, Math.floor(src.width * scale));
  const h = Math.max(1, Math.floor(src.height * scale));
  const widthBytes = Math.ceil(w / 8);
  const out = new Uint8Array(widthBytes * h);
  for (let y = 0; y < h; y++) {
    const y0 = Math.floor((y * src.height) / h);
    const y1 = Math.max(y0 + 1, Math.floor(((y + 1) * src.height) / h));
    for (let x = 0; x < w; x++) {
      const x0 = Math.floor((x * src.width) / w);
      const x1 = Math.max(x0 + 1, Math.floor(((x + 1) * src.width) / w));
      let sum = 0;
      let n = 0;
      for (let yy = y0; yy < y1; yy++) {
        for (let xx = x0; xx < x1; xx++) {
          const i = (yy * src.width + xx) * 4;
          const a = src.data[i + 3] / 255;
          const lum = 0.299 * src.data[i] + 0.587 * src.data[i + 1] + 0.114 * src.data[i + 2];
          sum += lum * a + 255 * (1 - a); // over white paper
          n++;
        }
      }
      if (sum / n < threshold) out[y * widthBytes + (x >> 3)] |= 0x80 >> (x & 7);
    }
  }
  return { widthBytes, rows: h, data: out };
}
