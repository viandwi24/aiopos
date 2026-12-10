<script lang="ts">
// Pemakaian promo (PAR-08, module Loyalti dan promo): orders that carry a promo's discount, the discount given and
// the value of those orders, per promo. An order with two promos is in both rows; the totals count it once.
import TagIcon from "phosphor-svelte/lib/Tag";
import { messages } from "#lib";
import type { PromoUsageReport, PromoUsageRow } from "#lib/reports/api.js";
import type { Column } from "#lib/reports/columns.js";
import { count } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";

const p = messages.reports.promoUsage;
const c = p.cols;
// ReportState wants the optional tablet warning on its type; these two reports never carry it.
type Shown = PromoUsageReport & { devices_not_synced?: string[] };
const load = new ReportLoad<Shown>();
const retry = followFilter(load, (q) => reportsApi.promoUsage(q));

const columns: Column<PromoUsageRow>[] = [
  {
    key: "promo",
    label: c.promo,
    kind: "text",
    value: (r) => r.name || p.unnamed,
    sub: (r) => (r.archived ? p.archived : ""),
    mobile: "title",
  },
  { key: "orders", label: c.orders, kind: "count", value: (r) => r.order_count },
  { key: "discount", label: c.discount, kind: "money", value: (r) => r.discount },
  { key: "sales", label: c.sales, kind: "money", value: (r) => r.sales },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: Shown)}
    {#if r.promos.length === 0}
      <EmptyState icon={TagIcon} title={p.empty} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: c.orders, text: count(r.totals.order_count) },
          { label: c.discount, money: r.totals.discount },
          { label: c.sales, money: r.totals.sales },
        ]}
      />
      <ReportTable
        label={p.title}
        testid="promo-usage-table"
        {columns}
        rows={r.promos}
        totals={r.totals}
        key={(row) => row.promo_id ?? row.name}
        initialSort={{ key: "discount", dir: "desc" }}
      />
    {/if}
  {/snippet}
</ReportState>
