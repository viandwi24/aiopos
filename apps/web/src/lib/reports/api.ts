import type { ApiClient, Schemas } from "@pos/contracts";
import { type Fetched, guard, type Result } from "../api/result.js";
import { type ExportFormat, filenameFromDisposition, type ReportKey, type ReportQuery } from "./filters.js";

export type SalesSummary = Schemas["SalesSummary"];
export type ProductSalesReport = Schemas["ProductSalesReport"];
export type ProductSalesRow = Schemas["ProductSalesRow"];
export type PaymentMethodReport = Schemas["PaymentMethodReport"];
export type PaymentMethodRow = Schemas["PaymentMethodRow"];
export type MdrReport = Schemas["MdrReport"];
export type MdrRow = Schemas["MdrRow"];
export type ShiftCashierReport = Schemas["ShiftCashierReport"];
export type ShiftReportRow = Schemas["ShiftReportRow"];
export type CashierReportRow = Schemas["CashierReportRow"];
export type ReceivableReport = Schemas["ReceivableReport"];
export type ReceivableReportRow = Schemas["ReceivableReportRow"];
export type CustomerReport = Schemas["CustomerReport"];
export type CustomerReportRow = Schemas["CustomerReportRow"];
export type CategorySalesReport = Schemas["CategorySalesReport"];
export type VoidRefundReport = Schemas["VoidRefundReport"];
export type ChargeReport = Schemas["ChargeReport"];
export type ChargeRow = Schemas["ChargeRow"];
export type VoidRefundEntry = Schemas["VoidRefundEntry"];
export type VisitorReport = Schemas["VisitorReport"];
export type VisitorRow = Schemas["VisitorRow"];
export type VisitorGroup = VisitorReport["group"];
export type OutletComparison = Schemas["OutletComparison"];
export type OutletComparisonRow = Schemas["OutletComparisonRow"];
export type ProfitLossReport = Schemas["ProfitLossReport"];
export type LoyaltyPointsReport = Schemas["LoyaltyPointsReport"];
export type LoyaltyPointsMember = Schemas["LoyaltyPointsMember"];
export type PromoUsageReport = Schemas["PromoUsageReport"];
export type PromoUsageRow = Schemas["PromoUsageRow"];
export type StockValueReport = Schemas["StockValueReport"];
export type StockValueRow = Schemas["StockValueRow"];

