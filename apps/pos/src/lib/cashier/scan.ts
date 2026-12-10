// Keyboard barcode scanner. A scanner is a keyboard that types the code very fast and ends with Enter
// (CORE-11 rule 5). We tell it from a person by speed: every key within a short gap of the last one.
// The detector is pure and takes the time as an argument so tests do not need a clock.

export interface ScanOptions {
  /** Longest pause between two keys of one scan, in ms. People type much slower than this. */
  maxGapMs: number;
  /** Shortest code that counts as a scan. */
  minLength: number;
}

export const SCAN_DEFAULTS: ScanOptions = { maxGapMs: 100, minLength: 2 };

export class ScanDetector {
  private buffer = "";
  private last = 0;
  private readonly options: ScanOptions;

  constructor(options: Partial<ScanOptions> = {}) {
    this.options = { ...SCAN_DEFAULTS, ...options };
  }

  /** Feed one key. Returns the code when this key was the Enter that ended a scan. */
  key(key: string, at: number): string | null {
    if (key === "Enter") {
      const code = this.buffer;
      const fast = at - this.last <= this.options.maxGapMs;
      this.buffer = "";
      return fast && code.length >= this.options.minLength ? code : null;
    }
    // Shift, Tab and so on are not part of a code; they also do not break one.
    if (key.length !== 1) return null;
    if (at - this.last > this.options.maxGapMs) this.buffer = "";
    this.buffer += key;
    this.last = at;
    return null;
  }

  reset(): void {
    this.buffer = "";
  }
}

/** The part of a key event the scanner uses. */
export interface KeyLike {
  key: string;
  ctrlKey?: boolean;
  metaKey?: boolean;
  altKey?: boolean;
  isComposing?: boolean;
  preventDefault(): void;
}

export interface AttachOptions extends Partial<ScanOptions> {
  /** Return false while a dialog with its own input is open: those keys are the person's. */
  enabled?: () => boolean;
  now?: () => number;
}

/** Listen on the page for scans. Returns the function that stops listening. */
export function attachScanner(
  target: {
    addEventListener: EventTarget["addEventListener"];
    removeEventListener: EventTarget["removeEventListener"];
  },
  onScan: (code: string) => void,
  options: AttachOptions = {},
): () => void {
  const detector = new ScanDetector(options);
  const now = options.now ?? (() => performance.now());
  const handler = (e: Event) => {
    const ev = e as unknown as KeyLike;
    if (ev.ctrlKey || ev.metaKey || ev.altKey || ev.isComposing) return;
    if (options.enabled && !options.enabled()) {
      detector.reset();
      return;
    }
    const code = detector.key(ev.key, now());
    if (code !== null) {
      ev.preventDefault(); // Enter must not also submit a form or press a focused button
      onScan(code);
    }
  };
  target.addEventListener("keydown", handler);
  return () => target.removeEventListener("keydown", handler);
}
