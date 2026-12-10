// The loading logic behind toast.svelte.ts, free of Svelte so it can be tested: toasts fired before the toaster has
// loaded wait in order; a failed load is never cached (the next toast, or `retry`, tries again); and when the toaster
// cannot be loaded (offline before the service worker finished its precache) the message still shows in a plain
// alert region, so an error is never lost.

export type ToastKind = "success" | "error" | "message";
export interface ToastApi {
  success(message: string): unknown;
  error(message: string): unknown;
  message(message: string): unknown;
}

export interface Toaster {
  show(kind: ToastKind, message: string): void;
  /** Starts the download without showing anything (idle prefetch, back online). */
  prefetch(): void;
}

export function createToaster(
  load: () => Promise<ToastApi>,
  fallback: (kind: ToastKind, message: string) => void,
): Toaster {
  let api: ToastApi | null = null;
  let loading: Promise<void> | null = null;
  let queue: { kind: ToastKind; message: string }[] = [];

  function start(): void {
    if (loading) return;
    loading = load().then(
      (loaded) => {
        api = loaded;
        loading = null;
        const waiting = queue;
        queue = [];
        for (const t of waiting) loaded[t.kind](t.message);
      },
      () => {
        loading = null; // not cached: the next toast tries again
        const waiting = queue;
        queue = [];
        for (const t of waiting) fallback(t.kind, t.message);
      },
    );
  }

  return {
    show(kind, message) {
      if (api) {
        api[kind](message);
        return;
      }
      queue.push({ kind, message });
      start();
    },
    prefetch: start,
  };
}

/** Minimal visible message with no dependency: a native alert region at the top of the screen. */
export function nativeToast(kind: ToastKind, message: string): void {
  if (typeof document === "undefined") return;
  const el = document.createElement("div");
  el.setAttribute("role", kind === "error" ? "alert" : "status");
  el.setAttribute("data-testid", "toast-fallback");
  el.textContent = message;
  el.style.cssText =
    "position:fixed;top:12px;left:50%;transform:translateX(-50%);z-index:2147483647;max-width:min(360px,calc(100vw - 32px));padding:10px 14px;border-radius:12px;border:1px solid #c9c7bf;background:#fff;color:#20201e;font:500 13.5px system-ui,sans-serif;box-shadow:0 4px 16px rgba(0,0,0,.15)";
  document.body.append(el);
  setTimeout(() => el.remove(), 4000);
}
