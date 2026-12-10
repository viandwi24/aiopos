// Toasts for the cashier without paying for them at first paint: svelte-sonner and its stylesheet (about 43 KB) are
// fetched the first time a toast is shown, or a few seconds after first paint (see +layout.svelte). Same call shape as
// `toast` from @pos/ui/ui/sonner, one message argument. The layout renders `toastHost.Toaster` once it has loaded.
// Queueing, retry and the plain fallback for a failed load live in toast-queue.ts.
import type { Component } from "svelte";
import { createToaster, nativeToast } from "./toast-queue";

export const toastHost = $state.raw<{ Toaster: Component<{ position?: "top-center" }> | null }>({
  Toaster: null,
});

const toaster = createToaster(async () => {
  const m = await import("@pos/ui/ui/sonner");
  toastHost.Toaster = m.Toaster as unknown as Component<{ position?: "top-center" }>;
  return m.toast;
}, nativeToast);

/** Starts the download (once at a time); a failed attempt is retried by the next call or toast. */
export function loadToaster(): void {
  toaster.prefetch();
}

export const toast = Object.assign((message: string) => toaster.show("message", message), {
  success: (message: string) => toaster.show("success", message),
  error: (message: string) => toaster.show("error", message),
  message: (message: string) => toaster.show("message", message),
});
