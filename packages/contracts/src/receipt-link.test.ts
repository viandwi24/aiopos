import { describe, expect, test } from "bun:test";
import {
  isReceiptToken,
  newReceiptToken,
  RECEIPT_TOKEN_LENGTH,
  receiptShareText,
  receiptUrl,
  waPhone,
  whatsappShareUrl,
} from "./receipt-link";

describe("receipt token", () => {
  test("22 base64url characters, never the same twice", () => {
    const seen = new Set<string>();
    for (let i = 0; i < 200; i++) {
      const t = newReceiptToken();
      expect(t).toHaveLength(RECEIPT_TOKEN_LENGTH);
      expect(isReceiptToken(t)).toBe(true);
      seen.add(t);
    }
    expect(seen.size).toBe(200);
  });

  test("shape matches the server", () => {
    expect(isReceiptToken("AAAAAAAAAAAAAAAAAAAAAA")).toBe(true);
    expect(isReceiptToken("abcdefghijklmnopqrstuA")).toBe(true);
    expect(isReceiptToken("abcdefghijklmnopqrstu-")).toBe(false);
    expect(isReceiptToken("AAAAAAAAAAAAAAAAAAAAA")).toBe(false);
    expect(isReceiptToken("0195f3a2-0000-7000-8000-000000000000")).toBe(false);
  });
});

describe("wa.me link", () => {
  test("Indonesian numbers become 62...", () => {
    expect(waPhone("0812-3456-7890")).toBe("6281234567890");
    expect(waPhone("+62 812 3456 7890")).toBe("6281234567890");
    expect(waPhone("81234567890")).toBe("6281234567890");
    expect(waPhone("12")).toBeNull();
    expect(waPhone("")).toBeNull();
  });

  test("url and text", () => {
    const url = receiptUrl("https://app.example/", "AAAAAAAAAAAAAAAAAAAAAA");
    expect(url).toBe("https://app.example/struk/AAAAAAAAAAAAAAAAAAAAAA");
    const text = receiptShareText({ businessName: "Kopi Senja", number: "KMG-K1-261206-0042", url });
    expect(text).toBe(`Terima kasih sudah berbelanja di Kopi Senja. Struk KMG-K1-261206-0042: ${url}`);
    expect(whatsappShareUrl("0812 3456 7890", "a b&c")).toBe("https://wa.me/6281234567890?text=a%20b%26c");
    expect(whatsappShareUrl(null, "x")).toBe("https://wa.me/?text=x");
    expect(whatsappShareUrl("12", "x")).toBe("https://wa.me/?text=x");
  });
});
