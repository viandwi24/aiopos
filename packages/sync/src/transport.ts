// What the sync engine needs from the network. Apps build one from the typed API client
// (`@pos/contracts`); tests build one in memory. The engine never imports fetch.
import type { Schemas } from "@pos/contracts";
import type { Mutation, MutationOutcome } from "./types";

export type Change = Schemas["Change"];

export interface PushReply {
  results: MutationOutcome[];
  server_time?: string;
}

export interface PullReply {
  changes: Change[];
  cursor: number;
  has_more: boolean;
  server_time?: string;
}

export interface BootstrapReply {
  entities: Change[];
  next_page_token: string | null;
  /** Pull cursor at the moment of the snapshot; pull continues from here. */
  cursor: number;
}

export interface SyncTransport {
  push(mutations: Mutation[]): Promise<PushReply>;
  pull(cursor: number, limit: number): Promise<PullReply>;
  bootstrap(pageToken: string | null): Promise<BootstrapReply>;
}

/**
 * `offline`: no answer (no network, timeout). `auth`: 401/403, the device token is not accepted (revoked or
 * wrong). `server`: 5xx or 429, try later. `rejected`: another 4xx, retrying the same request will not help.
 */
export type TransportErrorKind = "offline" | "auth" | "server" | "rejected";

export class TransportError extends Error {
  constructor(
    readonly kind: TransportErrorKind,
    message: string = kind,
    /** Seconds from a Retry-After header, if the server sent one. */
    readonly retryAfter?: number,
  ) {
    super(message);
    this.name = "TransportError";
  }
}

/** Map an HTTP status to an error kind. Use it in the app's transport. */
export function errorFromStatus(status: number, retryAfter?: number): TransportError {
  if (status === 401 || status === 403) return new TransportError("auth", `HTTP ${status}`);
  if (status === 429 || status >= 500) return new TransportError("server", `HTTP ${status}`, retryAfter);
  return new TransportError("rejected", `HTTP ${status}`);
}
