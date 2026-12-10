import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Area = Schemas["FnbArea"];
export type FloorTable = Schemas["FnbTable"];
export type TableNew = Schemas["FnbTableNew"];

export interface TablePatch {
  name?: string;
  sort?: number;
  seats?: number | null;
  area_id?: string | null;
}

/** Calls of the module fnb.tables. A table id doubles as the Idempotency-Key of a batch; an area id is its own. */
export class TablesApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  floor(outletId: string) {
    return guard(() =>
      this.client.GET("/fnb/floor", {
        params: { header: this.#header(), query: { outlet_id: outletId } },
      }),
    );
  }

  createArea(body: { id: string; outlet_id: string; name: string }) {
    return guard(() =>
      this.client.POST("/fnb/areas", {
        params: { header: this.#header() },
        body: { ...body, sort: 0 },
      }),
    );
  }

  archiveArea(id: string) {
    return guard(() =>
      this.client.POST("/fnb/areas/{area_id}/archive", {
        params: { header: this.#header(), path: { area_id: id } },
      }),
    );
  }

  createTables(outletId: string, items: TableNew[]) {
    return guard(() =>
      this.client.POST("/fnb/tables", {
        params: { header: { ...this.#header(), "Idempotency-Key": items[0]?.id ?? "" } },
        body: { outlet_id: outletId, items },
      }),
    );
  }

  updateTable(id: string, body: TablePatch) {
    return guard(() =>
      this.client.PATCH("/fnb/tables/{table_id}", {
        params: { header: this.#header(), path: { table_id: id } },
        body,
      }),
    );
  }

  archiveTable(id: string) {
    return guard(() =>
      this.client.POST("/fnb/tables/{table_id}/archive", {
        params: { header: this.#header(), path: { table_id: id } },
      }),
    );
  }
}

/** One Indonesian sentence for a refused call. */
export function tablesProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.tables.errors },
    { forbidden: messages.tables.errors.forbidden },
  );
}
