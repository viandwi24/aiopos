<script lang="ts">
// The head of every admin page: a small group label, the h1 (26/500, DESIGN 2.6), one lead line, and the
// page's actions on the right (one primary at most, DESIGN 3.1). Wraps under the title on a phone.
import type { Snippet } from "svelte";

let { title, lead, eyebrow, actions }: { title: string; lead?: string; eyebrow?: string; actions?: Snippet } =
  $props();
</script>

<header class="flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
  <div class="grid min-w-0 gap-1">
    {#if eyebrow}<p class="text-[13px] text-muted-foreground">{eyebrow}</p>{/if}
    <h1 class="text-[22px] font-medium tracking-[-0.5px] sm:text-[26px] sm:tracking-[-0.6px]">{title}</h1>
    {#if lead}<p class="max-w-2xl text-[14px] text-foreground-2">{lead}</p>{/if}
  </div>
  {#if actions}
    <div class="flex flex-wrap items-center gap-2">{@render actions()}</div>
  {/if}
</header>
