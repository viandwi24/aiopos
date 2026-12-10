<script lang="ts">
// Product import wizard (CORE-10, A-06): template, file, choices, a dry run that shows every row and error, then
// the real import with the same file and choices, and its result. The server parses and counts; this page reads.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { ImportsApi } from "#lib/imports/api.js";
import {
  blockedNote,
  committable,
  counts,
  errorsByRow,
  fileProblem,
  fileSize,
  type ImportMode,
  type ImportResult,
  importProblemText,
  MODES,
  ON_EXISTING,
  type OnExisting,
  resultLine,
  templateName,
} from "#lib/imports/wizard.js";
import { businessStore } from "#lib/shell/instance.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";
import { page } from "$app/state";

const m = messages.imports;
const api = new ImportsApi(makeApiClient(), () => session.businessId);
const PREVIEW_ROWS = 200;

let file = $state<File | null>(null);
let fileError = $state<string | null>(null);
// Defaults that need no thought: save the good rows, skip SKUs that already exist. Both are under "Opsi lanjutan".
let mode = $state<ImportMode>("valid_only");
// The bulk edit page links here with ?edit=1 to import an edited export (PAR-05): every column is updated.
const editMode = page.url.searchParams.get("edit") === "1";
let onExisting = $state<OnExisting>(editMode ? "update_all" : "skip");
let outletId = $state("");
let preview = $state<ImportResult | null>(null);
let checkedWith = $state("");
let result = $state<ImportResult | null>(null);
let busy = $state<"check" | "commit" | null>(null);
let error = $state<string | null>(null);
let downloading = $state<"xlsx" | "csv" | null>(null);
// One key per commit attempt of the same file and choices: a retry after a dropped answer is the same import.
let commitKey = uuidv7();

const outlets = $derived(businessStore.outlets);
const choice = $derived(`${file?.name}|${file?.size}|${file?.lastModified}|${onExisting}|${outletId}`);
const stale = $derived(preview !== null && checkedWith !== choice);
const step = $derived(result ? "done" : preview && !stale ? "check" : "file");
const writable = $derived(preview ? committable(preview, mode) : 0);
const note = $derived(preview ? blockedNote(preview, mode) : null);
const c = $derived(preview ? counts(preview) : null);
const grouped = $derived(preview ? errorsByRow(preview.errors) : []);

$effect(() => {
  void choice;
  void mode;
  commitKey = uuidv7();
});

function choose(event: Event & { currentTarget: HTMLInputElement }) {
  const picked = event.currentTarget.files?.[0] ?? null;
  file = picked;
  fileError = picked ? fileProblem(picked) : null;
  error = null;
}

