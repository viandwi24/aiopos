// CORE-05: the screen locks itself after 10 minutes with no touch. This class only counts; what "lock" does is
// the engine's business (it refuses while a payment is open, then we simply look again later). A touch only
// stores the time (cheap enough for every pointer move); one timer checks how long it has been quiet.

export const IDLE_MS = 10 * 60_000;

export interface IdleLockOptions {
  /** Lock now. Return false when it could not (a payment is open); the count starts over. */
  onIdle: () => boolean | Promise<boolean>;
  idleMs?: number;
  now?: () => number;
  setTimer?: (fn: () => void, ms: number) => unknown;
  clearTimer?: (id: unknown) => void;
}

export class IdleLock {
  private readonly idleMs: number;
  private readonly now: () => number;
  private readonly setTimer: (fn: () => void, ms: number) => unknown;
  private readonly clearTimer: (id: unknown) => void;
  private last = 0;
  private timer: unknown = null;
  private running = false;

  constructor(private readonly o: IdleLockOptions) {
    this.idleMs = o.idleMs ?? IDLE_MS;
    this.now = o.now ?? Date.now;
    this.setTimer = o.setTimer ?? ((fn, ms) => setTimeout(fn, ms));
    this.clearTimer = o.clearTimer ?? ((id) => clearTimeout(id as ReturnType<typeof setTimeout>));
  }

  /** Start counting from now. */
  start(): void {
    this.running = true;
    this.last = this.now();
    this.arm(this.idleMs);
  }

  stop(): void {
    this.running = false;
    if (this.timer !== null) this.clearTimer(this.timer);
    this.timer = null;
  }

  /** Any touch, key or scan. */
  touch(): void {
    this.last = this.now();
  }

  private arm(ms: number): void {
    if (this.timer !== null) this.clearTimer(this.timer);
    this.timer = this.setTimer(() => void this.check(), Math.max(ms, 1));
  }

  private async check(): Promise<void> {
    this.timer = null;
    if (!this.running) return;
    const quiet = this.now() - this.last;
    if (quiet < this.idleMs) return this.arm(this.idleMs - quiet);
    let locked = false;
    try {
      locked = await this.o.onIdle();
    } catch {
      // A failed lock is tried again after another quiet period.
    }
    if (!this.running) return;
    if (locked) return this.stop(); // the PIN screen is up; the wrapper starts us again after sign-in
    this.last = this.now();
    this.arm(this.idleMs);
  }
}
