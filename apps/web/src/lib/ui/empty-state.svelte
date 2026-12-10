<script lang="ts">
// One empty list: an icon in a soft square, what is missing, what to do, and the one action that fixes it.
import type { Component, Snippet } from "svelte";

let {
  icon: Icon,
  title,
  description,
  action,
  testid,
}: {
  icon?: Component<{ class?: string }>;
  title: string;
  description?: string;
  action?: Snippet;
  testid?: string;
} = $props();
</script>

<div class="grid justify-items-center gap-3 rounded-xl border border-dashed border-input bg-card px-6 py-10 text-center" data-testid={testid}>
  {#if Icon}
    <span class="grid size-11 place-items-center rounded-lg bg-secondary text-muted-foreground" aria-hidden="true">
      <Icon class="size-5" />
    </span>
  {/if}
  <div class="grid max-w-sm gap-1">
    <p class="text-[15px] font-semibold">{title}</p>
    {#if description}<p class="text-[14px] text-foreground-2">{description}</p>{/if}
  </div>
  {#if action}{@render action()}{/if}
</div>
