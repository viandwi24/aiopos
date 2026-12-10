<script lang="ts">
// Stock import (PAR-05): one outlet, one file; a dry run shows what each row would do, then the same file is saved as
// adjustment movements. The server reads, checks and counts; this page shows the report.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import {
  STOCK_MODES,
  StockImportApi,
  type StockImportMode,
  type StockImportResult,
  stockBlockedNote,
  stockCommittable,
  stockImportProblemText,
} from "#lib/imports/stock-import.js";
import { errorsByRow, fileProblem, fileSize } from "#lib/imports/wizard.js";
import { businessStore } from "#lib/shell/instance.js";
import SectionNav from "#lib/stock/section-nav.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.imports.stock;
const api = new StockImportApi(makeApiClient(), () => session.businessId);
const PREVIEW_ROWS = 200;

const outlets = $derived(businessStore.outlets);
let outletId = $state("");
let file = $state<File | null>(null);
let fileError = $state<string | null>(null);
let mode = $state<StockImportMode>("all_or_nothing");
let preview = $state<StockImportResult | null>(null);
let checkedWith = $state("");
let result = $state<StockImportResult | null>(null);
let busy = $state<"check" | "commit" | null>(null);
let error = $state<string | null>(null);
let commitKey = uuidv7();

// One outlet needs no choice.
const outlet = $derived(outletId || (outlets.length === 1 ? (outlets[0]?.id ?? "") : ""));
const choice = $derived(`${file?.name}|${file?.size}|${file?.lastModified}|${outlet}`);
const stale = $derived(preview !== null && checkedWith !== choice);
const writable = $derived(preview ? stockCommittable(preview, mode) : 0);
const note = $derived(preview ? stockBlockedNote(preview, mode) : null);
const grouped = $derived(preview ? errorsByRow(preview.errors) : []);

$effect(() => {
  void choice;
  void mode;
  commitKey = uuidv7();
});

function choose(event: Event & { currentTarget: HTMLInputElement }) {
  file = event.currentTarget.files?.[0] ?? null;
  fileError = file ? fileProblem(file) : null;
  error = null;
}

