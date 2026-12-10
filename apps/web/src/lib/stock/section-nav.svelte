<script lang="ts">
// The three parts of the stock screen as links (so each has its own URL and the back button works), drawn as the
// line tabs of DESIGN 3.3. Scrolls sideways on a phone instead of wrapping.
import { messages } from "#lib";
import { businessStore } from "#lib/shell/instance.js";

let { current }: { current: "levels" | "history" | "counts" | "transfers" | "import" } = $props();
const t = messages.stock.tabs;
const tabs = [
  { id: "levels", href: "/admin/stok", label: t.levels },
  { id: "history", href: "/admin/stok/riwayat", label: t.history },
  { id: "counts", href: "/admin/stok/opname", label: t.counts },
  { id: "transfers", href: "/admin/stok/transfer", label: t.transfers },
  { id: "import", href: "/admin/stok/impor", label: t.import },
] as const;
// Transfers need two outlets: a business with one sees the three tabs it always had (PKG-01).
const shown = $derived(tabs.filter((tab) => tab.id !== "transfers" || businessStore.outlets.length > 1));
</script>

<nav aria-label={t.label} class="-mx-4 overflow-x-auto px-4 sm:mx-0 sm:px-0">
  <ul class="flex min-w-max gap-5 border-b border-border">
    {#each shown as tab (tab.id)}
      <li>
        <a
          href={tab.href}
          aria-current={tab.id === current ? "page" : undefined}
          data-testid={`stock-tab-${tab.id}`}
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
