import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { PitiApi } from "./api.js";

/**
 * How many Piti refunds to customers need the owner (`needs_attention`): the badge on "Pembayaran digital" and the line
 * on the admin home. The layout loads it for the owner only; a failed read leaves the count at zero (the badge is a hint,
 * the list on the page is the truth).
 */
export class RefundAttention {
  count = $state(0);
  #latest = 0;

  constructor(private readonly api: () => PitiApi) {}

  reset(): void {
    this.#latest++;
    this.count = 0;
  }

  async load(): Promise<void> {
    const mine = ++this.#latest;
    const r = await this.api().refunds("needs_attention");
    if (mine !== this.#latest) return;
    this.count = r.ok ? (r.data.needs_attention ?? 0) : 0;
  }

  /** The list page knows the number first-hand. */
  set(n: number): void {
    this.#latest++;
    this.count = n;
  }
}

export const refundAttention = new RefundAttention(
  () => new PitiApi(makeApiClient(), () => session.businessId),
);
