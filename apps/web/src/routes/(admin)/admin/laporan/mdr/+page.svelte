<script lang="ts">
// Estimated MDR cost (PAR-23): non-cash payments per method and per day, the fee estimated from the owner's own
// rate table, and what is left. A day with no rate typed counts as gross only, and the page says so.
import { formatIDR } from "@pos/ui";
import CreditCardIcon from "phosphor-svelte/lib/CreditCard";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import type { MdrReport, MdrRow } from "#lib/reports/api.js";
import type { Column } from "#lib/reports/columns.js";
import { count } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Panel from "#lib/ui/panel.svelte";

const p = messages.reports.mdr;
const c = p.cols;
const load = new ReportLoad<MdrReport>();
const retry = followFilter(load, (q) => reportsApi.mdr(q));

const methodColumns: Column<MdrRow>[] = [
  {
    key: "method",
    label: c.method,
    kind: "text",
    value: (r) => r.method_name || r.method_code,
    mobile: "title",
  },
  { key: "count", label: c.count, kind: "count", value: (r) => r.payment_count },
  { key: "gross", label: c.gross, kind: "money", value: (r) => r.gross },
  { key: "mdr", label: c.mdr, kind: "money", value: (r) => r.mdr },
  { key: "net", label: c.net, kind: "money", value: (r) => r.net },
  { key: "unrated", label: c.unrated, kind: "money", value: (r) => r.unrated_amount, mobile: "hide" },
];

const dayColumns: Column<MdrRow>[] = [
  { key: "day", label: c.day, kind: "day", value: (r) => r.date, mobile: "title" },
  ...methodColumns,
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: MdrReport)}
    {#if r.totals.payment_count === 0}
      <EmptyState icon={CreditCardIcon} title={p.empty} testid="report-empty" />
    {:else}
      <p class="max-w-3xl text-[13px] text-foreground-2">{p.lead}</p>
      <StatGrid
        items={[
          { label: c.gross, money: r.totals.gross, note: `${count(r.totals.payment_count)} ${c.count.toLowerCase()}` },
          { label: c.mdr, money: r.totals.mdr },
          { label: c.net, money: r.totals.net },
        ]}
      />
      {#if r.totals.unrated_amount > 0}
        <p class="rounded-lg bg-secondary px-3 py-2 text-[13px]" data-testid="mdr-unrated">
          {fill(p.unrated, { amount: formatIDR(r.totals.unrated_amount) })}
          <a class="underline" href="/admin/pengaturan">{p.setRates}</a>
        </p>
      {/if}
      <Panel title={p.perMethod}>
        <ReportTable label={p.perMethod} testid="mdr-methods" columns={methodColumns} rows={r.methods} totals={r.totals} key={(row) => row.method_code} initialSort={{ key: "gross", dir: "desc" }} />
      </Panel>
      <Panel title={p.perDay}>
        <ReportTable label={p.perDay} testid="mdr-days" columns={dayColumns} rows={r.days} key={(row) => `${row.date}-${row.method_code}`} initialSort={{ key: "day", dir: "desc" }} />
      </Panel>
    {/if}
  {/snippet}
</ReportState>
