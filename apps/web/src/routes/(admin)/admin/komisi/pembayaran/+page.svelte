<script lang="ts">
// Pembayaran komisi: per staf for one month, what is due (commission plus target bonus), what was paid and what is
// left. A payout is recorded once and never edited; a mistake is taken back with a correction row.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import HandCoinsIcon from "phosphor-svelte/lib/HandCoins";
import { onMount } from "svelte";
import { messages } from "#lib";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { parseRupiah } from "#lib/catalog/price.js";
import { fill } from "#lib/catalog/text.js";
import {
  type CommissionPayable,
  type CommissionPayableRow,
  type CommissionPayout,
  commissionProblemText,
} from "#lib/commission/api.js";
import Gate from "#lib/commission/gate.svelte";
import { commissionApi as api } from "#lib/commission/instance.js";
import { dayIn } from "#lib/home/summary.js";
import { uuidv7 } from "#lib/ids.js";
import Amount from "#lib/reports/amount.svelte";
import { day as dayText } from "#lib/reports/format.js";
import { businessStore } from "#lib/shell/instance.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";

const m = messages.commission;
const t = m.payouts;

let month = $state("");
let data = $state<CommissionPayable | null>(null);
let history = $state<CommissionPayout[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);

let open = $state(false);
let target = $state<CommissionPayableRow | null>(null);
let amount = $state("");
let paidOn = $state("");
let note = $state("");
let payId = $state(uuidv7());
let busy = $state(false);
let formError = $state<string | null>(null);
let reversing = $state<CommissionPayout | null>(null);

onMount(() => {
  const today = dayIn(businessStore.timezone);
  month = today.slice(0, 7);
  void load();
});

async function load() {
  if (!/^\d{4}-\d{2}$/.test(month)) return;
  loading = true;
  const [a, h] = await Promise.all([api.payable(month), api.payouts(month)]);
  loading = false;
  if (!a.ok) {
    data = null;
    problem = a.problem;
    return;
  }
  problem = null;
  data = a.data;
  history = h.ok ? h.data.items : [];
}

function openRecord(row: CommissionPayableRow) {
  target = row;
  amount = row.outstanding > 0 ? String(row.outstanding) : "";
  paidOn = dayIn(businessStore.timezone);
  note = "";
  payId = uuidv7();
  formError = null;
  open = true;
}

async function record(event: SubmitEvent) {
  event.preventDefault();
  if (busy || !target) return;
  const value = parseRupiah(amount);
  if (value === null || value < 1 || paidOn === "") {
    formError = t.invalid;
    return;
  }
  busy = true;
  const a = await api.recordPayout({
    id: payId,
    membership_id: target.membership_id,
    month,
    amount: value,
    paid_on: paidOn,
    note: note.trim(),
  });
  busy = false;
  if (!a.ok) {
    formError = commissionProblemText(a.problem);
    return;
  }
  toast.success(t.saved);
  open = false;
  void load();
}

async function reverse() {
  const x = reversing;
  reversing = null;
  if (!x) return;
  const a = await api.recordPayout({
    id: uuidv7(),
    membership_id: x.membership_id,
    month,
    amount: -x.amount,
    paid_on: dayIn(businessStore.timezone),
    reverses_id: x.id,
  });
  if (!a.ok) {
    toast.error(commissionProblemText(a.problem));
    return;
  }
  toast.success(t.reverseSaved);
  void load();
}

const tone: Record<string, "secondary" | "default" | "outline"> = {
  none: "secondary",
  unpaid: "outline",
  partial: "outline",
  paid: "default",
  over: "outline",
};
</script>

<div class="flex flex-wrap items-end justify-between gap-3">
  <p class="max-w-2xl text-[14px] text-foreground-2">{t.lead}</p>
  <label class="grid gap-1 text-[13px] font-medium">{t.month}
    <input type="month" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm" bind:value={month} onchange={() => void load()} data-testid="payout-month" />
  </label>
</div>

