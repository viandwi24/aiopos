import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Settings = Schemas["LoyaltySettings"];
export type SettingsInput = Schemas["LoyaltySettingsInput"];
export type Tier = Schemas["LoyaltyTier"];
export type TierInput = Schemas["LoyaltyTierInput"];
export type TierCreate = Schemas["LoyaltyTierCreate"];
export type Promo = Schemas["LoyaltyPromo"];
export type PromoInput = Schemas["LoyaltyPromoInput"];
export type Member = Schemas["LoyaltyMember"];
export type MemberDetail = Schemas["LoyaltyMemberDetail"];
export type LedgerEntry = Schemas["LoyaltyLedgerEntry"];
export type PointRule = Schemas["LoyaltyPointRule"];
export type PointRuleInput = Schemas["LoyaltyPointRuleInput"];
export type Reward = Schemas["LoyaltyReward"];
export type PointsImportResult = Schemas["LoyaltyPointsImportResult"];
export type PromosImportResult = Schemas["LoyaltyPromosImportResult"];

/** The most a points file may weigh (the API refuses more). */
export const MAX_IMPORT_BYTES = 2 * 1024 * 1024;

/** Calls of the module loyalty.promo. Ids are made by the caller (UUIDv7). */
export class LoyaltyApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  settings() {
    return guard(() => this.client.GET("/loyalty/settings", { params: { header: this.#header() } }));
  }

  saveSettings(body: SettingsInput) {
    return guard(() => this.client.PUT("/loyalty/settings", { params: { header: this.#header() }, body }));
  }

  tiers() {
    return guard(() => this.client.GET("/loyalty/tiers", { params: { header: this.#header() } }));
  }

  createTier(body: TierCreate) {
    return guard(() => this.client.POST("/loyalty/tiers", { params: { header: this.#header() }, body }));
  }

  updateTier(id: string, body: Omit<TierInput, "archived"> & { archived?: boolean }) {
    return guard(() =>
      this.client.PATCH("/loyalty/tiers/{tier_id}", {
        params: { header: this.#header(), path: { tier_id: id } },
        body: { ...body, archived: body.archived ?? false },
      }),
    );
  }

  promos() {
    return guard(() => this.client.GET("/loyalty/promos", { params: { header: this.#header() } }));
  }

  createPromo(id: string, body: Omit<PromoInput, "archived">) {
    return guard(() =>
      this.client.POST("/loyalty/promos", {
        params: { header: this.#header() },
        body: { id, ...body, archived: false },
      }),
    );
  }

  updatePromo(id: string, body: Omit<PromoInput, "archived"> & { archived?: boolean }) {
    return guard(() =>
      this.client.PATCH("/loyalty/promos/{promo_id}", {
        params: { header: this.#header(), path: { promo_id: id } },
        body: { ...body, archived: body.archived ?? false },
      }),
    );
  }

  members(q: string) {
    return guard(() =>
      this.client.GET("/loyalty/members", {
        params: { header: this.#header(), query: { ...(q.trim() ? { q: q.trim() } : {}), limit: 100 } },
      }),
    );
  }

  member(id: string, before?: string) {
    return guard(() =>
      this.client.GET("/loyalty/members/{customer_id}", {
        params: {
          header: this.#header(),
          path: { customer_id: id },
          query: { ...(before ? { before } : {}), limit: 30 },
        },
      }),
    );
  }

  adjust(id: string, body: { id: string; points: number; note: string }) {
    return guard(() =>
      this.client.POST("/loyalty/members/{customer_id}/adjust", {
        params: { header: this.#header(), path: { customer_id: id } },
        body,
      }),
    );
  }

  // Advanced loyalty (PAR-12).
  pointRules() {
    return guard(() => this.client.GET("/loyalty/point-rules", { params: { header: this.#header() } }));
  }

  createPointRule(body: Schemas["LoyaltyPointRuleCreate"]) {
    return guard(() =>
      this.client.POST("/loyalty/point-rules", { params: { header: this.#header() }, body }),
    );
  }

  updatePointRule(id: string, body: PointRuleInput) {
    return guard(() =>
      this.client.PATCH("/loyalty/point-rules/{rule_id}", {
        params: { header: this.#header(), path: { rule_id: id } },
        body,
      }),
    );
  }

  rewards() {
    return guard(() => this.client.GET("/loyalty/rewards", { params: { header: this.#header() } }));
  }

  createReward(body: Schemas["LoyaltyRewardCreate"]) {
    return guard(() => this.client.POST("/loyalty/rewards", { params: { header: this.#header() }, body }));
  }

  updateReward(id: string, body: Schemas["LoyaltyRewardInput"]) {
    return guard(() =>
      this.client.PATCH("/loyalty/rewards/{reward_id}", {
        params: { header: this.#header(), path: { reward_id: id } },
        body,
      }),
    );
  }

  importPoints(file: File, mode: "set" | "add", note: string, dryRun: boolean, key: string) {
    return guard(() =>
      this.client.POST("/loyalty/points/import", {
        params: { header: { ...this.#header(), "Idempotency-Key": key } },
        body: { file: file as unknown as string, note, mode, dry_run: dryRun },
        bodySerializer: () => {
          const f = new FormData();
          f.append("file", file, file.name);
          f.append("note", note);
          f.append("mode", mode);
          f.append("dry_run", String(dryRun));
          return f;
        },
      }),
    );
  }

  /** Promo file (PAR-23): rows with a known name change that promo, new names make promos. */
  importPromos(file: File, dryRun: boolean, key: string) {
    return guard(() =>
      this.client.POST("/loyalty/promos/import", {
        params: { header: { ...this.#header(), "Idempotency-Key": key } },
        body: { file: file as unknown as string, dry_run: dryRun },
        bodySerializer: () => {
          const f = new FormData();
          f.append("file", file, file.name);
          f.append("dry_run", String(dryRun));
          return f;
        },
      }),
    );
  }

  /** The template of the promo import, as a blob to save. */
  promosTemplate(format: "xlsx" | "csv") {
    return guard(
      async () =>
        (await this.client.GET("/loyalty/promos/import/template", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        })) as Fetched<Blob>,
    );
  }

  /** The active promos as a file. */
  exportPromos(format: "xlsx" | "csv") {
    return guard(
      async () =>
        (await this.client.GET("/loyalty/promos/export", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        })) as Fetched<Blob>,
    );
  }

  resetPoints(id: string, note: string, customerIds?: string[]) {
    return guard(() =>
      this.client.POST("/loyalty/points/reset", {
        params: { header: this.#header() },
        body: { id, note, ...(customerIds ? { customer_ids: customerIds } : {}) },
      }),
    );
  }

  setMembersActive(customerIds: string[], active: boolean) {
    return guard(() =>
      this.client.POST("/loyalty/members/status", {
        params: { header: this.#header() },
        body: { customer_ids: customerIds, active },
      }),
    );
  }

  /** The template file of the points import, as a blob to save. */
  importTemplate(format: "xlsx" | "csv") {
    return guard(
      async () =>
        (await this.client.GET("/loyalty/points/import/template", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        })) as Fetched<Blob>,
    );
  }
}

/** One Indonesian sentence for a refused call. */
export function loyaltyProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.loyalty.errors },
    { forbidden: messages.loyalty.errors.forbidden },
  );
}
