import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type ImeiVariant = Schemas["ImeiVariantSummary"];
export type ImeiUnit = Schemas["ImeiUnit"];
export type ImeiHistory = Schemas["ImeiUnitHistory"];
export type ImeiReceiveResult = Schemas["ImeiReceiveResult"];
export type ImeiGapRow = Schemas["ImeiGapRow"];
export type ImeiImportResult = Schemas["ImeiImportResult"];
export type ImeiTransferResult = Schemas["ImeiTransferResult"];

/** Calls of the module retail.imei. Unit ids are made by the caller (UUIDv7). */
export class ImeiApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  variants() {
    return guard(() => this.client.GET("/imei/variants", { params: { header: this.#header() } }));
  }

  flag(variantId: string, kind: "imei" | "serial") {
    return guard(() =>
      this.client.PUT("/imei/variants/{variant_id}", {
        params: { header: this.#header(), path: { variant_id: variantId } },
        body: { kind },
      }),
    );
  }

  unflag(variantId: string) {
    return guard(() =>
      this.client.DELETE("/imei/variants/{variant_id}", {
        params: { header: this.#header(), path: { variant_id: variantId } },
      }),
    );
  }

  units(query: {
    variant_id?: string;
    status?: "in_stock" | "sold" | "returned";
    q?: string;
    before?: string;
  }) {
    return guard(() =>
      this.client.GET("/imei/units", { params: { header: this.#header(), query: { ...query, limit: 50 } } }),
    );
  }

  receive(body: {
    variant_id: string;
    outlet_id: string;
    reference?: string;
    items: { id: string; serial: string }[];
  }) {
    return guard(() => this.client.POST("/imei/units", { params: { header: this.#header() }, body }));
  }

  history(unitId: string) {
    return guard(() =>
      this.client.GET("/imei/units/{unit_id}", {
        params: { header: this.#header(), path: { unit_id: unitId } },
      }),
    );
  }

  gap(onlyGap: boolean) {
    return guard(() =>
      this.client.GET("/imei/gap", { params: { header: this.#header(), query: { only_gap: onlyGap } } }),
    );
  }

  importTemplate(format: "xlsx" | "csv"): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/imei/imports/template", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  /** Preview (dryRun) or save the numbers of a file. The server makes the unit ids. */
  importFile(
    file: File,
    options: { outletId: string; variantId?: string; reference?: string; dryRun: boolean },
  ): Promise<Result<ImeiImportResult>> {
    return guard(() =>
      this.client.POST("/imei/imports", {
        params: { header: this.#header() },
        // The contract types the file as a string; the multipart body is built here.
        body: { file: file as unknown as string, outlet_id: options.outletId, dry_run: options.dryRun },
        bodySerializer: () => {
          const form = new FormData();
          form.append("file", file, file.name);
          form.append("outlet_id", options.outletId);
          if (options.variantId) form.append("variant_id", options.variantId);
          if (options.reference) form.append("reference", options.reference);
          form.append("dry_run", String(options.dryRun));
          return form;
        },
      }),
    );
  }

  transfer(body: {
    id: string;
    from_outlet_id: string;
    to_outlet_id: string;
    unit_ids: string[];
    note?: string;
  }) {
    return guard(() => this.client.POST("/imei/transfers", { params: { header: this.#header() }, body }));
  }

  act(unitId: string, action: "restock" | "return", note?: string) {
    return guard(() =>
      this.client.POST("/imei/units/{unit_id}/actions", {
        params: { header: this.#header(), path: { unit_id: unitId } },
        body: { action, ...(note ? { note } : {}) },
      }),
    );
  }
}

export function imeiProblemText(problem: ApiProblem): string {
  return problemSentence(problem, { ...messages.imei.errors }, { forbidden: messages.imei.errors.forbidden });
}