{#if problem}
  <Gate {problem} />
{:else if loading}
  <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
{:else if data && data.rows.length === 0}
  <EmptyState icon={HandCoinsIcon} title={t.empty} description={t.emptyLead} testid="payout-empty" />
{:else if data}
  <div class="overflow-x-auto rounded-xl border border-border bg-card">
    <table class="w-full min-w-[820px] text-left text-[13px]" data-testid="payout-table">
      <thead class="bg-secondary text-[12px] font-medium text-muted-foreground">
        <tr>
          <th class="px-3 py-2">{t.staff}</th><th class="px-3 py-2 text-right">{t.netBase}</th><th class="px-3 py-2 text-right">{t.commission}</th>
          <th class="px-3 py-2 text-right">{t.bonus}</th><th class="px-3 py-2 text-right">{t.due}</th><th class="px-3 py-2 text-right">{t.paid}</th>
          <th class="px-3 py-2 text-right">{t.outstanding}</th><th class="px-3 py-2"></th>
        </tr>
      </thead>
      <tbody>
        {#each data.rows as row (row.membership_id)}
          <tr class="border-t border-border" data-testid={`payout-row-${row.membership_id}`}>
            <th class="px-3 py-2 text-[14px] font-medium">
              {row.staff_name}
              <span class="block text-[12px] font-normal text-muted-foreground">{row.group_name}</span>
              {#if row.next_tier}<span class="block text-[12px] font-normal text-muted-foreground">{fill(t.next, { base: formatIDR(row.next_tier.min_base), rate: String(row.next_tier.bonus_rate_bp / 100).replace(".", ",") })}</span>{/if}
            </th>
            <td class="px-3 py-2 text-right"><Amount value={row.net_base} /></td>
            <td class="px-3 py-2 text-right"><Amount value={row.commission} /></td>
            <td class="px-3 py-2 text-right"><Amount value={row.bonus} /></td>
            <td class="px-3 py-2 text-right font-medium"><Amount value={row.due} /></td>
            <td class="px-3 py-2 text-right"><Amount value={row.paid} /></td>
            <td class="px-3 py-2 text-right"><Amount value={row.outstanding} /> <Badge variant={tone[row.status]} data-testid={`payout-status-${row.membership_id}`}>{t.status[row.status]}</Badge></td>
            <td class="px-3 py-2 text-right whitespace-nowrap"><Button size="sm" variant="outline" onclick={() => openRecord(row)} data-testid={`payout-record-${row.membership_id}`}>{t.record}</Button></td>
          </tr>
        {/each}
      </tbody>
      <tfoot>
        <tr class="border-t border-border bg-secondary/50 font-medium">
          <td class="px-3 py-2" colspan="4">{t.total}</td>
          <td class="px-3 py-2 text-right"><Amount value={data.due} /></td>
          <td class="px-3 py-2 text-right"><Amount value={data.paid} /></td>
          <td class="px-3 py-2 text-right"><Amount value={data.outstanding} /></td>
          <td></td>
        </tr>
      </tfoot>
    </table>
  </div>

  <section class="grid gap-2" data-testid="payout-history">
    <h3 class="text-[15px] font-semibold">{t.historyTitle}</h3>
    {#if history.length === 0}
      <p class="text-[13px] text-muted-foreground">{t.historyEmpty}</p>
    {:else}
      <ul class="grid gap-1.5">
        {#each history as h (h.id)}
          <li class="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-card px-3 py-2 text-[13px]">
            <span class="min-w-0 flex-1">
              <span class="font-medium">{h.staff_name}</span> · {dayText(h.paid_on)}
              {#if h.reverses_id}<Badge variant="secondary">{t.correction}</Badge>{/if}
              {#if h.note}<span class="block text-muted-foreground">{h.note}</span>{/if}
            </span>
            <Amount value={h.amount} />
            {#if h.amount > 0}<Button size="sm" variant="ghost" onclick={() => (reversing = h)}>{t.reverse}</Button>{/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
{/if}

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{t.sheetTitle}{target ? `: ${target.staff_name}` : ""}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={record} novalidate data-testid="payout-form">
      {#if formError}<Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>{/if}
      <Field label={t.amount} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={amount} data-testid="payout-amount" />
      <label class="grid gap-1.5 text-[13px] font-medium">{t.paidOn}<input type="date" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm" bind:value={paidOn} data-testid="payout-date" /></label>
      <Field label={t.note} maxlength={200} autocomplete="off" bind:value={note} />
      <div><Button type="submit" disabled={busy} data-testid="payout-save">{t.record}</Button></div>
    </form>
  </SheetContent>
</Sheet>

<ConfirmDialog
  open={reversing !== null}
  title={t.reverseTitle}
  description={t.reverseBody}
  confirmLabel={t.reverseConfirm}
  destructive
  onconfirm={() => void reverse()}
/>
