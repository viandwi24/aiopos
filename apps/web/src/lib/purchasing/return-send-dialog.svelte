<script lang="ts">
// "Kirim retur": the last step. Stock leaves the outlet and the value is settled one of two ways: taken off the open
// bills of the supplier ("Potong hutang supplier", the default) or kept whole as a credit note. A sent return cannot
// be changed, so the dialog says so before the button.
import { formatIDR } from "@pos/ui";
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
import { fill } from "#lib/catalog/text.js";
import { type PurchasingApi, purchasingProblemText, type Return, type Settlement } from "./api.js";

type Props = { open: boolean; ret: Return | null; api: PurchasingApi; onsent: (r: Return) => void };
let { open = $bindable(false), ret, api, onsent }: Props = $props();

const d = messages.purchasing.returns.sendDialog;

let settlement = $state<Settlement>("bill");
let error = $state<string | null>(null);
let sending = $state(false);
let shownFor = $state<string | null>(null);

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = ret?.id ?? "";
  if (shownFor === key) return;
  shownFor = key;
  settlement = "bill";
  error = null;
});

async function send() {
  if (sending || !ret) return;
  error = null;
  sending = true;
  const r = await api.sendReturn(ret.id, settlement);
  sending = false;
  if (r.ok) {
    open = false;
    toast.success(fill(d.sent, { number: r.data.number }));
    onsent(r.data);
    return;
  }
  error = purchasingProblemText(r.problem);
}

const choices = [
  { value: "bill" as const, label: d.bill, hint: d.billHint },
  { value: "credit" as const, label: d.credit, hint: d.creditHint },
];
</script>

<Dialog bind:open>
  <DialogContent class="sm:max-w-lg">
    <DialogHeader>
      <DialogTitle>{fill(d.title, { number: ret?.number ?? "" })}</DialogTitle>
      <DialogDescription>{fill(d.lead, { total: formatIDR(ret?.total ?? 0) })}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void send();
      }}
      novalidate
      data-testid="return-send-form"
    >
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <fieldset class="grid gap-2">
        {#each choices as c (c.value)}
          <label class="flex items-start gap-2.5 rounded-lg border border-border p-3 text-[13.5px] has-[:checked]:border-primary">
            <input type="radio" name="settlement" class="mt-1" value={c.value} bind:group={settlement} data-testid={`settlement-${c.value}`} />
            <span class="grid gap-0.5">
              <span class="font-medium">{c.label}</span>
              <span class="text-xs text-muted-foreground">{c.hint}</span>
            </span>
          </label>
        {/each}
      </fieldset>
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={sending} data-testid="return-send-confirm">{sending ? d.sending : d.confirm}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
