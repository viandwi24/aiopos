<script lang="ts">
import { Button } from "@pos/ui/ui/button";
import CashRegisterIcon from "phosphor-svelte/lib/CashRegister";
import ChartBarIcon from "phosphor-svelte/lib/ChartBar";
import ReceiptIcon from "phosphor-svelte/lib/Receipt";
import SquaresFourIcon from "phosphor-svelte/lib/SquaresFour";
import { untrack } from "svelte";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import { businessStore } from "#lib/shell/instance.js";
import { invalidateAll } from "$app/navigation";
import { page } from "$app/state";
import type { LayoutProps } from "./$types";

let { children, data }: LayoutProps = $props();
const n = messages.owner.nav;

// The business zone decides what "today" is; it is read once per chosen business.
$effect(() => {
  const business = session.businessId;
  if (business === null || data.failure) return;
  untrack(() => {
    businessStore.reset();
    void businessStore.load();
  });
});

const tabs = [
  { href: "/owner", label: n.today, icon: ChartBarIcon },
  { href: "/admin/transaksi", label: n.orders, icon: ReceiptIcon },
  { href: "/admin/shift", label: n.shifts, icon: CashRegisterIcon },
  { href: "/admin", label: n.admin, icon: SquaresFourIcon },
];
</script>

<!-- Owner summary: phone first, one column, a tab bar at the bottom (DESIGN 3.13, 5). -->
<div class="mx-auto min-h-dvh max-w-md bg-background px-4 pt-4 pb-24">
  {#if data.failure}
    <div class="grid justify-items-center gap-3 rounded-xl border border-border bg-card p-6 text-center" role="alert">
      <p>{messages.auth.gate.failed} {data.failure}</p>
      <Button variant="outline" onclick={() => invalidateAll()}>{messages.auth.gate.retry}</Button>
    </div>
  {:else}
    {#key session.businessId}
      {@render children()}
    {/key}
  {/if}
</div>

<nav aria-label={n.label} class="fixed inset-x-0 bottom-0 z-20 border-t border-border bg-card pb-[env(safe-area-inset-bottom)]">
  <ul class="mx-auto grid max-w-md grid-cols-4">
    {#each tabs as tab (tab.href)}
      {@const here = page.url.pathname === tab.href}
      <li>
        <a
          href={tab.href}
          class="flex min-h-[54px] flex-col items-center justify-center gap-0.5 text-[11px] {here ? 'font-semibold text-brand-text' : 'text-muted-foreground'}"
          aria-current={here ? "page" : undefined}
        >
          <tab.icon class="size-5" aria-hidden="true" />
          {tab.label}
        </a>
      </li>
    {/each}
  </ul>
</nav>
