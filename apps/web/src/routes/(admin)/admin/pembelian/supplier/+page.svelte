<script lang="ts">
// Supplier (MOD-07): who the shop buys from, with what is owed to each. Archive instead of delete.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import TruckIcon from "phosphor-svelte/lib/Truck";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { saveBlob } from "#lib/customers/import.js";
import { PurchasingApi, purchasingProblemText, type Supplier } from "#lib/purchasing/api.js";
import SectionNav from "#lib/purchasing/section-nav.svelte";
import SettingsDialog from "#lib/purchasing/settings-dialog.svelte";
import SupplierImportDialog from "#lib/purchasing/supplier-import-dialog.svelte";
import SupplierSheet from "#lib/purchasing/supplier-sheet.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.purchasing;
const t = m.suppliers;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);

let items = $state<Supplier[]>([]);
let query = $state("");
let archived = $state(false);
let loading = $state(true);
let loaded = $state(false);
let problem = $state<ApiProblem | null>(null);
let sheetOpen = $state(false);
let editing = $state<Supplier | null>(null);
let importOpen = $state(false);
let settingsOpen = $state(false);
let run = 0;

const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const rows = $derived.by(() => {
  const q = query.trim().toLowerCase();
  return q === ""
    ? items
    : items.filter((s) => `${s.name} ${s.contact ?? ""} ${s.phone ?? ""}`.toLowerCase().includes(q));
});

onMount(() => void load());

async function load() {
  const mine = ++run;
  loading = true;
  const r = await api.suppliers(archived);
  if (mine !== run) return;
  loading = false;
  loaded = true;
  if (r.ok) {
    problem = null;
    items = r.data.items;
  } else problem = r.problem;
}

function open(s: Supplier | null) {
  editing = s;
  sheetOpen = true;
}

async function exportFile(format: "xlsx" | "csv") {
  const r = await api.exportSuppliers(format, archived);
  if (!r.ok) {
    toast.error(m.transfer.exportFailed);
    return;
  }
  saveBlob(r.data, `supplier.${format}`);
  toast.success(m.transfer.exported);
}

async function setArchived(s: Supplier, value: boolean) {
  const r = await api.updateSupplier(s.id, { archived: value });
  if (!r.ok) {
    toast.error(purchasingProblemText(r.problem));
    return;
  }
  toast.success(fill(value ? t.archived : t.unarchived, { name: s.name }));
  await load();
}
</script>

<svelte:head><title>{m.tabs.suppliers}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      <Button variant="outline" onclick={() => (settingsOpen = true)} data-testid="purchasing-settings">{m.settings.open}</Button>
      <Button variant="outline" onclick={() => (importOpen = true)} data-testid="supplier-import-open">{m.transfer.import}</Button>
      {#if items.length > 0}
        <Button variant="outline" onclick={() => exportFile("xlsx")} data-testid="supplier-export-xlsx">{m.transfer.exportXlsx}</Button>
        <Button variant="outline" onclick={() => exportFile("csv")} data-testid="supplier-export-csv">{m.transfer.exportCsv}</Button>
      {/if}
      {#if items.length > 0}<Button onclick={() => open(null)} data-testid="supplier-add">{t.add}</Button>{/if}
    {/snippet}
  </PageHeader>
  <SectionNav current="suppliers" />

  {#if notActive}
    <Alert><AlertDescription class="flex flex-wrap items-center justify-between gap-3">{m.notActive}<Button size="sm" variant="outline" href="/admin/modul">{m.toModules}</Button></AlertDescription></Alert>
  {:else if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    {#if problem && !loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {purchasingProblemText(problem)}
          <Button size="sm" variant="outline" onclick={load}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
    {#if !loaded || (loading && items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={t.loading}>{#each [0, 1, 2] as n (n)}<Skeleton class="h-11 w-full" />{/each}</div>
    {:else if items.length === 0 && !problem && !archived}
      <EmptyState icon={TruckIcon} title={t.empty} description={t.emptyLead} testid="suppliers-empty">
        {#snippet action()}<Button onclick={() => open(null)}>{t.add}</Button>{/snippet}
      </EmptyState>
    {:else}
      <div class="flex flex-wrap items-center gap-3">
        <Input class="max-w-xs" placeholder={t.search} aria-label={t.search} bind:value={query} />
        <label class="flex items-center gap-2 text-[13px] text-foreground-2">
          <input type="checkbox" bind:checked={archived} onchange={() => void load()} />{t.includeArchived}
        </label>
      </div>
      {#if rows.length === 0}
        <p class="text-[14px] text-muted-foreground">{t.emptyFiltered}</p>
      {:else}
        <div class="overflow-x-auto rounded-xl border border-border bg-card">
          <Table data-testid="supplier-table">
            <TableHeader>
              <TableRow>
                <TableHead>{t.table.name}</TableHead>
                <TableHead>{t.table.contact}</TableHead>
                <TableHead>{t.table.term}</TableHead>
                <TableHead class="text-end">{t.table.owed}</TableHead>
                <TableHead class="text-end">{t.table.overdue}</TableHead>
                <TableHead class="text-end"><span class="sr-only">{t.table.actions}</span></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {#each rows as s (s.id)}
                <TableRow data-testid="supplier-row">
                  <TableCell class="text-[13px] font-medium">{s.name}{#if s.archived}{" "}<Badge variant="outline">{t.archivedBadge}</Badge>{/if}</TableCell>
                  <TableCell class="text-[13px] text-foreground-2">{[s.contact, s.phone].filter(Boolean).join(" · ")}</TableCell>
                  <TableCell class="num text-[13px]">{s.term_days === 0 ? t.termNow : fill(t.term, { days: String(s.term_days) })}</TableCell>
                  <TableCell numeric>{formatIDR(s.outstanding)}</TableCell>
                  <TableCell numeric class={s.overdue > 0 ? "text-destructive-text" : ""}>{formatIDR(s.overdue)}</TableCell>
                  <TableCell class="text-end whitespace-nowrap">
                    <Button size="sm" variant="ghost" onclick={() => open(s)}>{t.edit}</Button>
                    <Button size="sm" variant="ghost" onclick={() => setArchived(s, !s.archived)}>{s.archived ? t.unarchive : t.archive}</Button>
                  </TableCell>
                </TableRow>
              {/each}
            </TableBody>
          </Table>
        </div>
      {/if}
    {/if}
  {/if}
</main>

<SettingsDialog bind:open={settingsOpen} {api} />
<SupplierImportDialog bind:open={importOpen} {api} onimported={load} />
<SupplierSheet bind:open={sheetOpen} supplier={editing} {api} onsaved={load} />
