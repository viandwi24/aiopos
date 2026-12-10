import type { ApiClient } from "@pos/contracts";
import { AuthApi, type BusinessSummary } from "../auth/api.js";
import { DevicesApi, type Outlet } from "../devices/api.js";

/**
 * What the frame knows about the chosen business beyond the session: its type, plan, preset and time zone
 * (`GET /businesses`) and the outlets this account may work at (`GET /outlets`, already narrowed to the
 * account's outlet scope by the server). Read once per business; a failed read leaves the frame with less
 * detail, never with another business's data.
 */
export class BusinessStore {
  details = $state<BusinessSummary[]>([]);
  outlets = $state<Outlet[]>([]);
  /** False until the outlet read came back; a role without `device.manage` never gets them. */
  outletsKnown = $state(false);
  /** True once the first read for this business came back, ok or not. */
  ready = $state(false);

  #latest = 0;

  constructor(
    private readonly client: () => ApiClient,
    private readonly businessId: () => string | null,
  ) {}

  detail(id: string | null): BusinessSummary | null {
    return this.details.find((b) => b.id === id) ?? null;
  }

  get current(): BusinessSummary | null {
    return this.detail(this.businessId());
  }

  /** Business-local zone for day boundaries; the server's default when not known yet. */
  get timezone(): string {
    return this.current?.timezone ?? "Asia/Jakarta";
  }

  async load(): Promise<void> {
    const mine = ++this.#latest;
    const client = this.client();
    const [list, outlets] = await Promise.all([
      new AuthApi(client).businesses(),
      this.businessId() === null ? Promise.resolve(null) : new DevicesApi(client, this.businessId).outlets(),
    ]);
    if (mine !== this.#latest) return;
    if (list.ok) this.details = list.data;
    this.ready = true;
    if (outlets?.ok) {
      this.outlets = outlets.data.items;
      this.outletsKnown = true;
    } else {
      this.outlets = [];
      this.outletsKnown = false;
    }
  }

  /** After a preset change or a new outlet, the frame reads again. */
  patch(id: string, change: Partial<BusinessSummary>): void {
    this.details = this.details.map((b) => (b.id === id ? { ...b, ...change } : b));
  }

  reset(): void {
    this.#latest += 1;
    this.outlets = [];
    this.outletsKnown = false;
    this.ready = false;
  }
}
