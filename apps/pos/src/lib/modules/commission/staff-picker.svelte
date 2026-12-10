<script lang="ts">
// Slot cashier.line_actions: "Staf: pilih" under a cart line of a service product; a tap lists the staff on this
// device and the choice is kept for the sale hook. Nothing shows for goods, so the sale screen stays as quiet as
// without the module (and a cash sale of goods is still product, Bayar, Uang pas).
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill } from "#lib";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { STAFF_TABLE, type StaffRow } from "../../cashier/staff";
import type { CartLine } from "../../cashier/types";
import "./hook";
import { asksForStaff } from "./logic";
import { commissionMessages as m } from "./messages";
import { clearStaff, setStaff, staffOf } from "./state";

let { line }: { line: CartLine } = $props();

const host = $derived(getModuleHost());
let kinds = $state<Record<string, string>>({});
let people = $state<{ id: string; name: string }[]>([]);
let open = $state(false);
let tick = $state(0);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void Promise.all([
    host.store.list<{ id: string; kind?: string }>("products"),
    host.store.list<StaffRow>(STAFF_TABLE),
  ]).then(([products, staff]) => {
    kinds = Object.fromEntries(products.map((p) => [p.id, p.kind ?? ""]));
    people = staff
      .filter((s) => !s.archived_at)
      .map((s) => ({ id: s.id, name: s.display_name }))
      .sort((a, b) => a.name.localeCompare(b.name, "id"));
  });
});

// The module going off (this component leaves the slot) forgets the choices.
$effect(() => () => clearStaff());

const name = $derived(line.variant_name ? `${line.product_name} ${line.variant_name}` : line.product_name);
const chosen = $derived.by(() => {
  void tick;
  return staffOf(line.id);
});

function choose(person: { id: string; name: string } | null) {
  setStaff(line.id, person);
  tick += 1;
  open = false;
}
</script>

{#if line.status === "active" && asksForStaff(kinds[line.product_id])}
  <button
    type="button"
    class="h-[48px] justify-self-start rounded-md px-2 text-[14px] font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring {chosen ? 'text-accent-strong' : 'text-muted-foreground'}"
    onclick={() => (open = true)}
    aria-label={fill(m.openLabel, { name })}
    data-testid="commission-staff-open"
  >{chosen ? fill(m.chosen, { staff: chosen.name }) : m.open}</button>

  <Dialog.Root bind:open>
    <Dialog.Content>
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { name })}</Dialog.Title>
        <Dialog.Description>{m.description}</Dialog.Description>
      </Dialog.Header>
      <ul class="grid max-h-[320px] gap-1 overflow-y-auto">
        <li><Button variant="outline" class="h-[48px] w-full justify-start" onclick={() => choose(null)} data-testid="commission-staff-none">{m.none}</Button></li>
        {#each people as p (p.id)}
          <li><Button variant={chosen?.id === p.id ? "default" : "outline"} class="h-[48px] w-full justify-start" onclick={() => choose(p)} data-testid="commission-staff-option">{p.name}</Button></li>
        {:else}
          <li class="text-[13px] text-muted-foreground">{m.empty}</li>
        {/each}
      </ul>
      <Dialog.Footer>
        <Button class="h-[48px]" onclick={() => (open = false)}>{m.done}</Button>
      </Dialog.Footer>
    </Dialog.Content>
  </Dialog.Root>
{/if}
