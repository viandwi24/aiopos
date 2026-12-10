import type { ApiClient, Schemas } from "@pos/contracts";
import { guard } from "../api/result.js";

export type Customer = Schemas["Customer"];
export type CustomerDetail = Schemas["CustomerDetail"];
export type CustomerCreate = Schemas["CustomerCreate"];
export type CustomerPatch = Schemas["CustomerPatch"];
export type MemberCard = Schemas["MemberCard"];
export type Receivable = Schemas["Receivable"];
export type Repayment = Schemas["Repayment"];

export interface CustomersQuery {
  q?: string;
  with_debt?: boolean;
  phone_conflicts?: boolean;
  include_archived?: boolean;
}

export interface ReceivablesQuery {
  status?: Receivable["status"];
  customer_id?: string;
  overdue?: boolean;
  due_on_or_before?: string;
}

export interface RepaymentBody {
  id: string;
  method_code: string;
  amount: number;
  reference?: string | null;
}

/** Customers and kasbon (CORE-30, CORE-20) on the typed client; every call returns a `Result`. */
export class CustomersApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  list(query: CustomersQuery, cursor: string | null, limit = 50) {
    return guard(() =>
      this.client.GET("/customers", {
        params: { header: this.#header(), query: { ...query, ...(cursor ? { cursor } : {}), limit } },
      }),
    );
  }

  get(id: string) {
    return guard(() =>
      this.client.GET("/customers/{customer_id}", {
        params: { header: this.#header(), path: { customer_id: id } },
      }),
    );
  }

  /** The id is made in the browser: the server answers a resend with the same id with the customer it has. */
  create(body: CustomerCreate & { id: string }) {
    return guard(() =>
      this.client.POST("/customers", {
        params: { header: this.#header() },
        body,
      }),
    );
  }

  update(id: string, body: CustomerPatch) {
    return guard(() =>
      this.client.PATCH("/customers/{customer_id}", {
        params: { header: this.#header(), path: { customer_id: id } },
        body,
      }),
    );
  }

  /** The free-text address (PAR-19); empty clears it. Printed on the paper receipt when the business turns that on. */
  setAddress(id: string, address: string) {
    return guard(() =>
      this.client.PUT("/customers/{customer_id}/address", {
        params: { header: this.#header(), path: { customer_id: id } },
        body: { address },
      }),
    );
  }

  /** A new member card (PAR-23): the token shows once in the answer; an older card stops working. */
  issueMemberCard(id: string) {
    return guard(() =>
      this.client.POST("/customers/{customer_id}/member-card", {
        params: { header: this.#header(), path: { customer_id: id } },
      }),
    );
  }

  /** Moves the phone of `from` to customer `id` in one server transaction (CORE-30 phone conflict). */
  takePhone(id: string, from: string) {
    return guard(() =>
      this.client.POST("/customers/{customer_id}/phone/take", {
        params: { header: this.#header(), path: { customer_id: id } },
        body: { from_customer_id: from },
      }),
    );
  }

  archive(id: string) {
    return guard(() =>
      this.client.POST("/customers/{customer_id}/archive", {
        params: { header: this.#header(), path: { customer_id: id } },
      }),
    );
  }

  receivables(query: ReceivablesQuery, cursor: string | null, limit = 50) {
    return guard(() =>
      this.client.GET("/receivables", {
        params: { header: this.#header(), query: { ...query, ...(cursor ? { cursor } : {}), limit } },
      }),
    );
  }

  receivable(id: string) {
    return guard(() =>
      this.client.GET("/receivables/{receivable_id}", {
        params: { header: this.#header(), path: { receivable_id: id } },
      }),
    );
  }

  /** Sending the same payment id again never records it twice. */
  repay(receivableId: string, body: RepaymentBody) {
    return guard(() =>
      this.client.POST("/receivables/{receivable_id}/payments", {
        params: { header: this.#header(), path: { receivable_id: receivableId } },
        body,
      }),
    );
  }

  writeOff(receivableId: string, reason: string) {
    return guard(() =>
      this.client.POST("/receivables/{receivable_id}/write-off", {
        params: { header: this.#header(), path: { receivable_id: receivableId } },
        body: { reason },
      }),
    );
  }

  /** Open kasbon due on `date` or before (count and unpaid rest), from the owner summary (CORE-20 rule 5). */
  dueSummary(date: string) {
    return guard(() =>
      this.client.GET("/reports/owner-summary", { params: { header: this.#header(), query: { date } } }),
    ).then((r) => (r.ok ? { ...r, data: r.data.receivables_due } : r));
  }

  /** Names of the method codes; readable with report.view (`GET /payment-methods/names`), not only settings.manage. */
  paymentMethods() {
    return guard(() => this.client.GET("/payment-methods/names", { params: { header: this.#header() } }));
  }
}
