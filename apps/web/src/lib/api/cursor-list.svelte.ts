import type { ApiProblem } from "../catalog/errors.js";
import type { Result } from "./result.js";

export type PageFetch<T> = (
  cursor: string | null,
) => Promise<Result<{ items: T[]; next_cursor?: string | null }>>;

/**
 * A list read page by page with `next_cursor`. A slow answer to an older filter never replaces the answer to a
 * newer one, and "load more" keeps using the filter of the first page.
 */
export class CursorList<T> {
  items = $state<T[]>([]);
  next = $state<string | null>(null);
  loading = $state(false);
  loaded = $state(false);
  error = $state<string | null>(null);
  /** Set when the last read failed: the status tells a screen to hide itself on 403. */
  problem = $state<ApiProblem | null>(null);

  #run = 0;
  #fetch: PageFetch<T> | null = null;

  constructor(private readonly text: (problem: ApiProblem) => string) {}

  async refresh(fetch: PageFetch<T>): Promise<void> {
    this.#fetch = fetch;
    const run = ++this.#run;
    this.loading = true;
    this.error = null;
    this.problem = null;
    const result = await fetch(null);
    if (run !== this.#run) return;
    this.loading = false;
    this.loaded = true;
    if (!result.ok) {
      this.items = [];
      this.next = null;
      this.problem = result.problem;
      this.error = this.text(result.problem);
      return;
    }
    this.items = result.data.items;
    this.next = result.data.next_cursor ?? null;
  }

  async more(): Promise<void> {
    const fetch = this.#fetch;
    if (!fetch || this.next === null || this.loading) return;
    const run = ++this.#run;
    this.loading = true;
    const result = await fetch(this.next);
    if (run !== this.#run) return;
    this.loading = false;
    if (!result.ok) {
      this.problem = result.problem;
      this.error = this.text(result.problem);
      return;
    }
    this.items = [...this.items, ...result.data.items];
    this.next = result.data.next_cursor ?? null;
  }

  /** Forget the list (another filter that cannot be sent): late answers are dropped. */
  clear(error: string | null = null): void {
    this.#run += 1;
    this.#fetch = null;
    this.items = [];
    this.next = null;
    this.loading = false;
    this.loaded = true;
    this.error = error;
    this.problem = null;
  }
}
