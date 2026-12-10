import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Station = Schemas["KitchenStation"];
export type StationCreate = Schemas["KitchenStationCreate"];
export type StationPatch = Schemas["KitchenStationPatch"];
export type KitchenSummary = Schemas["KitchenSummary"];

/** Calls of the module fnb.kitchen. A station id is made by the caller and doubles as the Idempotency-Key. */
export class KitchenApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  stations() {
    return guard(() => this.client.GET("/fnb/kitchen/stations", { params: { header: this.#header() } }));
  }

  createStation(body: StationCreate) {
    return guard(() =>
      this.client.POST("/fnb/kitchen/stations", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  updateStation(id: string, body: StationPatch) {
    return guard(() =>
      this.client.PATCH("/fnb/kitchen/stations/{station_id}", {
        params: { header: this.#header(), path: { station_id: id } },
        body,
      }),
    );
  }

  summary() {
    return guard(() =>
      this.client.GET("/fnb/kitchen/summary", { params: { header: this.#header(), query: {} } }),
    );
  }
}

/** One Indonesian sentence for a refused call. */
export function kitchenProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.kitchen.errors },
    { forbidden: messages.kitchen.errors.forbidden },
  );
}

/** `4 mnt 30 dtk`, `12 mnt`, `1 j 05 mnt`: waiting times as a person says them. */
export function waitText(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return `${s} dtk`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} mnt`;
  return `${Math.floor(m / 60)} j ${String(m % 60).padStart(2, "0")} mnt`;
}
