import type { ApiProblem } from "../catalog/errors.js";
import type { BillingApi, BillingOverview } from "./api.js";
import { billingProblemText } from "./summary.js";

type Outcome = { ok: true } | { ok: false; problem: ApiProblem };

/**
 * The Langganan state of the chosen business: the screen and the trial banner share it. Only the owner may read it
 * (billing.manage), so for anyone else a refusal leaves the banner empty.
 */
export class BillingStore {
  overview = $state<BillingOverview | null>(null);
  loading = $state(false);
  error = $state<string | null>(null);
  /** What is being done now (a key such as "plan" or a module key), so its button waits. */
  working = $state<string | null>(null);

  #latest = 0;

  constructor(private readonly api: () => BillingApi) {}

  async load(): Promise<void> {
    const mine = ++this.#latest;
    this.loading = true;
    const result = await this.api().overview();
    if (mine !== this.#latest) return;
    this.loading = false;
    if (!result.ok) {
      this.overview = null;
      this.error = billingProblemText(result.problem);
      return;
    }
    this.error = null;
    this.overview = result.data;
  }

  reset(): void {
    this.#latest += 1;
    this.overview = null;
    this.loading = false;
    this.error = null;
    this.working = null;
  }

  /** Runs one change and reloads on success. Returns the refusal text, or null when it went through. */
  async run(key: string, call: (api: BillingApi) => Promise<Outcome>): Promise<string | null> {
    if (this.working !== null) return null;
    const mine = this.#latest;
    this.working = key;
    const result = await call(this.api());
    if (mine !== this.#latest) return null;
    this.working = null;
    if (!result.ok) return billingProblemText(result.problem);
    await this.load();
    return null;
  }
}
