// State shared by the reports layout and its pages: the one filter (the layout draws and edits it, pages read
// its query) and a loader that keeps only the latest answer, so a slow read never replaces a newer range.
import { untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "../api/client.js";
import { problemSentence } from "../api/problem.js";
import type { Result } from "../api/result.js";
import { session } from "../api/session.svelte.js";
import type { ApiProblem } from "../catalog/errors.js";
import { ReportsApi, type VisitorGroup } from "./api.js";
import { type ReportFilter, type ReportQuery, toQuery } from "./filters.js";

export class ReportFilterState {
  filter = $state<ReportFilter | null>(null);

  /** The query of the current filter, or null while there is none or it is broken. */
  get query(): ReportQuery | null {
    if (!this.filter) return null;
    const q = toQuery(this.filter);
    return q.ok ? q.query : null;
  }

  get error(): string | null {
    if (!this.filter) return null;
    const q = toQuery(this.filter);
    return q.ok ? null : q.error;
  }

  /** A stable text of the query, so pages reload only when it really changed. */
  get key(): string {
    const q = this.query;
    return q ? `${session.businessId}|${q.from}|${q.to}|${q.outlet_id ?? ""}` : "";
  }
}

export const reportFilter = new ReportFilterState();

/** How the visitor report is grouped; the page draws it, the layout's export button reads it. */
export const visitorView = $state<{ group: VisitorGroup }>({ group: "hour" });
export const reportsApi = new ReportsApi(makeApiClient(), () => session.businessId);

export function reportProblemText(problem: ApiProblem): string {
  return problemSentence(problem, {}, { forbidden: messages.reports.forbidden });
}

export class ReportLoad<T> {
  data = $state<T | null>(null);
  error = $state<string | null>(null);
  forbidden = $state(false);
  loading = $state(false);
  #latest = 0;

  async run(read: () => Promise<Result<T>>): Promise<void> {
    const mine = ++this.#latest;
    this.loading = true;
    const answer = await read();
    if (mine !== this.#latest) return;
    this.loading = false;
    if (answer.ok) {
      this.data = answer.data;
      this.error = null;
      this.forbidden = false;
    } else {
      this.data = null;
      this.forbidden = answer.problem.status === 403 && answer.problem.code !== "outlet_out_of_scope";
      this.error = reportProblemText(answer.problem);
    }
  }

  clear(): void {
    this.#latest++;
    this.data = null;
    this.error = null;
    this.forbidden = false;
    this.loading = false;
  }
}

/**
 * Reads a report whenever the filter (or the business) changes; call it while a page is set up. Returns the
 * retry for the page's error banner.
 */
export function followFilter<T>(
  load: ReportLoad<T>,
  read: (query: ReportQuery) => Promise<Result<T>>,
): () => void {
  const again = () => {
    const query = reportFilter.query;
    if (query && reportFilter.key) void load.run(() => read(query));
    else load.clear();
  };
  $effect(() => {
    void reportFilter.key;
    untrack(again);
  });
  return again;
}
