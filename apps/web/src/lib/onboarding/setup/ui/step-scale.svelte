<script lang="ts">
// Step 2: team size and one outlet or more. Only raises related suggestions; creates nothing.
import { cn } from "@pos/ui";
import { messages } from "#lib";
import type { SetupWizard } from "../state.svelte.js";
import type { TeamSize } from "../types.js";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.scale;
const uid = $props.id();
const teams: TeamSize[] = ["solo", "small", "large"];
const radio =
  "relative flex min-h-11 cursor-pointer items-center gap-2 rounded-lg border bg-card px-3 py-2 text-[14px] has-[:focus-visible]:shadow-ring";
</script>

<div class="grid gap-5">
  <fieldset class="grid gap-2">
    <legend class="mb-1 text-[13px] font-medium">{m.team}</legend>
    <div class="grid gap-2 sm:grid-cols-3">
      {#each teams as t (t)}
        {@const on = wizard.answers.team === t}
        <label class={cn(radio, on ? "border-primary bg-brand-soft" : "border-input")}>
          <input type="radio" class="size-4 accent-[var(--primary)]" name={`${uid}-team`} checked={on} onchange={() => wizard.change((a) => ({ ...a, team: t }))} />
          {m[t]}
        </label>
      {/each}
    </div>
  </fieldset>
  <fieldset class="grid gap-2">
    <legend class="mb-1 text-[13px] font-medium">{m.outlets}</legend>
    <div class="grid gap-2 sm:grid-cols-2">
      {#each [false, true] as many (many)}
        {@const on = wizard.answers.multiOutlet === many}
        <label class={cn(radio, on ? "border-primary bg-brand-soft" : "border-input")}>
          <input type="radio" class="size-4 accent-[var(--primary)]" name={`${uid}-outlets`} checked={on} onchange={() => wizard.change((a) => ({ ...a, multiOutlet: many }))} />
          {many ? m.manyOutlets : m.oneOutlet}
        </label>
      {/each}
    </div>
    {#if wizard.answers.multiOutlet}<p class="text-[13px] text-muted-foreground" role="status">{m.outletNote}</p>{/if}
  </fieldset>
</div>
