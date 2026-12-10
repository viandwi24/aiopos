import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Settings = Schemas["BroadcastSettings"];
export type Summary = Schemas["BroadcastSummary"];
export type Segment = Schemas["BroadcastSegment"];
export type Campaign = Schemas["BroadcastCampaign"];
export type CampaignCreate = Schemas["BroadcastCampaignCreate"];
export type Recipient = Schemas["BroadcastRecipient"];
export type Consent = Schemas["BroadcastConsent"];
export type PublicConsent = Schemas["BroadcastPublicConsent"];
export type RecipientStatus = Recipient["status"];

/** Calls of the module crm.broadcast. Ids are made by the caller (UUIDv7). */
export class BroadcastApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  settings() {
    return guard(() => this.client.GET("/broadcast/settings", { params: { header: this.#header() } }));
  }

  saveSettings(body: { consent_wording: string; footer: string }) {
    return guard(() => this.client.PUT("/broadcast/settings", { params: { header: this.#header() }, body }));
  }

  summary() {
    return guard(() => this.client.GET("/broadcast/summary", { params: { header: this.#header() } }));
  }

  preview(segment: Segment) {
    return guard(() =>
      this.client.POST("/broadcast/segments/preview", {
        params: { header: this.#header() },
        body: { segment },
      }),
    );
  }

  campaigns() {
    return guard(() => this.client.GET("/broadcast/campaigns", { params: { header: this.#header() } }));
  }

  campaign(id: string) {
    return guard(() =>
      this.client.GET("/broadcast/campaigns/{campaign_id}", {
        params: { header: this.#header(), path: { campaign_id: id } },
      }),
    );
  }

  create(body: CampaignCreate) {
    return guard(() =>
      this.client.POST("/broadcast/campaigns", { params: { header: this.#header() }, body }),
    );
  }

  send(id: string) {
    return guard(() =>
      this.client.POST("/broadcast/campaigns/{campaign_id}/send", {
        params: { header: this.#header(), path: { campaign_id: id } },
      }),
    );
  }

  cancel(id: string) {
    return guard(() =>
      this.client.POST("/broadcast/campaigns/{campaign_id}/cancel", {
        params: { header: this.#header(), path: { campaign_id: id } },
      }),
    );
  }

  recipients(id: string, status: RecipientStatus | null, cursor: string | null) {
    return guard(() =>
      this.client.GET("/broadcast/campaigns/{campaign_id}/recipients", {
        params: {
          header: this.#header(),
          path: { campaign_id: id },
          query: { limit: 50, ...(status ? { status } : {}), ...(cursor ? { cursor } : {}) },
        },
      }),
    );
  }

  /** One recipient with a wa.me link made from the consent as it is right now (called when the link is tapped). */
  recipient(campaignId: string, recipientId: string) {
    return guard(() =>
      this.client.GET("/broadcast/campaigns/{campaign_id}/recipients/{recipient_id}", {
        params: { header: this.#header(), path: { campaign_id: campaignId, recipient_id: recipientId } },
      }),
    );
  }

  markSent(campaignId: string, recipientId: string) {
    return guard(() =>
      this.client.POST("/broadcast/campaigns/{campaign_id}/recipients/{recipient_id}/mark-sent", {
        params: { header: this.#header(), path: { campaign_id: campaignId, recipient_id: recipientId } },
      }),
    );
  }

  simulate(recipientId: string, type: "delivered" | "read" | "failed" | "stop") {
    return guard(() =>
      this.client.POST("/broadcast/mock/simulate", {
        params: { header: this.#header() },
        body: { recipient_id: recipientId, type },
      }),
    );
  }

  consent(customerId: string) {
    return guard(() =>
      this.client.GET("/broadcast/customers/{customer_id}/consent", {
        params: { header: this.#header(), path: { customer_id: customerId } },
      }),
    );
  }

  recordConsent(customerId: string, action: "opt_in" | "opt_out") {
    return guard(() =>
      this.client.POST("/broadcast/customers/{customer_id}/consent", {
        params: { header: this.#header(), path: { customer_id: customerId } },
        body: { action },
      }),
    );
  }
}

/** One Indonesian sentence for a refused call. */
export function broadcastProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.broadcast.errors },
    { forbidden: messages.broadcast.errors.forbidden },
  );
}
