<script lang="ts">
// Extra taxes and extra fees (PAR-16) on the "Uang" tab: the default tax stays the single field above; a business with
// one tax sees nothing new here but two empty lists and an "add" button. No rate is ever suggested (AGENTS.md rule 8).
import { Field } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import PlusIcon from "phosphor-svelte/lib/Plus";
import { messages } from "#lib";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";
import SwitchRow from "#lib/ui/switch-row.svelte";
import {
  type DraftErrors,
  MAX_EXTRA_TAXES,
  MAX_FEES,
  ORDER_TYPES,
  type OrderType,
  type SettingsDraft,
} from "./form.js";

let { draft = $bindable(), errors }: { draft: SettingsDraft; errors: DraftErrors } = $props();
const m = messages.settings.money.charges;
const orderTypes = messages.settings.orderTypes;

function toggleType(row: SettingsDraft["fees"][number], type: OrderType, on: boolean) {
  row.order_types = on ? [...row.order_types, type] : row.order_types.filter((t) => t !== type);
}
</script>

<Panel title={m.extraTitle} description={m.extraLead} testid="extra-taxes">
  <div class="grid gap-3 sm:max-w-xs">
    <Field label={m.taxName} hint={m.taxNameHint} error={errors.tax_name} bind:value={draft.tax_name} />
  </div>
  {#each draft.extra_taxes as row, i (i)}
    <div class="grid gap-2 rounded-lg border border-border-2 p-3" data-testid="extra-tax-row">
      <div class="grid gap-3 sm:grid-cols-[1fr_8rem]">
        <Field label={m.extraName} bind:value={row.name} />
        <Field label={m.extraRate} inputmode="decimal" class="[&_input]:font-mono" bind:value={row.rate} />
      </div>
      <SwitchRow label={m.compound} bind:checked={row.compound} />
      <div><Button variant="ghost" type="button" onclick={() => (draft.extra_taxes = draft.extra_taxes.filter((_, j) => j !== i))}>{m.remove}</Button></div>
    </div>
  {/each}
  {#if errors.extra_taxes}<p class="text-[13px] text-destructive" role="alert">{errors.extra_taxes}</p>{/if}
  {#if draft.extra_taxes.length < MAX_EXTRA_TAXES}
    <div>
      <Button variant="outline" type="button" data-testid="add-extra-tax" onclick={() => (draft.extra_taxes = [...draft.extra_taxes, { name: "", rate: "", compound: false }])}>
        <PlusIcon aria-hidden="true" class="size-4" />{m.extraAdd}
      </Button>
    </div>
  {/if}
</Panel>

<Panel title={m.feeTitle} description={m.feeLead} testid="extra-fees">
  {#each draft.fees as row, i (i)}
    <div class="grid gap-2 rounded-lg border border-border-2 p-3" data-testid="fee-row">
      <div class="grid gap-3 sm:grid-cols-[1fr_12rem_8rem]">
        <Field label={m.feeName} bind:value={row.name} />
        <Select label={m.feeKind} bind:value={row.kind}>
          <option value="percent">{m.feePercent}</option>
          <option value="amount">{m.feeAmount}</option>
        </Select>
        <Field label={m.feeValue} inputmode="decimal" class="[&_input]:font-mono" bind:value={row.value} />
      </div>
      <SwitchRow label={m.feeTaxable} bind:checked={row.taxable} />
      <div class="grid gap-1 sm:max-w-sm">
        <Select label={m.feeAppliesTo} bind:value={row.applies_to}>
          <option value="all">{m.feeAppliesAll}</option>
          <option value="product_flag">{m.feeAppliesFlag}</option>
        </Select>
        {#if row.applies_to === "product_flag"}<p class="text-[12px] text-muted-foreground">{m.feeAppliesFlagHint}</p>{/if}
      </div>
      <fieldset class="grid gap-2">
        <legend class="mb-1 text-[13px] font-medium">{m.feeTypes}</legend>
        <div class="flex flex-wrap gap-2">
          {#each ORDER_TYPES as type (type)}
            <label class="flex h-8 cursor-pointer items-center gap-2 rounded-md border border-input bg-card px-3 text-[13px] has-[:checked]:border-primary has-[:checked]:bg-brand-soft">
              <input type="checkbox" class="accent-[var(--primary)]" checked={row.order_types.includes(type)} onchange={(e) => toggleType(row, type, e.currentTarget.checked)} />
              {orderTypes[type]}
            </label>
          {/each}
        </div>
      </fieldset>
      <div><Button variant="ghost" type="button" onclick={() => (draft.fees = draft.fees.filter((_, j) => j !== i))}>{m.remove}</Button></div>
    </div>
  {/each}
  {#if errors.fees}<p class="text-[13px] text-destructive" role="alert">{errors.fees}</p>{/if}
  {#if draft.fees.length < MAX_FEES}
    <div>
      <Button variant="outline" type="button" data-testid="add-fee" onclick={() => (draft.fees = [...draft.fees, { name: "", kind: "percent", value: "", taxable: false, order_types: [], applies_to: "all" }])}>
        <PlusIcon aria-hidden="true" class="size-4" />{m.feeAdd}
      </Button>
    </div>
  {/if}
</Panel>
