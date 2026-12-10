// Bulk edit of products (PAR-05): the export download, the bulk call, and the checks that build its payload.
// The server does the maths and the rules; these helpers only shape the request and read the answer.
import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

export type BulkAction = Schemas["ProductBulkRequest"]["action"];
export type BulkResult = Schemas["ProductBulkResult"];
export type BulkPayload = Schemas["ProductBulkRequest"]["payload"];

export const MAX_BULK = 500;
export const BULK_ACTIONS: readonly BulkAction[] = [
  "archive",
  "restore",
  "set_category",
  "price_adjust",
  "set_min_stock",
];

const m = messages.imports.bulk;

export interface BulkForm {
  /** "" means no category. */
  categoryId: string;
  mode: "percent" | "amount";
  value: string;
  minStock: string;
}

/** The payload of an action, or the sentence that says what to fix. */
export function buildPayload(
  action: BulkAction,
  form: BulkForm,
): { ok: true; payload: BulkPayload } | { ok: false; error: string } {
  switch (action) {
    case "archive":
    case "restore":
      return { ok: true, payload: {} };
    case "set_category":
      return { ok: true, payload: { category_id: form.categoryId === "" ? null : form.categoryId } };
    case "price_adjust": {
      const raw = form.value.trim();
      if (raw === "") return { ok: false, error: m.errors.valueRequired };
      if (!/^-?\d{1,12}$/.test(raw)) return { ok: false, error: m.errors.valueInvalid };
      const value = Number(raw);
      if (value === 0) return { ok: false, error: m.errors.valueRequired };
      return { ok: true, payload: { mode: form.mode, value } };
    }
    case "set_min_stock": {
      const raw = form.minStock.trim().replace(",", ".");
      if (raw === "") return { ok: true, payload: { min_stock: null } };
      if (!/^\d{1,9}(\.\d{1,3})?$/.test(raw)) return { ok: false, error: m.errors.minStockInvalid };
      return { ok: true, payload: { min_stock: raw } };
    }
  }
}

export function resultSummary(result: BulkResult): string {
  return fill(m.result.summary, {
    changed: result.changed,
    unchanged: result.unchanged,
    failed: result.failed,
  });
}

export function bulkCodeText(code: string | undefined): string {
  const known = m.result.codes as Record<string, string | undefined>;
  return (code && known[code]) || code || "";
}

export function bulkProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { bulk_too_many: m.errors.bulk_too_many },
    { forbidden: m.errors.forbidden },
  );
}

export function exportName(format: "xlsx" | "csv"): string {
  return `produk.${format}`;
}

/** Export and bulk calls on the typed client. */
export class BulkApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  exportFile(format: "xlsx" | "csv", includeArchived: boolean): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/products/export", {
          params: { header: this.#header(), query: { format, include_archived: includeArchived } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  /** `key` is one per attempt of the same selection and action, so a retry after a dropped answer is the same call. */
  run(ids: string[], action: BulkAction, payload: BulkPayload, key: string): Promise<Result<BulkResult>> {
    return guard(() =>
      this.client.POST("/products/bulk", {
        params: { header: { ...this.#header(), "Idempotency-Key": key } },
        body: { ids, action, payload },
      }),
    );
  }
}
