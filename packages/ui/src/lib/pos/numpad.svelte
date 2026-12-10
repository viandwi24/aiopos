<script lang="ts">
// Number pad for cash amounts and PIN. The value is a string of digits the parent owns (bind:value);
// turn it into rupiah with digitsToAmount and show it with formatIDR. Works with touch and keyboard.
import BackspaceIcon from "phosphor-svelte/lib/Backspace";
import { cn } from "../utils.js";
import { type NumpadLabels, uiMessages } from "./messages.js";
import { applyKey, DEFAULT_MAX, keyFromEvent, type NumpadKey, type NumpadMode } from "./numpad.js";
import TouchButton from "./touch-button.svelte";

type Props = {
  value?: string;
  mode?: NumpadMode;
  maxLength?: number;
  disabled?: boolean;
  labels?: Partial<NumpadLabels>;
  /** Called with the digits when the enter key or the submit button is pressed. */
  onsubmit?: (digits: string) => void;
  /** Show the submit button under the keys. Default true. */
  showSubmit?: boolean;
  class?: string;
};

let {
  value = $bindable(""),
  mode = "amount",
  maxLength,
  disabled = false,
  labels,
  onsubmit,
  showSubmit = true,
  class: className,
}: Props = $props();

const text = $derived({ ...uiMessages.numpad, ...labels });
const rules = $derived({ mode, maxLength: maxLength ?? DEFAULT_MAX[mode] });

function press(key: NumpadKey): void {
  if (disabled) return;
  value = applyKey(value, key, rules);
}

function onkeydown(e: KeyboardEvent): void {
  if (disabled || e.ctrlKey || e.metaKey || e.altKey) return;
  const key = keyFromEvent(e.key);
  if (key === null) return;
  // A focused button handles Enter itself; only swallow keys we really act on.
  if (key === "enter") {
    if ((e.target as HTMLElement).tagName === "BUTTON") return;
    e.preventDefault();
    onsubmit?.(value);
    return;
  }
  e.preventDefault();
  press(key);
}

const digitKeys: NumpadKey[] = ["1", "2", "3", "4", "5", "6", "7", "8", "9"];
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
  role="group"
  aria-label={text.group}
  data-slot="numpad"
  data-mode={mode}
  class={cn("grid w-full max-w-[320px] gap-2", className)}
  {onkeydown}
>
  <div class="grid grid-cols-3 gap-2">
    {#each digitKeys as k (k)}
      <TouchButton variant="outline" class="font-mono text-lg" {disabled} onclick={() => press(k)} data-key={k}>
        {k}
      </TouchButton>
    {/each}
    {#if mode === "amount"}
      <TouchButton variant="outline" class="font-mono text-lg" {disabled} onclick={() => press("00")} data-key="00">00</TouchButton>
    {:else}
      <TouchButton variant="ghost" class="text-sm" {disabled} onclick={() => press("clear")} data-key="clear">{text.clear}</TouchButton>
    {/if}
    <TouchButton variant="outline" class="font-mono text-lg" {disabled} onclick={() => press("0")} data-key="0">0</TouchButton>
    <TouchButton variant="outline" {disabled} aria-label={text.back} onclick={() => press("back")} data-key="back">
      <BackspaceIcon class="size-5" aria-hidden="true" />
    </TouchButton>
  </div>
  {#if showSubmit}
    <TouchButton touch="pay" {disabled} onclick={() => onsubmit?.(value)} data-key="submit">{text.submit}</TouchButton>
  {/if}
</div>
