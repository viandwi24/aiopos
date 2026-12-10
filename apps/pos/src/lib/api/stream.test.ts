import { describe, expect, test } from "bun:test";
import { DeviceStream, parseSse, type StreamEvent, type StreamState } from "./stream";

describe("parseSse", () => {
  test("complete messages out, the unfinished rest kept", () => {
    const { events, rest } = parseSse(
      'event: ready\ndata: {"server_time":"t"}\n\n: ping\n\nevent: change\ndata: {"entity":"open_order"}\n\nevent: by',
    );
    expect(events).toEqual([
      { event: "ready", data: '{"server_time":"t"}' },
      { event: "change", data: '{"entity":"open_order"}' },
    ]);
    expect(rest).toBe("event: by");
  });

  test("retry and CRLF", () => {
    expect(parseSse("retry: 3000\r\nevent: bye\r\ndata: {}\r\n\r\n").events).toEqual([
      { event: "bye", data: "{}", retry: 3000 },
    ]);
  });
});

function body(chunks: string[]): ReadableStream<Uint8Array> {
  const enc = new TextEncoder();
  return new ReadableStream({
    start(c) {
      for (const ch of chunks) c.enqueue(enc.encode(ch));
      c.close();
    },
  });
}

describe("DeviceStream", () => {
  test("sends the token, reports live, hands events on and reconnects after bye", async () => {
    const events: StreamEvent[] = [];
    const states: StreamState[] = [];
    let calls = 0;
    const auth: string[] = [];
    let stream: DeviceStream | null = null;
    const done = new Promise<void>((resolve) => {
      stream = new DeviceStream({
        baseUrl: "http://api/v1",
        readToken: async () => "tok",
        onEvent: (e) => events.push(e),
        onState: (s) => states.push(s),
        sleep: async () => {
          if (calls >= 2) {
            stream?.stop();
            resolve();
          }
        },
        fetch: (async (req: Request) => {
          calls++;
          auth.push(req.headers.get("Authorization") ?? "");
          return new Response(
            body([
              'event: ready\ndata: {"server_time":"t"}\n\n',
              'event: open_order.claim\ndata: {"order_id":"o1","device_id":null}\n\nevent: bye\ndata: {"reason":"reconnect"}\n\n',
            ]),
            { status: 200 },
          );
        }) as typeof fetch,
      });
      stream.start();
    });
    await done;
    expect(auth[0]).toBe("Bearer tok");
    expect(events.slice(0, 3).map((e) => e.event)).toEqual(["ready", "open_order.claim", "bye"]);
    expect(events[1].data).toEqual({ order_id: "o1", device_id: null });
    expect(states).toContain("live");
    expect(states.at(-1)).toBe("off");
  });

  test("a refused token stops for good", async () => {
    const states: StreamState[] = [];
    const s = new DeviceStream({
      baseUrl: "http://api/v1",
      readToken: async () => "tok",
      onEvent: () => {},
      onState: (st) => states.push(st),
      sleep: async () => {},
      fetch: (async () => new Response("", { status: 401 })) as unknown as typeof fetch,
    });
    s.start();
    await new Promise((r) => setTimeout(r, 10));
    expect(states.at(-1)).toBe("off");
  });
});
