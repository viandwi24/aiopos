<script lang="ts">
// Komisi staf (PAR-09): the three parts of the module's admin, as tabs. Each part loads its own data and says
// "module belum menyala" itself.
import { cn } from "@pos/ui";
import type { Snippet } from "svelte";
import { messages } from "#lib";
import PageHeader from "#lib/ui/page-header.svelte";
import { page } from "$app/state";

let { children }: { children: Snippet } = $props();
const m = messages.commission;
const tabs = [
  { id: "report", label: m.tabs.report, href: "/admin/komisi" },
  { id: "groups", label: m.tabs.groups, href: "/admin/komisi/grup" },
  { id: "members", label: m.tabs.members, href: "/admin/komisi/anggota" },
  { id: "payouts", label: m.tabs.payouts, href: "/admin/komisi/pembayaran" },
];
const current = $derived(
  page.url.pathname.startsWith("/admin/komisi/grup")
    ? "groups"
    : page.url.pathname.startsWith("/admin/komisi/anggota")
      ? "members"
      : page.url.pathname.startsWith("/admin/komisi/pembayaran")
        ? "payouts"
        : "report",
);
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <nav aria-label={m.tabsLabel} class="-mx-1 overflow-x-auto">
    <ul class="flex min-w-max gap-1 border-b border-border px-1">
      {#each tabs as item (item.id)}
        <li>
          <a
            href={item.href}
            class={cn(
              "-mb-px inline-flex h-9 items-center border-b-2 px-3 text-[14px] whitespace-nowrap",
              item.id === current ? "border-primary font-medium text-foreground" : "border-transparent text-muted-foreground hover:text-foreground",
            )}
            aria-current={item.id === current ? "page" : undefined}
            data-testid={`commission-tab-${item.id}`}
          >
            {item.label}
          </a>
        </li>
      {/each}
    </ul>
  </nav>
  {@render children()}
</main>
