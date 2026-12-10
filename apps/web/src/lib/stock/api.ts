import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";

export type StockLevel = Schemas["StockLevel"];
export type StockMovement = Schemas["StockMovement"];
export type StockCount = Schemas["StockCount"];
export type StockCountLine = Schemas["StockCountLine"];
export type StockReason = Schemas["StockReason"];
export type StockAdjustReason = Schemas["StockAdjustReason"];
export type CountStatus = StockCount["status"];
export type StockTransfer = Schemas["StockTransfer"];
export type StockTransferLine = Schemas["StockTransferLine"];
export type TransferStatus = StockTransfer["status"];

export interface AdjustBody {
  id: string;
  outlet_id: string;
  variant_id: string;
  qty_delta: string;
  reason: StockAdjustReason;
  note?: string;
}

export interface MovementQuery {
  outlet_id?: string;
  variant_id?: string;
  reason?: StockReason;
}

/** Pages read by `allLevels` at most; 200 rows each, far beyond a small shop's catalog. */
const MAX_LEVEL_PAGES = 25;

/** Calls of the stock screens (CORE-28, CORE-29). Ids are made by the caller and double as the Idempotency-Key. */
export class StockApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  levels(query: { outlet_id?: string; variant_id?: string }, cursor: string | null) {
    return guard(() =>
      this.client.GET("/stock/levels", {
        params: {
          header: this.#header(),
          query: { ...query, ...(cursor ? { cursor } : {}), limit: 200 },
        },
      }),
    );
  }

  /**
   * Every level of an outlet (or of every outlet in scope), page after page, so search and the category filter
   * answer at once. `truncated` says the page cap was hit.
   */
  async allLevels(outletId: string | null): Promise<Result<{ items: StockLevel[]; truncated: boolean }>> {
    const items: StockLevel[] = [];
    let cursor: string | null = null;
    for (let page = 0; page < MAX_LEVEL_PAGES; page++) {
      const result = await this.levels(outletId ? { outlet_id: outletId } : {}, cursor);
      if (!result.ok) return result;
      items.push(...result.data.items);
      cursor = result.data.next_cursor ?? null;
      if (cursor === null) return { ok: true, data: { items, truncated: false }, etag: null };
    }
    return { ok: true, data: { items, truncated: true }, etag: null };
  }

  movements(query: MovementQuery, cursor: string | null) {
    return guard(() =>
      this.client.GET("/stock/movements", {
        params: { header: this.#header(), query: { ...query, ...(cursor ? { cursor } : {}), limit: 50 } },
      }),
    );
  }

  adjust(body: AdjustBody) {
    return guard(() =>
      this.client.POST("/stock/adjustments", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  setMinStock(variantId: string, minStock: string | null) {
    return guard(() =>
      this.client.PUT("/stock/variants/{variant_id}/min-stock", {
        params: { header: this.#header(), path: { variant_id: variantId } },
        body: { min_stock: minStock },
      }),
    );
  }

  counts(query: { outlet_id?: string; status?: CountStatus; limit?: number }, cursor: string | null) {
    return guard(() =>
      this.client.GET("/stock/counts", {
        params: { header: this.#header(), query: { limit: 50, ...query, ...(cursor ? { cursor } : {}) } },
      }),
    );
  }

  startCount(body: { id: string; outlet_id: string; note?: string }) {
    return guard(() =>
      this.client.POST("/stock/counts", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  count(id: string) {
    return guard(() =>
      this.client.GET("/stock/counts/{count_id}", {
        params: { header: this.#header(), path: { count_id: id } },
      }),
    );
  }

  setLines(id: string, lines: { variant_id: string; counted_qty: string | null }[]) {
    return guard(() =>
      this.client.PUT("/stock/counts/{count_id}/lines", {
        params: { header: this.#header(), path: { count_id: id } },
        body: { lines },
      }),
    );
  }

  /** `key` is kept for the whole finish attempt, so a retry after a dropped answer is the same finish. */
  finish(id: string, key: string) {
    return guard(() =>
      this.client.POST("/stock/counts/{count_id}/finish", {
        params: { header: { ...this.#header(), "Idempotency-Key": key }, path: { count_id: id } },
      }),
    );
  }

  cancel(id: string) {
    return guard(() =>
      this.client.POST("/stock/counts/{count_id}/cancel", {
        params: { header: this.#header(), path: { count_id: id } },
      }),
    );
  }

  // Transfers between outlets (PKG-01). The ids (transfer and receipt) are made by the caller, so a retry is the same call.
  transfers(query: { status?: TransferStatus }, cursor: string | null) {
    return guard(() =>
      this.client.GET("/stock/transfers", {
        params: { header: this.#header(), query: { limit: 50, ...query, ...(cursor ? { cursor } : {}) } },
      }),
    );
  }

  createTransfer(body: {
    id: string;
    from_outlet_id: string;
    to_outlet_id: string;
    note?: string;
    lines: { variant_id: string; qty: string }[];
  }) {
    return guard(() => this.client.POST("/stock/transfers", { params: { header: this.#header() }, body }));
  }

  transfer(id: string) {
    return guard(() =>
      this.client.GET("/stock/transfers/{transfer_id}", {
        params: { header: this.#header(), path: { transfer_id: id } },
      }),
    );
  }

  sendTransfer(id: string) {
    return guard(() =>
      this.client.POST("/stock/transfers/{transfer_id}/send", {
        params: { header: this.#header(), path: { transfer_id: id } },
      }),
    );
  }

  /** Send and receive in full in one step (PAR-23); both outlets must be in the caller's scope. */
  sendReceiveTransfer(id: string) {
    return guard(() =>
      this.client.POST("/stock/transfers/{transfer_id}/send-receive", {
        params: { header: this.#header(), path: { transfer_id: id } },
      }),
    );
  }

  receiveTransfer(
    id: string,
    body: {
      receipt_id: string;
      lines: { variant_id: string; qty: string }[];
      close_short?: boolean;
      note?: string;
    },
  ) {
    return guard(() =>
      this.client.POST("/stock/transfers/{transfer_id}/receive", {
        params: { header: this.#header(), path: { transfer_id: id } },
        body,
      }),
    );
  }

  cancelTransfer(id: string) {
    return guard(() =>
      this.client.POST("/stock/transfers/{transfer_id}/cancel", {
        params: { header: this.#header(), path: { transfer_id: id } },
      }),
    );
  }

  devices() {
    return guard(() => this.client.GET("/devices", { params: { header: this.#header(), query: {} } }));
  }

  categories() {
    return guard(() => this.client.GET("/categories", { params: { header: this.#header(), query: {} } }));
  }
}
