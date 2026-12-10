// The product import wizard (CORE-10): check the chosen file, read the server's report, and decide what the
// commit button may do. The server does all parsing and counting; these helpers only read its report.
import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

export type ImportResult = Schemas["ProductImportResult"];
export type ImportRowError = Schemas["ProductImportRowError"];
export type ImportMode = ImportResult["mode"];
export type OnExisting = "skip" | "update" | "update_all";

export const MAX_BYTES = 2 * 1024 * 1024;
export const MODES: readonly ImportMode[] = ["all_or_nothing", "valid_only"];
export const ON_EXISTING: readonly OnExisting[] = ["skip", "update", "update_all"];

const m = messages.imports;

/** Why a chosen file cannot be sent, or null when it can. */
export function fileProblem(file: { name: string; size: number } | null): string | null {
  if (!file) return m.file.required;
  if (!/\.(xlsx|csv)$/i.test(file.name)) return m.file.wrongType;
  if (file.size > MAX_BYTES) return m.file.tooBig;
  return null;
}

/** "12 KB", "1,4 MB": a display size, integer maths only. */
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

/** The figures of a report; `create`/`update`/`skip` come from the per-row actions of a dry run. */
export function counts(result: ImportResult): Counts {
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
export function committable(result: ImportResult, mode: ImportMode): number {
  const c = counts(result);
  if (mode === "all_or_nothing" && c.invalid > 0) return 0;
  return c.create + c.update;
}

/** The sentence under the preview about the wrong rows, or null when there are none. */
export function blockedNote(result: ImportResult, mode: ImportMode): string | null {
  const { invalid } = counts(result);
  if (invalid === 0) return null;
  return mode === "all_or_nothing"
    ? fill(m.preview.allOrNothingBlocked, { n: invalid })
    : fill(m.preview.validOnlyNote, { n: invalid });
}

/** Errors grouped by row number, rows in file order, so one row with three problems reads as one entry. */
export function errorsByRow(errors: readonly ImportRowError[]): { row: number; items: ImportRowError[] }[] {
  const map = new Map<number, ImportRowError[]>();
  for (const e of errors) map.set(e.row, [...(map.get(e.row) ?? []), e]);
  return [...map.entries()].sort((a, b) => a[0] - b[0]).map(([row, items]) => ({ row, items }));
}

/** The summary line after a commit. */
export function resultLine(result: ImportResult): string {
  if (!result.committed) return m.result.notSaved;
  return fill(m.result.saved, { created: result.created, updated: result.updated, skipped: result.skipped });
}

/** The download name of the template. */
export function templateName(format: "xlsx" | "csv"): string {
  return `templat-impor-produk.${format}`;
}

export function importProblemText(problem: ApiProblem): string {
  if (problem.status === 413) return m.errors.tooLarge;
  return problemSentence(
    problem,
    {
      import_file_invalid: m.errors.import_file_invalid,
      import_too_many_rows: m.errors.import_too_many_rows,
      import_outlet_required: m.errors.import_outlet_required,
    },
    { forbidden: m.errors.forbidden },
  );
}
