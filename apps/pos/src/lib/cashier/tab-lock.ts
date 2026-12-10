// One active cashier tab per device (#132). A second tab would run its own print queue recovery and sync runner
// over the same local data, so a waiting receipt could print twice and a sale could be pushed twice.
//
// The tab that holds the lease runs the cashier. Another tab only shows "Aplikasi sudah terbuka di tab lain"
// and a button that takes the lease over. Where the Web Locks API exists (secure contexts) the browser keeps the
// lease and drops it by itself when the tab closes or crashes. Where it does not (plain http on the shop's
// network, old WebViews) a BroadcastChannel conversation does the same job, with a small window for a race.

export type LeaseState = "pending" | "active" | "other";

/** What this file uses of `navigator.locks`. */
export interface LockManagerLike {
  request(
    name: string,
    options: { steal?: boolean; signal?: AbortSignal },
    callback: (lock: unknown) => Promise<unknown> | unknown,
  ): Promise<unknown>;
}

/** What this file uses of a `BroadcastChannel`. */
export interface ChannelLike {
  postMessage(message: unknown): void;
  onmessage: ((event: { data: unknown }) => void) | null;
  close(): void;
}

export const LEASE_NAME = "pos-kasir-active";

export interface TabLeaseOptions {
  /** `undefined`: the browser's own, if it has one. `null`: none (use the channel). */
  locks?: LockManagerLike | null;
  /** `undefined`: the browser's own BroadcastChannel, if it has one. `null`: none. */
  channel?: ((name: string) => ChannelLike) | null;
  /** How long to wait for a lock that a page that is closing or reloading has not let go yet. */
  graceMs?: number;
  /** Channel only: how long a new tab waits for "held" before it takes the lease. */
  askMs?: number;
  id?: string;
}

type Message = { t: "hello" | "held" | "take"; id: string };

const isMessage = (v: unknown): v is Message =>
  typeof v === "object" &&
  v !== null &&
  typeof (v as Message).id === "string" &&
  ["hello", "held", "take"].includes((v as Message).t);

export class TabLease {
  private current: LeaseState = "pending";
  private readonly listeners = new Set<(s: LeaseState) => void>();
  private readonly locks: LockManagerLike | null;
  private readonly makeChannel: ((name: string) => ChannelLike) | null;
  private readonly graceMs: number;
  private readonly askMs: number;
  private readonly id: string;
  private release: (() => void) | null = null;
  private channel: ChannelLike | null = null;
  private stopped = false;

  constructor(o: TabLeaseOptions = {}) {
    this.locks =
      o.locks === undefined
        ? typeof navigator !== "undefined" && navigator.locks
          ? (navigator.locks as unknown as LockManagerLike)
          : null
        : o.locks;
    this.makeChannel =
      o.channel === undefined
        ? typeof BroadcastChannel !== "undefined"
          ? (name) => new BroadcastChannel(name) as unknown as ChannelLike
          : null
        : o.channel;
    this.graceMs = o.graceMs ?? 1200;
    this.askMs = o.askMs ?? 400;
    this.id = o.id ?? `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10)}`;
  }

  get state(): LeaseState {
    return this.current;
  }

  subscribe(fn: (s: LeaseState) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  /** Ask for the lease once; resolves with `active` or `other`. */
  async start(): Promise<LeaseState> {
    if (this.locks) {
      const wait = new AbortController();
      const timer = setTimeout(() => wait.abort(), this.graceMs);
      const got = await this.grab({ signal: wait.signal });
      clearTimeout(timer);
      this.set(got ? "active" : "other");
    } else if (this.makeChannel) {
      this.open();
      this.channel?.postMessage({ t: "hello", id: this.id } satisfies Message);
      await new Promise((resolve) => setTimeout(resolve, this.askMs));
      if (this.current === "pending") this.set("active"); // nobody answered
    } else {
      this.set("active"); // nothing to talk to: a single tab is all there can be
    }
    return this.current;
  }

  /** "Pakai di tab ini": the other tab loses the lease and stops. */
  async take(): Promise<void> {
    if (this.locks) {
      this.set((await this.grab({ steal: true })) ? "active" : "other");
    } else {
      this.open();
      this.channel?.postMessage({ t: "take", id: this.id } satisfies Message);
      this.set("active");
    }
  }

  /** The tab goes away (or the page is torn down): let go. */
  stop(): void {
    this.stopped = true;
    this.listeners.clear();
    this.release?.();
    this.release = null;
    this.channel?.close();
    this.channel = null;
  }

  private set(next: LeaseState): void {
    if (this.stopped || this.current === next) return;
    this.current = next;
    for (const fn of this.listeners) fn(next);
  }

  /** Request the lock and keep holding it. Resolves true once held, false when it never came. */
  private grab(options: { steal?: boolean; signal?: AbortSignal }): Promise<boolean> {
    const locks = this.locks;
    if (!locks) return Promise.resolve(false);
    return new Promise<boolean>((resolve) => {
      const held = locks.request(LEASE_NAME, options, () => {
        if (this.stopped) {
          resolve(false);
          return undefined; // the page went away while waiting: do not hold on
        }
        return new Promise<void>((release) => {
          this.release = release;
          resolve(true);
        });
      });
      // Taken over by `steal` in another tab (AbortError), or the wait ran out: not ours any more.
      held.then(
        () => undefined,
        () => {
          resolve(false);
          if (this.current === "active") this.set("other");
        },
      );
    });
  }

  private open(): void {
    if (this.channel || !this.makeChannel) return;
    this.channel = this.makeChannel(LEASE_NAME);
    this.channel.onmessage = (e) => {
      if (isMessage(e.data) && e.data.id !== this.id) this.hear(e.data);
    };
  }

  private hear(msg: Message): void {
    if (msg.t === "take") {
      this.set("other");
    } else if (msg.t === "held") {
      if (this.current === "pending") this.set("other");
    } else if (this.current === "active") {
      this.channel?.postMessage({ t: "held", id: this.id } satisfies Message);
    } else if (this.current === "pending") {
      // Two tabs opened at the same moment: the smaller id stays, the other one yields.
      if (msg.id < this.id) this.set("other");
      else this.channel?.postMessage({ t: "held", id: this.id } satisfies Message);
    }
  }
}
