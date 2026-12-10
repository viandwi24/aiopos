<script lang="ts">
// The one small field of a module card (spec "Isian kecil"): a count, a checkbox, a set of names or the store address
// (applied by reading the storefront settings and saving them whole, see apply/items/module-input.ts).
import { Field } from "@pos/ui";
import { messages } from "#lib";
import { session } from "../../../api/session.svelte.js";
import { normalizeSlug } from "../plan.js";
import { setupText } from "../text.js";
import type { InlineInput, ModuleSetup } from "../types.js";
import type { InlineValue } from "../types-plan.js";

let {
  setup,
  values,
  onset,
}: {
  setup: ModuleSetup;
  values: Record<string, InlineValue>;
  onset: (id: string, value: InlineValue) => void;
} = $props();
const m = messages.setupUi.modules;
const uid = $props.id();

const inputs = $derived(setup.inline ?? []);
const hint: Record<string, string> = {
  count: m.countHint,
  default_channels: m.channelsHint,
  names: m.priceTypesHint,
};

function listOf(input: Extract<InlineInput, { kind: "multi" }>): string[] {
  const v = values[input.id];
  return Array.isArray(v) ? v : input.defaults;
}
</script>

{#each inputs as input (input.id)}
  {#if input.kind === "count"}
    <Field
      touch
      class="max-w-40"
      type="number"
      inputmode="numeric"
      min={input.min}
      max={input.max}
      label={setupText(input.labelKey)}
      hint={hint[input.id]}
      bind:value={() => (typeof values[input.id] === "number" ? (values[input.id] as number) : input.default), (v) => onset(input.id, Number(v) || input.default)}
    />
  {:else if input.kind === "text"}
    <Field
      touch
      class="max-w-sm"
      label={setupText(input.labelKey)}
      maxlength={input.maxLength}
      autocomplete="off"
      bind:value={() => (typeof values[input.id] === "string" && values[input.id] !== "" ? (values[input.id] as string) : normalizeSlug(session.business?.name ?? "")), (v) => onset(input.id, String(v))}
    />
  {:else if input.kind === "checkbox"}
    <div class="grid gap-0.5">
      <label class="flex min-h-11 cursor-pointer items-center gap-2 text-[14px]">
        <input type="checkbox" class="size-4 accent-[var(--primary)]" checked={values[input.id] === undefined ? input.default : values[input.id] === true} onchange={(e) => onset(input.id, e.currentTarget.checked)} />
        {setupText(input.labelKey)}
      </label>
      {#if hint[input.id]}<p class="text-[13px] text-muted-foreground">{hint[input.id]}</p>{/if}
    </div>
  {:else if input.kind === "multi"}
    <fieldset class="grid gap-1">
      <legend class="text-[13px] font-medium">{setupText(input.labelKey)}</legend>
      <div class="flex flex-wrap gap-x-4">
        {#each input.options as option (option)}
          <label class="flex min-h-11 cursor-pointer items-center gap-2 text-[14px]" for={`${uid}-${input.id}-${option}`}>
            <input
              id={`${uid}-${input.id}-${option}`}
              type="checkbox"
              class="size-4 accent-[var(--primary)]"
              checked={listOf(input).includes(option)}
              onchange={(e) => {
                const now = listOf(input);
                onset(input.id, e.currentTarget.checked ? [...new Set([...now, option])] : now.filter((x) => x !== option));
              }}
            />
            {option}
          </label>
        {/each}
      </div>
      {#if hint[input.id]}<p class="text-[13px] text-muted-foreground">{hint[input.id]}</p>{/if}
    </fieldset>
  {/if}
{/each}
