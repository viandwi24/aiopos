import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Shop = Schemas["MarketplaceShop"];
export type Listing = Schemas["MarketplaceListing"];
export type VariantRef = Schemas["MarketplaceVariantRef"];
export type Push = Schemas["MarketplacePush"];
export type MarketOrder = Schemas["MarketplaceOrder"];
export type MarketReport = Schemas["MarketplaceReport"];

export interface ShopPatch {
  name?: string;
  outlet_id?: string;
  buffer_qty?: number;
  fee_bp?: number;
  archived?: boolean;
}

/** Calls of the module sales.marketplace. Ids are made by the caller (UUIDv7). */
export class MarketplaceApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  shops() {
    return guard(() => this.client.GET("/marketplace/shops", { params: { header: this.#header() } }));
  }

  connect(body: { id: string; name: string; outlet_id: string; buffer_qty: number; fee_bp: number }) {
    return guard(() => this.client.POST("/marketplace/shops", { params: { header: this.#header() }, body }));
  }

  updateShop(id: string, body: ShopPatch) {
    return guard(() =>
      this.client.PATCH("/marketplace/shops/{shop_id}", {
        params: { header: this.#header(), path: { shop_id: id } },
        body,
      }),
    );
  }

  listings(shopId: string) {
    return guard(() =>
      this.client.GET("/marketplace/shops/{shop_id}/listings", {
        params: { header: this.#header(), path: { shop_id: shopId } },
      }),
    );
  }

  addListing(shopId: string, body: { id: string; listing_ref: string; title: string; sku?: string }) {
    return guard(() =>
      this.client.POST("/marketplace/shops/{shop_id}/listings", {
        params: { header: this.#header(), path: { shop_id: shopId } },
        body,
      }),
    );
  }

  importListings(shopId: string) {
    return guard(() =>
      this.client.POST("/marketplace/shops/{shop_id}/listings/import", {
        params: { header: this.#header(), path: { shop_id: shopId } },
      }),
    );
  }

  autoMap(shopId: string) {
    return guard(() =>
      this.client.POST("/marketplace/shops/{shop_id}/listings/auto-map", {
        params: { header: this.#header(), path: { shop_id: shopId } },
      }),
    );
  }

  map(listingId: string, variantId: string | null) {
    return guard(() =>
      this.client.PUT("/marketplace/listings/{listing_id}/mapping", {
        params: { header: this.#header(), path: { listing_id: listingId } },
        body: { variant_id: variantId },
      }),
    );
  }

  setSync(listingId: string, enabled: boolean) {
    return guard(() =>
      this.client.PATCH("/marketplace/listings/{listing_id}", {
        params: { header: this.#header(), path: { listing_id: listingId } },
        body: { sync_enabled: enabled },
      }),
    );
  }

  pushNow(listingId: string) {
    return guard(() =>
      this.client.POST("/marketplace/listings/{listing_id}/push", {
        params: { header: this.#header(), path: { listing_id: listingId } },
      }),
    );
  }

  pushes(listingId: string) {
    return guard(() =>
      this.client.GET("/marketplace/listings/{listing_id}/pushes", {
        params: { header: this.#header(), path: { listing_id: listingId } },
      }),
    );
  }

  variants(q: string) {
    return guard(() =>
      this.client.GET("/marketplace/variants", {
        params: { header: this.#header(), query: q === "" ? {} : { q } },
      }),
    );
  }

  orders(cursor: string | null) {
    return guard(() =>
      this.client.GET("/marketplace/orders", {
        params: { header: this.#header(), query: { limit: 30, ...(cursor ? { cursor } : {}) } },
      }),
    );
  }

  report(from: string, to: string) {
    return guard(() =>
      this.client.GET("/marketplace/report", { params: { header: this.#header(), query: { from, to } } }),
    );
  }

  simulate(body: {
    shop_id: string;
    type?: "order.created" | "order.cancelled";
    order_ref?: string;
    lines?: { listing_ref: string; sku?: string; name: string; qty: number; unit_price: number }[];
  }) {
    return guard(() =>
      this.client.POST("/marketplace/mock/simulate", { params: { header: this.#header() }, body }),
    );
  }
}

/** One Indonesian sentence for a refused call. */
export function marketplaceProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.marketplace.errors },
    { forbidden: messages.marketplace.errors.forbidden },
  );
}
