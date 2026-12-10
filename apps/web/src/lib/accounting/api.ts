import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";
import { filenameFromDisposition } from "../reports/filters.js";

export type Account = Schemas["AccountingAccount"];
export type AccountType = Schemas["AccountingAccountType"];
export type Entry = Schemas["AccountingEntry"];
export type SourceType = Schemas["AccountingSourceType"];
export type ProfitLoss = Schemas["AccountingProfitLoss"];
export type BalanceSheet = Schemas["AccountingBalanceSheet"];
export type Ledger = Schemas["AccountingLedger"];
export type ReportRow = Schemas["AccountingReportRow"];
export type ManualEntry = Schemas["AccountingManualEntry"];
export type SyncStatus = Schemas["AccountingSyncStatus"];
export type SyncConnection = Schemas["AccountingSyncConnection"];
export type SyncMapping = Schemas["AccountingSyncMapping"];
export type SyncPush = Schemas["AccountingSyncPush"];
export type SyncRun = Schemas["AccountingSyncRun"];
export type SyncPushStatus = SyncPush["status"];
export type ExportReport = "accounts" | "journal" | "ledger" | "profit-loss" | "balance-sheet";
export type ExportFormat = "xlsx" | "csv";

export interface Range {
  from: string;
  to: string;
}

/** Calls of the module finance.accounting. Ids are made by the caller and double as the Idempotency-Key. */
export class AccountingApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  settings() {
    return guard(() => this.client.GET("/accounting/settings", { params: { header: this.#header() } }));
  }

  accounts(includeArchived = false) {
    return guard(() =>
      this.client.GET("/accounting/accounts", {
        params: { header: this.#header(), query: { include_archived: includeArchived } },
      }),
    );
  }

  createAccount(body: { id: string; code: string; name: string; type: AccountType }) {
    return guard(() =>
      this.client.POST("/accounting/accounts", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  updateAccount(id: string, body: { code?: string; name?: string; archived?: boolean }) {
    return guard(() =>
      this.client.PATCH("/accounting/accounts/{account_id}", {
        params: { header: this.#header(), path: { account_id: id } },
        body,
      }),
    );
  }

  journal(q: Range & { account_id?: string; source_type?: SourceType; offset: number; limit: number }) {
    return guard(() =>
      this.client.GET("/accounting/journal", { params: { header: this.#header(), query: q } }),
    );
  }

  createManual(body: ManualEntry) {
    return guard(() =>
      this.client.POST("/accounting/journal", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  reverse(entryId: string, key: string) {
    return guard(() =>
      this.client.POST("/accounting/journal/{entry_id}/reverse", {
        params: { header: { ...this.#header(), "Idempotency-Key": key }, path: { entry_id: entryId } },
      }),
    );
  }

  ledger(q: Range & { account_id: string; offset: number; limit: number }) {
    return guard(() =>
      this.client.GET("/accounting/ledger", { params: { header: this.#header(), query: q } }),
    );
  }

  profitLoss(q: Range) {
    return guard(() =>
      this.client.GET("/accounting/profit-loss", { params: { header: this.#header(), query: q } }),
    );
  }

  balanceSheet(asOf: string) {
    return guard(() =>
      this.client.GET("/accounting/balance-sheet", {
        params: { header: this.#header(), query: { as_of: asOf } },
      }),
    );
  }

  backfill(key: string) {
    return guard(() =>
      this.client.POST("/accounting/backfill", {
        params: { header: { ...this.#header(), "Idempotency-Key": key } },
      }),
    );
  }

  syncStatus() {
    return guard(() => this.client.GET("/accounting/sync", { params: { header: this.#header() } }));
  }

  syncConnect(body: { key: string; label?: string }) {
    return guard(() =>
      this.client.PUT("/accounting/sync/connection", { params: { header: this.#header() }, body }),
    );
  }

  syncDisconnect() {
    return guard(() =>
      this.client.DELETE("/accounting/sync/connection", { params: { header: this.#header() } }),
    );
  }

  syncTest() {
    return guard(() =>
      this.client.POST("/accounting/sync/connection/test", { params: { header: this.#header() } }),
    );
  }

  syncMappings() {
    return guard(() => this.client.GET("/accounting/sync/mappings", { params: { header: this.#header() } }));
  }

  syncSetMappings(items: { account_id: string; external_code: string }[]) {
    return guard(() =>
      this.client.PUT("/accounting/sync/mappings", { params: { header: this.#header() }, body: { items } }),
    );
  }

  syncSimulate(mode: "ok" | "fail") {
    return guard(() =>
      this.client.POST("/accounting/sync/simulate", { params: { header: this.#header() }, body: { mode } }),
    );
  }

  syncPush() {
    return guard(() => this.client.POST("/accounting/sync/push", { params: { header: this.#header() } }));
  }

  syncPushes(status?: SyncPushStatus) {
    return guard(() =>
      this.client.GET("/accounting/sync/pushes", {
        params: { header: this.#header(), query: { status, limit: 100 } },
      }),
    );
  }

  syncRetryAll() {
    return guard(() =>
      this.client.POST("/accounting/sync/pushes/retry", { params: { header: this.#header() } }),
    );
  }

  syncRetry(pushId: string) {
    return guard(() =>
      this.client.POST("/accounting/sync/pushes/{push_id}/retry", {
        params: { header: this.#header(), path: { push_id: pushId } },
      }),
    );
  }

  /** The export is a file behind the session cookie: read as a blob and saved by the page. */
  export(q: {
    report: ExportReport;
    format: ExportFormat;
    from?: string;
    to?: string;
    as_of?: string;
    account_id?: string;
  }): Promise<Result<{ blob: Blob; filename: string | null }>> {
    return guard(async () => {
      const answer = (await this.client.GET("/accounting/export", {
        params: { header: this.#header(), query: q },
        parseAs: "blob",
      })) as Fetched<Blob>;
      if (answer.data === undefined) return answer as Fetched<never>;
      const filename = filenameFromDisposition(answer.response.headers.get("Content-Disposition"));
      return { ...answer, data: { blob: answer.data, filename } };
    });
  }
}

export function accountingProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.accounting.errors },
    { forbidden: messages.accounting.errors.forbidden },
  );
}

/** Today as `YYYY-MM-DD` in the business time zone. */
export function todayIn(timeZone: string, now = new Date()): string {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(now);
}

/** First day of the month of a `YYYY-MM-DD` day. */
export function monthStart(day: string): string {
  return `${day.slice(0, 8)}01`;
}

/** Whole days from one `YYYY-MM-DD` to another (inclusive range length), computed on UTC midnights. */
export function daysIn(from: string, to: string): number {
  return Math.round((Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / 86_400_000) + 1;
}

export const MAX_RANGE_DAYS = 732;

export function rangeOk(from: string, to: string): boolean {
  const n = daysIn(from, to);
  return Number.isFinite(n) && n >= 1 && n <= MAX_RANGE_DAYS;
}

/** Saves a blob the way the other admin exports do. */
export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Whole rupiah from what a person typed ("1.500.000"); null when not a whole number from 0 to 9 999 999 999. */
export function parseRupiah(text: string): number | null {
  const t = text.trim().replace(/\./g, "");
  if (t === "") return 0;
  if (!/^\d{1,10}$/.test(t)) return null;
  return Number(t);
}
