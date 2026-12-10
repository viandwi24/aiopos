// Barcode and QR drawing for labels (PAR-15). Pure functions, no dependency: Code 128, EAN-13, EAN-8 and QR.
// Each encoder turns a value into modules (true = dark); `barcodeSvg` draws them as an SVG string. QR reuses the
// matrix encoder of the receipt (`../print/qr.ts`). Check digits are computed here, never typed by a person.
import { qrMatrix } from "../print/qr";

export type BarcodeFormat = "code128" | "ean13" | "ean8" | "qr";
export const BARCODE_FORMATS: readonly BarcodeFormat[] = ["code128", "ean13", "ean8", "qr"];

export type BarcodeProblem = "empty" | "bad_chars" | "bad_length" | "bad_check" | "too_long";

/** Longest Code 128 value we draw: 40 symbols is still readable on a 58 mm label; longer is refused. */
export const CODE128_MAX_LENGTH = 40;

// ---------- EAN check digits ----------

/** Check digit of the digits before it (EAN-13: 12 digits, EAN-8: 7): weights 3,1,3,1 from the right. */
export function eanCheckDigit(body: string): number {
  let sum = 0;
  for (let i = 0; i < body.length; i++) {
    const weight = (body.length - i) % 2 === 1 ? 3 : 1;
    sum += Number(body[i]) * weight;
  }
  return (10 - (sum % 10)) % 10;
}

function eanValid(code: string, length: number): boolean {
  if (code.length !== length || !/^\d+$/.test(code)) return false;
  return eanCheckDigit(code.slice(0, -1)) === Number(code[length - 1]);
}

export const isEan13 = (code: string): boolean => eanValid(code, 13);
export const isEan8 = (code: string): boolean => eanValid(code, 8);

/** `body` (12 digits) plus its check digit. Throws on anything else: the callers build the body themselves. */
export function withEan13Check(body: string): string {
  if (!/^\d{12}$/.test(body)) throw new Error("EAN-13 body must be 12 digits");
  return body + eanCheckDigit(body);
}

export function withEan8Check(body: string): string {
  if (!/^\d{7}$/.test(body)) throw new Error("EAN-8 body must be 7 digits");
  return body + eanCheckDigit(body);
}

/**
 * Store-internal EAN-13 (GS1 reserves prefix 2 for in-store use): `2` + 11 digits + check. `digits` is 11 digits
 * (the caller picks them at random and checks the business has no such barcode yet).
 */
export function internalEan13(digits: string): string {
  if (!/^\d{11}$/.test(digits)) throw new Error("internal EAN-13 needs 11 digits");
  return withEan13Check(`2${digits}`);
}

// ---------- EAN-13 and EAN-8 modules ----------

const L = [
  "0001101",
  "0011001",
  "0010011",
  "0111101",
  "0100011",
  "0110001",
  "0101111",
  "0111011",
  "0110111",
  "0001011",
];
const flip = (s: string): string => [...s].map((c) => (c === "0" ? "1" : "0")).join("");
const R = L.map(flip);
const G = R.map((s) => [...s].reverse().join(""));
// Which of L or G each of the six left digits uses, by the first digit.
const PARITY = [
  "LLLLLL",
  "LLGLGG",
  "LLGGLG",
  "LLGGGL",
  "LGLLGG",
  "LGGLLG",
  "LGGGLL",
  "LGLGLG",
  "LGLGGL",
  "LGGLGL",
];

const bits = (s: string): boolean[] => [...s].map((c) => c === "1");

/** 95 modules: guard, 6 left digits, middle guard, 6 right digits, guard. Null when not a valid EAN-13. */
export function ean13Modules(code: string): boolean[] | null {
  if (!isEan13(code)) return null;
  const parity = PARITY[Number(code[0])];
  let s = "101";
  for (let i = 0; i < 6; i++) {
    const d = Number(code[i + 1]);
    s += parity[i] === "L" ? L[d] : G[d];
  }
  s += "01010";
  for (let i = 7; i < 13; i++) s += R[Number(code[i])];
  return bits(`${s}101`);
}

