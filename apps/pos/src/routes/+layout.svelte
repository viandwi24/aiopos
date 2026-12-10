<script lang="ts">
import "../app.css";
import { setModuleRegistry } from "@pos/ui/modules";
import { onMount } from "svelte";
import { registerServiceWorker } from "#lib";
import { registry } from "#lib/modules/index.js";
import { loadToaster, toastHost } from "#lib/toast.svelte.js";
import UpdateBanner from "#lib/update/update-banner.svelte";
import { ensurePersistent } from "../lib/device/persist.svelte";
import type { LayoutProps } from "./$types";

let { children }: LayoutProps = $props();

setModuleRegistry(registry);

onMount(() => {
  void registerServiceWorker();
  // Every time the app opens: ask the browser to keep the sales on this tablet (issue #128).
  void ensurePersistent();
  // The toaster downloads on the first toast, or a few seconds after first paint (not part of the initial load).
  const later = setTimeout(loadToaster, 3000);
  // A failed download (offline before the precache finished) is tried again when the network is back.
  window.addEventListener("online", loadToaster);
  return () => {
    clearTimeout(later);
    window.removeEventListener("online", loadToaster);
  };
});
</script>

{@render children()}
<UpdateBanner />
{#if toastHost.Toaster}<toastHost.Toaster position="top-center" />{/if}
