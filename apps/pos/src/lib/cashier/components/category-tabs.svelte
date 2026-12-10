<script lang="ts">
// Category tabs (DESIGN.md 3.3): a white row with a bottom border, 48 px tabs without a fill, the chosen one in
// `text` 600 with an orange underline, a mono count next to each label. Scrolls sideways; never wraps.
import { cn } from "@pos/ui/utils";
import { messages } from "#lib";
import { UNCATEGORIZED } from "../catalog";
import type { CatalogProduct, Category } from "../types";

const m = messages.kasir;

interface Props {
  categories: Category[];
  /** All products, for the counts. */
  products: CatalogProduct[];
  selected: string | null;
  onselect: (id: string | null) => void;
}

let { categories, products, selected, onselect }: Props = $props();

const counts = $derived.by(() => {
  const map = new Map<string | null, number>();
  for (const p of products) map.set(p.category_id, (map.get(p.category_id) ?? 0) + 1);
  return map;
});
// The catalog already turns an unknown category (archived, not synced yet) into null: "Tanpa kategori".
const uncategorized = $derived(counts.get(null) ?? 0);
const tabs = $derived([
  { id: null, name: m.categories.all, count: products.length },
  ...categories.map((c) => ({ id: c.id as string | null, name: c.name, count: counts.get(c.id) ?? 0 })),
  ...(uncategorized > 0 && categories.length > 0
    ? [{ id: UNCATEGORIZED as string | null, name: m.categories.none, count: uncategorized }]
    : []),
]);
</script>

<div
  role="tablist"
  aria-label={m.categories.label}
  class="flex shrink-0 gap-1 overflow-x-auto border-b border-border bg-card px-3 [scrollbar-width:none]"
>
  {#each tabs as tab (tab.id ?? "all")}
    {@const on = tab.id === selected}
    <button
      type="button"
      role="tab"
      aria-selected={on}
      data-testid={tab.id === UNCATEGORIZED ? "category-none" : undefined}
      class={cn(
        "inline-flex h-[48px] shrink-0 items-center gap-1.5 px-3 text-[14px] whitespace-nowrap transition-colors",
        "focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
        on ? "font-semibold text-foreground shadow-[inset_0_-2px_0_var(--primary)]" : "font-medium text-foreground-2 hover:text-foreground",
      )}
      onclick={() => onselect(tab.id)}
    >
      {tab.name}<span class="num text-[12px] font-normal text-muted-foreground">{tab.count}</span>
    </button>
  {/each}
</div>