/** The five standard reports (CORE-31, `report.view`) and their export (US-132), on the typed client. */
export class ReportsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  salesSummary(query: ReportQuery): Promise<Result<SalesSummary>> {
    return guard(() =>
      this.client.GET("/reports/sales-summary", { params: { header: this.#header(), query } }),
    );
  }

  salesByProduct(query: ReportQuery): Promise<Result<ProductSalesReport>> {
    return guard(() =>
      this.client.GET("/reports/sales-by-product", { params: { header: this.#header(), query } }),
    );
  }

  paymentMethods(query: ReportQuery): Promise<Result<PaymentMethodReport>> {
    return guard(() =>
      this.client.GET("/reports/payment-methods", { params: { header: this.#header(), query } }),
    );
  }

  mdr(query: ReportQuery): Promise<Result<MdrReport>> {
    return guard(() => this.client.GET("/reports/mdr", { params: { header: this.#header(), query } }));
  }

  shiftsCashiers(query: ReportQuery): Promise<Result<ShiftCashierReport>> {
    return guard(() =>
      this.client.GET("/reports/shifts-cashiers", { params: { header: this.#header(), query } }),
    );
  }

  receivables(query: ReportQuery): Promise<Result<ReceivableReport>> {
    return guard(() =>
      this.client.GET("/reports/receivables", { params: { header: this.#header(), query } }),
    );
  }

  /** What each customer bought in the range (PAR-04). */
  customers(query: ReportQuery): Promise<Result<CustomerReport>> {
    return guard(() => this.client.GET("/reports/customers", { params: { header: this.#header(), query } }));
  }

  /** Sales per category, the per-category rows of the per-product report (PAR-08). */
  salesByCategory(query: ReportQuery): Promise<Result<CategorySalesReport>> {
    return guard(() =>
      this.client.GET("/reports/sales-by-category", { params: { header: this.#header(), query } }),
    );
  }

  /** Refunds and voids as a list with their reasons and who did them (PAR-08). */
  refundsVoids(query: ReportQuery): Promise<Result<VoidRefundReport>> {
    return guard(() =>
      this.client.GET("/reports/refunds-voids", { params: { header: this.#header(), query } }),
    );
  }

  /** Tax collected per tax (PAR-16). */
  taxes(query: ReportQuery): Promise<Result<ChargeReport>> {
    return guard(() => this.client.GET("/reports/taxes", { params: { header: this.#header(), query } }));
  }

  /** Extra fees collected per fee (PAR-16). */
  fees(query: ReportQuery): Promise<Result<ChargeReport>> {
    return guard(() => this.client.GET("/reports/fees", { params: { header: this.#header(), query } }));
  }

  /** Paid orders per hour, weekday, day or month in the business zone (PAR-08). */
  visitors(query: ReportQuery, group: VisitorGroup): Promise<Result<VisitorReport>> {
    return guard(() =>
      this.client.GET("/reports/visitors", {
        params: { header: this.#header(), query: { ...query, group } },
      }),
    );
  }

  /** Laba Rugi sederhana (PAR-03): net sales, cost of goods, gross profit, other income and expenses, net profit. */
  profitLoss(query: ReportQuery): Promise<Result<ProfitLossReport>> {
    return guard(() =>
      this.client.GET("/reports/profit-loss", { params: { header: this.#header(), query } }),
    );
  }

  /** Points per customer in the range (PAR-08, module loyalty.promo; all outlets only). */
  loyaltyPoints(query: ReportQuery): Promise<Result<LoyaltyPointsReport>> {
    return guard(() =>
      this.client.GET("/reports/loyalty-points", {
        params: { header: this.#header(), query: { from: query.from, to: query.to } },
      }),
    );
  }

  /** Orders and discount per promo in the range (PAR-08, module loyalty.promo). */
  promoUsage(query: ReportQuery): Promise<Result<PromoUsageReport>> {
    return guard(() =>
      this.client.GET("/reports/promo-usage", { params: { header: this.#header(), query } }),
    );
  }

  /** Stock value now (PAR-03); the range of the filter does not matter, the outlet does. */
  stockValue(query: Pick<ReportQuery, "outlet_id">): Promise<Result<StockValueReport>> {
    return guard(() =>
      this.client.GET("/reports/stock-value", { params: { header: this.#header(), query } }),
    );
  }

  /** Outlets side by side (PKG-01): one row per outlet in scope, totals equal to the combined report. */
  outletComparison(query: ReportQuery): Promise<Result<OutletComparison>> {
    return guard(() =>
      this.client.GET("/reports/outlet-comparison", { params: { header: this.#header(), query } }),
    );
  }

  /**
   * The export is a file behind the session cookie, so it is read as a blob and saved by the page. `filename` is
   * the server's own (`Content-Disposition`, exposed by the API's CORS), null when the header could not be read.
   */
  export(
    report: ReportKey,
    query: ReportQuery,
    format: ExportFormat,
    group: VisitorGroup = "hour",
  ): Promise<Result<{ blob: Blob; filename: string | null }>> {
    return guard(async () => {
      const params = { header: this.#header() };
      // Some reports have an export path of their own (their own `sort` or `group`), the rest share one.
      let answer: Fetched<Blob>;
      switch (report) {
        case "customers":
          answer = (await this.client.GET("/reports/customers/export", {
            params: { ...params, query: { ...query, format } },
            parseAs: "blob",
          })) as Fetched<Blob>;
          break;
        case "sales-by-category":
          answer = (await this.client.GET("/reports/sales-by-category/export", {
            params: { ...params, query: { ...query, format } },
            parseAs: "blob",
          })) as Fetched<Blob>;
          break;
        case "refunds-voids":
          answer = (await this.client.GET("/reports/refunds-voids/export", {
            params: { ...params, query: { ...query, format } },
            parseAs: "blob",
          })) as Fetched<Blob>;
          break;
        case "loyalty-points":
          answer = (await this.client.GET("/reports/loyalty-points/export", {
            params: { ...params, query: { from: query.from, to: query.to, format } },
            parseAs: "blob",
          })) as Fetched<Blob>;
          break;
        case "promo-usage":
          answer = (await this.client.GET("/reports/promo-usage/export", {
            params: { ...params, query: { ...query, format } },
            parseAs: "blob",
          })) as Fetched<Blob>;
          break;
        case "taxes":
        case "fees":
          answer = (await this.client.GET(
            report === "taxes" ? "/reports/taxes/export" : "/reports/fees/export",
            {
              params: { ...params, query: { ...query, format } },
              parseAs: "blob",
            },
          )) as Fetched<Blob>;
          break;
        case "visitors":
          answer = (await this.client.GET("/reports/visitors/export", {
            params: { ...params, query: { ...query, group, format } },
            parseAs: "blob",
          })) as Fetched<Blob>;
          break;
        default:
          answer = (await this.client.GET("/reports/{report}/export", {
            params: { ...params, path: { report }, query: { ...query, format } },
            parseAs: "blob",
          })) as Fetched<Blob>;
      }
      if (answer.data === undefined) return answer as Fetched<never>;
      const filename = filenameFromDisposition(answer.response.headers.get("Content-Disposition"));
      return { ...answer, data: { blob: answer.data, filename } };
    });
  }
}
