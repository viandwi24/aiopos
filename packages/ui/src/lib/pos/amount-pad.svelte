<script lang="ts">
// A rupiah amount typed on the numpad, shown large in mono above it (opening cash, cash in and out, counted cash).
// The digits belong to the caller (bind:value); `digitsToAmount` turns them into rupiah.
import { cn } from "../utils.js";
import { formatIDR } from "./format.js";
import type { NumpadLabels } from "./messages.js";
import { digitsToAmount } from "./numpad.js";
import Numpad from "./numpad.svelte";

type Props = {
  /** What the amount is, e.g. "Uang awal di laci". Also names the pad for screen readers. */
  label: string;
  value?: string;
  disabled?: boolean;
  /** Words of the submit key. */
  submit?: string;
  showSubmit?: boolean;
  onsubmit?: (amount: number) => void;
  labels?: Partial<NumpadLabels>;
  /** `data-testid` of the shown amount. */
  amountTestId?: string;
  class?: string;
};

let {
  label,
  value = $bindable(""),
  disabled = false,
  submit,
  showSubmit = true,
  onsubmit,
  labels,
  amountTestId,
  class: className,
}: Props = $props();

const amount = $derived(digitsToAmount(value));
</script>

<div data-slot="amount-pad" class={cn("grid w-full max-w-[320px] gap-3", className)}>
  <div class="grid gap-0.5 rounded-lg border border-border bg-surface-sunken px-4 py-3">
    <span class="text-[13px] text-foreground-2">{label}</span>
    <output class="num text-[28px] leading-tight font-medium tracking-[-0.8px]" aria-live="polite" data-testid={amountTestId}>
      {formatIDR(amount)}
    </output>
  </div>
  <Numpad
    bind:value
    {disabled}
    {showSubmit}
    labels={{ group: label, ...(submit ? { submit } : {}), ...labels }}
    onsubmit={(d) => onsubmit?.(digitsToAmount(d))}
  />
</div>
