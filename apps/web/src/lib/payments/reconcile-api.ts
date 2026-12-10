import type { ApiClient, Schemas } from "@pos/contracts";
import { type Fetched, guard, type Result } from "../api/result.js";
import { filenameFromDisposition } from "../reports/filters.js";

export type RoutesView = Schemas["PaymentRoutes"];
export type ProviderInfo = Schemas["PaymentProviderInfo"];
export type PaymentRoute = Schemas["PaymentRoute"];
export type FallbackOn = PaymentRoute["fallback_on"];
export type ReconRow = Schemas["PaymentReconciliationRow"];
export type ReconPage = Schemas["PaymentReconciliationPage"];
export type ReconStatus = ReconRow["status"];
export type SettlementReport = Schemas["PaymentSettlementReport"];
export type Batch = Schemas["PaymentSettlementBatch"];
export type ImportResult = Schemas["PaymentSettlementImportResult"];
export type ExportFormat = "xlsx" | "csv";

export interface ReconFilter {
  provider: string;
  status: ReconStatus | "";
  from: string;
  to: string;
}

const clean = (f: Partial<ReconFilter>) => ({
  ...(f.provider ? { provider_code: f.provider } : {}),
  ...(f.status ? { status: f.status } : {}),
  ...(f.from ? { from: f.from } : {}),
  ...(f.to ? { to: f.to } : {}),
});

/** Calls of the reconciliation screen (PKG-03): routes, settlement import, the match, the report, notes, export. */
export class ReconcileApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  routes() {
    return guard(() => this.client.GET("/payments/routes", { params: { header: this.#header() } }));
  }

  setRoute(method: string, primary: string, fallback: string, fallbackOn: FallbackOn) {
    return guard(() =>
      this.client.PUT("/payments/routes/{method_code}", {
        params: { header: this.#header(), path: { method_code: method } },
        body: { primary: primary || null, fallback: fallback || null, fallback_on: fallbackOn },
      }),
    );
  }

  reconciliation(f: ReconFilter, offset: number, limit: number) {
    return guard(() =>
      this.client.GET("/payments/reconciliation", {
        params: { header: this.#header(), query: { ...clean(f), limit, offset } },
      }),
    );
  }

  report(f: Pick<ReconFilter, "provider" | "from" | "to">) {
    return guard(() =>
      this.client.GET("/payments/settlement-report", {
        params: { header: this.#header(), query: clean(f) },
      }),
    );
  }

  batches() {
    return guard(() =>
      this.client.GET("/payments/settlements/batches", { params: { header: this.#header(), query: {} } }),
    );
  }

  importCsv(provider: string, csv: string) {
    return guard(() =>
      this.client.POST("/payments/settlements/import", {
        params: { header: this.#header() },
        body: { provider_code: provider, csv },
      }),
    );
  }

  pull(provider: string, from: string, to: string) {
    return guard(() =>
      this.client.POST("/payments/settlements/pull", {
        params: { header: this.#header() },
        body: { provider_code: provider, from, to },
      }),
    );
  }

  addNote(row: Pick<ReconRow, "provider_code" | "provider_ref" | "intent_id">, note: string) {
    return guard(() =>
      this.client.POST("/payments/reconciliation/notes", {
        params: { header: this.#header() },
        body: {
          provider_code: row.provider_code,
          provider_ref: row.provider_ref,
          note: note.trim(),
          ...(row.intent_id ? { intent_id: row.intent_id } : {}),
        },
      }),
    );
  }

  /** The export is a file behind the session cookie: read as a blob and saved by the page. */
  export(
    report: "reconciliation" | "settlement",
    format: ExportFormat,
    f: ReconFilter,
  ): Promise<Result<{ blob: Blob; filename: string | null }>> {
    return guard(async () => {
      const answer = (await this.client.GET("/payments/reconciliation/export", {
        params: { header: this.#header(), query: { report, format, ...clean(f) } },
        parseAs: "blob",
      })) as Fetched<Blob>;
      if (answer.data === undefined) return answer as Fetched<never>;
      const filename = filenameFromDisposition(answer.response.headers.get("Content-Disposition"));
      return { ...answer, data: { blob: answer.data, filename } };
    });
  }
}
