// Calls of the module sales.storefront: the public shop (no sign-in) and the owner's admin. Never throws: every failure is
// a state the page can show.
import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard, guardEmpty, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Shop = Schemas["PublicStore"];
export type ShopProduct = Schemas["PublicStoreProduct"];
export type ShopQuote = Schemas["PublicStoreQuote"];
export type ShopOption = Schemas["PublicStoreShippingOption"];
export type ShopLinks = Schemas["PublicStoreLinks"];
export type Tracking = Schemas["PublicStoreOrder"];
export type Settings = Schemas["StorefrontSettings"];
export type Overview = Schemas["StorefrontOverview"];
export type CatalogProduct = Schemas["StorefrontCatalogProduct"];
export type Rate = Schemas["StorefrontRate"];
export type OrderRow = Schemas["StorefrontOrderRow"];
export type OrderDetail = Schemas["StorefrontOrderDetail"];
export type OrderAction = Schemas["StorefrontOrderAction"];
export type AdminLink = Schemas["StorefrontLink"];
export type LinkInput = Schemas["StorefrontLinkInput"];

export interface Line {
  variant_id: string;
  qty: number;
}

/** A 22-character URL-safe token the buyer's browser makes: the only key to the tracking page. */
export function newToken(): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return btoa(String.fromCharCode(...bytes))
    .replaceAll("+", "-")
    .replaceAll("/", "_")
    .replaceAll("=", "");
}

/** Public calls: no credential, no cookie. */
export class ShopApi {
  constructor(private readonly client: ApiClient) {}

  shop(slug: string) {
    return guard(() => this.client.GET("/public/store/{slug}", { params: { path: { slug } } }));
  }
  links(slug: string) {
    return guard(() => this.client.GET("/public/store/{slug}/links", { params: { path: { slug } } }));
  }
  click(slug: string, linkId: string) {
    return guardEmpty(() =>
      this.client.POST("/public/store/{slug}/links/{link_id}/click", {
        params: { path: { slug, link_id: linkId } },
      }),
    );
  }
  quote(slug: string, body: Schemas["PublicStoreQuoteInput"]) {
    return guard(() => this.client.POST("/public/store/{slug}/quote", { params: { path: { slug } }, body }));
  }
  place(slug: string, body: Schemas["PublicStoreOrderInput"]) {
    return guard(() => this.client.POST("/public/store/{slug}/orders", { params: { path: { slug } }, body }));
  }
  track(token: string) {
    return guard(() => this.client.GET("/public/store-orders/{token}", { params: { path: { token } } }));
  }
  simulatePay(token: string) {
    return guard(() =>
      this.client.POST("/public/store-orders/{token}/simulate-pay", { params: { path: { token } } }),
    );
  }
}

/** The owner's calls. */
export class StorefrontApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #h() {
    return { "X-Business-Id": this.business() ?? "" };
  }
  overview() {
    return guard(() => this.client.GET("/storefront", { params: { header: this.#h() } }));
  }
  saveSettings(body: Settings) {
    return guard(() => this.client.PUT("/storefront/settings", { params: { header: this.#h() }, body }));
  }
  products() {
    return guard(() => this.client.GET("/storefront/products", { params: { header: this.#h() } }));
  }
  setProduct(productId: string, body: Schemas["StorefrontProductInput"]) {
    return guardEmpty(() =>
      this.client.PUT("/storefront/products/{product_id}", {
        params: { header: this.#h(), path: { product_id: productId } },
        body,
      }),
    );
  }
  rates() {
    return guard(() => this.client.GET("/storefront/rates", { params: { header: this.#h() } }));
  }
  addRate(body: Schemas["StorefrontRateInput"]) {
    return guard(() => this.client.POST("/storefront/rates", { params: { header: this.#h() }, body }));
  }
  removeRate(id: string) {
    return guardEmpty(() =>
      this.client.DELETE("/storefront/rates/{rate_id}", {
        params: { header: this.#h(), path: { rate_id: id } },
      }),
    );
  }
  orders(status?: string) {
    return guard(() =>
      this.client.GET("/storefront/orders", {
        params: { header: this.#h(), query: status ? ({ status } as never) : {} },
      }),
    );
  }
  order(id: string) {
    return guard(() =>
      this.client.GET("/storefront/orders/{order_id}", {
        params: { header: this.#h(), path: { order_id: id } },
      }),
    );
  }
  act(id: string, body: OrderAction) {
    return guard(() =>
      this.client.POST("/storefront/orders/{order_id}/actions", {
        params: { header: this.#h(), path: { order_id: id } },
        body,
      }),
    );
  }
  simulateCourier(id: string, status: Schemas["StorefrontCourierSimulation"]["status"]) {
    return guard(() =>
      this.client.POST("/storefront/orders/{order_id}/simulate-courier", {
        params: { header: this.#h(), path: { order_id: id } },
        body: { status },
      }),
    );
  }
  links() {
    return guard(() => this.client.GET("/storefront/links", { params: { header: this.#h() } }));
  }
  addLink(body: LinkInput) {
    return guard(() => this.client.POST("/storefront/links", { params: { header: this.#h() }, body }));
  }
  removeLink(id: string) {
    return guardEmpty(() =>
      this.client.DELETE("/storefront/links/{link_id}", {
        params: { header: this.#h(), path: { link_id: id } },
      }),
    );
  }
}

export type { Result };

/** One Indonesian sentence for a refused call (public and admin). */
export function storeProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.storefront.errors },
    { forbidden: messages.storefront.errors.forbidden, notFound: messages.storefront.errors.store_not_found },
  );
}