async function download(format: "xlsx" | "csv") {
  const answer = await api.template(format);
  if (!answer.ok) {
    error = `${m.template.failed} ${stockImportProblemText(answer.problem)}`;
    return;
  }
  const url = URL.createObjectURL(answer.data);
  const a = document.createElement("a");
  a.href = url;
  a.download = `templat-impor-stok.${format}`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function run(dryRun: boolean) {
  fileError = fileProblem(file);
  if (fileError || !file) return;
  if (!outlet) {
    error = m.errors.outletRequired;
    return;
  }
  error = null;
  busy = dryRun ? "check" : "commit";
  const sentWith = choice;
  const answer = await api.run(file, { outletId: outlet, mode, dryRun, key: dryRun ? uuidv7() : commitKey });
  busy = null;
  if (!answer.ok) {
    error = stockImportProblemText(answer.problem);
    return;
  }
  if (dryRun) {
    preview = answer.data;
    checkedWith = sentWith;
  } else {
    result = answer.data;
  }
}

function restart() {
  file = null;
  preview = null;
  result = null;
  error = null;
  fileError = null;
  checkedWith = "";
}

const actionVariant = { adjust: "info", skip: "secondary", error: "destructive" } as const;
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <SectionNav current="import" />

  {#if error}
    <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
  {/if}

  {#if result}
    <Panel title={m.done.title} testid="stock-import-result">
      <div class="flex items-start gap-3">
        <CheckCircleIcon class="mt-0.5 size-5 shrink-0 {result.committed ? 'text-success-text' : 'text-muted-foreground'}" aria-hidden="true" />
        <p class="text-[15px] font-semibold">{result.committed ? fill(m.done.saved, { n: result.adjusted }) : m.done.notSaved}</p>
      </div>
      <div class="flex flex-wrap gap-2">
        <Button href="/admin/stok/riwayat">{m.done.history}</Button>
        <Button variant="outline" onclick={restart}>{m.done.another}</Button>
      </div>
    </Panel>
  {:else}
    <div class="grid gap-[14px] lg:grid-cols-3">
      <Panel title={m.template.title} description={m.template.lead}>
        <div class="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" onclick={() => download("xlsx")}><DownloadSimpleIcon aria-hidden="true" />{m.template.xlsx}</Button>
          <Button variant="outline" size="sm" onclick={() => download("csv")}><DownloadSimpleIcon aria-hidden="true" />{m.template.csv}</Button>
        </div>
      </Panel>

      <Panel title={m.file.title}>
        {#if outlets.length > 1}
          <Select label={m.file.outlet} bind:value={outletId} data-testid="stock-import-outlet">
            <option value="">–</option>
            {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
          </Select>
        {/if}
        <div class="grid min-w-0 gap-1.5">
          <label for="stock-import-file" class="text-[13px] font-medium">{m.file.label}</label>
          <input
            id="stock-import-file"
            type="file"
            accept=".xlsx,.csv,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
            class="w-full min-w-0 text-[13px] file:me-3 file:h-8 file:rounded-md file:border file:border-input file:bg-card file:px-3 file:text-[13px] file:font-medium"
            onchange={choose}
            data-testid="stock-import-file"
          />
          {#if fileError}
            <p class="text-xs text-destructive-text" role="alert">{fileError}</p>
          {:else if file}
            <p class="text-xs text-muted-foreground">{file.name} · {fileSize(file.size)}</p>
          {/if}
        </div>
      </Panel>

      <Panel title={m.mode}>
        <fieldset class="grid gap-1.5">
          {#each STOCK_MODES as id (id)}
            <label class="flex items-center gap-2 text-[14px]"><input type="radio" name="stock-mode" value={id} bind:group={mode} />{m.modes[id]}</label>
          {/each}
        </fieldset>
      </Panel>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <Button variant={preview && !stale ? "outline" : "default"} disabled={busy !== null || !file || fileError !== null} onclick={() => run(true)} data-testid="stock-check">
        {busy === "check" ? m.checking : m.check}
      </Button>
      {#if preview && !stale}
        <Button disabled={busy !== null || writable === 0} onclick={() => run(false)} data-testid="stock-commit">
          {busy === "commit" ? m.committing : writable === 0 ? m.commitNone : fill(m.commit, { n: writable })}
        </Button>
      {/if}
    </div>

    {#if preview && !stale}
      <Panel title={m.preview.title} description={m.preview.lead} testid="stock-import-preview">
        <dl class="grid grid-cols-2 overflow-hidden rounded-lg border border-border sm:grid-cols-4">
          {#each [["total", preview.total_rows], ["valid", preview.valid_rows], ["adjust", preview.adjusted], ["skip", preview.skipped]] as const as [id, value] (id)}
            <div class="grid gap-0.5 border-border-2 px-3 py-2.5">
              <dt class="text-[13px] text-muted-foreground">{m.preview[id]}</dt>
              <dd class="num text-[20px] font-medium">{value}</dd>
            </div>
          {/each}
        </dl>
        {#if note}
          <p class="rounded-lg border border-brand-soft-border bg-brand-soft px-3 py-2 text-[14px] text-brand-soft-text" role="status">{note}</p>
        {/if}

        {#if grouped.length > 0}
          <h3 class="text-[14px] font-semibold">{m.preview.errorsTitle}</h3>
          <div class="overflow-x-auto rounded-lg border border-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead class="w-20">{m.preview.row}</TableHead>
                  <TableHead>{m.preview.column}</TableHead>
                  <TableHead>{m.preview.problem}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {#each grouped as entry (entry.row)}
                  {#each entry.items as item, j (j)}
                    <TableRow data-testid="stock-import-error">
                      <TableCell class="num">{j === 0 ? entry.row : ""}</TableCell>
                      <TableCell>{item.column}</TableCell>
                      <TableCell class="whitespace-normal text-destructive-text">{item.message}</TableCell>
                    </TableRow>
                  {/each}
                {/each}
              </TableBody>
            </Table>
          </div>
        {/if}

        {#if preview.rows.length > 0}
          <h3 class="text-[14px] font-semibold">{m.preview.rowsTitle}</h3>
          <div class="max-h-[420px] overflow-auto rounded-lg border border-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead class="w-20">{m.preview.row}</TableHead>
                  <TableHead>{m.preview.product}</TableHead>
                  <TableHead>{m.preview.sku}</TableHead>
                  <TableHead class="text-end">{m.preview.before}</TableHead>
                  <TableHead class="text-end">{m.preview.delta}</TableHead>
                  <TableHead class="text-end">{m.preview.after}</TableHead>
                  <TableHead>{m.preview.action}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {#each preview.rows.slice(0, PREVIEW_ROWS) as row (row.row)}
                  <TableRow>
                    <TableCell class="num">{row.row}</TableCell>
                    <TableCell>{row.product_name}{row.variant_name ? ` · ${row.variant_name}` : ""}</TableCell>
                    <TableCell class="font-mono text-xs">{row.sku}</TableCell>
                    <TableCell numeric>{row.action === "error" ? "" : row.before}</TableCell>
                    <TableCell numeric>{row.action === "error" ? "" : row.delta}</TableCell>
                    <TableCell numeric>{row.action === "error" ? "" : row.after}</TableCell>
                    <TableCell><Badge variant={actionVariant[row.action]}>{m.preview.actions[row.action]}</Badge></TableCell>
                  </TableRow>
                {/each}
              </TableBody>
            </Table>
          </div>
        {/if}
      </Panel>
    {/if}
  {/if}
</main>
