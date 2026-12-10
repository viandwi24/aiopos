// A printer that exists only in a build with VITE_POS_DEMO=1 or VITE_POS_PRINTER_SIM=1, so the print flow can be
// tried and tested with no hardware: switch it off and the next receipt fails, switch it on and "Ulangi" prints it.
// A release build never imports this file. The real printers (Bluetooth, USB, LAN) come with the native plugin.

import { MockPrinter } from "@pos/ui/print";

export class DemoPrinter {
  readonly printer = new MockPrinter({ columns: 32 });
  offline = false;
  private gate: Promise<void> | null = null;
  private open: (() => void) | null = null;

  constructor() {
    // Tests hold a write on the wire (a job "in flight") and let it go; see e2e/one-tab.spec.ts.
    const write = this.printer.write.bind(this.printer);
    this.printer.write = async (data) => {
      if (this.gate) await this.gate;
      return write(data);
    };
    (globalThis as { __posDemoPrinter?: DemoPrinter }).__posDemoPrinter = this;
  }

  /** The next writes wait until `release()`. */
  hold(): void {
    this.gate = new Promise<void>((resolve) => {
      this.open = resolve;
    });
  }

  release(): void {
    this.open?.();
    this.gate = null;
    this.open = null;
  }

  setOffline(value: boolean): void {
    this.offline = value;
    this.printer.setOffline(value);
  }
}
