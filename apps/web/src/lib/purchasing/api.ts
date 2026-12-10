import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Supplier = Schemas["PurchasingSupplier"];
export type Order = Schemas["PurchasingOrder"];
export type OrderLine = Schemas["PurchasingOrderLine"];
export type Receipt = Schemas["PurchasingReceipt"];
export type Bill = Schemas["PurchasingBill"];
export type Payment = Schemas["PurchasingPayment"];
export type Summary = Schemas["PurchasingSummary"];
export type OrderStatus = Schemas["PurchasingOrderStatus"];
export type Settings = Schemas["PurchasingSettings"];
export type CostMethod = Settings["cost_method"];
export type Return = Schemas["PurchasingReturn"];
export type ReturnLine = Schemas["PurchasingReturnLine"];
export type ReturnStatus = Schemas["PurchasingReturnStatus"];
export type Credit = Schemas["PurchasingCredit"];
export type SupplierImportResult = Schemas["PurchasingSupplierImportResult"];
export type InvoiceScan = Schemas["PurchasingInvoiceScan"];
export type InvoiceLine = Schemas["PurchasingInvoiceLine"];
export type InvoiceConfig = Schemas["PurchasingInvoiceConfig"];
export type InvoiceReviewBody = Schemas["PurchasingInvoiceReview"];
export type InvoiceStatus = InvoiceScan["status"];
export type Report = Schemas["PurchasingReport"];
export type ReportRow = Schemas["PurchasingReportRow"];
export type ReportGroup = Report["group_by"];
export type ImportMode = SupplierImportResult["mode"];
export type OnExisting = "skip" | "update";
export type Settlement = "bill" | "credit";
export type BillFilter = "open" | "overdue" | "paid" | "all";
export type PayMethod = "cash" | "transfer";

export interface SupplierBody {
  name: string;
  contact?: string;
  phone?: string;
  address?: string;
  note?: string;
  term_days?: number;
}

export interface OrderBody {
  supplier_id: string;
  outlet_id: string;
  expected_date?: string | null;
  note?: string;
  lines: { id?: string; kind: "variant" | "ingredient"; item_id: string; qty: string; unit_cost: number }[];
}

export interface ReceiveBody {
  receipt_id: string;
  lines: { order_line_id: string; qty: string; unit_cost?: number }[];
  due_date?: string;
  update_cost?: boolean;
  note?: string;
}

export interface ReturnBody {
  supplier_id: string;
  outlet_id: string;
  note?: string;
  lines: { id?: string; variant_id: string; qty: string; unit_cost?: number | null }[];
}

export interface ReportQuery {
  from?: string;
  to?: string;
  supplier_id?: string;
  group_by: ReportGroup;
}

/** Calls of the module inventory.purchasing. Ids are made by the caller and double as the Idempotency-Key. */
export class PurchasingApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  suppliers(includeArchived = false) {
    return guard(() =>
      this.client.GET("/purchasing/suppliers", {
        params: { header: this.#header(), query: { include_archived: includeArchived } },
      }),
    );
  }

