<script lang="ts">
// Catat pemasukan atau pengeluaran (PAR-03): amount, category, day, note. The id is made when the sheet opens and
// is the Idempotency-Key, so a retry after a lost answer never writes a second entry. A refusal that keeps the
// request (a bad amount) keeps the id too; a refusal of the request itself gets a fresh one.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { parseRupiah } from "../catalog/price.js";
import { uuidv7 } from "../ids.js";
import Select from "../ui/select.svelte";
import { type EntryKind, type FinanceApi, type FinanceCategory, financeProblemText } from "./api.js";

type Outlet = { id: string; name: string };
type Props = {
  open: boolean;
  api: FinanceApi;
  categories: FinanceCategory[];
  outlets: Outlet[];
  today: string;
  onsaved: () => void;
  oncategory: () => void;
};
let { open = $bindable(), api, categories, outlets, today, onsaved, oncategory }: Props = $props();

const m = messages.finance.record;
let kind = $state<EntryKind>("expense");
let amount = $state("");
let category = $state("");
let day = $state("");
let outlet = $state("");
let note = $state("");
let newCategory = $state("");
let id = $state(uuidv7());
let busy = $state(false);
let formError = $state<string | null>(null);
let wasOpen = false;

const choices = $derived(categories.filter((c) => c.kind === kind && !c.archived));
const amountValue = $derived(parseRupiah(amount));

$effect(() => {
  if (open && !wasOpen) {
    kind = "expense";
    amount = "";
    category = "";
    day = today;
    // One outlet: the entry belongs to it. Several: the owner picks, "whole business" being the first choice.
    outlet = outlets.length === 1 ? (outlets[0]?.id ?? "") : "";
    note = "";
    newCategory = "";
    id = uuidv7();
    formError = null;
  }
  wasOpen = open;
});

function pickKind(next: EntryKind) {
  kind = next;
  category = "";
}

async function addCategory() {
  const name = newCategory.trim();
  if (!name || busy) return;
  busy = true;
  const result = await api.createCategory({ id: uuidv7(), name, kind });
  busy = false;
  if (!result.ok) {
    formError = financeProblemText(result.problem);
    return;
  }
  formError = null;
  newCategory = "";
  category = result.data.id;
  toast.success(m.categorySaved);
  oncategory();
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  if (amountValue === null || amountValue <= 0) {
    formError = m.amountInvalid;
    return;
  }
  if (!category || !day) {
    formError = m.invalid;
    return;
  }
  formError = null;
  busy = true;
  const result = await api.record({
    id,
    outlet_id: outlet === "" ? null : outlet,
    category_id: category,
    amount: amountValue,
    occurred_on: day,
    note: note.trim(),
  });
  busy = false;
  if (!result.ok) {
    formError = financeProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  toast.success(m.saved);
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{m.title}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="finance-form">
      <p class="text-[13px] text-foreground-2">{m.lead}</p>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{m.kind}</span>
        <div class="grid grid-cols-2 gap-2" role="group" aria-label={m.kind}>
          {#each ["expense", "income"] as const as k (k)}
            <Button type="button" variant={kind === k ? "default" : "outline"} aria-pressed={kind === k} onclick={() => pickKind(k)} data-testid={`finance-kind-${k}`}>
              {messages.finance.kinds[k]}
            </Button>
          {/each}
        </div>
      </div>
      <Field label={m.amount} hint={amountValue ? formatIDR(amountValue) : m.amountHint} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={amount} data-testid="finance-amount" />
      <Select label={m.category} bind:value={category} data-testid="finance-category">
        <option value="">{m.pick}</option>
        {#each choices as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
      </Select>
      <div class="flex items-end gap-2">
        <Field label={m.addCategory} placeholder={m.categoryName} maxlength={60} autocomplete="off" class="flex-1" bind:value={newCategory} data-testid="finance-new-category" />
        <Button type="button" variant="outline" disabled={busy || newCategory.trim() === ""} onclick={() => void addCategory()} data-testid="finance-add-category">{m.categoryAdd}</Button>
      </div>
      <Field label={m.day} type="date" max={today} bind:value={day} data-testid="finance-day" />
      {#if outlets.length > 1}
        <Select label={m.outlet} bind:value={outlet} data-testid="finance-outlet">
          <option value="">{messages.finance.list.wholeBusiness}</option>
          {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
        </Select>
      {/if}
      <Field label={m.note} placeholder={m.notePlaceholder} maxlength={300} autocomplete="off" bind:value={note} data-testid="finance-note" />
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="finance-submit">{busy ? m.saving : m.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
