import type { CatalogApi } from "./api.js";
import { type ApiProblem, problemText } from "./errors.js";
import type { Category, Product } from "./summary.js";

/** State of the product list: search, category filter, archived toggle, paging. Calls go through CatalogApi. */
export class CatalogStore {
  products = $state<Product[]>([]);
  categories = $state<Category[]>([]);
  query = $state("");
  categoryId = $state("");
  showArchived = $state(false);
  loading = $state(false);
  loaded = $state(false);
  nextCursor = $state<string | null>(null);
  error = $state<string | null>(null);

  // A slow answer to an old search must not replace the answer to the newer one.
  #run = 0;

  constructor(private readonly api: CatalogApi) {}

  get filtered(): boolean {
    return this.query.trim() !== "" || this.categoryId !== "";
  }

  categoryName(id: string | null): string | null {
    if (id === null) return null;
    return this.categories.find((c) => c.id === id)?.name ?? null;
  }

  /** First page again with the current filters. */
  async refresh(): Promise<void> {
    const run = ++this.#run;
    this.loading = true;
    this.error = null;
    const result = await this.api.listProducts({
      q: this.query.trim(),
      categoryId: this.categoryId,
      includeArchived: this.showArchived,
    });
    if (run !== this.#run) return;
    this.loading = false;
    this.loaded = true;
    if (!result.ok) {
      this.error = problemText(result.problem);
      return;
    }
    this.products = result.data.items ?? [];
    this.nextCursor = result.data.next_cursor ?? null;
  }

  async more(): Promise<void> {
    if (this.nextCursor === null || this.loading) return;
    const run = ++this.#run;
    this.loading = true;
    const result = await this.api.listProducts({
      q: this.query.trim(),
      categoryId: this.categoryId,
      includeArchived: this.showArchived,
      cursor: this.nextCursor,
    });
    if (run !== this.#run) return;
    this.loading = false;
    if (!result.ok) {
      this.error = problemText(result.problem);
      return;
    }
    this.products = [...this.products, ...(result.data.items ?? [])];
    this.nextCursor = result.data.next_cursor ?? null;
  }

  async loadCategories(): Promise<ApiProblem | null> {
    const result = await this.api.listCategories(true);
    if (!result.ok) return result.problem;
    this.categories = result.data.items ?? [];
    return null;
  }

  /** Put a saved product into the list at once, so the screen does not wait for another fetch. */
  put(product: Product): void {
    const index = this.products.findIndex((p) => p.id === product.id);
    const hidden = product.archived && !this.showArchived;
    if (index === -1) {
      if (!hidden) this.products = [product, ...this.products];
      return;
    }
    this.products = hidden
      ? this.products.filter((p) => p.id !== product.id)
      : this.products.map((p) => (p.id === product.id ? product : p));
  }

  putCategory(category: Category): void {
    const index = this.categories.findIndex((c) => c.id === category.id);
    this.categories =
      index === -1
        ? [...this.categories, category]
        : this.categories.map((c) => (c.id === category.id ? category : c));
  }
}
