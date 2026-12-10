import type { ModuleRegistry } from "@pos/ui/modules";
import type { BusinessModule, PlatformApi } from "./api.js";
import { moduleProblemText } from "./errors.js";
import { activeKeys } from "./summary.js";

/**
 * Which modules the signed-in business has, and the one place that tells the slot registry which are on.
 * The admin layout loads it for the chosen business; the Modul screen switches modules through it, so the home
 * page cards follow a switch without a reload.
 */
export class ModulesStore {
  items = $state<BusinessModule[]>([]);
  loaded = $state(false);
  loading = $state(false);
  error = $state<string | null>(null);
  /** The key being switched, so its button waits while the others stay usable. */
  working = $state<string | null>(null);

  // Counts the loads; a business switch makes an older answer stale and it must not fill the screen.
  #latest = 0;

  constructor(
    private readonly registry: ModuleRegistry,
    private readonly api: () => PlatformApi,
  ) {}

  /** The modules of the business now chosen. A failure leaves every slot empty: no card is better than a wrong one. */
  async load(): Promise<void> {
    const mine = ++this.#latest;
    this.loading = true;
    const result = await this.api().modules();
    if (mine !== this.#latest) return;
    this.loading = false;
    if (!result.ok) {
      this.items = [];
      this.loaded = false;
      this.error = moduleProblemText(result.problem);
      this.registry.setActive([]);
      return;
    }
    this.error = null;
    this.items = result.data.items;
    this.loaded = true;
    this.registry.setActive(activeKeys(this.items));
  }

  /** Forget everything, for example when the person signs out or another business is chosen. */
  reset(): void {
    this.#latest += 1;
    this.working = null;
    this.items = [];
    this.loaded = false;
    this.loading = false;
    this.error = null;
    this.registry.setActive([]);
  }

  /** Returns the refusal text, or null when the module is now in the asked state. */
  async set(key: string, on: boolean): Promise<string | null> {
    if (this.working !== null) return null;
    // Same guard as load(): a business switch in flight must not write its answer into another business.
    const mine = this.#latest;
    this.working = key;
    const result = await this.api().setModule(key, on);
    if (mine !== this.#latest) return null;
    this.working = null;
    if (!result.ok) return moduleProblemText(result.problem);
    this.items = this.items.map((item) => (item.key === key ? result.data : item));
    this.registry.setActive(activeKeys(this.items));
    return null;
  }
}