/** 67 modules: guard, 4 left digits (L), middle guard, 4 right digits (R), guard. */
export function ean8Modules(code: string): boolean[] | null {
  if (!isEan8(code)) return null;
  let s = "101";
  for (let i = 0; i < 4; i++) s += L[Number(code[i])];
  s += "01010";
  for (let i = 4; i < 8; i++) s += R[Number(code[i])];
  return bits(`${s}101`);
}

// ---------- Code 128 ----------

// Bar and space widths of symbols 0..105, then the stop (7 elements). Index = symbol value.
const C128 = [
  "212222",
  "222122",
  "222221",
  "121223",
  "121322",
  "131222",
  "122213",
  "122312",
  "132212",
  "221213",
  "221312",
  "231212",
  "112232",
  "122132",
  "122231",
  "113222",
  "123122",
  "123221",
  "223211",
  "221132",
  "221231",
  "213212",
  "223112",
  "312131",
  "311222",
  "321122",
  "321221",
  "312212",
  "322112",
  "322211",
  "212123",
  "212321",
  "232121",
  "111323",
  "131123",
  "131321",
  "112313",
  "132113",
  "132311",
  "211313",
  "231113",
  "231311",
  "112133",
  "112331",
  "132131",
  "113123",
  "113321",
  "133121",
  "313121",
  "211331",
  "231131",
  "213113",
  "213311",
  "213131",
  "311123",
  "311321",
  "331121",
  "312113",
  "312311",
  "332111",
  "314111",
  "221411",
  "431111",
  "111224",
  "111422",
  "121124",
  "121421",
  "141122",
  "141221",
  "112214",
  "112412",
  "122114",
  "122411",
  "142112",
  "142211",
  "241211",
  "221114",
  "413111",
  "241112",
  "134111",
  "111242",
  "121142",
  "121241",
  "114212",
  "124112",
  "124211",
  "411212",
  "421112",
  "421211",
  "212141",
  "214121",
  "412121",
  "111143",
  "111341",
  "131141",
  "114113",
  "114311",
  "411113",
  "411311",
  "113141",
  "114131",
  "311141",
  "411131",
  "211412",
  "211214",
  "211232",
] as const;
const C128_STOP = "2331112";
const START_B = 104;
const START_C = 105;
const CODE_C = 99;
const CODE_B = 100;

/** The symbol values of `value` including start and check, before the stop. Null if a char is outside ASCII 32-126. */
export function code128Symbols(value: string): number[] | null {
  if (value === "") return null;
  for (const ch of value) {
    const c = ch.charCodeAt(0);
    if (c < 32 || c > 126) return null;
  }
  const symbols: number[] = [];
  // Code C packs two digits per symbol: used when the whole value is digits in pairs. Otherwise Code B throughout.
  if (value.length >= 2 && value.length % 2 === 0 && /^\d+$/.test(value)) {
    symbols.push(START_C);
    for (let i = 0; i < value.length; i += 2) symbols.push(Number(value.slice(i, i + 2)));
  } else {
    symbols.push(START_B);
    for (const ch of value) symbols.push(ch.charCodeAt(0) - 32);
  }
  let sum = symbols[0];
  for (let i = 1; i < symbols.length; i++) sum += symbols[i] * i;
  symbols.push(sum % 103);
  return symbols;
}

/** Modules of a Code 128 symbol row with quiet zone left out: 11 per symbol (start, data, check) plus 13 for the stop. */
export function code128Modules(value: string): boolean[] | null {
  const symbols = code128Symbols(value);
  if (symbols === null) return null;
  const out: boolean[] = [];
  const widths = (pattern: string) => {
    let dark = true;
    for (const w of pattern) {
      for (let i = 0; i < Number(w); i++) out.push(dark);
      dark = !dark;
    }
  };
  for (const s of symbols) widths(C128[s]);
  widths(C128_STOP);
  return out;
}

// Exported for tests: the symbol table and the code-set switch values.
export const code128Internals = {
  table: C128,
  stop: C128_STOP,
  startB: START_B,
  startC: START_C,
  codeC: CODE_C,
  codeB: CODE_B,
};

