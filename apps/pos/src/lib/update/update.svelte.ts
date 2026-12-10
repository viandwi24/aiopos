// Service worker registration and the "new version ready" state.
// A new version waits until the cashier taps the banner; nothing here reloads on its own, so an open
// cart is never lost. The worker side is in src/service-worker/index.ts.
import { version } from "$app/env";
import { resolve } from "$app/paths";

class UpdateState {
  /** True when a new version has installed and is waiting for the cashier to agree. */
  ready = $state(false);
  /** True after the cashier tapped "reload": only then does this tab reload when the new worker takes over. */
  applying = false;
  #waiting: ServiceWorker | null = null;

  /** Remembers the waiting worker and shows the banner. */
  offer(worker: ServiceWorker): void {
    this.#waiting = worker;
    this.ready = true;
  }

  /** Hides the banner; the update stays waiting and installs when the app is closed. */
  dismiss(): void {
    this.ready = false;
  }

  /** The cashier agreed: the waiting worker takes over, then the page reloads (see `register`). */
  apply(): void {
    this.applying = true;
    this.#waiting?.postMessage({ type: "skip-waiting" });
  }
}

export const update = new UpdateState();

/** Watches a registration: a worker that finishes installing while another one runs is an update. */
function watch(registration: ServiceWorkerRegistration): void {
  const offerWaiting = (): void => {
    if (registration.waiting && navigator.serviceWorker.controller) update.offer(registration.waiting);
  };
  offerWaiting();
  registration.addEventListener("updatefound", () => {
    registration.installing?.addEventListener("statechange", offerWaiting);
  });
}

/** Registers the worker once, at app start. Does nothing where service workers do not exist. */
export async function register(): Promise<void> {
  if (!("serviceWorker" in navigator)) return;
  const container = navigator.serviceWorker;

  // The worker asks which version this tab runs before it deletes the caches of older versions.
  container.addEventListener("message", (event: MessageEvent<{ type?: string }>) => {
    if (event.data?.type === "which-version") event.ports[0]?.postMessage({ version });
  });

  // The new worker took over. Only the tab where the cashier agreed reloads; other open tabs keep the
  // version they loaded (the old caches stay for them) and move on when their cashier reloads.
  let reloading = false;
  container.addEventListener("controllerchange", () => {
    if (!update.applying || reloading) return;
    reloading = true;
    location.reload();
  });

  const registration = await container.register(`${resolve("/")}service-worker.js`, { type: "module" });
  watch(registration);
  // Check for a new version whenever the cashier comes back to the app (the app may stay open for days).
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") void registration.update().catch(() => undefined);
  });
  // This tab runs the current version: old caches can go once no other tab needs them.
  void container.ready.then((ready) => ready.active?.postMessage({ type: "hello" }));
}
