// Typed API client. Types come from docs/architecture/openapi.yaml via `bun run gen`
// (docs/decisions/0017-openapi-codegen.md). This is the only place a client is made;
// apps wrap it in their own src/lib/api/ module.
import createClient, { type ClientOptions } from "openapi-fetch";
import type { components, paths } from "../gen/api";

export type { components, paths };
export type Schemas = components["schemas"];

export type ApiClient = ReturnType<typeof createApiClient>;

/** `baseUrl` is the API root including /v1. Pass `fetch` in tests or to add auth. */
export function createApiClient(baseUrl: string, options: Omit<ClientOptions, "baseUrl"> = {}) {
  return createClient<paths>({ baseUrl, ...options });
}
