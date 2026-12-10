<script lang="ts">
// Sales by payment method (CORE-31): each method's payments, refunds and receivable settlements, its share as
// bars in the fixed method colours, and the server's totals.
import CreditCardIcon from "phosphor-svelte/lib/CreditCard";
import { messages } from "#lib";
import type { PaymentMethodReport, PaymentMethodRow } from "#lib/reports/api.js";
import BarChart from "#lib/reports/bar-chart.svelte";
import type { Column } from "#lib/reports/columns.js";
import { count, methodColor, percent, topBy } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.reports;
const p = m.payments;
const c = p.cols;
const load = new ReportLoad<PaymentMethodReport>();
const retry = followFilter(load, (q) => reportsApi.paymentMethods(q));

function kindLabel(kind: string): string {
  return (p.kinds as Record<string, string>)[kind] ?? kind;
}

const columns: Column<PaymentMethodRow>[] = [
  {
    key: "method",
    label: c.method,
    kind: "text",
    value: (r) => r.name || r.method_code,
    sub: (r) => kindLabel(r.kind),
    mobile: "title",
  },
  { key: "count", label: c.count, kind: "count", value: (r) => r.payment_count },
  { key: "amount", label: c.amount, kind: "money", value: (r) => r.amount },
  { key: "refund_count", label: c.refundCount, kind: "count", value: (r) => r.refund_count, mobile: "hide" },
  { key: "refunded", label: c.refunded, kind: "money", value: (r) => r.refunded },
  { key: "net", label: c.net, kind: "money", value: (r) => r.net },
  { key: "collected", label: c.collected, kind: "money", value: (r) => r.collected, mobile: "hide" },
];

function isEmpty(r: PaymentMethodReport): boolean {
  return r.methods.every((x) => x.payment_count === 0 && x.refund_count === 0 && x.collected_count === 0);
}
</script>

<ReportState {load} {retry}>
  {#snippet children(r: PaymentMethodReport)}
    {#if isEmpty(r)}
      <EmptyState icon={CreditCardIcon} title={p.empty} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: c.amount, money: r.totals.amount, note: `${count(r.totals.payment_count)} ${c.count.toLowerCase()}` },
          { label: c.refunded, money: r.totals.refunded },
          { label: c.net, money: r.totals.net },
          { label: c.collected, money: r.totals.collected },
        ]}
      />
      <Panel title={p.share}>
        <BarChart
          title={p.share}
          testid="payments-chart"
          items={topBy(
            r.methods.filter((x) => x.amount > 0),
            (x) => x.amount,
            r.methods.length,
          ).map((x) => ({
              label: x.name || x.method_code,
              value: x.amount,
              color: methodColor(x.kind),
              note: `${percent(x.amount, r.totals.amount)} · ${count(x.payment_count)} ${c.count.toLowerCase()}`,
            }))}
        />
      </Panel>
      <ReportTable
        label={p.title}
        testid="payments-table"
        {columns}
        rows={r.methods}
        totals={r.totals}
        key={(row) => row.method_code}
        initialSort={{ key: "amount", dir: "desc" }}
      />
    {/if}
  {/snippet}
</ReportState>