async function download(format: "xlsx" | "csv") {
  downloading = format;
  const answer = await api.template(format);
  downloading = null;
  if (!answer.ok) {
    error = `${m.template.failed} ${importProblemText(answer.problem)}`;
    return;
  }
  const url = URL.createObjectURL(answer.data);
  const a = document.createElement("a");
  a.href = url;
  a.download = templateName(format);
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function run(dryRun: boolean) {
  fileError = fileProblem(file);
  if (fileError || !file) return;
  error = null;
  busy = dryRun ? "check" : "commit";
  const sentWith = choice;
  const answer = await api.run(file, {
    mode,
    dryRun,
    onExisting,
    ...(outletId ? { outletId } : {}),
    key: dryRun ? uuidv7() : commitKey,
  });
  busy = null;
  if (!answer.ok) {
    error = importProblemText(answer.problem);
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

const actionVariant = { create: "success", update: "info", skip: "secondary", error: "destructive" } as const;
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/produk" class="inline-flex items-center gap-1.5 justify-self-start text-[13px] text-brand-text hover:underline">
    <ArrowLeftIcon class="size-3.5" aria-hidden="true" />{m.back}
  </a>
  <PageHeader title={m.title} lead={m.lead} />

  <ol class="flex flex-wrap gap-2 text-[13px]" aria-label={m.title}>
    {#each ["file", "check", "done"] as const as id, i (id)}
      <li
        class="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 {step === id ? 'border-brand-soft-border bg-brand-soft font-semibold text-brand-text' : 'border-border bg-card text-foreground-2'}"
        aria-current={step === id ? "step" : undefined}
      >
        <span class="num">{i + 1}</span>{m.steps[id]}
      </li>
    {/each}
  </ol>

  {#if error}
    <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
  {/if}

  {#if result}
    <Panel title={m.result.title} testid="import-result">
      <div class="flex items-start gap-3">
        <CheckCircleIcon class="mt-0.5 size-5 shrink-0 {result.committed ? 'text-success-text' : 'text-muted-foreground'}" aria-hidden="true" />
        <div class="grid gap-1">
          <p class="text-[15px] font-semibold">{resultLine(result)}</p>
          {#if result.committed}<p class="text-[13px] text-muted-foreground">{m.result.syncNote}</p>{/if}
        </div>
      </div>
      {#if result.errors.length > 0}
        <p class="text-[13px] text-foreground-2">{fill(m.preview.validOnlyNote, { n: counts(result).invalid })}</p>
      {/if}
      <div class="flex flex-wrap gap-2">
        <Button href="/admin/produk">{m.toProducts}</Button>
        <Button variant="outline" onclick={restart}>{m.another}</Button>
      </div>
    </Panel>
  {:else}
    <div class="grid gap-[14px] lg:grid-cols-3">
      <Panel title={m.template.title} description={m.template.lead}>
        <div class="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" disabled={downloading !== null} onclick={() => download("xlsx")}>
            <DownloadSimpleIcon aria-hidden="true" />{downloading === "xlsx" ? m.template.downloading : m.template.xlsx}
          </Button>
          <Button variant="outline" size="sm" disabled={downloading !== null} onclick={() => download("csv")}>
            <DownloadSimpleIcon aria-hidden="true" />{downloading === "csv" ? m.template.downloading : m.template.csv}
          </Button>
        </div>
      </Panel>

      <Panel title={m.file.title}>
        <div class="grid min-w-0 gap-1.5">
          <label for="import-file" class="text-[13px] font-medium">{m.file.label}</label>
          <input
            id="import-file"
            type="file"
            accept=".xlsx,.csv,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
            class="w-full min-w-0 text-[13px] file:me-3 file:h-8 file:rounded-md file:border file:border-input file:bg-card file:px-3 file:text-[13px] file:font-medium"
            aria-describedby="import-file-note"
            onchange={choose}
            data-testid="import-file"
          />
          <p id="import-file-note" class="text-xs {fileError ? 'text-destructive-text' : 'text-muted-foreground'}" role={fileError ? "alert" : undefined}>
            {fileError ?? (file ? fill(m.file.chosen, { name: file.name, size: fileSize(file.size) }) : m.file.hint)}
          </p>
        </div>
      </Panel>

      <Panel title={m.options.title}>
        <p class="text-sm text-foreground-2" data-testid="import-defaults">{m.options.defaults}</p>
        <details class="grid gap-3" data-testid="import-advanced" open={editMode || undefined}>
          <summary class="w-fit cursor-pointer text-[13px] font-medium text-primary-strong hover:text-primary-hover">{m.options.advanced}</summary>
          <div class="mt-3 grid gap-4">
        <fieldset class="grid gap-1.5">
          <legend class="mb-1 text-[13px] font-medium">{m.options.mode}</legend>
          {#each MODES as id (id)}
            <label class="flex items-center gap-2 text-[14px]"><input type="radio" name="mode" value={id} bind:group={mode} />{m.options.modes[id]}</label>
          {/each}
        </fieldset>
        <fieldset class="grid gap-1.5">
          <legend class="mb-1 text-[13px] font-medium">{m.options.existing}</legend>
          {#each ON_EXISTING as id (id)}
            <label class="flex items-center gap-2 text-[14px]"><input type="radio" name="existing" value={id} bind:group={onExisting} />{m.options.onExisting[id]}</label>
          {/each}
          {#if onExisting === "update_all"}<p class="text-xs text-muted-foreground" data-testid="import-edit-note">{m.options.editNote}</p>{/if}
        </fieldset>
        {#if outlets.length > 1}
          <Select label={m.options.outlet} hint={m.options.outletHint} bind:value={outletId}>
            <option value="">{m.options.outletAuto}</option>
            {#each outlets as outlet (outlet.id)}<option value={outlet.id}>{outlet.name}</option>{/each}
          </Select>
        {/if}
          </div>
        </details>
      </Panel>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <Button variant={preview && !stale ? "outline" : "default"} disabled={busy !== null || !file || fileError !== null} onclick={() => run(true)} data-testid="check-import">
        {busy === "check" ? m.checking : m.check}
      </Button>
      {#if preview && !stale}
        <Button disabled={busy !== null || writable === 0} onclick={() => run(false)} data-testid="commit-import">
          {busy === "commit" ? m.committing : writable === 0 ? m.commitNone : fill(m.commit, { n: writable })}
        </Button>
      {/if}
    </div>

    {#if preview && !stale && c}
      <Panel title={m.preview.title} description={m.preview.lead} testid="import-preview">
        <dl class="grid grid-cols-3 overflow-hidden rounded-lg border border-border sm:grid-cols-6">
          {#each [["total", c.total], ["valid", c.valid], ["invalid", c.invalid], ["create", c.create], ["update", c.update], ["skip", c.skip]] as const as [id, value], i (id)}
            <div class="grid gap-0.5 px-3 py-2.5 {i % 3 !== 0 ? 'border-s border-border-2' : ''} {i >= 3 ? 'border-t border-border-2 sm:border-t-0 sm:border-s' : ''}">
              <dt class="text-[13px] text-muted-foreground">{m.preview[id]}</dt>
              <dd class="num text-[20px] font-medium {id === 'invalid' && value > 0 ? 'text-destructive-text' : ''}">{value}</dd>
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
                    <TableRow data-testid="import-error">
                      <TableCell class="num">{j === 0 ? entry.row : ""}</TableCell>
                      <TableCell>{item.column || m.preview.wholeRow}</TableCell>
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
                  <TableHead>{m.preview.name}</TableHead>
                  <TableHead>{m.preview.sku}</TableHead>
                  <TableHead>{m.preview.action}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {#each preview.rows.slice(0, PREVIEW_ROWS) as row (row.row)}
                  <TableRow>
                    <TableCell class="num">{row.row}</TableCell>
                    <TableCell>{row.name}</TableCell>
                    <TableCell class="font-mono text-xs">{row.sku}</TableCell>
                    <TableCell><Badge variant={actionVariant[row.action]}>{m.preview.actions[row.action]}</Badge></TableCell>
                  </TableRow>
                {/each}
              </TableBody>
            </Table>
          </div>
          {#if preview.rows.length > PREVIEW_ROWS}
            <p class="text-[13px] text-muted-foreground">{fill(m.preview.moreRows, { shown: PREVIEW_ROWS, total: preview.rows.length })}</p>
          {/if}
        {/if}
      </Panel>
    {/if}
  {/if}
</main>
