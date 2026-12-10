<script lang="ts">
// A labelled native select in the admin style (32 px, DESIGN 5). Native, so phones get their own picker.
import { cn } from "@pos/ui";
import type { HTMLSelectAttributes } from "svelte/elements";

let {
  label,
  hint,
  error,
  value = $bindable(),
  children,
  class: className,
  ...rest
}: Omit<HTMLSelectAttributes, "id"> & {
  label?: string;
  hint?: string;
  error?: string;
  value?: unknown;
} = $props();
const uid = $props.id();
const note = $derived(error ?? hint);
</script>

<div class={cn("grid gap-1.5", className)}>
  {#if label}<label for={uid} class="text-[13px] font-medium">{label}</label>{/if}
  <select
    {...rest}
    id={uid}
    bind:value
    aria-invalid={error ? true : undefined}
    aria-describedby={note ? `${uid}-note` : undefined}
    class={cn(
      "h-9 w-full rounded-md border border-input bg-card px-2.5 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring",
      error && "border-destructive",
    )}
  >
    {@render children?.()}
  </select>
  {#if note}
    <p id={`${uid}-note`} class={cn("text-xs", error ? "text-destructive-text" : "text-muted-foreground")} role={error ? "alert" : undefined}>{note}</p>
  {/if}
</div>
