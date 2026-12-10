<script lang="ts">
// The customer of the order on top of the cart (CORE-30): name and open kasbon, or one button to add one.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import UserIcon from "phosphor-svelte/lib/User";
import XIcon from "phosphor-svelte/lib/X";
import { fill, messages } from "#lib";
import type { CartCustomer } from "../types";

const m = messages.kasir.customers;

interface Props {
  customer: CartCustomer | null | undefined;
  /** Open kasbon of that customer. */
  debt: number;
  onpick: () => void;
  onclear: () => void;
}

let { customer, debt, onpick, onclear }: Props = $props();
</script>

{#if customer}
  <div class="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface-sunken ps-3 pe-1" data-testid="customer-bar">
    <button type="button" class="grid min-h-[48px] min-w-0 flex-1 py-1 text-start focus-visible:outline-2 focus-visible:outline-ring" onclick={onpick}>
      <span class="flex items-center gap-1.5 truncate text-[14px] font-medium"><UserIcon aria-hidden="true" class="size-4 shrink-0" />{customer.name}</span>
      {#if debt > 0}<span class="num text-[12px] text-warning-text">{fill(m.debt, { amount: formatIDR(debt) })}</span>{/if}
    </button>
    <Button variant="ghost" class="size-[44px] p-0" aria-label={m.remove} data-testid="customer-clear" onclick={onclear}><XIcon aria-hidden="true" class="size-4" /></Button>
  </div>
{:else}
  <Button variant="outline" class="h-[44px] w-full justify-start gap-2 text-[14px]" data-testid="customer-open" onclick={onpick}>
    <UserIcon aria-hidden="true" class="size-4" />{m.cartAdd}
  </Button>
{/if}