// ---------- choosing and drawing ----------

/** The format that suits a value: valid EAN-13 or EAN-8 digits keep their EAN, anything else Code 128. */
export function suggestFormat(value: string): BarcodeFormat {
  if (isEan13(value)) return "ean13";
  if (isEan8(value)) return "ean8";
  return "code128";
}

/** Why `value` cannot be drawn as `format`; null when it can. */
export function barcodeProblem(format: BarcodeFormat, value: string): BarcodeProblem | null {
  if (value === "") return "empty";
  switch (format) {
    case "ean13":
    case "ean8": {
      const length = format === "ean13" ? 13 : 8;
      if (!/^\d+$/.test(value)) return "bad_chars";
      if (value.length !== length) return "bad_length";
      return eanValid(value, length) ? null : "bad_check";
    }
    case "code128":
      if (code128Symbols(value) === null) return "bad_chars";
      return value.length > CODE128_MAX_LENGTH ? "too_long" : null;
    case "qr":
      return qrMatrix(value) === null ? "too_long" : null;
  }
}

export interface BarcodeDrawing {
  svg: string;
  /** Size of the viewBox, in module units. */
  width: number;
  height: number;
}

export interface BarcodeOptions {
  /** Height of the bars in module units (1-D formats). Default 40. */
  barHeight?: number;
  /** Print the value under the bars (1-D formats). Default true. */
  text?: boolean;
}

const QUIET = 10; // quiet zone of a 1-D code, in modules
const escapeXml = (s: string): string =>
  s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

/** Runs of dark modules as one SVG path (`M x 0 h w v H h-w z` per run). */
function runsPath(modules: readonly boolean[], offset: number, height: number): string {
  let d = "";
  for (let i = 0; i < modules.length; ) {
    if (!modules[i]) {
      i++;
      continue;
    }
    let j = i;
    while (j < modules.length && modules[j]) j++;
    d += `M${i + offset} 0h${j - i}v${height}h-${j - i}z`;
    i = j;
  }
  return d;
}

/**
 * Draw `value` as `format`. Null with a problem when it cannot be drawn. The SVG has no colours other than black
 * on a white rectangle, so it prints and scans the same everywhere.
 */
export function barcodeSvg(
  format: BarcodeFormat,
  value: string,
  options: BarcodeOptions = {},
): { ok: true; drawing: BarcodeDrawing } | { ok: false; problem: BarcodeProblem } {
  const problem = barcodeProblem(format, value);
  if (problem !== null) return { ok: false, problem };
  if (format === "qr") {
    const matrix = qrMatrix(value) as boolean[][];
    const size = matrix.length + 8;
    let d = "";
    for (let y = 0; y < matrix.length; y++)
      for (let x = 0; x < matrix.length; x++) if (matrix[y][x]) d += `M${x + 4} ${y + 4}h1v1h-1z`;
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${size} ${size}" shape-rendering="crispEdges"><rect width="${size}" height="${size}" fill="#fff"/><path d="${d}" fill="#000"/></svg>`;
    return { ok: true, drawing: { svg, width: size, height: size } };
  }
  const modules = (
    format === "ean13" ? ean13Modules(value) : format === "ean8" ? ean8Modules(value) : code128Modules(value)
  ) as boolean[];
  const barHeight = options.barHeight ?? 40;
  const withText = options.text ?? true;
  const textHeight = withText ? 10 : 0;
  const width = modules.length + QUIET * 2;
  const height = barHeight + textHeight + 2;
  const label = withText
    ? `<text x="${width / 2}" y="${barHeight + 9}" font-family="monospace" font-size="8" text-anchor="middle" fill="#000">${escapeXml(value)}</text>`
    : "";
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${width} ${height}" shape-rendering="crispEdges"><rect width="${width}" height="${height}" fill="#fff"/><path d="${runsPath(modules, QUIET, barHeight)}" fill="#000"/>${label}</svg>`;
  return { ok: true, drawing: { svg, width, height } };
}
