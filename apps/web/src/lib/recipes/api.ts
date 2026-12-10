import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Ingredient = Schemas["FnbIngredient"];
export type Movement = Schemas["FnbMovement"];
export type Recipe = Schemas["FnbRecipe"];
export type HppRow = Schemas["FnbHppRow"];
export type Unit = Schemas["FnbUnit"];
export type MoveKind = "receive" | "adjustment" | "count";

export interface NewIngredient {
  id: string;
  name: string;
  unit: Unit;
  cost_per_k: number;
  min_qty: number;
  initial_qty: number;
}

export interface IngredientPatch {
  name?: string;
  cost_per_k?: number;
  min_qty?: number;
  archived?: boolean;
}

/** Calls of the module fnb.recipes. Ids are made by the caller and double as the Idempotency-Key. */
export class RecipesApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  ingredients(opts: { lowOnly?: boolean; includeArchived?: boolean } = {}) {
    return guard(() =>
      this.client.GET("/fnb/ingredients", {
        params: {
          header: this.#header(),
          query: { low_only: opts.lowOnly ?? false, include_archived: opts.includeArchived ?? false },
        },
      }),
    );
  }

  createIngredient(body: NewIngredient) {
    return guard(() =>
      this.client.POST("/fnb/ingredients", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  updateIngredient(id: string, body: IngredientPatch) {
    return guard(() =>
      this.client.PATCH("/fnb/ingredients/{ingredient_id}", {
        params: { header: this.#header(), path: { ingredient_id: id } },
        body,
      }),
    );
  }

  movements(query: { ingredient_id?: string; offset: number; limit: number }) {
    return guard(() =>
      this.client.GET("/fnb/ingredient-movements", {
        params: { header: this.#header(), query },
      }),
    );
  }

  record(body: { id: string; ingredient_id: string; kind: MoveKind; qty: number; note?: string }) {
    return guard(() =>
      this.client.POST("/fnb/ingredient-movements", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  recipe(variantId: string) {
    return guard(() =>
      this.client.GET("/fnb/recipes/{variant_id}", {
        params: { header: this.#header(), path: { variant_id: variantId } },
      }),
    );
  }

  setRecipe(variantId: string, lines: { ingredient_id: string; qty: number }[]) {
    return guard(() =>
      this.client.PUT("/fnb/recipes/{variant_id}", {
        params: { header: this.#header(), path: { variant_id: variantId } },
        body: { lines },
      }),
    );
  }

  hpp() {
    return guard(() => this.client.GET("/fnb/hpp", { params: { header: this.#header() } }));
  }
}

/** One Indonesian sentence for a refused call. */
export function recipesProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.recipes.errors },
    { forbidden: messages.recipes.errors.forbidden },
  );
}
