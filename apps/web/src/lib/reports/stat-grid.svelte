<script lang="ts">
// Summary figures of a report (DESIGN 3.6): one panel, equal cells divided by lines, label 13 and a mono figure.
// Two cells per row on a phone, all in one row on a laptop. Money cells go through `Amount`, so negative and
// hidden figures look the same as in the tables.
import Amount from "./amount.svelte";

let {
  items,
  testid,
}: {
  items: { label: string; money?: number | null; text?: string; hiddenReason?: string; note?: string }[];
  testid?: string;
} = $props();
</script>

<section
  class="grid grid-cols-2 overflow-hidden rounded-xl border border-border bg-card md:grid-flow-col md:grid-cols-none md:auto-cols-fr"
  data-testid={testid}
>
  {#each items as item, i (i)}
    <div class="grid content-start gap-1 border-border px-4 py-3.5 [&:nth-child(even)]:border-s [&:nth-child(n+3)]:border-t md:border-t-0! md:not-first:border-s">
      <span class="text-[13px] text-muted-foreground">{item.label}</span>
      <span class="text-[20px] font-medium tracking-[-0.4px] sm:text-[22px]">
        {#if item.text !== undefined}
          <span class="num">{item.text}</span>
        {:else}
          <Amount value={item.money} hiddenReason={item.hiddenReason} />
        {/if}
      </span>
      {#if item.note}<span class="text-xs text-muted-foreground">{item.note}</span>{/if}
    </div>
  {/each}
</section>
