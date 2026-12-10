<script lang="ts">
// From and to days (or one "per tanggal" day) in the business time zone; the page reloads when they change.
import { Field } from "@pos/ui";
import { messages } from "#lib";

let {
  from = $bindable(),
  to = $bindable(),
  single = false,
  invalid = false,
}: { from: string; to: string; single?: boolean; invalid?: boolean } = $props();
const m = messages.accounting.range;
</script>

<div class="flex flex-wrap items-end gap-3">
  {#if single}
    <Field label={m.asOf} type="date" bind:value={to} data-testid="accounting-as-of" />
  {:else}
    <Field label={m.from} type="date" bind:value={from} data-testid="accounting-from" />
    <Field label={m.to} type="date" bind:value={to} data-testid="accounting-to" />
  {/if}
  {#if invalid}<p class="text-[13px] text-destructive-text" role="alert">{m.invalid}</p>{/if}
</div>
