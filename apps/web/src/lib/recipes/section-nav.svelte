<script lang="ts">
// The four parts of the recipe module as links (each has its own URL), drawn as the line tabs of DESIGN 3.3.
import { messages } from "#lib";

let { current }: { current: "ingredients" | "recipes" | "hpp" | "history" } = $props();
const t = messages.recipes.tabs;
const tabs = [
  { id: "ingredients", href: "/admin/bahan-baku", label: t.ingredients },
  { id: "recipes", href: "/admin/bahan-baku/resep", label: t.recipes },
  { id: "hpp", href: "/admin/bahan-baku/hpp", label: t.hpp },
  { id: "history", href: "/admin/bahan-baku/riwayat", label: t.history },
] as const;
</script>

<nav aria-label={t.label} class="-mx-4 overflow-x-auto px-4 sm:mx-0 sm:px-0">
  <ul class="flex min-w-max gap-5 border-b border-border">
    {#each tabs as tab (tab.id)}
      <li>
        <a
          href={tab.href}
          aria-current={tab.id === current ? "page" : undefined}
          data-testid={`recipes-tab-${tab.id}`}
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
