<script lang="ts">
// The three parts of the purchasing module as links (each has its own URL), drawn as the line tabs of DESIGN 3.3.
import { messages } from "#lib";

let { current }: { current: "orders" | "suppliers" | "payables" | "returns" | "invoices" | "report" } =
  $props();
const t = messages.purchasing.tabs;
const tabs = [
  { id: "orders", href: "/admin/pembelian", label: t.orders },
  { id: "suppliers", href: "/admin/pembelian/supplier", label: t.suppliers },
  { id: "payables", href: "/admin/pembelian/hutang", label: t.payables },
  { id: "returns", href: "/admin/pembelian/retur", label: t.returns },
  { id: "invoices", href: "/admin/pembelian/faktur-ai", label: t.invoices },
  { id: "report", href: "/admin/pembelian/laporan", label: t.report },
] as const;
</script>

<nav aria-label={t.label} class="-mx-4 overflow-x-auto px-4 sm:mx-0 sm:px-0">
  <ul class="flex min-w-max gap-5 border-b border-border">
    {#each tabs as tab (tab.id)}
      <li>
        <a
          href={tab.href}
          aria-current={tab.id === current ? "page" : undefined}
          data-testid={`purchasing-tab-${tab.id}`}
          class="-mb-px inline-flex border-b-2 px-0.5 pb-[11px] text-[13.5px] whitespace-nowrap transition-colors {tab.id === current
            ? 'border-primary font-semibold text-foreground'
            : 'border-transparent font-medium text-muted-foreground hover:text-foreground'}"
        >
          {tab.label}
        </a>
      </li>
    {/each}
  </ul>
</nav>
