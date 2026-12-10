<script lang="ts" generics="T extends string">
// Segmented control (DESIGN.md section 3.2): a `track` box with one white, raised segment. A single choice, so it is
// a radiogroup: arrow keys move the choice, only the chosen segment is in the tab order.
import { cn } from "../utils.js";
import type { SegmentOption } from "./types.js";

type Props = {
  options: ReadonlyArray<SegmentOption<T>>;
  value: T | null;
  /** Read out for the whole group. */
  label: string;
  onchange?: (value: T) => void;
  /** `touch` 48 px (cashier, default), `compact` 32 px (admin). */
  size?: "touch" | "compact";
  /** Prefix of each segment's `data-testid` (`<prefix>-<value>`). */
  testid?: string;
  class?: string;
};

let { options, value, label, onchange, size = "touch", testid, class: className }: Props = $props();

let buttons: HTMLButtonElement[] = $state([]);

function pick(v: T): void {
  if (v !== value) onchange?.(v);
}

function onkeydown(e: KeyboardEvent, index: number): void {
  const step =
    e.key === "ArrowRight" || e.key === "ArrowDown"
      ? 1
      : e.key === "ArrowLeft" || e.key === "ArrowUp"
        ? -1
        : 0;
  if (step === 0) return;
  e.preventDefault();
  const enabled = options.map((o, i) => ({ o, i })).filter(({ o }) => !o.disabled);
  if (enabled.length === 0) return;
  const at = enabled.findIndex(({ i }) => i === index);
  const next = enabled[(at + step + enabled.length) % enabled.length];
  pick(next.o.value);
  buttons[next.i]?.focus();
}
</script>

<div
  role="radiogroup"
  aria-label={label}
  data-slot="segmented"
  class={cn("inline-flex gap-0.5 rounded-lg bg-secondary p-0.5", className)}
>
  {#each options as option, i (option.value)}
    {@const on = option.value === value}
    <button
      bind:this={buttons[i]}
      type="button"
      role="radio"
      aria-checked={on}
      tabindex={on || (value === null && i === 0) ? 0 : -1}
      disabled={option.disabled}
      data-testid={testid ? `${testid}-${option.value}` : undefined}
      class={cn(
        "inline-flex items-center justify-center gap-1.5 rounded-md font-medium whitespace-nowrap transition-colors",
        "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50",
        size === "touch" ? "h-[44px] min-w-[48px] px-4 text-[14px]" : "h-[28px] px-3 text-[13px]",
        on ? "bg-card font-semibold text-foreground shadow-selected" : "text-foreground-2 hover:text-foreground",
      )}
      onclick={() => pick(option.value)}
      onkeydown={(e) => onkeydown(e, i)}
    >
      {option.label}
      {#if option.count !== undefined}<span class="num text-[12px] text-brand-text">{option.count}</span>{/if}
    </button>
  {/each}
</div>
