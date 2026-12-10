import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";
import type { Category, Product } from "./summary.js";

export type { Result };

export type CreateProduct = Schemas["CreateProductRequest"];
export type UpdateProduct = Schemas["UpdateProductRequest"];
export type CreateVariant = Schemas["CreateVariantRequest"];
export type UpdateVariant = Schemas["UpdateVariantRequest"];
export type UpdateCategory = Schemas["UpdateCategoryRequest"];

export interface ProductFilter {
  q?: string;
  categoryId?: string;
  includeArchived?: boolean;
  cursor?: string | null;
}

/** Catalog calls of the admin web (CORE-08). Ids are made here, so a retry of a create never doubles it. */
export class CatalogApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #business(): string {
    return this.business() ?? "";
  }

  listProducts(filter: ProductFilter = {}) {
    return guard(() =>
      this.client.GET("/products", {
        params: {
          header: { "X-Business-Id": this.#business() },
          query: {
            ...(filter.q ? { q: filter.q } : {}),
            ...(filter.categoryId ? { category_id: filter.categoryId } : {}),
            ...(filter.includeArchived ? { include_archived: true } : {}),
            ...(filter.cursor ? { cursor: filter.cursor } : {}),
          },
        },
      }),
    );
  }

  /** Exact SKU lookup, archived included: the warning before saving (CORE-08 acceptance 4). */
  findBySku(sku: string) {
    return guard(() =>
      this.client.GET("/products", {
        params: { header: { "X-Business-Id": this.#business() }, query: { sku, include_archived: true } },
      }),
    );
  }

  getProduct(id: string) {
    return guard(() =>
      this.client.GET("/products/{product_id}", {
        params: { header: { "X-Business-Id": this.#business() }, path: { product_id: id } },
      }),
    );
  }

  createProduct(body: CreateProduct) {
    return guard(() =>
      this.client.POST("/products", {
        params: { header: { "X-Business-Id": this.#business(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  updateProduct(id: string, body: UpdateProduct, etag: string | null) {
    return guard(() =>
      this.client.PATCH("/products/{product_id}", {
        params: {
          header: { "X-Business-Id": this.#business(), ...(etag ? { "If-Match": etag } : {}) },
          path: { product_id: id },
        },
        body,
      }),
    );
  }

  // Price per outlet (PKG-01): overrides of a variant's price at one outlet.
  outletPrices(productId: string) {
    return guard(() =>
      this.client.GET("/products/{product_id}/outlet-prices", {
        params: { header: { "X-Business-Id": this.#business() }, path: { product_id: productId } },
      }),
    );
  }

  setOutletPrice(productId: string, variantId: string, outletId: string, price: number) {
    return guard(() =>
      this.client.PUT("/products/{product_id}/variants/{variant_id}/outlet-prices/{outlet_id}", {
        params: {
          header: { "X-Business-Id": this.#business() },
          path: { product_id: productId, variant_id: variantId, outlet_id: outletId },
        },
        body: { price },
      }),
    );
  }

  clearOutletPrice(productId: string, variantId: string, outletId: string) {
    return guard(() =>
      this.client.DELETE("/products/{product_id}/variants/{variant_id}/outlet-prices/{outlet_id}", {
        params: {
          header: { "X-Business-Id": this.#business() },
          path: { product_id: productId, variant_id: variantId, outlet_id: outletId },
        },
      }),
    );
  }

  createVariant(productId: string, body: CreateVariant) {
    return guard(() =>
      this.client.POST("/products/{product_id}/variants", {
        params: {
          header: { "X-Business-Id": this.#business(), "Idempotency-Key": body.id },
          path: { product_id: productId },
        },
        body,
      }),
    );
  }

  updateVariant(productId: string, variantId: string, body: UpdateVariant, etag: string | null) {
    return guard(() =>
      this.client.PATCH("/products/{product_id}/variants/{variant_id}", {
        params: {
          header: { "X-Business-Id": this.#business(), ...(etag ? { "If-Match": etag } : {}) },
          path: { product_id: productId, variant_id: variantId },
        },
        body,
      }),
    );
  }

  listCategories(includeArchived = false) {
    return guard(() =>
      this.client.GET("/categories", {
        params: {
          header: { "X-Business-Id": this.#business() },
          query: includeArchived ? { include_archived: true } : {},
        },
      }),
    );
  }

  createCategory(id: string, name: string) {
    return guard(() =>
      this.client.POST("/categories", {
        params: { header: { "X-Business-Id": this.#business(), "Idempotency-Key": id } },
        body: { id, name, sort: 0 },
      }),
    );
  }

  updateCategory(id: string, body: UpdateCategory) {
    return guard(() =>
      this.client.PATCH("/categories/{category_id}", {
        params: { header: { "X-Business-Id": this.#business() }, path: { category_id: id } },
        body,
      }),
    );
  }
}

export type { Category, Product };
