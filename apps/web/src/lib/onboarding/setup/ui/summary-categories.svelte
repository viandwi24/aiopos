<script lang="ts">
// The "Data awal" group of the summary: starter category names, each ticked by default, renamed or dropped here.

import { Field } from "@pos/ui";
import { messages } from "#lib";
import { fill } from "../../../catalog/text.js";
import type { SetupWizard } from "../state.svelte.js";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.summary;
const rows = $derived(wizard.answers.categories ?? []);
const existing = $derived(new Set((wizard.current?.categories ?? []).map((c) => c.trim().toLowerCase())));

function patch(i: number, change: Partial<{ name: string; enabled: boolean }>) {
  wizard.change((a) => ({
    ...a,
    categories: (a.categories ?? []).map((c, at) => (at === i ? { ...c, ...change } : c)),
  }));
}
</script>

{#if rows.length > 0}
  <ul class="grid divide-y divide-border-2" data-testid="summary-categories">
    {#each rows as c, i (i)}
      {@const have = existing.has(c.name.trim().toLowerCase())}
      <li class="flex flex-wrap items-center gap-3 py-2">
        <input type="checkbox" class="size-5 accent-[var(--primary)]" checked={c.enabled && !have} disabled={have} aria-label={fill(m.categoryKeep, { name: c.name })} onchange={(e) => patch(i, { enabled: e.currentTarget.checked })} />
        <Field class="min-w-0 flex-1" label={m.category} maxlength={40} autocomplete="off" disabled={have || !c.enabled} bind:value={() => c.name, (v) => patch(i, { name: String(v ?? "") })} />
        {#if have}<span class="text-[13px] text-muted-foreground">{m.categoryExists}</span>{/if}
      </li>
    {/each}
  </ul>
{/if}
