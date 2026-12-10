import { describe, expect, test } from "bun:test";
import { type ChannelLike, type LockManagerLike, TabLease } from "./tab-lock";

/** A LockManager with the parts of the spec this code leans on: queue, `signal`, `steal` (the old holder gets AbortError). */
class FakeLocks implements LockManagerLike {
  private holder: { lost: (e: Error) => void } | null = null;
  private queue: Array<() => void> = [];

  request(
    name: string,
    options: { steal?: boolean; signal?: AbortSignal },
    callback: (lock: unknown) => Promise<unknown> | unknown,
  ): Promise<unknown> {
    return new Promise((resolve, reject) => {
      const grant = () => {
        const mine = { lost: (e: Error) => reject(e) };
        this.holder = mine;
        Promise.resolve(callback({ name })).then((v) => {
          if (this.holder === mine) {
            this.holder = null;
            this.queue.shift()?.();
          }
          resolve(v);
        }, reject);
      };
      if (options.steal) {
        const old = this.holder;
        this.holder = null;
        old?.lost(new DOMException("stolen", "AbortError"));
        grant();
      } else if (!this.holder) {
        grant();
      } else {
        const turn = () => grant();
        this.queue.push(turn);
        options.signal?.addEventListener("abort", () => {
          const i = this.queue.indexOf(turn);
          if (i >= 0) {
            this.queue.splice(i, 1);
            reject(new DOMException("aborted", "AbortError"));
          }
        });
      }
    });
  }
}

/** Channels on one name reach each other, but not themselves (as in a browser). */
class Bus {
  private readonly all = new Set<FakeChannel>();
  open(): ChannelLike {
    const c = new FakeChannel(this);
    this.all.add(c);
    return c;
  }
  send(from: FakeChannel, data: unknown) {
    for (const c of this.all) if (c !== from) queueMicrotask(() => c.onmessage?.({ data }));
  }
  drop(c: FakeChannel) {
    this.all.delete(c);
  }
}
class FakeChannel implements ChannelLike {
  onmessage: ((e: { data: unknown }) => void) | null = null;
  constructor(private readonly bus: Bus) {}
  postMessage(m: unknown) {
    this.bus.send(this, m);
  }
  close() {
    this.bus.drop(this);
  }
}

const SHORT = { graceMs: 30, askMs: 30 };

describe("TabLease with Web Locks", () => {
  test("the first tab is active, the second one is told another tab has it", async () => {
    const locks = new FakeLocks();
    const a = new TabLease({ locks, channel: null, ...SHORT });
    const b = new TabLease({ locks, channel: null, ...SHORT });
    expect(await a.start()).toBe("active");
    expect(await b.start()).toBe("other");
  });

  test("a tab that closes lets the next one in; a reload gets its own lock back", async () => {
    const locks = new FakeLocks();
    const a = new TabLease({ locks, channel: null, ...SHORT });
    await a.start();
    const reloaded = new TabLease({ locks, channel: null, graceMs: 200 });
    const next = reloaded.start(); // the old page has not let go yet
    setTimeout(() => a.stop(), 20);
    expect(await next).toBe("active");
  });

  test("taking over: the old tab is told it lost, the new one is active", async () => {
    const locks = new FakeLocks();
    const a = new TabLease({ locks, channel: null, ...SHORT });
    const b = new TabLease({ locks, channel: null, ...SHORT });
    await a.start();
    await b.start();
    const seenByA: string[] = [];
    a.subscribe((s) => seenByA.push(s));
    await b.take();
    expect(b.state).toBe("active");
    await Promise.resolve();
    expect(a.state).toBe("other");
    expect(seenByA).toEqual(["other"]);
  });

  test("taking back works both ways, and a tab told it lost can ask again", async () => {
    const locks = new FakeLocks();
    const a = new TabLease({ locks, channel: null, ...SHORT });
    const b = new TabLease({ locks, channel: null, ...SHORT });
    await a.start();
    await b.start();
    await b.take();
    await a.take();
    await Promise.resolve();
    expect(a.state).toBe("active");
    expect(b.state).toBe("other");
  });

  test("stop() while waiting does not leave a lock held", async () => {
    const locks = new FakeLocks();
    const a = new TabLease({ locks, channel: null, ...SHORT });
    await a.start();
    const b = new TabLease({ locks, channel: null, graceMs: 200 });
    const waiting = b.start();
    b.stop();
    a.stop();
    await waiting;
    const c = new TabLease({ locks, channel: null, ...SHORT });
    expect(await c.start()).toBe("active");
  });
});

describe("TabLease with BroadcastChannel (no Web Locks)", () => {
  const make = (bus: Bus, id: string) =>
    new TabLease({ locks: null, channel: () => bus.open(), id, ...SHORT });

  test("the first tab is active, the second hears it is held", async () => {
    const bus = new Bus();
    const a = make(bus, "a");
    const b = make(bus, "b");
    expect(await a.start()).toBe("active");
    expect(await b.start()).toBe("other");
  });

  test("take: the other tab is told and goes to `other`", async () => {
    const bus = new Bus();
    const a = make(bus, "a");
    const b = make(bus, "b");
    await a.start();
    await b.start();
    await b.take();
    await Promise.resolve();
    await Promise.resolve();
    expect(b.state).toBe("active");
    expect(a.state).toBe("other");
  });

  test("a tab that vanished answers nothing, so the next one is active", async () => {
    const bus = new Bus();
    const a = make(bus, "a");
    await a.start();
    a.stop();
    expect(await make(bus, "b").start()).toBe("active");
  });

  test("two tabs opening at once: exactly one stays active", async () => {
    const bus = new Bus();
    const a = make(bus, "a");
    const b = make(bus, "b");
    const [ra, rb] = await Promise.all([a.start(), b.start()]);
    expect([ra, rb].sort()).toEqual(["active", "other"]);
  });

  test("without Web Locks and without a channel there is nothing to wait for", async () => {
    expect(await new TabLease({ locks: null, channel: null }).start()).toBe("active");
  });
});
