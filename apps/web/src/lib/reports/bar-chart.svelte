<script lang="ts">
// Horizontal bars (DESIGN 2.5): one row per item with its label, an inline SVG bar scaled to the largest value,
// and the amount. A negative amount draws its bar in the danger colour and keeps the minus sign in the text.
// The whole chart is one image for screen readers, with the figures in its label.
import { formatIDR } from "@pos/ui";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import Amount from "./amount.svelte";
import { bars } from "./format.js";

let {
  title,
  items,
  testid,
}: {
  title: string;
  /** `color` is a CSS colour such as `var(--chart-1)`; default is the first chart colour. */
  items: { label: string; value: number; color?: string; note?: string }[];
  testid?: string;
} = $props();

const drawn = $derived(
  bars(items).map((bar, i) => ({ ...bar, color: items[i]?.color, note: items[i]?.note })),
);
const summary = $derived(
  fill(messages.reports.chartOf, {
    title,
    items: items.map((i) => `${i.label} ${formatIDR(i.value)}`).join(", "),
  }),
);
</script>

<div class="grid gap-2" role="img" aria-label={summary} data-testid={testid}>
  {#each drawn as bar, i (i)}
    <div class="grid grid-cols-[minmax(0,9rem)_1fr_auto] items-center gap-3 text-[13px] sm:grid-cols-[minmax(0,14rem)_1fr_auto]" aria-hidden="true">
      <span class="grid min-w-0">
        <span class="truncate">{bar.label}</span>
        {#if bar.note}<span class="truncate text-xs text-muted-foreground">{bar.note}</span>{/if}
      </span>
      <svg class="h-3 w-full overflow-visible" preserveAspectRatio="none" viewBox="0 0 100 12">
        <rect x="0" y="0" width="100" height="12" rx="2" fill="var(--secondary)" />
        {#if bar.share > 0}
          <rect
            x="0"
            y="0"
            width={Math.max(bar.share * 100, 1)}
            height="12"
            rx="2"
            fill={bar.negative ? "var(--destructive)" : (bar.color ?? "var(--chart-1)")}
          />
        {/if}
      </svg>
      <Amount value={bar.value} class="text-end" />
    </div>
  {/each}
</div>
