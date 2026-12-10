<script lang="ts">
// One option group of a product (CORE-09, DESIGN.md 3.2 look): the group name, a hint that says whether a choice is
// required and how many, and the options as 48 px toggles with the price added. A group of one is a radiogroup; a
// group of more is a set of checkboxes. The component only shows and reports taps; the rules (min, max, which tap
// replaces which) belong to the app, which passes the chosen ids back in.
import { cn } from "../utils.js";
import { formatIDR } from "./format.js";
import { type OptionGroupLabels, uiMessages } from "./messages.js";

type Option = { id: string; name: string; priceDelta: number };

type Props = {
  name: string;
  min: number;
  max: number;
  options: ReadonlyArray<Option>;
  selected: ReadonlyArray<string>;
  /** A tap on one option; the app decides the new selection. */
  ontoggle?: (optionId: string) => void;
  /** Shown under the hint in the danger colour, e.g. "Pilih dulu". */
  error?: string | null;
  labels?: Partial<OptionGroupLabels>;
  /** Prefix of each option's `data-testid` (`<prefix>-<index>`). */
  testid?: string;
  class?: string;
};

let {
  name,
  min,
  max,
  options,
  selected,
  ontoggle,
  error = null,
  labels,
  testid,
  class: className,
}: Props = $props();

const t = $derived({ ...uiMessages.optionGroup, ...labels });
const single = $derived(max === 1);
const hint = $derived(
  min >= 1
    ? min === max
      ? t.requiredExactly.replace("{count}", String(min))
      : t.requiredRange.replace("{min}", String(min)).replace("{max}", String(max))
    : single
      ? t.optionalOne
      : t.optionalUpTo.replace("{max}", String(max)),
);
const full = $derived(!single && selected.length >= max);
</script>

<fieldset class={cn("grid gap-2", className)} data-slot="option-group">
  <legend class="mb-2 flex w-full items-baseline justify-between gap-3">
    <span class="text-[15px] font-semibold">{name}</span>
    <span class={cn("text-[13px]", min >= 1 ? "font-medium text-brand-soft-text" : "text-foreground-2")}>{hint}</span>
  </legend>
  <div class="grid grid-cols-2 gap-2" role={single ? "radiogroup" : "group"} aria-label={name}>
    {#each options as option, i (option.id)}
      {@const on = selected.includes(option.id)}
      <button
        type="button"
        role={single ? "radio" : "checkbox"}
        aria-checked={on}
        disabled={!on && full}
        data-testid={testid ? `${testid}-${i}` : undefined}
        class={cn(
          "flex h-[56px] items-center justify-between gap-2 rounded-lg border px-4 text-start text-[15px] transition-colors",
          "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50",
          on ? "border-primary bg-brand-soft font-semibold text-foreground" : "border-border bg-card hover:bg-accent",
        )}
        onclick={() => ontoggle?.(option.id)}
      >
        <span class="min-w-0 truncate">{option.name}</span>
        <span class="num shrink-0 text-[13px] text-foreground-2">{option.priceDelta > 0 ? `+${formatIDR(option.priceDelta)}` : t.free}</span>
      </button>
    {/each}
  </div>
  {#if error}
    <p class="text-[13px] font-medium text-destructive-text" role="alert">{error}</p>
  {/if}
</fieldset>
