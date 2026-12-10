<script lang="ts">
// The strip on top of the cart while it is an open bill (CORE-14): its label, who else holds it, rename and close.
import { Button } from "@pos/ui/ui/button";
import LockSimpleIcon from "phosphor-svelte/lib/LockSimple";
import PencilSimpleIcon from "phosphor-svelte/lib/PencilSimple";
import XIcon from "phosphor-svelte/lib/X";
import { fill, messages } from "#lib";
import type { BillClaim } from "../openbill";

const m = messages.kasir.bills;

interface Props {
  label: string;
  /** Another device holds the bill: adding is fine, paying waits. */
  claim: BillClaim | null;
  /** Edits not yet sent. */
  dirty: boolean;
  onrename: () => void;
  onclose: () => void;
}

let { label, claim, dirty, onrename, onclose }: Props = $props();
</script>

<div class="grid gap-1.5 rounded-lg border border-brand-soft-border bg-brand-soft px-3 py-2 text-brand-soft-text" data-testid="bill-bar">
  <div class="flex items-center justify-between gap-2">
    <p class="min-w-0 truncate text-[15px] font-semibold" data-testid="bill-label">{fill(m.bill, { name: label })}{#if dirty}<span class="ms-1 text-[12px] font-normal">*</span>{/if}</p>
    <div class="flex shrink-0 gap-1">
      <Button variant="ghost" class="h-[44px] px-2 text-[13px]" onclick={onrename} data-testid="bill-rename"><PencilSimpleIcon aria-hidden="true" class="size-4" />{m.rename}</Button>
      <Button variant="ghost" class="h-[44px] px-2 text-[13px]" onclick={onclose} data-testid="bill-close"><XIcon aria-hidden="true" class="size-4" />{m.closeBill}</Button>
    </div>
  </div>
  {#if claim}
    <p class="flex items-start gap-1.5 text-[12px] text-warning-text" role="status" data-testid="bill-held">
      <LockSimpleIcon aria-hidden="true" class="mt-0.5 size-4 shrink-0" />{fill(m.held, { device: claim.device_code })}
    </p>
  {/if}
</div>
