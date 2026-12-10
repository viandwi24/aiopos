<script lang="ts">
// Shifts and cashiers (CORE-31): the shifts opened in the range with their cash (expected cash and variance are
// "—" without `shift.view_expected`), and per cashier: sales, voids and refunds, with the server's totals.
import ClockIcon from "phosphor-svelte/lib/Clock";
import UsersIcon from "phosphor-svelte/lib/Users";
import { messages } from "#lib";
import type { CashierReportRow, ShiftCashierReport, ShiftReportRow } from "#lib/reports/api.js";
import BarChart from "#lib/reports/bar-chart.svelte";
import type { BadgeTone, Column } from "#lib/reports/columns.js";
import { topBy } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import { businessStore } from "#lib/shell/instance.js";
import EmptyState from "#lib/ui/empty-state.svelte";

const m = messages.reports;
const s = m.shifts;
const c = s.cols;
const load = new ReportLoad<ShiftCashierReport>();
const retry = followFilter(load, (q) => reportsApi.shiftsCashiers(q));
const tz = $derived(businessStore.timezone);
const manyOutlets = $derived(businessStore.outlets.length > 1);

const statusTone: Record<ShiftReportRow["status"], BadgeTone> = {
  open: "info",
  closed: "secondary",
  conflict: "warning",
};

const shiftColumns = $derived<Column<ShiftReportRow>[]>([
  {
    key: "opened",
    label: c.opened,
    kind: "datetime",
    value: (r) => r.opened_at,
    sub: (r) => (manyOutlets ? `${r.outlet_name} · ${r.device_code}` : r.device_code),
    mobile: "title",
  },
  { key: "by", label: c.by, kind: "text", value: (r) => r.opened_by_name },
  {
    key: "status",
    label: c.status,
    kind: "badge",
    value: (r) => s.status[r.status],
    tone: (r) => statusTone[r.status],
  },
  { key: "opening", label: c.opening, kind: "money", value: (r) => r.opening_cash, mobile: "hide" },
  {
    key: "expected",
    label: c.expected,
    kind: "money",
    value: (r) => r.expected_cash,
    hiddenReason: m.hiddenCash,
  },
  {
    key: "counted",
    label: c.counted,
    kind: "money",
    value: (r) => r.counted_cash,
    hiddenReason: m.hiddenCounted,
  },
  {
    key: "variance",
    label: c.variance,
    kind: "variance",
    value: (r) => r.variance,
    hiddenReason: m.hiddenCash,
  },
  { key: "orders", label: c.orders, kind: "count", value: (r) => r.order_count, mobile: "hide" },
  { key: "sales", label: c.sales, kind: "money", value: (r) => r.sales_total },
]);

const cashierColumns: Column<CashierReportRow>[] = [
  { key: "cashier", label: c.cashier, kind: "text", value: (r) => r.name, mobile: "title" },
  { key: "orders", label: c.orders, kind: "count", value: (r) => r.order_count },
  { key: "total", label: c.total, kind: "money", value: (r) => r.total_sales },
  { key: "voids", label: c.voids, kind: "count", value: (r) => r.void_count },
  { key: "voided_lines", label: c.voidedLines, kind: "count", value: (r) => r.voided_lines, mobile: "hide" },
  { key: "void_amount", label: c.voidAmount, kind: "money", value: (r) => r.void_amount },
  { key: "refunds", label: c.refunds, kind: "count", value: (r) => r.refund_count, mobile: "hide" },
  { key: "refund_amount", label: c.refundAmount, kind: "money", value: (r) => r.refund_amount },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: ShiftCashierReport)}
    <section class="grid gap-2" aria-label={s.shiftsTitle}>
      <h2 class="text-[15px] font-semibold">{s.shiftsTitle}</h2>
      {#if r.shifts.length === 0}
        <EmptyState icon={ClockIcon} title={s.emptyShifts} testid="shifts-empty" />
      {:else}
        <ReportTable
          label={s.shiftsTitle}
          testid="shifts-table"
          columns={shiftColumns}
          rows={r.shifts}
          key={(row) => row.shift_id}
          timezone={tz}
          initialSort={{ key: "opened", dir: "desc" }}
        />
      {/if}
    </section>
    <section class="grid gap-2" aria-label={s.cashiersTitle}>
      <h2 class="text-[15px] font-semibold">{s.cashiersTitle}</h2>
      {#if r.cashiers.length === 0}
        <EmptyState icon={UsersIcon} title={s.emptyCashiers} testid="cashiers-empty" />
      {:else}
        {#if r.cashiers.length > 1}
          <div class="rounded-xl border border-border bg-card p-4">
          <BarChart
            title={s.cashiersTitle}
            testid="cashiers-chart"
            items={topBy(r.cashiers, (x) => x.total_sales, 8).map((x) => ({ label: x.name, value: x.total_sales }))}
          />
          </div>
        {/if}
        <ReportTable
          label={s.cashiersTitle}
          testid="cashiers-table"
          columns={cashierColumns}
          rows={r.cashiers}
          totals={r.totals}
          key={(row) => row.member_id}
          initialSort={{ key: "total", dir: "desc" }}
        />
      {/if}
    </section>
  {/snippet}
</ReportState>
