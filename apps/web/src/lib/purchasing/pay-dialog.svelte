<script lang="ts">
// "Bayar hutang": an amount up to the balance, cash or transfer. Payments are never undone, so the dialog says so and
// offers "Lunasi" to fill the whole balance. The payment id is made when the dialog opens and is the Idempotency-Key.
import { Field, formatIDR, SegmentedControl } from "@pos/ui";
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
import { type Bill, type PayMethod, type PurchasingApi, purchasingProblemText } from "./api.js";
import { parseRupiah } from "./format.js";

type Props = { open: boolean; bill: Bill | null; api: PurchasingApi; onsaved: (bill: Bill) => void };
let { open = $bindable(false), bill, api, onsaved }: Props = $props();

const m = messages.purchasing;
const p = m.pay;

let amount = $state("");
let method = $state<PayMethod>("transfer");
let note = $state("");
let id = $state(uuidv7());
let error = $state<string | null>(null);
let saving = $state(false);
let shownFor = $state<string | null>(null);

const options = [
  { value: "transfer" as const, label: m.methods.transfer },
  { value: "cash" as const, label: m.methods.cash },
];

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = bill?.id ?? "";
  if (shownFor === key) return;
  shownFor = key;
  amount = "";
  method = "transfer";
  note = "";
  error = null;
  id = uuidv7();
});

async function save() {
  if (saving || !bill) return;
  error = null;
  const value = parseRupiah(amount, { min: 1, max: bill.balance });
  if (value === null) {
    error = p.badAmount;
    return;
  }
  saving = true;
  const result = await api.pay(bill.id, {
    id,
    amount: value,
    method,
    ...(note.trim() !== "" ? { note: note.trim() } : {}),
  });
  saving = false;
  if (result.ok) {
    open = false;
    toast.success(fill(p.saved, { amount: formatIDR(value) }));
    onsaved(result.data);
    return;
  }
  error = purchasingProblemText(result.problem);
  if (refusalKept(result.problem)) id = uuidv7();
}
</script>

<Dialog bind:open>
  <DialogContent class="sm:max-w-md">
    <DialogHeader>
      <DialogTitle>{fill(p.title, { number: bill?.number ?? "" })}</DialogTitle>
      <DialogDescription>{fill(p.lead, { balance: formatIDR(bill?.balance ?? 0) })}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      novalidate
      data-testid="pay-form"
    >
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <div class="grid gap-1.5">
        <Field label={p.amount} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={amount} data-testid="pay-amount" />
        {#if bill}<Button type="button" size="sm" variant="outline" class="w-fit" onclick={() => (amount = String(bill.balance))}>{p.full}</Button>{/if}
      </div>
      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{p.method}</span>
        <SegmentedControl size="compact" label={p.method} {options} value={method} onchange={(v: PayMethod) => (method = v)} testid="pay-method" />
        {#if method === "cash"}<p class="text-xs text-muted-foreground">{p.cashNote}</p>{/if}
      </div>
      <Field label={p.note} maxlength={200} autocomplete="off" bind:value={note} />
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving} data-testid="pay-save">{saving ? p.saving : p.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
