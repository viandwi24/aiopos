<script lang="ts">
// "Masa coba segera berakhir": one line per trial that ends within 3 days (the server decides which), with a link to
// Langganan. Shown on every admin screen and on the owner's phone home; nothing for a member who may not read it.
import ClockCountdownIcon from "phosphor-svelte/lib/ClockCountdown";
import { messages } from "#lib";
import { billingStore as store } from "./instance.js";
import { noticeText } from "./summary.js";

const m = messages.billing.banner;
const notices = $derived(store.overview?.notices ?? []);
</script>

{#if notices.length > 0}
  <section class="grid gap-1.5 rounded-xl border border-warning bg-warning-soft px-4 py-3 text-warning-text" aria-label={m.label} data-testid="trial-banner">
    {#each notices as n (n.kind + n.subject)}
      <p class="flex flex-wrap items-center gap-2 text-sm">
        <ClockCountdownIcon class="size-4 shrink-0" aria-hidden="true" />
        <span>{noticeText(n)}</span>
        <a class="font-medium underline underline-offset-2" href="/admin/langganan">{m.cta}</a>
      </p>
    {/each}
  </section>
{/if}
