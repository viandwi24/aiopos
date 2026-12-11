// The catalog fake behind a real HTTP server on another origin than the app, with the CORS rules of the real API
// (apps/api/internal/platform/httpx/cors.go). `page.route` fakes skip the browser's CORS checks, so a request the
// browser would refuse on staging (a header outside the list, a method, a header it cannot read) passes there.
// Keep the three constants in step with that file.
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import type { Route } from "@playwright/test";
import type { FakeCatalogApi } from "./fake-catalog-api";

const CORS_METHODS = "GET, POST, PUT, PATCH, DELETE, OPTIONS";
const CORS_HEADERS =
  "Content-Type, Authorization, X-Business-Id, X-CSRF-Token, If-Match, Idempotency-Key, X-Request-Id";
const CORS_EXPOSE = "ETag, X-Request-Id, Idempotent-Replayed, Retry-After, Content-Disposition";

/** The origin of the web app under test (playwright.config.ts baseURL). */
export const APP_ORIGIN = "http://localhost:4174";

export interface CorsApi {
  close(): Promise<void>;
  /** Requests the browser sent that the real server would not have answered with CORS headers. */
  refused: string[];
  /** While true, every request gets its connection closed without an answer, like a dropped network. */
  down: boolean;
}

interface FulfillOptions {
  status?: number;
  headers?: Record<string, string>;
  contentType?: string;
  body?: string;
}

/** Just enough of Playwright's `Route` for the fake: the request it reads and `fulfill` it answers with. */
function routeOf(req: IncomingMessage, body: string, res: ServerResponse): Route {
  const request = {
    method: () => req.method ?? "GET",
    url: () => `http://${req.headers.host}${req.url}`,
    headers: () => req.headers as Record<string, string>,
    postData: () => (body === "" ? null : body),
  };
  return {
    request: () => request,
    fulfill: async (options: FulfillOptions) => {
      const headers: Record<string, string> = {};
      // The fake writes its own CORS headers for `page.route`; here only the real rules may set them.
      for (const [key, value] of Object.entries(options.headers ?? {}))
        if (!key.toLowerCase().startsWith("access-control-")) headers[key] = value;
      if (options.contentType) headers["content-type"] = options.contentType;
      const origin = req.headers.origin;
      if (origin === APP_ORIGIN) {
        headers["access-control-allow-origin"] = origin;
        headers["access-control-allow-credentials"] = "true";
        headers["access-control-expose-headers"] = CORS_EXPOSE;
      }
      res.writeHead(options.status ?? 200, headers);
      res.end(options.body ?? "");
    },
  } as unknown as Route;
}

function allowed(requested: string | undefined): boolean {
  if (!requested) return true;
  const ok = CORS_HEADERS.toLowerCase().split(/,\s*/);
  return requested
    .toLowerCase()
    .split(/,\s*/)
    .every((name) => ok.includes(name));
}

export async function serveCors(api: FakeCatalogApi, port = 8080): Promise<CorsApi> {
  const refused: string[] = [];
  const state = { down: false };
  const server: Server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (chunk: Buffer) => chunks.push(chunk));
    req.on("end", () => {
      const origin = req.headers.origin;
      const preflight =
        req.method === "OPTIONS" && req.headers["access-control-request-method"] !== undefined;
      if (preflight) {
        // Like the real middleware: the answer names the allowed headers; the browser then checks its own list.
        if (origin !== APP_ORIGIN) {
          res.writeHead(204).end();
          return;
        }
        if (!allowed(req.headers["access-control-request-headers"] as string | undefined))
          refused.push(
            `${req.headers["access-control-request-method"]} ${req.url} ${req.headers["access-control-request-headers"]}`,
          );
        res
          .writeHead(204, {
            "access-control-allow-origin": origin,
            "access-control-allow-credentials": "true",
            "access-control-allow-methods": CORS_METHODS,
            "access-control-allow-headers": CORS_HEADERS,
            "access-control-max-age": "600",
          })
          .end();
        return;
      }
      if (state.down) {
        req.socket.destroy();
        return;
      }
      const path = (req.url ?? "").replace(/^\/v1/, "").split("?")[0];
      void api.handle(routeOf(req, Buffer.concat(chunks).toString("utf8"), res)).catch((error) => {
        refused.push(`error ${path}: ${String(error)}`);
        res.writeHead(500).end();
      });
    });
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", (error: NodeJS.ErrnoException) =>
      reject(
        error.code === "EADDRINUSE"
          ? new Error(
              `port ${port} is taken (a dev API running?): the app under test is built for http://localhost:${port}, stop what listens there`,
            )
          : error,
      ),
    );
    server.listen(port, "localhost", resolve);
  });
  return {
    refused,
    get down() {
      return state.down;
    },
    set down(value: boolean) {
      state.down = value;
    },
    close: () =>
      new Promise<void>((resolve) => {
        server.closeAllConnections();
        server.close(() => resolve());
      }),
  };
}
