<script lang="ts">
// A manual entry (opening balance, a correction): date, memo, lines. The page shows the difference as the
// person types; the server refuses anything unbalanced. The id is made when the sheet opens (Idempotency-Key).
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import Select from "../ui/select.svelte";
import { type Account, type AccountingApi, accountingProblemText, parseRupiah } from "./api.js";

type Props = { open: boolean; accounts: Account[]; today: string; api: AccountingApi; onsaved: () => void };
let { open = $bindable(), accounts, today, api, onsaved }: Props = $props();

const m = messages.accounting.manual;
interface Row {
  key: number;
  account: string;
  debit: string;
  credit: string;
}

let n = 0;
const blank = (): Row => ({ key: ++n, account: "", debit: "", credit: "" });
let date = $state("");
let memo = $state("");
let rows = $state<Row[]>([blank(), blank()]);
let id = $state(uuidv7());
let busy = $state(false);
let formError = $state<string | null>(null);
let wasOpen = false;

$effect(() => {
  if (open && !wasOpen) {
    date = today;
    memo = "";
    rows = [blank(), blank()];
    id = uuidv7();
    formError = null;
  }
  wasOpen = open;
});

const sums = $derived.by(() => {
  let debit = 0;
  let credit = 0;
  for (const r of rows) {
    debit += parseRupiah(r.debit) ?? 0;
    credit += parseRupiah(r.credit) ?? 0;
  }
  return { debit, credit };
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  const lines = [];
  for (const r of rows) {
    const debit = parseRupiah(r.debit);
    const credit = parseRupiah(r.credit);
    if (r.account === "" && !r.debit && !r.credit) continue;
    if (r.account === "" || debit === null || credit === null || debit > 0 === credit > 0) {
      formError = m.invalid;
      return;
    }
    lines.push({ account_id: r.account, debit, credit });
  }
  if (!date || lines.length < 2 || sums.debit !== sums.credit) {
    formError = m.invalid;
    return;
  }
  formError = null;
  busy = true;
  const result = await api.createManual({ id, date, memo: memo.trim(), lines });
  busy = false;
  if (!result.ok) {
    formError = accountingProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  toast.success(m.saved);
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-xl">
    <SheetHeader><SheetTitle>{m.title}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="manual-form">
      <p class="text-[13px] text-foreground-2">{m.lead}</p>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={m.date} type="date" max={today} bind:value={date} data-testid="manual-date" />
      <Field label={m.memo} placeholder={m.memoPlaceholder} maxlength={200} autocomplete="off" bind:value={memo} data-testid="manual-memo" />
      <div class="grid gap-3">
        {#each rows as row, i (row.key)}
          <div class="grid grid-cols-[1fr_7rem_7rem_auto] items-end gap-2">
            <Select label={i === 0 ? m.account : undefined} aria-label={m.account} bind:value={row.account} data-testid={`manual-account-${i}`}>
              <option value="">{m.pick}</option>
              {#each accounts as a (a.id)}<option value={a.id}>{a.code} {a.name}</option>{/each}
            </Select>
            <Field label={m.debit} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={row.debit} data-testid={`manual-debit-${i}`} />
            <Field label={m.credit} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={row.credit} data-testid={`manual-credit-${i}`} />
            <Button type="button" variant="ghost" size="sm" disabled={rows.length <= 2} onclick={() => (rows = rows.filter((r) => r.key !== row.key))}>{m.removeLine}</Button>
          </div>
        {/each}
        <div><Button type="button" variant="outline" size="sm" disabled={rows.length >= 40} onclick={() => (rows = [...rows, blank()])}>{m.addLine}</Button></div>
      </div>
      <p class="text-[13px] text-foreground-2" data-testid="manual-totals">
        {fill(m.totals, { debit: formatIDR(sums.debit), credit: formatIDR(sums.credit) })}
        {#if sums.debit !== sums.credit} · {fill(m.diff, { diff: formatIDR(Math.abs(sums.debit - sums.credit)) })}{/if}
      </p>
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="manual-submit">{busy ? messages.common.saving : m.submit}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
