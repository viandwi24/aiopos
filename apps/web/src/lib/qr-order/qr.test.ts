import { describe, expect, test } from "bun:test";
import { qrFileName, qrPicture, qrSvgFile } from "./qr.js";

describe("qr picture", () => {
  const url = "https://pos.example.com/pesan/AbCdEfGhIjKlMnOpQrStUv";
  test("an order address fits and is deterministic", () => {
    const a = qrPicture(url);
    expect(a).not.toBeNull();
    expect(a?.size).toBeGreaterThan(20);
    expect(qrPicture(url)).toEqual(a);
    expect(qrPicture(`${url}x`)?.path).not.toBe(a?.path);
  });
  test("an address past the encoder's size is null, not a broken picture", () => {
    expect(qrPicture(`https://pos.example.com/${"a".repeat(400)}`)).toBeNull();
  });
  test("the SVG file is standalone and escapes its label", () => {
    const svg = qrSvgFile(url, 'Meja <1> "A"') ?? "";
    expect(svg).toContain("<svg");
    expect(svg).toContain('fill="#fff"');
    expect(svg).not.toContain("<1>");
    expect(qrSvgFile(`https://x/${"a".repeat(400)}`, "x")).toBeNull();
  });
  test("file names are slugs", () => {
    expect(qrFileName("Meja 3")).toBe("qr-meja-3.svg");
    expect(qrFileName("Lantai 2 / Teras")).toBe("qr-lantai-2-teras.svg");
    expect(qrFileName("!!!")).toBe("qr-meja.svg");
  });
});
