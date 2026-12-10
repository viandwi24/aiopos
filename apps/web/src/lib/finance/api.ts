import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";
import { filenameFromDisposition } from "../reports/filters.js";

export type FinanceCategory = Schemas["FinanceCategory"];
export type FinanceEntry = Schemas["FinanceEntry"];
export type FinanceEntryPage = Schemas["FinanceEntryPage"];
export type EntryKind = FinanceEntry["kind"];
export type ExportFormat = "xlsx" | "csv";

export interface EntryQuery {
  from: string;
  to: string;
  outlet_id?: string;
  kind?: EntryKind;
  category_id?: string;
  cursor?: string;
  limit?: number;
}

/** Calls of the finance book (PAR-03). Ids are made by the caller (UUIDv7) and double as the Idempotency-Key. */
export class FinanceApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  categories(includeArchived = false) {
    return guard(() =>
      this.client.GET("/finance/categories", {
        params: { header: this.#header(), query: { include_archived: includeArchived } },
      }),
    );
  }

  createCategory(body: { id: string; name: string; kind: EntryKind }) {
    return guard(() =>
      this.client.POST("/finance/categories", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  entries(query: EntryQuery): Promise<Result<FinanceEntryPage>> {
    return guard(() => this.client.GET("/finance/entries", { params: { header: this.#header(), query } }));
  }

  record(body: {
    id: string;
    outlet_id?: string | null;
    category_id: string;
    amount: number;
    occurred_on: string;
    note?: string;
  }) {
    return guard(() =>
      this.client.POST("/finance/entries", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  /** Reverses an entry; `id` is the id of the reversing entry. */
  void(entryId: string, body: { id: string; reason: string }) {
    return guard(() =>
      this.client.POST("/finance/entries/{entry_id}/void", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id }, path: { entry_id: entryId } },
        body,
      }),
    );
  }

  /** A file behind the session cookie: read as a blob and saved by the page. */
  export(
    query: Omit<EntryQuery, "cursor" | "limit">,
    format: ExportFormat,
  ): Promise<Result<{ blob: Blob; filename: string | null }>> {
    return guard(async () => {
      const answer = (await this.client.GET("/finance/entries/export", {
        params: { header: this.#header(), query: { ...query, format } },
        parseAs: "blob",
      })) as Fetched<Blob>;
      if (answer.data === undefined) return answer as Fetched<never>;
      const filename = filenameFromDisposition(answer.response.headers.get("Content-Disposition"));
      return { ...answer, data: { blob: answer.data, filename } };
    });
  }
}

export function financeProblemText(problem: ApiProblem): string {
  const known: Record<string, string> = { ...messages.finance.errors };
  // The server names the broken field in `fields`; its code is the sentence's key.
  const field = problem.fields?.find((f) => known[f.code] !== undefined);
  if (field) return known[field.code] as string;
  return problemSentence(problem, known, { forbidden: messages.finance.errors.forbidden });
}

/** Saves a blob the way the other admin exports do. */
export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** The signed amount of an entry as the books count it: a reversal is minus. */
export function signedAmount(entry: Pick<FinanceEntry, "amount" | "voids_entry_id">): number {
  return entry.voids_entry_id ? -entry.amount : entry.amount;
}
