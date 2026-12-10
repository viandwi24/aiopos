<script lang="ts">
// Quantity stepper (DESIGN.md section 3.11): − value +, on a `bg` box. Buttons are 48 px on the cashier. The value is
// text the caller formats (thousandths, units); tapping it may open an exact-number dialog (`onedit`).
import MinusIcon from "phosphor-svelte/lib/Minus";
import PlusIcon from "phosphor-svelte/lib/Plus";
import { cn } from "../utils.js";
import { type StepperLabels, uiMessages } from "./messages.js";

type Props = {
  /** The quantity as shown, e.g. "2" or "1,25". */
  value: string;
  onless: () => void;
  onmore: () => void;
  /** Tap on the number. Without it the number is plain text. */
  onedit?: () => void;
  /** Words for screen readers; usually with the item name ("Kurangi Kopi susu"). */
  labels?: Partial<StepperLabels>;
  disabled?: boolean;
  /** `touch` 48 px (cashier), `compact` 32 px. */
  size?: "touch" | "compact";
  /** `data-testid` of the number. */
  valueTestId?: string;
  class?: string;
};

let {
  value,
  onless,
  onmore,
  onedit,
  labels,
  disabled = false,
  size = "touch",
  valueTestId,
  class: className,
}: Props = $props();

const text = $derived({ ...uiMessages.stepper, ...labels });
const box = $derived(size === "touch" ? "size-[48px]" : "size-[32px]");
const button =
  "grid place-items-center rounded-md text-foreground hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-40";
</script>

<div data-slot="qty-stepper" class={cn("inline-flex items-center rounded-lg bg-background", className)}>
  <button type="button" class={cn(button, box)} aria-label={text.less} {disabled} onclick={onless} data-step="less">
    <MinusIcon aria-hidden="true" class={size === "touch" ? "size-5" : "size-4"} />
  </button>
  {#if onedit}
    <button
      type="button"
      class={cn(button, "num min-w-[44px] px-1 font-semibold", size === "touch" ? "h-[48px] text-[16px]" : "h-[32px] text-[14px]")}
      aria-label={text.edit}
      {disabled}
      onclick={onedit}
      data-step="value"
      data-testid={valueTestId}
    >{value}</button>
  {:else}
    <span class="num min-w-[40px] text-center font-semibold" data-step="value">{value}</span>
  {/if}
  <button type="button" class={cn(button, box)} aria-label={text.more} {disabled} onclick={onmore} data-step="more">
    <PlusIcon aria-hidden="true" class={size === "touch" ? "size-5" : "size-4"} />
  </button>
</div>
