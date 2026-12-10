import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { type ApiProblem, problemText } from "../catalog/errors.js";
import type { DevicesApi } from "../devices/api.js";
import type { HomeApi, SalesSummary } from "./api.js";
import { dayIn, daysBefore } from "./summary.js";

type Device = Schemas["Device"];

const m = messages.home;

function salesProblem(problem: ApiProblem): string {
  return problem.status === 403 ? m.salesForbidden : problemText(problem);
}

/**
 * What the "Hari ini" home reads: today's and yesterday's sales summary in the business zone, the tablets,
 * and whether the first steps are done. Each read fails on its own; a panel that cannot load says so and
 * the others still show.
 */
export class HomeStore {
  day = $state("");
  today = $state<SalesSummary | null>(null);
  yesterday = $state<SalesSummary | null>(null);
  salesError = $state<string | null>(null);
  salesLoading = $state(true);

  devices = $state<Device[] | null>(null);
  devicesError = $state<string | null>(null);

  hasProducts = $state<boolean | null>(null);
  staffCount = $state<number | null>(null);

  updatedAt = $state<Date | null>(null);

  #latest = 0;

  constructor(
    private readonly api: HomeApi,
    private readonly devicesApi: DevicesApi,
    private readonly timezone: () => string,
  ) {}

  async load(opts: { setup: boolean }): Promise<void> {
    const mine = ++this.#latest;
    const day = dayIn(this.timezone());
    this.day = day;
    const [today, yesterday, devices, products, staff] = await Promise.all([
      this.api.salesSummary(day, day),
      this.api.salesSummary(daysBefore(day, 1), daysBefore(day, 1)),
      this.devicesApi.list(),
      opts.setup ? this.api.hasProducts() : Promise.resolve(null),
      opts.setup ? this.api.staffCount() : Promise.resolve(null),
    ]);
    if (mine !== this.#latest) return;
    this.salesLoading = false;
    if (today.ok) {
      this.today = today.data;
      this.salesError = null;
    } else {
      this.salesError = salesProblem(today.problem);
    }
    this.yesterday = yesterday.ok ? yesterday.data : null;
    if (devices.ok) {
      this.devices = devices.data.items ?? [];
      this.devicesError = null;
    } else {
      this.devices = null;
      // A role without device.manage has no tablet panel at all; any other failure is said.
      this.devicesError = devices.problem.status === 403 ? null : m.devices.error;
    }
    if (products?.ok) this.hasProducts = products.data;
    if (staff?.ok) this.staffCount = staff.data;
    this.updatedAt = new Date();
  }
}
