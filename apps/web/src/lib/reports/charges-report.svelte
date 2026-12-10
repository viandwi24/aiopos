<script lang="ts">
// Tax or extra-fee report (PAR-16): one row per tax or fee with the amount collected, given back by refunds and the net.
import ReceiptIcon from "phosphor-svelte/lib/Receipt";
import { messages } from "#lib";
import EmptyState from "../ui/empty-state.svelte";
import type { ChargeReport, ChargeRow } from "./api.js";
import type { Column } from "./columns.js";
import ReportState from "./report-state.svelte";
import ReportTable from "./report-table.svelte";
import StatGrid from "./stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "./state.svelte.js";

let { kind }: { kind: "taxes" | "fees" } = $props();
const m = messages.reports.charges;
const c = m.cols;
const load = new ReportLoad<ChargeReport>();
// svelte-ignore state_referenced_locally
const retry = followFilter(load, (q) => (kind === "taxes" ? reportsApi.taxes(q) : reportsApi.fees(q)));

const columns: Column<ChargeRow>[] = [
  { key: "name", label: c.name, kind: "text", value: (r) => r.name, mobile: "title" },
  { key: "orders", label: c.orders, kind: "count", value: (r) => r.order_count, mobile: "hide" },
  { key: "base", label: c.base, kind: "money", value: (r) => r.base ?? 0, mobile: "hide" },
  { key: "amount", label: c.amount, kind: "money", value: (r) => r.amount },
  { key: "refunded", label: c.refunded, kind: "money", value: (r) => r.refunded, mobile: "hide" },
  { key: "net", label: c.net, kind: "money", value: (r) => r.net },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: ChargeReport)}
    {#if r.rows.length === 0}
      <EmptyState icon={ReceiptIcon} title={m.empty} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: c.amount, money: r.totals.amount },
          { label: c.refunded, money: r.totals.refunded },
          { label: c.net, money: r.totals.net },
        ]}
      />
      <p class="text-[13px] text-muted-foreground">{kind === "taxes" ? m.taxLead : m.feeLead}</p>
      <ReportTable label={kind === "taxes" ? messages.reports.tabs.taxes : messages.reports.tabs.fees} testid={`${kind}-table`} {columns} rows={r.rows} key={(x) => `${x.name}-${x.rate_bp ?? ""}`} />
    {/if}
  {/snippet}
</ReportState>
