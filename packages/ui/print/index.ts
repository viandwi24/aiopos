// Public surface of the print code: apps import `@pos/ui/print`, never deep paths.

export type { KitchenRenderOptions, KitchenTicketData, KitchenTicketLine } from "./kitchen";
export { kitchenQty, renderKitchenTicket } from "./kitchen";
export type { LogoBitmap, Rgba } from "./logo";
export { LOGO_MAX_DOTS, rasterizeLogo } from "./logo";
export { MockPrinter } from "./mock-printer";
export type { JobStore, PaymentPrintPlan, PrintJob, PrintQueueOptions } from "./print-queue";
export { MemoryJobStore, PrintQueue } from "./print-queue";
export { qrMatrix, qrPath } from "./qr";
export type { PaperWidth, ReceiptData, ReceiptLine, ReceiptNote, RenderOptions } from "./receipt";
export { displayReceiptNo, idr, receiptSequence, taxPercentText } from "./receipt";
export type { PrintErrorCode, PrintTransport } from "./transport";
export { PrintError } from "./transport";