  createSupplier(id: string, body: SupplierBody) {
    return guard(() =>
      this.client.POST("/purchasing/suppliers", {
        params: { header: { ...this.#header(), "Idempotency-Key": id } },
        body: { id, ...body },
      }),
    );
  }

  updateSupplier(id: string, body: Partial<SupplierBody> & { archived?: boolean }) {
    return guard(() =>
      this.client.PATCH("/purchasing/suppliers/{supplier_id}", {
        params: { header: this.#header(), path: { supplier_id: id } },
        body,
      }),
    );
  }

  orders(query: { status?: OrderStatus; supplier_id?: string; offset: number; limit: number }) {
    return guard(() => this.client.GET("/purchasing/orders", { params: { header: this.#header(), query } }));
  }

  order(id: string) {
    return guard(() =>
      this.client.GET("/purchasing/orders/{order_id}", {
        params: { header: this.#header(), path: { order_id: id } },
      }),
    );
  }

  createOrder(id: string, body: OrderBody) {
    return guard(() =>
      this.client.POST("/purchasing/orders", {
        params: { header: { ...this.#header(), "Idempotency-Key": id } },
        body: { id, ...body },
      }),
    );
  }

  setOrder(id: string, body: OrderBody) {
    return guard(() =>
      this.client.PUT("/purchasing/orders/{order_id}", {
        params: { header: this.#header(), path: { order_id: id } },
        body,
      }),
    );
  }

  place(id: string) {
    return guard(() =>
      this.client.POST("/purchasing/orders/{order_id}/place", {
        params: { header: this.#header(), path: { order_id: id } },
      }),
    );
  }

  cancel(id: string) {
    return guard(() =>
      this.client.POST("/purchasing/orders/{order_id}/cancel", {
        params: { header: this.#header(), path: { order_id: id } },
      }),
    );
  }

  close(id: string) {
    return guard(() =>
      this.client.POST("/purchasing/orders/{order_id}/close", {
        params: { header: this.#header(), path: { order_id: id } },
      }),
    );
  }

  receive(orderId: string, body: ReceiveBody) {
    return guard(() =>
      this.client.POST("/purchasing/orders/{order_id}/receive", {
        params: {
          header: { ...this.#header(), "Idempotency-Key": body.receipt_id },
          path: { order_id: orderId },
        },
        body,
      }),
    );
  }

  bills(query: { status: BillFilter; supplier_id?: string; offset: number; limit: number }) {
    return guard(() => this.client.GET("/purchasing/bills", { params: { header: this.#header(), query } }));
  }

  bill(id: string) {
    return guard(() =>
      this.client.GET("/purchasing/bills/{bill_id}", {
        params: { header: this.#header(), path: { bill_id: id } },
      }),
    );
  }

  pay(billId: string, body: { id: string; amount: number; method: PayMethod; note?: string }) {
    return guard(() =>
      this.client.POST("/purchasing/bills/{bill_id}/payments", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id }, path: { bill_id: billId } },
        body,
      }),
    );
  }

  summary() {
    return guard(() =>
      this.client.GET("/purchasing/payables/summary", { params: { header: this.#header() } }),
    );
  }

  settings() {
    return guard(() => this.client.GET("/purchasing/settings", { params: { header: this.#header() } }));
  }

  saveSettings(body: Settings) {
    return guard(() => this.client.PUT("/purchasing/settings", { params: { header: this.#header() }, body }));
  }

  returns(query: { status?: ReturnStatus; supplier_id?: string; offset: number; limit: number }) {
    return guard(() => this.client.GET("/purchasing/returns", { params: { header: this.#header(), query } }));
  }

  return(id: string) {
    return guard(() =>
      this.client.GET("/purchasing/returns/{return_id}", {
        params: { header: this.#header(), path: { return_id: id } },
      }),
    );
  }

  createReturn(id: string, body: ReturnBody) {
    return guard(() =>
      this.client.POST("/purchasing/returns", {
        params: { header: { ...this.#header(), "Idempotency-Key": id } },
        body: { id, ...body },
      }),
    );
  }

  setReturn(id: string, body: ReturnBody) {
    return guard(() =>
      this.client.PUT("/purchasing/returns/{return_id}", {
        params: { header: this.#header(), path: { return_id: id } },
        body: { id, ...body },
      }),
    );
  }

  sendReturn(id: string, settlement: Settlement) {
    return guard(() =>
      this.client.POST("/purchasing/returns/{return_id}/send", {
        // One key per return: sending twice is the same send.
        params: { header: { ...this.#header(), "Idempotency-Key": `${id}:send` }, path: { return_id: id } },
        body: { settlement },
      }),
    );
  }

  cancelReturn(id: string) {
    return guard(() =>
      this.client.POST("/purchasing/returns/{return_id}/cancel", {
        params: { header: { ...this.#header(), "Idempotency-Key": `${id}:cancel` }, path: { return_id: id } },
      }),
    );
  }

  invoiceConfig() {
    return guard(() =>
      this.client.GET("/purchasing/invoice-scans/config", { params: { header: this.#header() } }),
    );
  }

  invoiceScans(query: { status?: InvoiceStatus; offset: number; limit: number }) {
    return guard(() =>
      this.client.GET("/purchasing/invoice-scans", { params: { header: this.#header(), query } }),
    );
  }

  /** The id is made by the caller (UUIDv7) and doubles as the Idempotency-Key: a retried upload is the same scan. */
  uploadInvoice(file: File, id: string) {
    return guard(() =>
      this.client.POST("/purchasing/invoice-scans", {
        params: { header: { ...this.#header(), "Idempotency-Key": id } },
        // The contract types the file as a string; the multipart body is built here.
        body: { file: file as unknown as string, id },
        bodySerializer: () => {
          const form = new FormData();
          form.append("id", id);
          form.append("file", file, file.name);
          return form;
        },
      }),
    );
  }

  invoiceScan(id: string) {
    return guard(() =>
      this.client.GET("/purchasing/invoice-scans/{scan_id}", {
        params: { header: this.#header(), path: { scan_id: id } },
      }),
    );
  }

  saveInvoice(id: string, body: InvoiceReviewBody) {
    return guard(() =>
      this.client.PUT("/purchasing/invoice-scans/{scan_id}", {
        params: { header: this.#header(), path: { scan_id: id } },
        body,
      }),
    );
  }

  /** Makes a DRAFT purchase order; the order id is the Idempotency-Key, so a second press returns the same order. */
  convertInvoice(
    id: string,
    body: { order_id: string; outlet_id: string; expected_date?: string | null; note?: string | null },
  ) {
    return guard(() =>
      this.client.POST("/purchasing/invoice-scans/{scan_id}/order", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.order_id }, path: { scan_id: id } },
        body,
      }),
    );
  }

  discardInvoice(id: string) {
    return guard(() =>
      this.client.POST("/purchasing/invoice-scans/{scan_id}/discard", {
        params: { header: { ...this.#header(), "Idempotency-Key": `${id}:discard` }, path: { scan_id: id } },
      }),
    );
  }

  /** An object URL of the uploaded file or its thumbnail, or null when it cannot be read. The caller revokes it. */
  async invoiceFileUrl(id: string, thumb: boolean): Promise<string | null> {
    try {
      const params = { header: this.#header(), path: { scan_id: id } };
      const answer = thumb
        ? await this.client.GET("/purchasing/invoice-scans/{scan_id}/thumb", { params, parseAs: "blob" })
        : await this.client.GET("/purchasing/invoice-scans/{scan_id}/file", { params, parseAs: "blob" });
      if (!answer.response.ok || !(answer.data instanceof Blob)) return null;
      return URL.createObjectURL(answer.data);
    } catch {
      return null;
    }
  }

  credits(query: { supplier_id?: string; only_open: boolean; offset: number; limit: number }) {
    return guard(() => this.client.GET("/purchasing/credits", { params: { header: this.#header(), query } }));
  }

  applyCredit(billId: string, body: { id: string; credit_id: string; amount: number }) {
    return guard(() =>
      this.client.POST("/purchasing/bills/{bill_id}/credits", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id }, path: { bill_id: billId } },
        body,
      }),
    );
  }

  report(query: ReportQuery) {
    return guard(() => this.client.GET("/purchasing/report", { params: { header: this.#header(), query } }));
  }

  reportFile(query: ReportQuery, format: "xlsx" | "csv"): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/purchasing/report/export", {
          params: { header: this.#header(), query: { ...query, format } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  supplierTemplate(format: "xlsx" | "csv"): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/purchasing/suppliers/imports/template", {
          params: { header: this.#header(), query: { format } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  exportSuppliers(format: "xlsx" | "csv", includeArchived: boolean): Promise<Result<Blob>> {
    return guard(
      () =>
        this.client.GET("/purchasing/suppliers/export", {
          params: { header: this.#header(), query: { format, include_archived: includeArchived } },
          parseAs: "blob",
        }) as Promise<Fetched<Blob>>,
    );
  }

  importSuppliers(
    file: File,
    options: { mode: ImportMode; dryRun: boolean; onExisting: OnExisting; key: string },
  ): Promise<Result<SupplierImportResult>> {
    return guard(() =>
      this.client.POST("/purchasing/suppliers/imports", {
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

/** One Indonesian sentence for a refused call. */
export function purchasingProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.purchasing.errors },
    { forbidden: messages.purchasing.errors.forbidden },
  );
}
