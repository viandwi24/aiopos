<script lang="ts">
// The free-text address of a customer on the detail page (PAR-19): shown as text, edited in place, saved on its own
// (PUT /customers/{id}/address). The paper receipt prints it under the name only when the business turned that option on.
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { Textarea } from "@pos/ui/ui/textarea";
import { messages } from "#lib";
import type { Customer, CustomersApi } from "./api.js";
import { customerProblemText } from "./rules.js";

let { api, customer, onsaved }: { api: CustomersApi; customer: Customer; onsaved: (c: Customer) => void } =
  $props();
const m = messages.customers.detail.address;

let editing = $state(false);
let text = $state("");
let busy = $state(false);
let error = $state<string | null>(null);

function start() {
  text = customer.address ?? "";
  error = null;
  editing = true;
}

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  if ([...text.trim()].length > 300) {
    error = m.tooLong;
    return;
  }
  busy = true;
  error = null;
  const result = await api.setAddress(customer.id, text.trim());
  busy = false;
  if (!result.ok) {
    error = customerProblemText(result.problem);
    return;
  }
  editing = false;
  onsaved(result.data);
  toast.success(m.saved);
}
</script>

<div class="grid gap-1" data-testid="customer-address">
  <div class="flex items-center justify-between gap-2">
    <span class="text-xs text-muted-foreground">{m.label}</span>
    {#if !editing}<Button variant="ghost" size="sm" onclick={start} data-testid="edit-address">{m.edit}</Button>{/if}
  </div>
  {#if editing}
    <form class="grid gap-2" onsubmit={save} novalidate>
      <Textarea rows={2} maxlength={300} aria-label={m.label} bind:value={text} />
      <p class="text-xs {error ? 'text-destructive-text' : 'text-muted-foreground'}">{error ?? m.hint}</p>
      <div class="flex gap-2">
        <Button type="submit" size="sm" disabled={busy}>{m.save}</Button>
        <Button type="button" variant="outline" size="sm" onclick={() => (editing = false)}>{m.cancel}</Button>
      </div>
    </form>
  {:else}
    <p class="whitespace-pre-line text-[14px]">{customer.address ?? messages.common.none}</p>
  {/if}
</div>
