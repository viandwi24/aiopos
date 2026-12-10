// Reads ESC/POS bytes back into a text preview plus a list of events (drawer pulse, cut, QR, image).
// Covers the subset a receipt needs; anything else is reported as "unknown", never silently dropped.
// Command meanings: Epson ESC/POS reference, see docs/research/c12-printing.md.

export type CutMode = "full" | "partial";

export type PrintEvent =
  | { type: "drawer"; pin: 2 | 5; onMs: number; offMs: number }
  | { type: "cut"; mode: CutMode }
  | { type: "qr"; data: string }
  | { type: "raster"; widthDots: number; heightDots: number }
  | { type: "codepage"; n: number }
  | { type: "unknown"; offset: number; bytes: string };

export interface Decoded {
  /** One entry per printed line, already aligned and wrapped to `columns`. Events appear as `[...]` lines. */
  lines: string[];
  events: PrintEvent[];
  /** `lines` joined with newlines. */
  preview: string;
}

type Align = "left" | "center" | "right";

// Box-drawing byte from code page 437, which the encoder library uses for rules. Others show as "?".
const CP437: Record<number, string> = { 196: "─", 179: "│", 218: "┌", 191: "┐", 192: "└", 217: "┘" };

const hex = (b: Uint8Array, from: number, to: number): string =>
  [...b.slice(from, Math.min(to, b.length))].map((x) => x.toString(16).padStart(2, "0")).join(" ");

export function decodeEscPos(bytes: Uint8Array, opts: { columns?: number } = {}): Decoded {
  const columns = opts.columns ?? 32;
  const lines: string[] = [];
  const events: PrintEvent[] = [];
  let align: Align = "left";
  let widthMul = 1;
  let cur = ""; // text of the line being built, one char per cell column
  let curCells = 0;
  let qrData = "";

  const flush = (): void => {
    if (!curCells) return;
    const pad = columns - curCells;
    if (align === "center") lines.push(" ".repeat(Math.max(0, pad >> 1)) + cur);
    else if (align === "right") lines.push(" ".repeat(Math.max(0, pad)) + cur);
    else lines.push(cur);
    cur = "";
    curCells = 0;
  };
  const newline = (): void => {
    if (curCells) flush();
    else lines.push("");
  };
  const emit = (e: PrintEvent, label: string): void => {
    flush();
    events.push(e);
    lines.push(`[${label}]`);
  };
  const put = (ch: string): void => {
    if (curCells + widthMul > columns) flush(); // printers wrap at the paper edge
    cur += ch + " ".repeat(widthMul - 1);
    curCells += widthMul;
  };

  let i = 0;
  const n = bytes.length;
  while (i < n) {
    const b = bytes[i];
    if (b === 0x0a) {
      newline();
      i++;
    } else if (b === 0x0d) {
      i++; // CR is ignored
    } else if (b === 0x1c && bytes[i + 1] === 0x2e) {
      i += 2; // FS . : cancel Kanji mode, sent by the encoder library at start
    } else if (b === 0x1b || b === 0x1d) {
      const start = i;
      const cmd = bytes[i + 1];
      const isEsc = b === 0x1b;
      i += 2;
      if (cmd === undefined) {
        events.push({ type: "unknown", offset: start, bytes: hex(bytes, start, n) });
        break;
      }
      if (isEsc && cmd === 0x40) {
        align = "left";
        widthMul = 1;
      } else if (isEsc && cmd === 0x61) {
        const v = bytes[i++];
        align = v === 1 || v === 49 ? "center" : v === 2 || v === 50 ? "right" : "left";
      } else if (isEsc && cmd === 0x45) {
        i += 1; // bold on/off: no effect on the text preview
      } else if (isEsc && cmd === 0x21) {
        widthMul = bytes[i++] & 0x20 ? 2 : 1;
      } else if (isEsc && cmd === 0x74) {
        events.push({ type: "codepage", n: bytes[i++] });
      } else if (isEsc && cmd === 0x64) {
        flush();
        for (let k = bytes[i++]; k > 0; k--) lines.push("");
      } else if (isEsc && cmd === 0x4d) {
        i += 1; // select font
      } else if (isEsc && cmd === 0x4a) {
        i += 1; // feed n dots
      } else if (isEsc && cmd === 0x70) {
        const [m, t1, t2] = [bytes[i], bytes[i + 1], bytes[i + 2]];
        i += 3;
        emit(
          { type: "drawer", pin: m === 1 || m === 49 ? 5 : 2, onMs: t1 * 2, offMs: t2 * 2 },
          "LACI TERBUKA",
        );
      } else if (isEsc && cmd === 0x2a) {
        const m = bytes[i];
        const cols = bytes[i + 1] + bytes[i + 2] * 256;
        i += 3 + cols * (m === 32 || m === 33 ? 3 : 1);
        emit(
          { type: "raster", widthDots: cols, heightDots: m >= 32 ? 24 : 8 },
          `GAMBAR ${cols}x${m >= 32 ? 24 : 8}`,
        );
      } else if (!isEsc && cmd === 0x21) {
        widthMul = (bytes[i++] >> 4) + 1;
      } else if (!isEsc && cmd === 0x56) {
        const m = bytes[i++];
        if (m === 65 || m === 66) i += 1; // function B carries a feed amount
        const mode: CutMode = m === 1 || m === 49 || m === 66 ? "partial" : "full";
        emit({ type: "cut", mode }, mode === "full" ? "POTONG" : "POTONG SEBAGIAN");
      } else if (!isEsc && cmd === 0x28 && bytes[i] === 0x6b) {
        const len = bytes[i + 1] + bytes[i + 2] * 256;
        const cn = bytes[i + 3];
        const fn = bytes[i + 4];
        const body = bytes.slice(i + 5, i + 3 + len);
        i += 3 + len;
        if (cn === 49 && fn === 80)
          qrData = new TextDecoder().decode(body.slice(1)); // skip m byte
        else if (cn === 49 && fn === 81) emit({ type: "qr", data: qrData }, `QR ${qrData}`);
      } else if (!isEsc && cmd === 0x76 && bytes[i] === 0x30) {
        const w = bytes[i + 2] + bytes[i + 3] * 256;
        const h = bytes[i + 4] + bytes[i + 5] * 256;
        i += 6 + w * h;
        emit({ type: "raster", widthDots: w * 8, heightDots: h }, `GAMBAR ${w * 8}x${h}`);
      } else {
        events.push({ type: "unknown", offset: start, bytes: hex(bytes, start, start + 4) });
      }
    } else if (b >= 0x20 && b < 0x7f) {
      put(String.fromCharCode(b));
      i++;
    } else {
      put(CP437[b] ?? "?");
      i++;
    }
  }
  flush();
  return { lines, events, preview: lines.join("\n") };
}
