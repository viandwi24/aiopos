import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";
import type { PriceChange } from "./rules.js";

export type Channel = Schemas["OnlineChannel"];
export type ChannelReport = Schemas["OnlineReport"];
export type ReportRow = Schemas["OnlineReportRow"];

export interface ChannelPatch {
  name?: string;
  commission_bp?: number;
  payment_method_code?: string | null;
  provider_code?: string | null;
  provider_store_ref?: string | null;
  inbound_outlet_id?: string | null;
  archived?: boolean;
}

/** Calls of the module sales.online_orders. A channel id doubles as its own idempotency: a resend of a create is the same channel. */
export class OnlineApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  channels() {
    return guard(() =>
      this.client.GET("/online/channels", {
        params: { header: this.#header(), query: { include_archived: true } },
      }),
    );
  }

  createChannel(body: {
    id: string;
    name: string;
    commission_bp?: number;
    payment_method_code?: string | null;
  }) {
    return guard(() => this.client.POST("/online/channels", { params: { header: this.#header() }, body }));
  }

  createDefaults() {
    return guard(() => this.client.POST("/online/channels/defaults", { params: { header: this.#header() } }));
  }

  updateChannel(id: string, body: ChannelPatch) {
    return guard(() =>
      this.client.PATCH("/online/channels/{channel_id}", {
        params: { header: this.#header(), path: { channel_id: id } },
        body,
      }),
    );
  }

  prices(id: string) {
    return guard(() =>
      this.client.GET("/online/channels/{channel_id}/prices", {
        params: { header: this.#header(), path: { channel_id: id } },
      }),
    );
  }

  setPrices(id: string, items: PriceChange[]) {
    return guard(() =>
      this.client.PUT("/online/channels/{channel_id}/prices", {
        params: { header: this.#header(), path: { channel_id: id } },
        body: { items },
      }),
    );
  }

  report(from: string, to: string, outletId?: string) {
    return guard(() =>
      this.client.GET("/online/report", {
        params: {
          header: this.#header(),
          query: { from, to, ...(outletId ? { outlet_id: outletId } : {}) },
        },
      }),
    );
  }

  simulate(body: Schemas["OnlineSimulateInput"]) {
    return guard(() =>
      this.client.POST("/online/mock/simulate", { params: { header: this.#header() }, body }),
    );
  }
}

/** One Indonesian sentence for a refused call. */
export function onlineProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.online.errors },
    { forbidden: messages.online.errors.forbidden },
  );
}
