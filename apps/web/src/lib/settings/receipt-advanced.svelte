<script lang="ts">
// The "Lanjutan" panel of the receipt tab (PAR-19): closed by default, every switch off until the owner turns it on,
// so the five switches in front stay the whole story for most businesses. The draft belongs to the page; this only
// binds its fields.
import { Field } from "@pos/ui";
import { messages } from "#lib";
import SwitchRow from "#lib/ui/switch-row.svelte";
import type { DraftErrors, SettingsDraft } from "./form.js";
import { MAX_RECEIPT_PREFIX } from "./form.js";

let { draft = $bindable(), errors }: { draft: SettingsDraft; errors: DraftErrors } = $props();
const m = messages.settings.receipt.advanced;
</script>

<details class="group border-t border-border-2" data-testid="receipt-advanced">
  <summary class="flex cursor-pointer list-none items-center justify-between gap-3 py-3 text-[14px] font-medium">
    <span>{m.title}</span>
    <span class="text-[18px] leading-none text-muted-foreground transition-transform group-open:rotate-45" aria-hidden="true">+</span>
  </summary>
  <div class="grid gap-1 pb-3">
    <p class="text-[13px] text-muted-foreground">{m.lead}</p>
    <div class="divide-y divide-border-2">
      <SwitchRow label={m.totalQty} hint={m.totalQtyHint} bind:checked={draft.receipt_show_total_qty} testid="adv-total-qty" />
      <SwitchRow label={m.hideTaxPercent} hint={m.hideTaxPercentHint} bind:checked={draft.receipt_hide_tax_percent} testid="adv-hide-tax" />
      <SwitchRow label={m.customerAddress} hint={m.customerAddressHint} bind:checked={draft.receipt_show_customer_address} testid="adv-customer-address" />
      <SwitchRow label={m.debtSignature} hint={m.debtSignatureHint} bind:checked={draft.receipt_show_debt_signature} testid="adv-signature" />
      <SwitchRow label={m.points} hint={m.pointsHint} bind:checked={draft.receipt_show_points} testid="adv-points" />
      <SwitchRow label={m.sequence} hint={m.sequenceHint} bind:checked={draft.receipt_show_sequence} testid="adv-sequence" />
    </div>
    <Field
      label={m.prefix}
      hint={m.prefixHint}
      error={errors.receipt_number_prefix}
      class="[&_input]:font-mono"
      maxlength={MAX_RECEIPT_PREFIX}
      bind:value={draft.receipt_number_prefix}
    />
  </div>
</details>
