<script lang="ts">
// One rupiah figure of a report: negative in red with the real minus sign, a variance over zero with "+", and
// a figure the server hid (null) as "—" whose reason shows on hover and is read out by screen readers.
import { cn } from "@pos/ui";
import { messages } from "#lib";
import { money, signedMoney } from "./format.js";

let {
  value,
  signed = false,
  compact = false,
  hiddenReason = messages.reports.hidden,
  class: className,
}: {
  value: number | null | undefined;
  /** Show "+" above zero (a variance over is still a difference, so it is not coloured as good). */
  signed?: boolean;
  compact?: boolean;
  hiddenReason?: string;
  class?: string;
} = $props();

const shown = $derived(signed ? signedMoney(value) : money(value, { compact }));
</script>

{#if shown.tone === "hidden"}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <span class={cn("num cursor-help text-muted-foreground", className)} title={hiddenReason} tabindex="0" data-hidden="">
    <span aria-hidden="true">{shown.text}</span><span class="sr-only">{hiddenReason}</span>
  </span>
{:else}
  <span
    class={cn(
      "num",
      shown.tone === "negative" && "text-destructive-text",
      className,
    )}
    data-negative={shown.tone === "negative" ? "" : undefined}>{shown.text}</span
  >
{/if}
