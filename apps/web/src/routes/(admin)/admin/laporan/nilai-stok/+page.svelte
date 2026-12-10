<script lang="ts">
// Nilai persediaan (PAR-03): stock on hand times cost per tracked variant and outlet, the server's total under
// them. Without report.view_profit the server hides cost and value (shown as "—"). It is the stock now, so the
// date range of the filter does not change it; the outlet does.
import PackageIcon from "phosphor-svelte/lib/Package";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import type { StockValueReport, StockValueRow } from "#lib/reports/api.js";
import type { Column } from "#lib/reports/columns.js";
import { count } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";

const m = messages.finance;
const s = m.stockValue;
const c = s.cols;
// The stock is not tied to a sales range, so there is no "devices not synced" warning; the frame wants the field.
type Stock = StockValueReport & { devices_not_synced?: string[] };
const load = new ReportLoad<Stock>();
const retry = followFilter(load, (q) => reportsApi.stockValue({ outlet_id: q.outlet_id }));

const columns: Column<StockValueRow>[] = [
  {
    key: "product",
    label: c.product,
    kind: "text",
    value: (r) => (r.variant_name ? `${r.product_name} · ${r.variant_name}` : r.product_name),
    sub: (r) => r.sku,
    mobile: "title",
  },
  { key: "outlet", label: c.outlet, kind: "text", value: (r) => r.outlet_name, mobile: "hide" },
  { key: "on_hand", label: c.onHand, kind: "qty", value: (r) => r.on_hand },
  { key: "cost", label: c.cost, kind: "money", value: (r) => r.cost, hiddenReason: s.hidden, mobile: "hide" },
  { key: "value", label: c.value, kind: "money", value: (r) => r.value, hiddenReason: s.hidden },
  {
    key: "flag",
    label: c.flag,
    kind: "text",
    value: (r) => (r.has_cost ? "" : s.noCost),
    mobile: "hide",
  },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: Stock)}
    {#if r.rows.length === 0}
      <EmptyState icon={PackageIcon} title={s.empty} description={s.emptyLead} testid="report-empty" />
    {:else}
      <StatGrid
        testid="stock-value-summary"
        items={[
          { label: s.total, money: r.total, hiddenReason: s.hidden },
          { label: s.rows, text: count(r.rows.length) },
          { label: s.withoutCost, text: count(r.variants_without_cost) },
        ]}
      />
      <p class="text-[13px] text-muted-foreground">
        {fill(s.asOf, { moment: dateTimeIn(r.as_of, businessStore.timezone) })}
        {#if r.variants_without_cost > 0}· {s.withoutCostNote}{/if}
      </p>
      <ReportTable
        label={s.title}
        testid="stock-value-table"
        {columns}
        rows={r.rows}
        key={(row) => `${row.outlet_id}:${row.variant_id}`}
        initialSort={{ key: "value", dir: "desc" }}
      />
    {/if}
  {/snippet}
</ReportState>
