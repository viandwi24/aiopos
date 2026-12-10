<script lang="ts">
// The two halves of A-09 under one menu entry: customers and kasbon. Links, so the back button works.
import { cn } from "@pos/ui";
import { messages } from "#lib";

let { current }: { current: "customers" | "receivables" } = $props();
const t = messages.customers.tabs;
const tabs = [
  { id: "customers", href: "/admin/pelanggan", label: t.customers },
  { id: "receivables", href: "/admin/pelanggan/kasbon", label: t.receivables },
] as const;
</script>

<nav aria-label={t.label} class="flex gap-1 border-b border-border">
  {#each tabs as tab (tab.id)}
    <a
      href={tab.href}
      aria-current={tab.id === current ? "page" : undefined}
      class={cn(
        "-mb-px border-b-2 px-3 py-2 text-[14px] font-medium",
        tab.id === current ? "border-brand text-foreground" : "border-transparent text-muted-foreground hover:text-foreground",
      )}
    >
      {tab.label}
    </a>
  {/each}
</nav>
