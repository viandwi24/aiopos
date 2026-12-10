<script lang="ts">
// Laporan komisi: per staf for a period, an optional ledger detail, and the Excel/CSV export. Read only.
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import HandCoinsIcon from "phosphor-svelte/lib/HandCoins";
import { onMount } from "svelte";
import { messages } from "#lib";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import {
  type CommissionMember,
  type CommissionReport,
  commissionProblemText,
  type ExportFormat,
} from "#lib/commission/api.js";
import Gate from "#lib/commission/gate.svelte";
import { commissionApi as api } from "#lib/commission/instance.js";
import { daysInclusive, lastMonth, MAX_RANGE_DAYS, monthToDate } from "#lib/commission/pure.js";
import { saveBlob } from "#lib/finance/api.js";
import { dayIn } from "#lib/home/summary.js";
import Amount from "#lib/reports/amount.svelte";
import { day as dayText } from "#lib/reports/format.js";
import { businessStore } from "#lib/shell/instance.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.commission;
const r = m.report;

let from = $state("");
let to = $state("");
let staff = $state("");
let outlet = $state("");
let detail = $state(false);
let data = $state<CommissionReport | null>(null);
let people = $state<CommissionMember[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let exporting = $state<string | null>(null);

const rangeOk = $derived(from !== "" && to !== "" && from <= to && daysInclusive(from, to) <= MAX_RANGE_DAYS);
const staffChoices = $derived(
  [...new Map(people.map((p) => [p.membership_id, p.staff_name])).entries()].map(([id, name]) => ({
    id,
    name,
  })),
);

onMount(() => {
  const today = dayIn(businessStore.timezone);
  ({ from, to } = monthToDate(today));
  void api.members().then((a) => {
    if (a.ok) people = a.data.items;
  });
  void load();
});

const query = () => ({
  from,
  to,
  membershipId: staff || undefined,
  outletId: outlet || undefined,
  detail,
});

async function load() {
  if (!rangeOk) {
    data = null;
    problem = null;
    loading = false;
    return;
  }
  loading = true;
  const a = await api.report(query());
  loading = false;
  if (!a.ok) {
    data = null;
    problem = a.problem;
    return;
  }
  problem = null;
  data = a.data;
}

function preset(kind: "month" | "lastMonth" | "week") {
  const today = dayIn(businessStore.timezone);
  if (kind === "month") ({ from, to } = monthToDate(today));
  else if (kind === "lastMonth") ({ from, to } = lastMonth(today));
  else {
    ({ from, to } = monthToDate(today));
    from = new Date(Date.parse(`${today}T12:00:00Z`) - 6 * 86_400_000).toISOString().slice(0, 10);
  }
  void load();
}

async function download(format: ExportFormat, withDetail: boolean) {
  if (exporting || !rangeOk) return;
  exporting = `${format}${withDetail}`;
  const a = await api.export({ ...query(), detail: withDetail }, format);
  exporting = null;
  if (!a.ok) {
    toast.error(fill(r.failed, { reason: commissionProblemText(a.problem) }));
    return;
  }
  saveBlob(a.data.blob, a.data.filename ?? `komisi-${from}-${to}.${format}`);
}

const control =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring";
const cell = "px-3 py-2 text-right font-mono whitespace-nowrap";
</script>

<div class="flex flex-wrap items-end gap-3">
  <label class="grid gap-1 text-[13px] font-medium">{r.from}<input type="date" class={`${control} font-mono`} bind:value={from} onchange={() => void load()} data-testid="commission-from" /></label>
  <label class="grid gap-1 text-[13px] font-medium">{r.to}<input type="date" class={`${control} font-mono`} bind:value={to} onchange={() => void load()} data-testid="commission-to" /></label>
  <div class="flex gap-1">
    <Button size="sm" variant="outline" onclick={() => preset("month")}>{r.presets.month}</Button>
    <Button size="sm" variant="outline" onclick={() => preset("lastMonth")}>{r.presets.lastMonth}</Button>
    <Button size="sm" variant="outline" onclick={() => preset("week")}>{r.presets.week}</Button>
  </div>
  <Select label={r.staff} bind:value={staff} onchange={() => void load()} data-testid="commission-staff" class="w-44">
    <option value="">{r.allStaff}</option>
    {#each staffChoices as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
  </Select>
  {#if businessStore.outlets.length > 1}
    <Select label={r.outlet} bind:value={outlet} onchange={() => void load()} class="w-44">
      <option value="">{r.allOutlets}</option>
      {#each businessStore.outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
    </Select>
  {/if}
  <div class="ml-auto flex flex-wrap gap-2">
    {#each ["xlsx", "csv"] as const as format (format)}
      <Button size="sm" variant="outline" disabled={!rangeOk || exporting !== null || problem !== null} onclick={() => void download(format, false)} data-testid={`commission-export-${format}`}>
        <DownloadSimpleIcon class="size-4" aria-hidden="true" />{exporting === `${format}false` ? r.working : r[format]}
      </Button>
    {/each}
    <Button size="sm" variant="outline" disabled={!rangeOk || exporting !== null || problem !== null} onclick={() => void download("csv", true)} data-testid="commission-export-detail">
      {exporting === "csvtrue" ? r.working : r.exportDetail}
    </Button>
  </div>
</div>

{#if !rangeOk}
  <p class="text-[13px] text-destructive-text" role="alert">{r.rangeInvalid}</p>
{:else if problem}
  <Gate {problem} />
{:else if loading || !data}
  <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
{:else if data.rows.length === 0}
  <EmptyState icon={HandCoinsIcon} title={r.empty} description={r.emptyLead} testid="commission-empty" />
{:else}
  <div class="overflow-x-auto rounded-xl border border-border bg-card">
    <table class="w-full min-w-[760px] text-left text-[13px]" data-testid="commission-table">
      <thead class="bg-secondary text-[12px] font-medium text-muted-foreground">
        <tr>
          <th class="px-3 py-2">{r.staff}</th>
          <th class="px-3 py-2 text-right">{r.orders}</th>
          <th class="px-3 py-2 text-right">{r.salesBase}</th>
          <th class="px-3 py-2 text-right">{r.refundBase}</th>
          <th class="px-3 py-2 text-right">{r.earned}</th>
          <th class="px-3 py-2 text-right">{r.takenBack}</th>
          <th class="px-3 py-2 text-right">{r.net}</th>
        </tr>
      </thead>
      <tbody>
        {#each data.rows as row (row.membership_id)}
          <tr class="border-t border-border" data-testid={`commission-row-${row.membership_id}`}>
            <th class="px-3 py-2 text-[14px] font-medium whitespace-nowrap">{row.staff_name}</th>
            <td class={cell}>{row.order_count}</td>
            <td class={cell}><Amount value={row.sales_base} /></td>
            <td class={cell}><Amount value={row.refund_base} /></td>
            <td class={cell}><Amount value={row.earned} /></td>
            <td class={cell}><Amount value={row.taken_back} /></td>
            <td class={`${cell} font-medium`}><Amount value={row.commission} /></td>
          </tr>
        {/each}
      </tbody>
      <tfoot>
        <tr class="border-t border-border bg-secondary/50 font-medium" data-testid="commission-total">
          <th class="px-3 py-2">{r.total}</th>
          <td class={cell}>{data.totals.order_count}</td>
          <td class={cell}><Amount value={data.totals.sales_base} /></td>
          <td class={cell}><Amount value={data.totals.refund_base} /></td>
          <td class={cell}><Amount value={data.totals.earned} /></td>
          <td class={cell}><Amount value={data.totals.taken_back} /></td>
          <td class={cell}><Amount value={data.totals.commission} /></td>
        </tr>
      </tfoot>
    </table>
  </div>
  <p class="text-[13px] text-muted-foreground">{r.note}</p>

  <div>
    <Button size="sm" variant="outline" onclick={() => { detail = !detail; void load(); }} data-testid="commission-detail-toggle">
      {detail ? r.hideDetail : r.showDetail}
    </Button>
  </div>
  {#if detail && data.entries}
    {#if data.entries_truncated}<p class="text-[13px] text-muted-foreground">{r.truncated}</p>{/if}
    <div class="overflow-x-auto rounded-xl border border-border bg-card">
      <table class="w-full min-w-[760px] text-left text-[13px]" data-testid="commission-entries">
        <thead class="bg-secondary text-[12px] font-medium text-muted-foreground">
          <tr>
            <th class="px-3 py-2">{r.date}</th><th class="px-3 py-2">{r.staff}</th><th class="px-3 py-2">{r.order}</th>
            <th class="px-3 py-2">{r.product}</th><th class="px-3 py-2 text-right">{r.base}</th>
            <th class="px-3 py-2 text-right">{r.rate}</th><th class="px-3 py-2 text-right">{r.amount}</th>
          </tr>
        </thead>
        <tbody>
          {#each data.entries as e (e.id)}
            <tr class="border-t border-border">
              <td class="px-3 py-2 whitespace-nowrap">{dayText(e.date)}</td>
              <td class="px-3 py-2">{e.staff_name}</td>
              <td class="px-3 py-2 font-mono">{e.order_number} <span class="text-muted-foreground">{r.kind[e.kind]}</span></td>
              <td class="px-3 py-2">{e.product_name}</td>
              <td class={cell}><Amount value={e.base_amount} /></td>
              <td class={cell}>{e.rate_bp / 100}%</td>
              <td class={cell}><Amount value={e.amount} /></td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
{/if}
