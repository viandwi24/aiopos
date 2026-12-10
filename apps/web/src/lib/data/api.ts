import type { ApiClient, Schemas } from "@pos/contracts";
import { type Fetched, guard, type Result } from "../api/result.js";

export type AuditEntry = Schemas["AuditEntry"];
export type DataExport = Schemas["DataExport"];
export type SupportGrant = Schemas["SupportAccessGrant"];

export interface AuditQuery {
  from?: string;
  to?: string;
  action?: string;
  actor_id?: string;
  outlet_id?: string;
}

/** Calls of the audit log (CORE-35), data export (CORE-36) and support access (US-152) screens. */
export class DataApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  audit(query: AuditQuery, cursor: string | null) {
    return guard(() =>
      this.client.GET("/audit-log", {
        params: { header: this.#header(), query: { ...query, ...(cursor ? { cursor } : {}), limit: 50 } },
      }),
    );
  }

  staff() {
    return guard(() => this.client.GET("/staff", { params: { header: this.#header() } }));
  }

  exports() {
    return guard(() => this.client.GET("/exports", { params: { header: this.#header() } }));
  }

  export(id: string) {
    return guard(() =>
      this.client.GET("/exports/{export_id}", {
        params: { header: this.#header(), path: { export_id: id } },
      }),
    );
  }

  /** The id is made in the browser and doubles as the Idempotency-Key. */
  requestExport(id: string) {
    return guard(() =>
      this.client.POST("/exports", {
        params: { header: { ...this.#header(), "Idempotency-Key": id } },
        body: { id },
      }),
    );
  }

  /** The zip is behind the session, so it is read as a blob and saved by the page. */
  download(id: string): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/exports/{export_id}/download", {
          params: { header: this.#header(), path: { export_id: id } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  grants() {
    return guard(() => this.client.GET("/support-access", { params: { header: this.#header() } }));
  }

  grant(id: string, hours: number, note: string) {
    return guard(() =>
      this.client.POST("/support-access", {
        params: { header: { ...this.#header(), "Idempotency-Key": id } },
        body: { id, hours, note: note.trim() === "" ? null : note.trim() },
      }),
    );
  }

  revoke(id: string) {
    return guard(() =>
      this.client.POST("/support-access/{grant_id}/revoke", {
        params: { header: this.#header(), path: { grant_id: id } },
      }),
    );
  }
}
