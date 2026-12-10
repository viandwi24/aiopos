<script lang="ts">
// The tax question of step 4. Every number is typed by the owner; the fields start empty (or with what the business
// already has) and there is no placeholder that looks like a rate.
import { cn, Field } from "@pos/ui";
import { messages } from "#lib";
import { validateTax } from "../plan.js";
import type { SetupWizard } from "../state.svelte.js";
import type { TaxAnswer } from "../types-plan.js";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.payments;
const uid = $props.id();
const tax = $derived(wizard.answers.tax);
const check = $derived(validateTax(tax));
const modes: TaxAnswer["mode"][] = ["no", "yes", "later"];
const label: Record<TaxAnswer["mode"], string> = { no: m.taxNo, yes: m.taxYes, later: m.taxLater };

function set(patch: Partial<TaxAnswer>) {
  wizard.change((a) => ({ ...a, tax: { ...a.tax, ...patch } }));
}
</script>

<section class="grid gap-3 rounded-xl border border-border bg-card p-4">
  <fieldset class="grid gap-2">
    <legend class="mb-1 text-[15px] font-semibold">{m.taxQuestion}</legend>
    <div class="flex flex-wrap gap-2">
      {#each modes as mode (mode)}
        {@const on = tax.mode === mode}
        <label class={cn("relative inline-flex min-h-11 cursor-pointer items-center gap-2 rounded-lg border px-4 text-[14px] has-[:focus-visible]:shadow-ring", on ? "border-primary bg-brand-soft font-medium" : "border-input")}>
          <input type="radio" class="size-4 accent-[var(--primary)]" name={`${uid}-tax`} checked={on} onchange={() => set({ mode })} />
          {label[mode]}
        </label>
      {/each}
    </div>
  </fieldset>
  {#if tax.mode === "yes"}
    <div class="grid gap-3 sm:grid-cols-3" data-testid="tax-fields">
      <Field touch label={m.taxName} maxlength={40} autocomplete="off" bind:value={() => tax.name, (v) => set({ name: String(v ?? "") })} />
      <Field touch label={m.taxPercent} inputmode="decimal" autocomplete="off" error={check.errors.taxPercent ? m.taxFormat : undefined} bind:value={() => tax.taxPercent, (v) => set({ taxPercent: String(v ?? "") })} />
      <Field touch label={m.servicePercent} inputmode="decimal" autocomplete="off" error={check.errors.servicePercent ? m.taxFormat : undefined} bind:value={() => tax.servicePercent, (v) => set({ servicePercent: String(v ?? "") })} />
    </div>
    <p class="text-[13px] text-muted-foreground">{m.percentHint}</p>
    <label class="flex min-h-11 cursor-pointer items-center gap-2 text-[14px]">
      <input type="checkbox" class="size-4 accent-[var(--primary)]" checked={tax.inclusive ?? wizard.current?.taxInclusive ?? false} onchange={(e) => set({ inclusive: e.currentTarget.checked })} />
      {m.inclusive}
    </label>
  {/if}
</section>
