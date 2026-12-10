<script lang="ts">
// The app's front door. A tablet never stays here: not paired → /pasang; paired → /kasir, which shows the PIN screen
// while nobody is signed in or the screen is locked, and the sale once someone is. Demo pages (/contoh, /bench) are
// not linked from the cashier; they are opened by URL only.
import { onMount } from "svelte";
import { messages, text } from "#lib";
import { goto } from "$app/navigation";
import { openCashierStore } from "../lib/cashier/store";
import { entryPath } from "../lib/device/entry";
import { deviceState, readIdentity } from "../lib/device/storage";

const m = messages.home;

onMount(() => {
  openCashierStore()
    .then(async (store) => ({ state: await deviceState(store), role: (await readIdentity(store))?.role }))
    .catch(() => ({ state: null, role: undefined }))
    .then(({ state, role }) => goto(entryPath(state, role), { replaceState: true }));
});
</script>

<svelte:head>
  <title>{text(m.title)}</title>
</svelte:head>

<main class="grid min-h-dvh place-items-center bg-background p-6">
  <div class="grid justify-items-center gap-2 text-center" role="status">
    <h1 class="font-wordmark text-[26px] font-medium tracking-[-0.6px]">{text(m.title)}</h1>
    <p class="text-[14px] text-foreground-2">{m.lead}</p>
  </div>
</main>
