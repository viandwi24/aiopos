// Digital receipt link and WhatsApp share (CORE-22, docs/specs/receipts.md). Shared by the cashier, which makes
// the token offline when an order is paid and opens wa.me, and the web, which serves the page at /struk/{token}.
// The server keeps only the SHA-256 of the token (mutation `receipt.link`, schema ReceiptLinkPayload).

/** 16 random bytes in unpadded base64url: 22 characters, 128 bits (docs/architecture/security.md). */
export const RECEIPT_TOKEN_LENGTH = 22;

const TOKEN_RE = /^[A-Za-z0-9_-]{21}[AQgw]$/; // 22 chars; the last one carries 2 bits and 4 zero bits

/** A fresh receipt token from the platform's cryptographic random source. */
export function newReceiptToken(): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** Same rule as the server (receipts/api.ParseToken). */
export function isReceiptToken(token: string): boolean {
  return TOKEN_RE.test(token);
}

/** `https://web.example/struk/{token}`; `webBase` is the web app's origin without a trailing slash. */
export function receiptUrl(webBase: string, token: string): string {
  return `${webBase.replace(/\/+$/, "")}/struk/${token}`;
}

/**
 * A phone number as wa.me wants it: digits only, country code 62, no leading 0 or +.
 * `0812-3456-7890`, `+62 812 3456 7890` and `812345678 90` all become `6281234567890`.
 * Anything that is not 9 to 15 digits afterwards is null: open WhatsApp without a number.
 */
export function waPhone(input: string): string | null {
  let d = input.replace(/\D/g, "");
  if (d.startsWith("0")) d = `62${d.slice(1)}`;
  else if (d.startsWith("8")) d = `62${d}`;
  return d.length >= 9 && d.length <= 15 ? d : null;
}

/** The message the cashier sends. Plain words only, no legal text (docs/specs/receipts.md CORE-22). */
export function receiptShareText(p: { businessName: string; number: string; url: string }): string {
  return `Terima kasih sudah berbelanja di ${p.businessName}. Struk ${p.number}: ${p.url}`;
}

/**
 * `https://wa.me/<phone>?text=<message>` (or `https://wa.me/?text=...` without a usable number, where
 * WhatsApp asks for the contact). Opened on the device; nothing goes through a paid API (Q4).
 */
export function whatsappShareUrl(phone: string | null | undefined, text: string): string {
  const to = phone ? waPhone(phone) : null;
  return `https://wa.me/${to ?? ""}?text=${encodeURIComponent(text)}`;
}
