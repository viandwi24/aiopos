<script lang="ts">
// Step 3: how the shop sells (chips, several allowed). Defaults follow the shop kind.
import { cn } from "@pos/ui";
import { messages } from "#lib";
import type { SetupWizard } from "../state.svelte.js";
import { presetOf, sellingOptions } from "../subtypes.js";
import type { SellingWay } from "../types.js";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.selling;
const chosen = $derived(wizard.answers.selling ?? []);
const options = $derived(sellingOptions(wizard.answers.subtype ? presetOf(wizard.answers.subtype) : "other"));

function toggle(way: SellingWay, on: boolean) {
  wizard.change((a) => {
    const now = a.selling ?? [];
    return { ...a, selling: on ? [...new Set([...now, way])] : now.filter((w) => w !== way) };
  });
}
</script>

<fieldset class="grid gap-3">
  <legend class="sr-only">{m.group}</legend>
  <div class="flex flex-wrap gap-2">
    {#each options as way (way)}
      {@const on = chosen.includes(way)}
      <label class={cn("relative inline-flex min-h-11 cursor-pointer items-center gap-2 rounded-full border px-4 text-[14px] has-[:focus-visible]:shadow-ring", on ? "border-primary bg-brand-soft font-medium text-brand-soft-text" : "border-input bg-card")}>
        <input type="checkbox" class="size-4 accent-[var(--primary)]" checked={on} onchange={(e) => toggle(way, e.currentTarget.checked)} />
        {messages.setup.selling[way]}
      </label>
    {/each}
  </div>
  {#if chosen.length === 0}<p class="text-[13px] text-muted-foreground">{m.none}</p>{/if}
</fieldset>
