// Calls of the wizard on the typed client: the saved progress (`/onboarding`) and a read of the business as it is now
// (settings, payment methods, categories, modules). Applying the plan is the executor's job (apply/executor.ts).
import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, guardEmpty, problemOf, type Result } from "../../api/result.js";
import { session } from "../../api/session.svelte.js";
import { CatalogApi } from "../../catalog/api.js";
import type { ApiProblem } from "../../catalog/errors.js";
import { PaymentMethodsApi } from "../../payment-methods/api.js";
import { SettingsApi } from "../../settings/api.js";
import type {
  CurrentState,
  PaymentMethodState,
  Preset,
  ServiceOrderType,
  SetupModule,
} from "./types-plan.js";

export type Progress = Schemas["OnboardingState"];
export type ProgressStatus = Progress["status"];
export type EventName = Schemas["OnboardingEvent"]["name"];

export interface SaveBody {
  version: number;
  answers: Record<string, unknown>;
  status: "in_progress" | "dismissed";
  step?: string;
  subtype?: string;
}

export type SaveResult =
  | { ok: true; data: Progress }
  | { ok: false; conflict: Progress }
  | { ok: false; problem: ApiProblem };

export interface Counts {
  items_ok: number;
  items_failed: number;
  modules_enabled: number;
  /** Size of the applied plan; the server clamps the counts to it. */
  items_total?: number;
}

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null;

export class SetupApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  get(): Promise<Result<Progress>> {
    return guard(() => this.client.GET("/onboarding", { params: { header: this.#header() } }));
  }

  /** 409 `version_conflict` comes back as `conflict`: the newest state, which the caller takes. */
  async save(body: SaveBody): Promise<SaveResult> {
    try {
      const answer = await this.client.PUT("/onboarding", { params: { header: this.#header() }, body });
      if (answer.data !== undefined) return { ok: true, data: answer.data };
      const problem = problemOf(answer);
      const current = isRecord(answer.error) ? (answer.error as Record<string, unknown>).current : undefined;
      if (problem.status === 409 && problem.code === "version_conflict" && isRecord(current)) {
        return { ok: false, conflict: current as unknown as Progress };
      }
      return { ok: false, problem };
    } catch {
      return { ok: false, problem: { status: 0, code: "network" } };
    }
  }

  complete(counts?: Counts): Promise<Result<Progress>> {
    return guard(() =>
      this.client.POST("/onboarding/complete", { params: { header: this.#header() }, body: counts }),
    );
  }

  /** Analytics: best effort. A failure is dropped; nothing here may stop the owner. */
  async event(name: EventName, data?: Record<string, string | number | boolean>): Promise<void> {
    await guardEmpty(() =>
      this.client.POST("/onboarding/events", { params: { header: this.#header() }, body: { name, data } }),
    );
  }

  /** The modules with the prerequisites the server lists (`depends_on`). */
  async modules(): Promise<Result<SetupModule[]>> {
    const r = await guard(() => this.client.GET("/modules", { params: { header: this.#header() } }));
    if (!r.ok) return r;
    const items = Array.isArray(r.data?.items) ? r.data.items : [];
    return {
      ok: true,
      etag: r.etag,
      data: items.map((m) => ({
        key: m.key,
        name: m.name,
        depends_on: m.depends_on ?? [],
        active: m.status !== "disabled",
      })),
    };
  }
}

/** The business as it is now: re-runs start from this, never from old answers (spec "Menjalankan ulang aman"). */
export async function loadCurrent(
  client: ApiClient,
  business: () => string | null,
): Promise<Result<CurrentState>> {
  const [settings, methods, categories, modules] = await Promise.all([
    new SettingsApi(client, business).get(),
    new PaymentMethodsApi(client, business).list(),
    new CatalogApi(client, business).listCategories(),
    new SetupApi(client, business).modules(),
  ]);
  if (!settings.ok) return settings;
  if (!methods.ok) return methods;
  if (!categories.ok) return categories;
  if (!modules.ok) return modules;
  const s = settings.data;
  const paymentMethods: PaymentMethodState[] = methods.data.map((m) => ({
    code: m.code,
    name: m.name,
    kind: m.kind,
    active: m.enabled,
  }));
  return {
    ok: true,
    etag: null,
    data: {
      preset: s.preset as Preset,
      orderTypesEnabled: s.order_types_enabled,
      serviceOrderTypes: s.service_order_types as ServiceOrderType[],
      taxRateBp: s.tax_rate_bp,
      serviceChargeBp: s.service_charge_bp,
      taxName: s.tax_name,
      taxInclusive: s.tax_inclusive,
      paymentMethods,
      categories: (categories.data.items ?? []).filter((c) => !c.archived).map((c) => c.name),
      modules: modules.data,
      businessName: session.business?.name,
    },
  };
}
