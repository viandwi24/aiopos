<script lang="ts">
// The parts of the accounting module as links (each has its own URL), drawn as the line tabs of DESIGN 3.3.
import { messages } from "#lib";

let { current }: { current: "journal" | "ledger" | "profitLoss" | "balance" | "accounts" | "integration" } =
  $props();
const t = messages.accounting.tabs;
const tabs = [
  { id: "journal", href: "/admin/akuntansi", label: t.journal },
  { id: "ledger", href: "/admin/akuntansi/buku-besar", label: t.ledger },
  { id: "profitLoss", href: "/admin/akuntansi/laba-rugi", label: t.profitLoss },
  { id: "balance", href: "/admin/akuntansi/neraca", label: t.balance },
  { id: "accounts", href: "/admin/akuntansi/akun", label: t.accounts },
  { id: "integration", href: "/admin/akuntansi/integrasi", label: t.integration },
] as const;
</script>

<nav aria-label={t.label} class="-mx-4 overflow-x-auto px-4 sm:mx-0 sm:px-0">
  <ul class="flex min-w-max gap-5 border-b border-border">
    {#each tabs as tab (tab.id)}
      <li>
        <a
          href={tab.href}
          aria-current={tab.id === current ? "page" : undefined}
          data-testid={`accounting-tab-${tab.id}`}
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
