<script lang="ts">
// "Pakai nota kredit" on a bill: pick one of the open credit notes of the same supplier and an amount up to the smaller
// of the note's balance and the bill's balance. The use id is made when the dialog opens and is the Idempotency-Key.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "#lib/api/result.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import Select from "#lib/ui/select.svelte";
import { type Bill, type Credit, type PurchasingApi, purchasingProblemText } from "./api.js";
import { parseRupiah } from "./format.js";

type Props = { open: boolean; bill: Bill | null; api: PurchasingApi; onsaved: (bill: Bill) => void };
let { open = $bindable(false), bill, api, onsaved }: Props = $props();

const c = messages.purchasing.creditUse;

let credits = $state<Credit[]>([]);
let creditId = $state("");
let amount = $state("");
let id = $state(uuidv7());
let error = $state<string | null>(null);
let saving = $state(false);
let loading = $state(false);
let shownFor = $state<string | null>(null);

const chosen = $derived(credits.find((x) => x.id === creditId) ?? null);
const most = $derived(chosen && bill ? Math.min(chosen.balance, bill.balance) : 0);

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = bill?.id ?? "";
  if (shownFor === key || !bill) return;
  shownFor = key;
  amount = "";
  error = null;
  credits = [];
  creditId = "";
  id = uuidv7();
  loading = true;
  void api.credits({ supplier_id: bill.supplier_id, only_open: true, offset: 0, limit: 200 }).then((r) => {
    loading = false;
    if (r.ok) {
      credits = r.data.items;
      creditId = credits[0]?.id ?? "";
    } else error = c.loadFailed;
  });
});

async function save() {
  if (saving || !bill || !chosen) return;
  error = null;
  const value = parseRupiah(amount, { min: 1, max: most });
  if (value === null) {
    error = c.badAmount;
    return;
  }
  saving = true;
  const r = await api.applyCredit(bill.id, { id, credit_id: chosen.id, amount: value });
  saving = false;
  if (r.ok) {
    open = false;
    toast.success(fill(c.saved, { amount: formatIDR(value) }));
    onsaved(r.data);
    return;
  }
  error = purchasingProblemText(r.problem);
  if (refusalKept(r.problem)) id = uuidv7();
}
</script>

<Dialog bind:open>
  <DialogContent class="sm:max-w-md">
    <DialogHeader>
      <DialogTitle>{fill(c.title, { number: bill?.number ?? "" })}</DialogTitle>
      <DialogDescription>{fill(c.lead, { balance: formatIDR(bill?.balance ?? 0) })}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      novalidate
      data-testid="credit-form"
    >
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      {#if !loading && credits.length === 0 && !error}
        <p class="text-[13.5px] text-muted-foreground">{c.none}</p>
      {:else}
        <Select label={c.credit} bind:value={creditId} data-testid="credit-select">
          {#each credits as x (x.id)}<option value={x.id}>{fill(c.option, { number: x.number, left: formatIDR(x.balance) })}</option>{/each}
        </Select>
        <div class="grid gap-1.5">
          <Field label={c.amount} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={amount} data-testid="credit-amount" />
          {#if chosen}<Button type="button" size="sm" variant="outline" class="w-fit" onclick={() => (amount = String(most))}>{c.full}</Button>{/if}
        </div>
      {/if}
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving || !chosen} data-testid="credit-save">{saving ? c.saving : c.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
