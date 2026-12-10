// Customer import and export (PAR-04): the calls on the typed client and the small rules of the wizard page. The
// server parses, normalises and counts; this reads its report.
import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

export type CustomerImportResult = Schemas["CustomerImportResult"];
export type CustomerImportRowError = Schemas["CustomerImportRowError"];
export type ImportMode = CustomerImportResult["mode"];
export type OnExisting = "skip" | "update";

export const MAX_BYTES = 2 * 1024 * 1024;
const m = messages.customerImport;

export interface CustomerImportOptions {
  mode: ImportMode;
  dryRun: boolean;
  onExisting: OnExisting;
  /** Idempotency-Key: one per sent file and choice, so a retry after a dropped answer is not a second import. */
  key: string;
}

export class CustomerImportApi {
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
        this.client.GET("/customers/imports/template", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  export(format: "xlsx" | "csv", includeArchived: boolean): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/customers/export", {
          params: { header: this.#header(), query: { format, include_archived: includeArchived } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  run(file: File, options: CustomerImportOptions): Promise<Result<CustomerImportResult>> {
    return guard(() =>
      this.client.POST("/customers/imports", {
        params: { header: { ...this.#header(), "Idempotency-Key": options.key } },
        // The contract types the file as a string; the multipart body is built here.
        body: {
          file: file as unknown as string,
          mode: options.mode,
          dry_run: options.dryRun,
          on_existing: options.onExisting,
        },
        bodySerializer: (body) => {
          const form = new FormData();
          form.append("file", file, file.name);
          form.append("mode", String(body.mode));
          form.append("dry_run", String(body.dry_run));
          form.append("on_existing", String(body.on_existing));
          return form;
        },
      }),
    );
  }
}

/** Why a chosen file cannot be sent, or null when it can. */
export function fileProblem(file: { name: string; size: number } | null): string | null {
  if (!file) return m.file.required;
  if (!/\.(xlsx|csv)$/i.test(file.name)) return m.file.wrongType;
  if (file.size > MAX_BYTES) return m.file.tooBig;
  return null;
}

export function fileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.ceil(bytes / 1024)} KB`;
  const tenths = Math.round((bytes * 10) / (1024 * 1024));
  const whole = Math.floor(tenths / 10);
  const frac = tenths % 10;
  return frac === 0 ? `${whole} MB` : `${whole},${frac} MB`;
}

export interface Counts {
  total: number;
  valid: number;
  invalid: number;
  create: number;
  update: number;
  skip: number;
}

export function counts(result: CustomerImportResult): Counts {
  const by = (action: string) => result.rows.filter((r) => r.action === action).length;
  const dry = result.dry_run;
  return {
    total: result.total_rows,
    valid: result.valid_rows,
    invalid: Math.max(0, result.total_rows - result.valid_rows),
    create: dry ? by("create") : result.created,
    update: dry ? by("update") : result.updated,
    skip: dry ? by("skip") : result.skipped,
  };
}

/** How many rows a commit with `mode` would write, judged from a dry run; 0 when it would write nothing. */
export function committable(result: CustomerImportResult, mode: ImportMode): number {
  const c = counts(result);
  if (mode === "all_or_nothing" && c.invalid > 0) return 0;
  return c.create + c.update;
}

export function blockedNote(result: CustomerImportResult, mode: ImportMode): string | null {
  const { invalid } = counts(result);
  if (invalid === 0) return null;
  return mode === "all_or_nothing"
    ? fill(m.preview.allOrNothingBlocked, { n: invalid })
    : fill(m.preview.validOnlyNote, { n: invalid });
}

export function errorsByRow(
  errors: readonly CustomerImportRowError[],
): { row: number; items: CustomerImportRowError[] }[] {
  const map = new Map<number, CustomerImportRowError[]>();
  for (const e of errors) map.set(e.row, [...(map.get(e.row) ?? []), e]);
  return [...map.entries()].sort((a, b) => a[0] - b[0]).map(([row, items]) => ({ row, items }));
}

export function resultLine(result: CustomerImportResult): string {
  if (!result.committed) return m.result.notSaved;
  return fill(m.result.saved, { created: result.created, updated: result.updated, skipped: result.skipped });
}

export function importProblemText(problem: ApiProblem): string {
  if (problem.status === 413) return m.errors.tooLarge;
  return problemSentence(
    problem,
    {
      import_file_invalid: m.errors.import_file_invalid,
      import_too_many_rows: m.errors.import_too_many_rows,
    },
    { forbidden: m.errors.forbidden },
  );
}

/** Saves a downloaded blob under a name. */
export function saveBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
