<script lang="ts">
// A white panel (DESIGN 3.5): 15/600 title on the left, a link or unit on the right, body below.
// Panels never nest.
import { cn } from "@pos/ui";
import type { Snippet } from "svelte";

let {
  title,
  description,
  action,
  children,
  class: className,
  testid,
}: {
  title?: string;
  description?: string;
  action?: Snippet;
  children: Snippet;
  class?: string;
  testid?: string;
} = $props();
</script>

<section class={cn("grid content-start gap-3 rounded-xl border border-border bg-card p-4", className)} data-testid={testid}>
  {#if title || action}
    <div class="flex items-start justify-between gap-3">
      <div class="grid gap-0.5">
        {#if title}<h2 class="text-[15px] font-semibold">{title}</h2>{/if}
        {#if description}<p class="text-[13px] text-muted-foreground">{description}</p>{/if}
      </div>
      {#if action}<div class="shrink-0 text-[13px]">{@render action()}</div>{/if}
    </div>
  {/if}
  {@render children()}
</section>
