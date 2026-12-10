<script lang="ts">
// Laporan poin (PAR-08, module Loyalti dan promo): points earned, redeemed, taken back and corrected in the range,
// what customers hold now, and one row per customer with a points entry. Points have no outlet.

import { formatIDR } from "@pos/ui";
import MedalIcon from "phosphor-svelte/lib/Medal";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import type { LoyaltyPointsMember, LoyaltyPointsReport } from "#lib/reports/api.js";
import type { Column } from "#lib/reports/columns.js";
import { count } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";

const p = messages.reports.loyaltyPoints;
const c = p.cols;
// ReportState wants the optional tablet warning on its type; these two reports never carry it.
type Shown = LoyaltyPointsReport & { devices_not_synced?: string[] };
const load = new ReportLoad<Shown>();
const retry = followFilter(load, (q) => reportsApi.loyaltyPoints(q));

const columns: Column<LoyaltyPointsMember>[] = [
  {
    key: "name",
    label: c.customer,
    kind: "text",
    value: (r) => r.name,
    sub: (r) => r.phone ?? "",
    mobile: "title",
  },
  { key: "earned", label: c.earned, kind: "count", value: (r) => r.earned },
  { key: "redeemed", label: c.redeemed, kind: "count", value: (r) => r.redeemed },
  { key: "reversed", label: c.reversed, kind: "count", value: (r) => r.reversed, mobile: "hide" },
  { key: "restored", label: c.restored, kind: "count", value: (r) => r.restored, mobile: "hide" },
  { key: "adjusted", label: c.adjusted, kind: "count", value: (r) => r.adjusted, mobile: "hide" },
  { key: "net", label: c.net, kind: "count", value: (r) => r.net },
  { key: "balance", label: c.balance, kind: "count", value: (r) => r.balance },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: Shown)}
    {#if r.members.length === 0 && r.outstanding_points === 0}
      <EmptyState icon={MedalIcon} title={p.empty} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: c.earned, text: count(r.earned) },
          { label: c.redeemed, text: count(r.redeemed) },
          { label: c.reversed, text: count(r.reversed) },
          { label: c.adjusted, text: count(r.adjusted) },
          { label: c.net, text: count(r.net) },
          {
            label: p.outstanding,
            text: count(r.outstanding_points),
            note: fill(p.outstandingNote, { members: count(r.outstanding_members), value: formatIDR(r.outstanding_value) }),
          },
        ]}
      />
      <ReportTable
        label={p.title}
        testid="loyalty-points-table"
        {columns}
        rows={r.members}
        key={(row) => row.customer_id}
        initialSort={{ key: "net", dir: "desc" }}
      />
    {/if}
  {/snippet}
</ReportState>
