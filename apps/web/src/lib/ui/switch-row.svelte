<script lang="ts">
// One on/off setting: label and hint on the left, a switch on the right. A native checkbox with
// role="switch", so it works with the keyboard and screen readers without extra code.
let {
  label,
  hint,
  checked = $bindable(false),
  disabled = false,
  testid,
}: { label: string; hint?: string; checked?: boolean; disabled?: boolean; testid?: string } = $props();
const uid = $props.id();
</script>

<div class="flex items-start justify-between gap-4 py-2.5">
  <div class="grid gap-0.5">
    <label for={uid} class="text-[14px] font-medium">{label}</label>
    {#if hint}<p id={`${uid}-hint`} class="text-[13px] text-muted-foreground">{hint}</p>{/if}
  </div>
  <span class="relative mt-0.5 inline-flex shrink-0">
    <input
      id={uid}
      type="checkbox"
      role="switch"
      class="peer h-5 w-9 cursor-pointer appearance-none rounded-full bg-input transition-colors checked:bg-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:opacity-50"
      aria-describedby={hint ? `${uid}-hint` : undefined}
      bind:checked
      {disabled}
      data-testid={testid}
    />
    <span
      class="pointer-events-none absolute top-0.5 left-0.5 size-4 rounded-full bg-white shadow-selected transition-transform peer-checked:translate-x-4"
      aria-hidden="true"
    ></span>
  </span>
</div>
