// Shared sample order for receipt and queue tests and the demo. Made-up business, no real data.
import type { ReceiptData } from "./receipt";

export const sampleReceipt: ReceiptData = {
  businessName: "Warung Kopi Contoh",
  outletName: "Outlet Pusat",
  address: "Jl. Contoh No. 1, Jakarta",
  receiptNo: "S-0042",
  issuedAt: "2026-12-08 14:05",
  cashier: "Ani",
  lines: [
    { name: "Kopi susu", qty: 2, unitPrice: 18000, total: 40000, options: ["Es batu", "Gula aren +Rp2.000"] },
    { name: "Roti bakar cokelat keju spesial", qty: 1, unitPrice: 22500, total: 22500 },
  ],
  subtotal: 62500,
  discount: 2500,
  serviceFee: 0,
  tax: 6600,
  rounding: 0,
  total: 66600,
  payments: [{ method: "Tunai", amount: 70000 }],
  change: 3400,
  footer: "Terima kasih, sampai jumpa lagi!",
  qrUrl: "https://example.test/r/abc123",
};
