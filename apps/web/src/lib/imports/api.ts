import type { ApiClient } from "@pos/contracts";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ImportMode, ImportResult, OnExisting } from "./wizard.js";

export interface ImportOptions {
  mode: ImportMode;
  dryRun: boolean;
  onExisting: OnExisting;
  outletId?: string;
  /** Idempotency-Key: one per sent file and choice, so a retry after a dropped answer is not a second import. */
  key: string;
}

/** Product import calls (CORE-10): the template and the import itself, both on the typed client. */
export class ImportsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  /** The template is a file behind the session, so it is read as a blob and saved by the page. */
  template(format: "xlsx" | "csv"): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/products/imports/template", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  run(file: File, options: ImportOptions): Promise<Result<ImportResult>> {
    return guard(() =>
      this.client.POST("/products/imports", {
        params: { header: { ...this.#header(), "Idempotency-Key": options.key } },
        // The contract types the file as a string; the multipart body is built here.
        body: {
          file: file as unknown as string,
          mode: options.mode,
          dry_run: options.dryRun,
          on_existing: options.onExisting,
          ...(options.outletId ? { outlet_id: options.outletId } : {}),
        },
        bodySerializer: (body) => {
          const form = new FormData();
          form.append("file", file, file.name);
          form.append("mode", String(body.mode));
          form.append("dry_run", String(body.dry_run));
          form.append("on_existing", String(body.on_existing));
          if (body.outlet_id) form.append("outlet_id", body.outlet_id);
          return form;
        },
      }),
    );
  }
}
