// Server-Sent Events from `GET /v1/stream` (US-144, docs/architecture/openapi.yaml `/stream`). Every event is a
// signal to pull, never data: losing the stream only makes changes arrive at the next pull. EventSource cannot
// send the device token, so the stream is read with fetch here (src/lib/api is the only network code).
//
// The connection is opened again after `bye`, an error, or silence longer than two pings, with the sync backoff
// (or the server's `retry:`). A refused token stops it: the sync runner sees the same 401 and marks the device.

import { backoffMs } from "@pos/sync";

export interface StreamEvent {
  event: string;
  data: unknown;
}

export type StreamState = "connecting" | "live" | "off";

export interface DeviceStreamOptions {
  baseUrl: string;
  readToken: () => Promise<string | undefined>;
  onEvent: (e: StreamEvent) => void;
  onState?: (s: StreamState) => void;
  fetch?: typeof fetch;
  sleep?: (ms: number) => Promise<void>;
  random?: () => number;
  /** No byte for this long (the server pings every 25 s) counts as a dead connection. Default 60 s. */
  silenceMs?: number;
  maxBackoffMs?: number;
}

/** Splits a text buffer into complete SSE messages; the rest stays for the next chunk. Pure. */
export function parseSse(buffer: string): {
  events: Array<{ event: string; data: string; retry?: number }>;
  rest: string;
} {
  const events: Array<{ event: string; data: string; retry?: number }> = [];
  const text = buffer.replace(/\r\n?/g, "\n");
  const blocks = text.split("\n\n");
  const rest = blocks.pop() ?? "";
  for (const block of blocks) {
    let event = "message";
    const data: string[] = [];
    let retry: number | undefined;
    for (const line of block.split("\n")) {
      if (line === "" || line.startsWith(":")) continue;
      const i = line.indexOf(":");
      const field = i < 0 ? line : line.slice(0, i);
      const value = i < 0 ? "" : line.slice(i + 1).replace(/^ /, "");
      if (field === "event") event = value;
      else if (field === "data") data.push(value);
      else if (field === "retry" && /^\d+$/.test(value)) retry = Number(value);
    }
    if (data.length > 0 || retry !== undefined)
      events.push({ event, data: data.join("\n"), ...(retry !== undefined ? { retry } : {}) });
  }
  return { events, rest };
}

export class DeviceStream {
  private stopped = true;
  private abort: AbortController | null = null;
  private failures = 0;
  private retryMs: number | null = null;
  private state: StreamState = "off";

  constructor(private readonly o: DeviceStreamOptions) {}

  start(): void {
    if (!this.stopped) return;
    this.stopped = false;
    void this.loop();
  }

  stop(): void {
    this.stopped = true;
    this.abort?.abort();
    this.setState("off");
  }

  /** The browser came back online: try at once instead of waiting out the backoff. */
  nudge(): void {
    this.failures = 0;
    this.abort?.abort();
  }

  private setState(s: StreamState): void {
    if (s === this.state) return;
    this.state = s;
    this.o.onState?.(s);
  }

  private async loop(): Promise<void> {
    const sleep = this.o.sleep ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
    while (!this.stopped) {
      this.setState("connecting");
      const result = await this.once().catch(() => "error" as const);
      if (this.stopped) break;
      if (result === "auth") {
        this.stop();
        break;
      }
      if (result === "bye") this.failures = 0;
      else this.failures++;
      this.setState("connecting");
      const wait =
        this.retryMs ?? backoffMs(Math.max(this.failures, 1), this.o.maxBackoffMs ?? 60_000, this.o.random);
      this.retryMs = null;
      await sleep(wait);
    }
  }

  /** One connection, until it ends. */
  private async once(): Promise<"bye" | "error" | "auth"> {
    const token = await this.o.readToken();
    if (!token) return "auth";
    const abort = new AbortController();
    this.abort = abort;
    const send = this.o.fetch ?? ((req: Request) => globalThis.fetch(req));
    const silence = this.o.silenceMs ?? 60_000;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const arm = () => {
      clearTimeout(timer);
      timer = setTimeout(() => abort.abort(), silence);
    };
    try {
      arm();
      const res = await send(
        new Request(`${this.o.baseUrl}/stream`, {
          headers: { Authorization: `Bearer ${token}`, Accept: "text/event-stream" },
          signal: abort.signal,
        }),
      );
      if (res.status === 401 || res.status === 403) return "auth";
      if (!res.ok || !res.body) return "error";
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";
      for (;;) {
        const { value, done } = await reader.read();
        if (done) return "error";
        arm();
        buffer += decoder.decode(value, { stream: true });
        const { events, rest } = parseSse(buffer);
        buffer = rest;
        for (const e of events) {
          if (e.retry !== undefined) this.retryMs = e.retry;
          if (e.data === "" && e.event === "message") continue;
          let data: unknown = null;
          try {
            data = e.data === "" ? null : JSON.parse(e.data);
          } catch {
            data = null;
          }
          if (e.event === "ready") {
            this.failures = 0;
            this.setState("live");
          }
          this.o.onEvent({ event: e.event, data });
          if (e.event === "bye") {
            abort.abort();
            return "bye";
          }
        }
      }
    } catch {
      return "error";
    } finally {
      clearTimeout(timer);
      if (this.abort === abort) this.abort = null;
    }
  }
}
