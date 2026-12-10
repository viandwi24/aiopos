// Stock import page (PAR-05): the template, the import call and the words for its answer. The server parses and counts.
import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

export type StockImportResult = Schemas["StockImportResult"];
export type StockImportMode = StockImportResult["mode"];

export const STOCK_MODES: readonly StockImportMode[] = ["all_or_nothing", "valid_only"];

const m = messages.imports.stock;

/** How many adjustments a commit with `mode` would write, judged from a dry run; 0 when it would write nothing. */
export function stockCommittable(result: StockImportResult, mode: StockImportMode): number {
  const invalid = Math.max(0, result.total_rows - result.valid_rows);
  if (mode === "all_or_nothing" && invalid > 0) return 0;
  return result.adjusted;
}

export function stockBlockedNote(result: StockImportResult, mode: StockImportMode): string | null {
  const invalid = Math.max(0, result.total_rows - result.valid_rows);
  if (invalid === 0) return null;
  return fill(mode === "all_or_nothing" ? m.preview.blocked : m.preview.invalidNote, { n: invalid });
}

export function stockImportProblemText(problem: ApiProblem): string {
  if (problem.status === 413) return m.errors.tooLarge;
  return problemSentence(
    problem,
    {
      import_file_invalid: m.errors.import_file_invalid,
      import_too_many_rows: m.errors.import_too_many_rows,
      not_found: m.errors.not_found,
    },
    { forbidden: m.errors.forbidden },
  );
}

export class StockImportApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  template(format: "xlsx" | "csv"): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/stock/imports/template", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  run(
    file: File,
    options: { outletId: string; mode: StockImportMode; dryRun: boolean; key: string },
  ): Promise<Result<StockImportResult>> {
    return guard(() =>
      this.client.POST("/stock/imports", {
        params: { header: { ...this.#header(), "Idempotency-Key": options.key } },
        // The contract types the file as a string; the multipart body is built here.
        body: {
          file: file as unknown as string,
          outlet_id: options.outletId,
          mode: options.mode,
          dry_run: options.dryRun,
        },
        bodySerializer: (body) => {
          const form = new FormData();
          form.append("file", file, file.name);
          form.append("outlet_id", String(body.outlet_id));
          form.append("mode", String(body.mode));
          form.append("dry_run", String(body.dry_run));
          return form;
        },
      }),
    );
  }
}
