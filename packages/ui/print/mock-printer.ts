// Mock printer for tests, demos and development without hardware.
// It records every byte it is given, decodes them into a text preview, and can fail on demand:
// printer offline, a write that fails, or a printer that dies part-way through a job.
import { type Decoded, decodeEscPos, type PrintEvent } from "./decode";
import { PrintError, type PrintTransport } from "./transport";

export interface MockPrinterOptions {
  /** Characters per line: 32 for 58 mm paper, 48 for 80 mm (docs/architecture/devices-and-printing.md). */
  columns?: 32 | 48;
}

export class MockPrinter implements PrintTransport {
  readonly kind = "mock" as const;
  readonly columns: number;
  private chunks: Uint8Array[] = [];
  private offline = false;
  private failures = 0;
  private dieAfter: number | null = null;
  private closed = false;

  constructor(opts: MockPrinterOptions = {}) {
    this.columns = opts.columns ?? 32;
  }

  // --- failure injection -------------------------------------------------------------------------

  /** Printer is switched off or out of range: every write rejects with code "offline". */
  setOffline(value: boolean): void {
    this.offline = value;
  }

  /** The next `times` writes reject with code "io" and print nothing. */
  failNextWrites(times = 1): void {
    this.failures = times;
  }

  /** The next write prints only its first `bytes` bytes, then rejects. Models power loss mid-receipt. */
  dieAfterBytes(bytes: number): void {
    this.dieAfter = bytes;
  }

  // --- PrintTransport ----------------------------------------------------------------------------

  async write(data: Uint8Array): Promise<void> {
    if (this.closed) throw new PrintError("io", "mock printer is closed");
    if (this.offline) throw new PrintError("offline", "mock printer is offline");
    if (this.failures > 0) {
      this.failures--;
      throw new PrintError("io", "mock write failed");
    }
    if (this.dieAfter !== null) {
      const accepted = Math.min(this.dieAfter, data.length);
      this.dieAfter = null;
      this.chunks.push(data.slice(0, accepted));
      this.offline = true;
      throw new PrintError("offline", "mock printer lost power mid-job", accepted);
    }
    this.chunks.push(data.slice());
  }

  async close(): Promise<void> {
    this.closed = true;
  }

  // --- inspection --------------------------------------------------------------------------------

  /** Every byte received so far, in order. */
  get bytes(): Uint8Array {
    const out = new Uint8Array(this.chunks.reduce((n, c) => n + c.length, 0));
    let at = 0;
    for (const c of this.chunks) {
      out.set(c, at);
      at += c.length;
    }
    return out;
  }

  get hex(): string {
    return [...this.bytes].map((x) => x.toString(16).padStart(2, "0")).join(" ");
  }

  get jobs(): number {
    return this.chunks.length;
  }

  decode(): Decoded {
    return decodeEscPos(this.bytes, { columns: this.columns });
  }

  get preview(): string {
    return this.decode().preview;
  }

  get events(): PrintEvent[] {
    return this.decode().events;
  }

  get drawerOpens(): number {
    return this.events.filter((e) => e.type === "drawer").length;
  }

  /** Forget everything printed; keeps the offline/failure settings. */
  clear(): void {
    this.chunks = [];
  }
}
