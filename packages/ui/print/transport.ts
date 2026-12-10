// The seam between the receipt generator and a connection. Every real driver (Capacitor Bluetooth,
// USB, LAN, WebUSB, Web Serial, Web Bluetooth) implements this, and so does the mock.
// Print path decided in docs/decisions/0019-print-path.md.

export type TransportKind =
  | "mock"
  | "native-bluetooth"
  | "native-usb"
  | "native-lan"
  | "webusb"
  | "webserial"
  | "webbluetooth";

export type PrintErrorCode = "offline" | "io" | "unsupported";

export class PrintError extends Error {
  readonly code: PrintErrorCode;
  /** Bytes the printer accepted before the failure. A retry that resends the whole job can duplicate them. */
  readonly bytesAccepted: number;
  constructor(code: PrintErrorCode, message: string, bytesAccepted = 0) {
    super(message);
    this.name = "PrintError";
    this.code = code;
    this.bytesAccepted = bytesAccepted;
  }
}

export interface PrintTransport {
  readonly kind: TransportKind;
  /** Send one complete print job (ESC/POS bytes). Rejects with PrintError. */
  write(data: Uint8Array): Promise<void>;
  close(): Promise<void>;
}
