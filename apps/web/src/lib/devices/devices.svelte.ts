import type { Device, DevicesApi, Outlet } from "./api.js";
import { deviceProblemText } from "./errors.js";

/** What the devices screen shows: the outlets of the account and the tablets paired to them. */
export class DevicesStore {
  outlets = $state<Outlet[]>([]);
  devices = $state<Device[]>([]);
  /** "" means every outlet. */
  outletId = $state("");
  /** Days without a sync after which the server calls a tablet idle (the server's own setting). */
  idleAfterDays = $state(3);
  loaded = $state(false);
  loading = $state(false);
  error = $state<string | null>(null);

  // Counts the list requests; only the last one may fill the screen (a slow earlier answer is for another filter).
  #latest = 0;

  constructor(private readonly api: DevicesApi) {}

  outletName(id: string): string {
    const outlet = this.outlets.find((o) => o.id === id);
    return outlet ? outlet.name : "";
  }

  /** Outlets first (the screen cannot make a code without one), then the list. */
  async load(): Promise<void> {
    this.loading = true;
    this.error = null;
    const outlets = await this.api.outlets();
    if (!outlets.ok) {
      this.error = deviceProblemText(outlets.problem);
      this.loading = false;
      return;
    }
    this.outlets = outlets.data.items;
    await this.#fetch();
    this.loading = false;
  }

  /** Reload the list without the loading flash; used after a change and while a code is on screen. */
  async refresh(): Promise<void> {
    await this.#fetch();
  }

  async #fetch(): Promise<void> {
    const mine = ++this.#latest;
    const list = await this.api.list(this.outletId || undefined);
    if (mine !== this.#latest) return;
    if (!list.ok) {
      this.error = deviceProblemText(list.problem);
      return;
    }
    this.error = null;
    this.devices = list.data.items;
    this.idleAfterDays = list.data.idle_after_days;
    this.loaded = true;
  }
}
