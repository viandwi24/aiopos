<script lang="ts">
// "Lainnya": the rarely used screens (plan and invoices, review of refused sync data, QRIS and reconciliation, audit
// log, data and keys) behind one menu entry, each with one line saying what it is. Only what the member may open is
// listed (the same permission rules as the menu); the server still decides on every call.
import { Badge } from "@pos/ui/ui/badge";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import { refundAttention } from "#lib/piti/attention.svelte.js";
import { attentionLabel, badgeText } from "#lib/piti/refunds.js";
import { modulesStore } from "#lib/platform/instance.js";
import { activeKeys } from "#lib/platform/summary.js";
import { moreFor } from "#lib/shell/nav.js";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.shell.nav;

const items = $derived(moreFor(session.business, undefined, new Set(activeKeys(modulesStore.items))));
</script>

<svelte:head>
  <title>{m.more}</title>
</svelte:head>

<main class="grid max-w-3xl gap-[14px]">
  <PageHeader title={m.more} lead={m.moreLead} />
  <ul class="grid gap-3" data-testid="more-list">
    {#each items as item (item.id)}
      <li>
        <a
          href={item.href}
          class="grid gap-0.5 rounded-xl border border-border bg-card p-4 outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          data-testid="more-item"
          data-nav={item.id}
        >
          <span class="flex items-center gap-2 font-medium">
            {item.label}
            {#if item.id === "digital-payments" && badgeText(refundAttention.count)}
              <Badge variant="destructive" data-testid="more-refund-badge" aria-label={attentionLabel(refundAttention.count)} title={attentionLabel(refundAttention.count)}>{badgeText(refundAttention.count)}</Badge>
            {/if}
          </span>
          <span class="text-sm text-foreground-2">{m.moreAbout[item.id as keyof typeof m.moreAbout]}</span>
        </a>
      </li>
    {:else}
      <li class="rounded-xl border border-dashed border-input bg-card px-4 py-8 text-center text-foreground-2">{m.moreEmpty}</li>
    {/each}
  </ul>
</main>
