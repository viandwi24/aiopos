<script lang="ts">
// Supplier import (PAR-13): template, file, choices, a dry run that reports every row and error, then the real import
// with the same file and choices. The server parses and counts; this reads its report. The key of a commit is one per
// file and choices, so a retry after a dropped answer is the same import.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import { fileSize, MAX_BYTES, saveBlob } from "#lib/customers/import.js";
import { uuidv7 } from "#lib/ids.js";
import Select from "#lib/ui/select.svelte";
import {
  type ImportMode,
  type OnExisting,
  type PurchasingApi,
  purchasingProblemText,
  type SupplierImportResult,
} from "./api.js";

type Props = { open: boolean; api: PurchasingApi; onimported: () => void };
let { open = $bindable(false), api, onimported }: Props = $props();

const t = messages.purchasing.transfer;

let file = $state<File | null>(null);
let onExisting = $state<OnExisting>("skip");
let mode = $state<ImportMode>("valid_only");
let preview = $state<SupplierImportResult | null>(null);
let checkedWith = $state("");
let result = $state<SupplierImportResult | null>(null);
let busy = $state<"check" | "commit" | null>(null);
let error = $state<string | null>(null);
let commitKey = uuidv7();
let shown = $state(false);

const choice = $derived(`${file?.name}|${file?.size}|${file?.lastModified}|${onExisting}|${mode}`);
const stale = $derived(preview !== null && checkedWith !== choice);
const writable = $derived(preview ? preview.created + preview.updated : 0);
const canCommit = $derived(
  preview !== null &&
    !stale &&
    writable > 0 &&
    (preview.mode === "valid_only" || preview.errors.length === 0),
);

$effect(() => {
  if (!open) {
    shown = false;
    return;
  }
  if (shown) return;
  shown = true;
  file = null;
  preview = null;
  result = null;
  error = null;
  onExisting = "skip";
  mode = "valid_only";
  commitKey = uuidv7();
});

function pick(e: Event) {
  const f = (e.currentTarget as HTMLInputElement).files?.[0] ?? null;
  file = f;
  preview = null;
  result = null;
  error = null;
  commitKey = uuidv7();
  if (f && !/\.(xlsx|csv)$/i.test(f.name)) error = t.wrongType;
  else if (f && f.size > MAX_BYTES) error = t.tooBig;
}

async function run(dryRun: boolean) {
  if (busy) return;
  if (!file) {
    error = t.required;
    return;
  }
  if (/\.(xlsx|csv)$/i.test(file.name) === false || file.size > MAX_BYTES) return;
  error = null;
  busy = dryRun ? "check" : "commit";
  const r = await api.importSuppliers(file, { mode, dryRun, onExisting, key: dryRun ? uuidv7() : commitKey });
  busy = null;
  if (!r.ok) {
    error = purchasingProblemText(r.problem);
    return;
  }
  if (dryRun) {
    preview = r.data;
    checkedWith = choice;
    return;
  }
  result = r.data;
  if (r.data.committed) {
    toast.success(
      fill(t.saved, {
        create: String(r.data.created),
        update: String(r.data.updated),
        skip: String(r.data.skipped),
      }),
    );
    onimported();
  }
}

async function template(format: "xlsx" | "csv") {
  const r = await api.supplierTemplate(format);
  if (r.ok) saveBlob(r.data, `templat-impor-supplier.${format}`);
  else error = purchasingProblemText(r.problem);
}

const shownErrors = $derived((result ?? preview)?.errors.slice(0, 50) ?? []);
</script>

<Dialog bind:open>
  <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-xl">
    <DialogHeader>
      <DialogTitle>{t.importTitle}</DialogTitle>
      <DialogDescription>{t.importLead}</DialogDescription>
    </DialogHeader>
    <div class="grid gap-4" data-testid="supplier-import">
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <div class="flex flex-wrap items-center gap-2">
        <span class="text-[13px] font-medium">{t.template}:</span>
        <Button type="button" size="sm" variant="outline" onclick={() => template("xlsx")}>{t.templateXlsx}</Button>
        <Button type="button" size="sm" variant="outline" onclick={() => template("csv")}>{t.templateCsv}</Button>
      </div>
      <label class="grid gap-1.5 text-[13px] font-medium">
        {t.file}
        <input type="file" accept=".xlsx,.csv" class="text-[13px] font-normal" onchange={pick} data-testid="supplier-import-file" />
      </label>
      {#if file}<p class="num text-xs text-muted-foreground">{fill(t.chosen, { name: file.name, size: fileSize(file.size) })}</p>{/if}
      <div class="grid gap-3 sm:grid-cols-2">
        <Select label={t.onExisting} bind:value={onExisting}>
          <option value="skip">{t.skip}</option>
          <option value="update">{t.update}</option>
        </Select>
        <Select label={t.mode} bind:value={mode}>
          <option value="valid_only">{t.validOnly}</option>
          <option value="all_or_nothing">{t.allOrNothing}</option>
        </Select>
      </div>

      {#if result}
        <Alert data-testid="supplier-import-result">
          <AlertDescription>
            {result.committed
              ? fill(t.saved, { create: String(result.created), update: String(result.updated), skip: String(result.skipped) })
              : result.errors.length > 0 ? t.notSaved : t.nothing}
          </AlertDescription>
        </Alert>
      {:else if preview && !stale}
        <Alert data-testid="supplier-import-preview">
          <AlertDescription>
            {fill(t.checked, {
              create: String(preview.created),
              update: String(preview.updated),
              skip: String(preview.skipped),
              error: String(preview.errors.length),
              total: String(preview.total_rows),
            })}
          </AlertDescription>
        </Alert>
      {/if}
      {#if shownErrors.length > 0 && !stale}
        <ul class="grid gap-1 text-[13px]" data-testid="supplier-import-errors">
          {#each shownErrors as e, i (i)}
            <li class="flex flex-wrap items-center gap-2"><Badge variant="destructive">{fill(t.row, { row: String(e.row) })}</Badge><span>{e.column}: {e.message}</span></li>
          {/each}
        </ul>
      {/if}
    </div>
    <DialogFooter>
      <Button type="button" variant="outline" onclick={() => (open = false)}>{t.close}</Button>
      {#if result?.committed}
        <Button type="button" onclick={() => { result = null; preview = null; file = null; commitKey = uuidv7(); }}>{t.again}</Button>
      {:else}
        <Button type="button" variant="outline" disabled={busy !== null || !file} onclick={() => run(true)} data-testid="supplier-import-check">{busy === "check" ? t.checking : t.check}</Button>
        <Button type="button" disabled={busy !== null || !canCommit} onclick={() => run(false)} data-testid="supplier-import-commit">{busy === "commit" ? t.committing : fill(t.commit, { count: String(writable) })}</Button>
      {/if}
    </DialogFooter>
  </DialogContent>
</Dialog>
