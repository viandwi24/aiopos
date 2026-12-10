import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type PriceType = Schemas["PriceType"];
export type PriceMatrix = Schemas["PriceMatrix"];
export type PriceMatrixItem = Schemas["PriceMatrixItem"];
export type ImportResult = Schemas["PriceTypeImportResult"];
export type CustomerType = Schemas["PriceTypeCustomer"];

export const MAX_BYTES = 2 * 1024 * 1024;

/** Calls of the module retail.price_types. Ids are made by the caller (UUIDv7). */
export class PriceTypesApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  types() {
    return guard(() => this.client.GET("/price-types", { params: { header: this.#header() } }));
  }

  createType(body: { id: string; name: string; sort?: number }) {
    return guard(() =>
      this.client.POST("/price-types", {
        params: { header: this.#header() },
        body: { ...body, sort: body.sort ?? 0 },
      }),
    );
  }

  updateType(id: string, body: { name: string; sort?: number; archived?: boolean }) {
    return guard(() =>
      this.client.PATCH("/price-types/{type_id}", {
        params: { header: this.#header(), path: { type_id: id } },
        body: { ...body, sort: body.sort ?? 0, archived: body.archived ?? false },
      }),
    );
  }

  matrix(query: string, offset: number, limit = 50) {
    return guard(() =>
      this.client.GET("/price-types/prices", {
        params: {
          header: this.#header(),
          query: { ...(query.trim() ? { query: query.trim() } : {}), limit, offset },
        },
      }),
    );
  }

  setPrice(typeId: string, variantId: string, price: number | null) {
    return guard(() =>
      this.client.PUT("/price-types/prices", {
        params: { header: this.#header() },
        body: { type_id: typeId, variant_id: variantId, price },
      }),
    );
  }

  exportPrices(format: "xlsx" | "csv"): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/price-types/prices/export", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  importPrices(file: File, dryRun: boolean, key: string) {
    return guard(() =>
      this.client.POST("/price-types/prices/imports", {
        params: { header: { ...this.#header(), "Idempotency-Key": key } },
        body: { file: file as unknown as string, dry_run: dryRun },
        bodySerializer: (body) => form(file, body.dry_run),
      }),
    );
  }

  importCustomers(file: File, dryRun: boolean, key: string) {
    return guard(() =>
      this.client.POST("/price-types/customers/imports", {
        params: { header: { ...this.#header(), "Idempotency-Key": key } },
        body: { file: file as unknown as string, dry_run: dryRun },
        bodySerializer: (body) => form(file, body.dry_run),
      }),
    );
  }

  customerTypes(ids: string[]) {
    return guard(() =>
      this.client.GET("/price-types/customer-types", {
        params: { header: this.#header(), query: { ids: ids.join(",") } },
      }),
    );
  }

  setCustomerType(customerId: string, typeId: string | null) {
    return guard(() =>
      this.client.PUT("/price-types/customers/{customer_id}", {
        params: { header: this.#header(), path: { customer_id: customerId } },
        body: { type_id: typeId },
      }),
    );
  }
}

function form(file: File, dryRun: boolean | undefined): FormData {
  const f = new FormData();
  f.append("file", file, file.name);
  f.append("dry_run", String(dryRun === true));
  return f;
}

/** One Indonesian sentence for a refused call. */
export function priceTypesProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.pricetypes.errors },
    { forbidden: messages.pricetypes.errors.forbidden },
  );
}

/** Rupiah typed by a person to an integer; null when it is not whole rupiah (empty is handled by the caller). */
export function parseRupiah(text: string): number | null {
  const t = text.trim().replace(/^rp\.?\s*/i, "");
  if (!/^\d{1,3}(\.\d{3})+$|^\d+$/.test(t)) return null;
  const n = Number(t.replace(/\./g, ""));
  return Number.isSafeInteger(n) && n <= 2_000_000_000 ? n : null;
}
