<script lang="ts">
// Laporan pembelian (PAR-13): goods received and returns sent in a period, by supplier, day or month. The numbers come
// from the same receipts and returns as the lists; this page only asks and reads. Download gives the same rows.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { saveBlob } from "#lib/customers/import.js";
import {
  PurchasingApi,
  purchasingProblemText,
  type Report,
  type ReportGroup,
  type Supplier,
} from "#lib/purchasing/api.js";
import SectionNav from "#lib/purchasing/section-nav.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.purchasing;
const t = m.report;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);

function isoDay(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}
const today = new Date();
let from = $state(isoDay(new Date(today.getFullYear(), today.getMonth(), 1)));
let to = $state(isoDay(today));
let supplier = $state("");
let group = $state<ReportGroup>("supplier");
let suppliers = $state<Supplier[]>([]);
let report = $state<Report | null>(null);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let badRange = $state(false);
let run = 0;

const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const first = $derived(
  group === "supplier" ? t.table.supplier : group === "day" ? t.table.day : t.table.month,
);

function query() {
  return { from, to, group_by: group, ...(supplier ? { supplier_id: supplier } : {}) };
}

onMount(() => {
  void api.suppliers(true).then((r) => {
    if (r.ok) suppliers = r.data.items;
  });
  void load();
});

async function load() {
  const days = (Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / 86_400_000;
  badRange = !(days >= 0 && days <= 366);
  if (badRange) return;
  const mine = ++run;
  loading = true;
  const r = await api.report(query());
  if (mine !== run) return;
  loading = false;
  if (r.ok) {
    problem = null;
    report = r.data;
  } else problem = r.problem;
}

async function download(format: "xlsx" | "csv") {
  const r = await api.reportFile(query(), format);
  if (r.ok) saveBlob(r.data, `laporan-pembelian-${from}-${to}.${format}`);
  else toast.error(t.downloadFailed);
}
</script>

<svelte:head><title>{m.tabs.report}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <SectionNav current="report" />

  {#if notActive}
    <Alert><AlertDescription class="flex flex-wrap items-center justify-between gap-3">{m.notActive}<Button size="sm" variant="outline" href="/admin/modul">{m.toModules}</Button></AlertDescription></Alert>
  {:else if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    <form
      class="grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-5"
      onsubmit={(e) => {
        e.preventDefault();
        void load();
      }}
      data-testid="report-filter"
    >
      <Field label={t.from} type="date" bind:value={from} />
      <Field label={t.to} type="date" bind:value={to} />
      <Select label={t.supplier} bind:value={supplier}>
        <option value="">{t.allSuppliers}</option>
        {#each suppliers as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
      </Select>
      <Select label={t.group} bind:value={group}>
        <option value="supplier">{t.groups.supplier}</option>
        <option value="day">{t.groups.day}</option>
        <option value="month">{t.groups.month}</option>
      </Select>
      <Button type="submit" disabled={loading} data-testid="report-apply">{t.apply}</Button>
    </form>
    {#if badRange}<p class="text-[13px] text-destructive-text" role="alert">{t.badRange}</p>{/if}
    {#if problem && !loading}
      <Alert variant="destructive" role="alert"><AlertDescription>{purchasingProblemText(problem)}</AlertDescription></Alert>
    {/if}

    {#if loading && !report}
      <div class="grid gap-2" role="status" aria-label={t.loading}>{#each [0, 1, 2] as n (n)}<Skeleton class="h-11 w-full" />{/each}</div>
    {:else if report}
      <div class="flex flex-wrap items-center justify-between gap-2">
        <p class="text-xs text-muted-foreground">{group === "supplier" ? t.owedNote : ""}</p>
        <span class="flex items-center gap-2">
          <span class="text-[13px] text-foreground-2">{t.download}:</span>
          <Button size="sm" variant="outline" onclick={() => download("xlsx")} data-testid="report-xlsx">{t.downloadXlsx}</Button>
          <Button size="sm" variant="outline" onclick={() => download("csv")} data-testid="report-csv">{t.downloadCsv}</Button>
        </span>
      </div>
      {#if report.rows.length === 0}
        <p class="text-[14px] text-muted-foreground" data-testid="report-empty">{t.empty}</p>
      {:else}
        <div class="overflow-x-auto rounded-xl border border-border bg-card">
          <Table data-testid="report-table">
            <TableHeader>
              <TableRow>
                <TableHead>{first}</TableHead>
                <TableHead class="text-end">{t.table.receipts}</TableHead>
                <TableHead class="text-end">{t.table.purchased}</TableHead>
                <TableHead class="text-end">{t.table.returns}</TableHead>
                <TableHead class="text-end">{t.table.returned}</TableHead>
                <TableHead class="text-end">{t.table.net}</TableHead>
                {#if group === "supplier"}<TableHead class="text-end">{t.table.owed}</TableHead>{/if}
              </TableRow>
            </TableHeader>
            <TableBody>
              {#each report.rows as r (r.key)}
                <TableRow data-testid="report-row">
                  <TableCell class="text-[13px] font-medium">{r.label}</TableCell>
                  <TableCell numeric>{r.receipts}</TableCell>
                  <TableCell numeric>{formatIDR(r.purchased)}</TableCell>
                  <TableCell numeric>{r.returns}</TableCell>
                  <TableCell numeric>{formatIDR(r.returned)}</TableCell>
                  <TableCell numeric>{formatIDR(r.net)}</TableCell>
                  {#if group === "supplier"}<TableCell numeric>{r.owed == null ? "" : formatIDR(r.owed)}</TableCell>{/if}
                </TableRow>
              {/each}
            </TableBody>
            <TableFooter>
              <TableRow data-testid="report-total">
                <TableCell class="text-[13px] font-semibold">{t.total}</TableCell>
                <TableCell numeric>{report.receipts}</TableCell>
                <TableCell numeric>{formatIDR(report.purchased)}</TableCell>
                <TableCell numeric>{report.returns}</TableCell>
                <TableCell numeric>{formatIDR(report.returned)}</TableCell>
                <TableCell numeric>{formatIDR(report.net)}</TableCell>
                {#if group === "supplier"}<TableCell></TableCell>{/if}
              </TableRow>
            </TableFooter>
          </Table>
        </div>
      {/if}
    {/if}
  {/if}
</main>
