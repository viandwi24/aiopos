<script lang="ts">
// The 6-digit code box: one input (so paste and the phone's "one-time-code" fill work), drawn as six
// mono cells. Only digits are kept.
import { cn } from "@pos/ui";
import { otpDigits } from "./rules.js";

let {
  value = $bindable(""),
  label,
  error,
  disabled = false,
  oncomplete,
}: {
  value?: string;
  label: string;
  error?: string;
  disabled?: boolean;
  oncomplete?: (code: string) => void;
} = $props();

const uid = $props.id();
let focused = $state(false);

function onInput(event: Event & { currentTarget: HTMLInputElement }) {
  const digits = otpDigits(event.currentTarget.value);
  event.currentTarget.value = digits;
  value = digits;
  if (digits.length === 6) oncomplete?.(digits);
}
</script>

<div class="grid gap-1.5">
  <label for={uid} class="text-[13px] font-medium">{label}</label>
  <div class="relative">
    <input
      id={uid}
      class="absolute inset-0 z-10 h-full w-full cursor-text opacity-0"
      inputmode="numeric"
      autocomplete="one-time-code"
      maxlength={6}
      pattern="[0-9]*"
      {value}
      {disabled}
      aria-invalid={error ? true : undefined}
      aria-describedby={error ? `${uid}-error` : undefined}
      oninput={onInput}
      onfocus={() => (focused = true)}
      onblur={() => (focused = false)}
      data-testid="otp-input"
    />
    <div class="grid grid-cols-6 gap-2" aria-hidden="true">
      {#each [0, 1, 2, 3, 4, 5] as i (i)}
        {@const active = focused && (value.length === i || (value.length === 6 && i === 5))}
        <span
          class={cn(
            "grid h-12 place-items-center rounded-md border bg-card font-mono text-[22px] font-medium",
            error ? "border-destructive" : active ? "border-ring shadow-ring" : "border-input",
          )}
        >
          {value[i] ?? ""}
        </span>
      {/each}
    </div>
  </div>
  {#if error}<p id={`${uid}-error`} class="text-xs text-destructive-text" role="alert">{error}</p>{/if}
</div>
