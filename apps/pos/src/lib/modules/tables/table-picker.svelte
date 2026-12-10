<script lang="ts">
// The floor as a dialog (module fnb.tables): tables by area, one tap to choose. Three ways in (tables-state.svelte.ts):
// "pick" for the cart on screen, "join" to put several tables on one bill, "browse" from the menu (a full floor view:
// a busy table opens its bill). Words are the module's own (messages.ts).
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill } from "#lib";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { type FloorTable, groupByArea, statusOf, toggleJoined } from "./floor";
import { tablesMessages as m } from "./messages";
import { tablesUi } from "./tables-state.svelte";

const host = $derived(getModuleHost());
const mode = $derived(tablesUi.mode);
const cart = $derived(tablesUi.target);
const groups = $derived(groupByArea(tablesUi.tables));
const bills = $derived(host?.state().bills ?? []);
const current = $derived(cart ? tablesUi.tablesOf(cart).map((t) => t.id) : []);

let selection = $state<string[]>([]);
let note = $state<string | null>(null);
/** In browse mode, a table with several bills lists them under the floor. */
let expanded = $state<string | null>(null);

$effect(() => {
  if (mode !== null) {
    selection = mode === "join" ? [...current] : [];
    note = null;
    expanded = null;
  }
});

const title = $derived(mode === "join" ? m.joinTitle : mode === "browse" ? m.browseTitle : m.pickTitle);
const lead = $derived(mode === "join" ? m.joinLead : mode === "browse" ? m.browseLead : m.pickLead);

function billName(id: string): string {
  return bills.find((b) => b.id === id)?.label ?? "";
}

async function apply(ids: string[]): Promise<void> {
  if (!host || !cart) return;
  if (await tablesUi.choose(host, cart, ids)) tablesUi.closePicker();
  else note = m.failed;
}

async function openBill(id: string): Promise<void> {
  if (!host) return;
  const r = await host.openBill(id);
  if (r === "ok") tablesUi.closePicker();
  else note = r === "gone" ? m.gone : m.openFailed;
}

async function tap(t: FloorTable): Promise<void> {
  note = null;
  if (mode === "join") {
    selection = toggleJoined(selection, t.id);
    return;
  }
  if (mode === "browse") {
    const busy = t.bills.filter((b) => bills.some((x) => x.id === b.order_id));
    if (busy.length === 1 && busy[0]) return openBill(busy[0].order_id);
    if (busy.length > 1) {
      expanded = expanded === t.id ? null : t.id;
      return;
    }
    if (!cart || cart.open) {
      note = m.closeBillFirst;
      return;
    }
  }
  await apply([t.id]);
}

const expandedBills = $derived(tablesUi.tables.find((t) => t.id === expanded)?.bills ?? []);
const card =
  "grid min-h-[72px] content-between gap-1 rounded-lg border p-2.5 text-start focus-visible:outline-2 focus-visible:outline-ring";
</script>

<Dialog.Root open={mode !== null} onOpenChange={(o) => !o && tablesUi.closePicker()}>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[680px]" data-testid="table-picker">
    {#if mode !== null}
      <Dialog.Header>
        <Dialog.Title>{title}</Dialog.Title>
        <Dialog.Description>{lead}</Dialog.Description>
      </Dialog.Header>
      {#if tablesUi.tables.length === 0}
        <p class="rounded-lg border border-dashed border-border px-4 py-6 text-center text-foreground-2" data-testid="table-empty">{m.empty}</p>
      {:else}
        <div class="grid max-h-[58dvh] gap-4 overflow-y-auto">
          {#each groups as g (g.key)}
            <section class="grid gap-2" aria-label={g.name ?? m.noArea}>
              {#if groups.length > 1 || g.name}<h3 class="text-[13px] font-semibold text-foreground-2">{g.name ?? m.noArea}</h3>{/if}
              <ul class="grid grid-cols-2 gap-2 sm:grid-cols-3">
                {#each g.tables as t (t.id)}
                  {@const busy = statusOf(t) === "occupied"}
                  {@const chosen = mode === "join" ? selection.includes(t.id) : current.includes(t.id)}
                  <li>
                    <button
                      type="button"
                      class="{card} w-full {chosen ? 'border-brand bg-brand-soft text-brand-soft-text' : busy ? 'border-brand-soft-border bg-brand-soft/50' : 'border-border bg-card hover:bg-accent'}"
                      aria-pressed={mode === "join" ? chosen : undefined}
                      data-testid="table-card"
                      data-status={statusOf(t)}
                      onclick={() => tap(t)}
                    >
                      <span class="truncate text-[15px] font-semibold">{t.name}</span>
                      <span class="text-[12px] {busy ? 'text-brand-soft-text' : 'text-foreground-2'}">
                        {#if mode === "join" && chosen}{m.selected}{selection[0] === t.id ? ` · ${m.main}` : ` · ${m.joined}`}
                        {:else if busy}{t.bills.length > 1 ? fill(m.bills, { count: t.bills.length }) : (billName(t.bills[0]?.order_id ?? "") || m.occupied)}
                        {:else}{m.free}{#if t.seats} · {fill(m.seats, { count: t.seats })}{/if}{/if}
                      </span>
                    </button>
                  </li>
                {/each}
              </ul>
            </section>
          {/each}
        </div>
        {#if expanded}
          <ul class="grid rounded-lg border border-border" data-testid="table-bills">
            {#each expandedBills as b (b.order_id)}
              <li class="border-b border-border-2 last:border-b-0">
                <button type="button" class="min-h-[48px] w-full px-3 text-start text-[15px] hover:bg-accent" onclick={() => openBill(b.order_id)}>{billName(b.order_id) || b.order_id.slice(0, 8)}</button>
              </li>
            {/each}
          </ul>
        {/if}
      {/if}
      {#if note}<p class="text-[13px] text-warning-text" role="status" data-testid="table-note">{note}</p>{/if}
      <Dialog.Footer class="gap-2">
        <Button variant="ghost" class="h-[48px]" onclick={() => tablesUi.closePicker()}>{mode === "browse" ? m.close : m.cancel}</Button>
        {#if mode === "pick" && cart}
          {#if current.length > 0}<Button variant="outline" class="h-[48px]" data-testid="table-release" onclick={() => apply([])}>{m.release}</Button>{/if}
          {#if tablesUi.tables.length > 1}<Button variant="outline" class="h-[48px]" data-testid="table-join" onclick={() => tablesUi.open("join", cart)}>{m.join}</Button>{/if}
        {:else if mode === "join"}
          <Button class="h-[48px]" disabled={selection.length === 0} data-testid="table-join-done" onclick={() => apply(selection)}>{m.done}</Button>
        {/if}
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
