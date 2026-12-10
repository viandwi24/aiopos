// Answers, current state and the plan (list of items) of the quick-setup wizard (CORE-37, ONB-2).
// Pure data: no Svelte, no network. The executor (ONB-5) consumes `PlanItem`; the wizard state (ONB-3) owns `SetupAnswers`.
import type { BusinessSubtype, SellingWay, TeamSize } from "./types.js";

export type Preset = "fnb" | "retail" | "service" | "other";
export type ServiceOrderType = "dine_in" | "takeaway" | "delivery";
export type InlineValue = number | string | boolean | string[];

/** A module as the server lists it (`GET /v1/modules`), reduced to what the wizard needs. */
export interface SetupModule {
  key: string;
  name: string;
  /** One line from the server, for modules without a `ModuleSetup` entry. */
  description?: string;
  /** `depends_on` of the server; merged with `ModuleSetup.dependsOn`. */
  depends_on?: string[];
  /** Switched on for this business now. */
  active: boolean;
}

export interface PaymentMethodState {
  code: string;
  name: string;
  kind: "cash" | "qris" | "manual" | "receivable";
  active: boolean;
}

/** The real state of the business when the plan is built; re-runs derive from this, never from old answers. */
export interface CurrentState {
  preset: Preset;
  orderTypesEnabled: boolean;
  serviceOrderTypes: ServiceOrderType[];
  taxRateBp: number;
  serviceChargeBp: number;
  taxName: string;
  taxInclusive: boolean;
  paymentMethods: PaymentMethodState[];
  /** Names of the categories that exist (any case). */
  categories: string[];
  modules: SetupModule[];
  /** Name of the business; the store address of the storefront card starts from it. */
  businessName?: string;
}

export type StepKey = "type" | "scale" | "selling" | "payments" | "staff" | "modules" | "summary";

export interface TaxAnswer {
  /** "no" is the default; "later" = "Atur nanti" (nothing is written). */
  mode: "no" | "yes" | "later";
  /** Text typed by the owner. Never pre-filled with a rate of our own. */
  name: string;
  taxPercent: string;
  servicePercent: string;
  /** null = leave as it is. */
  inclusive: boolean | null;
}

export interface ModuleAnswer {
  answer: "yes" | "later";
  inputs: Record<string, InlineValue>;
}

export interface SetupAnswers {
  subtype: BusinessSubtype | null;
  /** Owner confirmed that the derived preset replaces the current one. */
  confirmPresetChange: boolean;
  team: TeamSize | null;
  multiOutlet: boolean;
  /** null = step not answered. */
  selling: SellingWay[] | null;
  /** Wanted `active` per payment method code; null = not answered. Cash and QRIS are never switched off here. */
  payments: Record<string, boolean> | null;
  tax: TaxAnswer;
  /** Cashiers already created in step 5 (never holds a PIN). */
  staff: { mode: "solo" | "team" | null; created: { id: string; name: string }[] };
  /** Only modules the owner answered; absent = not answered. */
  modules: Record<string, ModuleAnswer>;
  /** Starter categories as edited in the summary; null = use `starterCategories(subtype)`. */
  categories: { name: string; enabled: boolean }[] | null;
  /** Steps skipped with "Lewati langkah ini". */
  skipped: StepKey[];
}

export type PlanGroup = "cashier" | "payments" | "modules" | "starter" | "staff";

interface Base {
  /** Stable id inside a plan (e.g. "module:fnb.tables"); the executor derives its idempotency key from it. */
  id: string;
  group: PlanGroup;
}

/** The discriminated union the executor (ONB-5) consumes, in execution order. */
export type PlanItem =
  | (Base & { kind: "preset"; preset: Preset }) // PUT /v1/settings/preset
  | (Base & {
      kind: "cashier_setting"; // PATCH /v1/settings, only these columns
      patch: { order_types_enabled?: boolean; service_order_types?: ServiceOrderType[] };
    })
  | (Base & { kind: "payment_method"; code: string; active: boolean }) // PATCH /v1/payment-methods/{code}
  | (Base & {
      kind: "tax_fee"; // PATCH /v1/settings; every value was typed by the owner
      patch: { tax_rate_bp?: number; service_charge_bp?: number; tax_name?: string; tax_inclusive?: boolean };
    })
  | (Base & { kind: "module_enable"; moduleKey: string; pulledBy: string[]; needs?: string[] }) // POST /v1/modules/{key}/enable
  | (Base & { kind: "module_input"; moduleKey: string; op: string; values: Record<string, InlineValue> })
  | (Base & { kind: "category"; name: string }) // POST /v1/categories
  | (Base & { kind: "staff"; staffId: string; name: string; alreadyCreated: true }); // info only, made in step 5

export type PlanItemKind = PlanItem["kind"];

export interface SetupPlan {
  items: PlanItem[];
  /** Modules that will be switched on (including prerequisites), in order. */
  modulesToEnable: string[];
}
