// ESC/POS byte builder: the one place that knows printer commands (ADR-0019, decision 1).
// Pure and synchronous, so receipts are testable as bytes. Callers never write raw bytes themselves.
// Text is ASCII only: accents are stripped and other characters become "?", because code pages differ
// per printer model and no real printer has been tested yet (docs/research/c12-printing.md).

const ESC = 0x1b;
const GS = 0x1d;
/** Printable ASCII only. "é" becomes "e"; anything else without an ASCII base becomes "?". */
export function toAscii(s: string): string {
  return s
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[^\x20-\x7e]/g, "?");
}
const ascii = (s: string): number[] => [...toAscii(s)].map((c) => c.charCodeAt(0));

/** Drawer pulse: pin 2, on 100 ms, off 250 ms (ESC p). Same bytes everywhere the drawer opens. */
export const DRAWER_PULSE = Uint8Array.from([ESC, 0x70, 0, 50, 125]);

export class EscPosBuilder {
  private out: number[] = [];

  constructor(private readonly columns: 32 | 48 = 32) {}

  private push(...b: number[]): this {
    for (const x of b) this.out.push(x);
    return this;
  }

  init(): this {
    return this.push(ESC, 0x40);
  }

  align(a: "left" | "center" | "right"): this {
    return this.push(ESC, 0x61, { left: 0, center: 1, right: 2 }[a]);
  }

  bold(on: boolean): this {
    return this.push(ESC, 0x45, on ? 1 : 0);
  }

  /** Character size, 1 to 8 times in each direction (GS !). */
  size(width: number, height = width): this {
    return this.push(GS, 0x21, ((width - 1) << 4) | (height - 1));
  }

  text(s: string): this {
    return this.push(...ascii(s));
  }

  line(s = ""): this {
    return this.text(s).push(0x0a);
  }

  /** Left text and right text on one line, padded to the paper width. */
  row(left: string, right: string): this {
    const gap = Math.max(1, this.columns - left.length - right.length);
    return this.line(left + " ".repeat(gap) + right);
  }

  feed(lines: number): this {
    return this.push(ESC, 0x64, lines);
  }

  /** Open the cash drawer: pulse pin 2, on 100 ms, off 250 ms (ESC p). */
  drawer(): this {
    return this.push(...DRAWER_PULSE);
  }

  cut(): this {
    return this.push(GS, 0x56, 0);
  }

  /** QR code, model 2, using the printer's own QR command (GS ( k). */
  qr(data: string, moduleSize = 6): this {
    const store = ascii(data);
    const len = store.length + 3;
    return this.push(GS, 0x28, 0x6b, 4, 0, 49, 65, 50, 0)
      .push(GS, 0x28, 0x6b, 3, 0, 49, 67, moduleSize)
      .push(GS, 0x28, 0x6b, 3, 0, 49, 69, 49)
      .push(GS, 0x28, 0x6b, len & 0xff, len >> 8, 49, 80, 48, ...store)
      .push(GS, 0x28, 0x6b, 3, 0, 49, 81, 48);
  }

  /** Black-and-white image from real data: `widthBytes` bytes per row, 1 = black dot (GS v 0). */
  image(widthBytes: number, rows: number, data: Uint8Array): this {
    if (data.length !== widthBytes * rows)
      throw new RangeError("image data does not match widthBytes x rows");
    this.push(GS, 0x76, 0x30, 0, widthBytes & 0xff, widthBytes >> 8, rows & 0xff, rows >> 8);
    for (const b of data) this.out.push(b);
    return this;
  }

  /** Black-and-white image, one bit per dot, rows of `widthBytes` bytes (GS v 0). */
  raster(widthBytes: number, rows: number, fill = 0xff): this {
    this.push(GS, 0x76, 0x30, 0, widthBytes & 0xff, widthBytes >> 8, rows & 0xff, rows >> 8);
    for (let k = 0; k < widthBytes * rows; k++) this.out.push(fill);
    return this;
  }

  build(): Uint8Array {
    return Uint8Array.from(this.out);
  }
}
