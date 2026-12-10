// Offline shell: the build output is cached at install, so the cashier opens with no network.
// Only same-origin GETs of shell files are handled (API traffic goes through packages/sync).
//
// Updates never interrupt a cashier: a new worker installs and then waits. It takes over only when the
// page asks for it ("skip-waiting", sent when the cashier taps the banner) or when every tab is closed.
// Old caches stay until every open tab runs the new version, so a tab opened before a deploy can still
// load its lazy chunks (the server no longer has them).
import { version } from "$app/env";
import { assets, immutable, prerendered } from "$app/manifest";
import { self as sw } from "$app/service-worker";

const CACHE = `shell-${version}`;
const PREFIX = "shell-";
// How long a tab gets to answer "which version are you on?" before it counts as an old one.
const ASK_TIMEOUT_MS = 1500;
// Manifest paths are relative to the scope; the scope root ("/") is the SPA entry page.
const here = (path: string): string => new URL(path, sw.registration.scope).pathname;
const SHELL: string[] = [...immutable, ...assets, ...prerendered].map((entry) => here(entry.path));
const ENTRY = here("./");
const IMMUTABLE = here("_app/immutable/");
SHELL.push(ENTRY);
const ASSETS = new Set(SHELL);

/** Asks one tab which app version it runs. A tab that never answers (a very old one) gives null. */
function askVersion(client: Client): Promise<string | null> {
  return new Promise((resolve) => {
    const channel = new MessageChannel();
    const timer = setTimeout(() => resolve(null), ASK_TIMEOUT_MS);
    channel.port1.onmessage = (event: MessageEvent<{ version?: string }>) => {
      clearTimeout(timer);
      resolve(event.data?.version ?? null);
    };
    client.postMessage({ type: "which-version" }, [channel.port2]);
  });
}

/** Deletes the caches of older versions, but only when no open tab still runs one of them. */
async function dropOldCaches(): Promise<void> {
  // A newer version is installing or waiting: its cache is not "old", and this worker is the one being replaced.
  if (sw.registration.installing || sw.registration.waiting) return;
  const clients = await sw.clients.matchAll({ type: "window" });
  const versions = await Promise.all(clients.map(askVersion));
  if (versions.some((v) => v !== version)) return;
  const keys = await caches.keys();
  await Promise.all(keys.filter((k) => k.startsWith(PREFIX) && k !== CACHE).map((k) => caches.delete(k)));
}

sw.addEventListener("install", (event) => {
  // No skipWaiting here: the update waits until the cashier agrees (see the "message" handler).
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(SHELL)));
});

sw.addEventListener("activate", (event) => {
  event.waitUntil(sw.clients.claim().then(dropOldCaches));
});

sw.addEventListener("message", (event) => {
  const type = (event.data as { type?: string } | null)?.type;
  if (type === "skip-waiting") event.waitUntil(sw.skipWaiting());
  // A page on this version has loaded: a good moment to remove what older versions left behind.
  if (type === "hello") event.waitUntil(dropOldCaches());
});

sw.addEventListener("fetch", (event) => {
  const { request } = event;
  if (request.method !== "GET") return;
  const url = new URL(request.url);
  if (url.origin !== sw.location.origin) return;

  // Everything the shell needs was cached at install, so no network call is made here (and this file
  // never calls fetch). A page address that is not a file is an SPA route: it gets the app shell.
  // Anything else (for example API traffic) is not intercepted at all. `ignoreVary`: module scripts send an
  // Origin header that servers may list in Vary, which would otherwise make the cached copy not match.
  // The current version answers first; older caches are the fallback for tabs that have not reloaded yet.
  if (!ASSETS.has(url.pathname) && url.pathname.startsWith(IMMUTABLE)) {
    // A file of an older build, asked for by a tab that did not move to the new version (its lazy chunk). The
    // host no longer has it, so every cache is searched. No cache has it: the file is unknown (the host would
    // not have it either), so it fails like any other missing file. Without this search the tab hits a 404 and
    // SvelteKit reloads it silently.
    event.respondWith(
      caches.match(request, { ignoreVary: true }).then((cached) => cached ?? Response.error()),
    );
    return;
  }
  const target = ASSETS.has(url.pathname) ? request : request.mode === "navigate" ? ENTRY : null;
  if (target === null) return;
  event.respondWith(
    caches.open(CACHE).then(async (cache) => {
      const options = { ignoreVary: true };
      return (
        (await cache.match(target, options)) ?? (await caches.match(target, options)) ?? Response.error()
      );
    }),
  );
});
