<script lang="ts">
// Receive numbers from an .xlsx or .csv file: check first (nothing is written), then save the good rows. The same
// rules as typing them in; the server judges every row.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import Select from "../ui/select.svelte";
import { type ImeiApi, type ImeiImportResult, type ImeiVariant, imeiProblemText } from "./api.js";

let {
  open = $bindable(),
  variants,
  outlets,
  api,
  ondone,
}: {
  open: boolean;
  variants: ImeiVariant[];
  outlets: { id: string; name: string }[];
  api: ImeiApi;
  ondone: () => void;
} = $props();
const m = messages.imei.importFile;

let file = $state<File | null>(null);
let outletId = $state("");
let variantId = $state("");
let reference = $state("");
let preview = $state<ImeiImportResult | null>(null);
let error = $state<string | null>(null);
let busy = $state(false);

$effect(() => {
  if (open) {
    if (outletId === "" && outlets.length > 0) outletId = outlets[0]?.id ?? "";
    return;
  }
  file = null;
  preview = null;
  error = null;
  reference = "";
});

function save(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function template(format: "xlsx" | "csv") {
  const r = await api.importTemplate(format);
  if (!r.ok) {
    error = imeiProblemText(r.problem);
    return;
  }
  save(r.data, `templat-impor-nomor-seri.${format}`);
}

function picked(e: Event) {
  file = (e.currentTarget as HTMLInputElement).files?.[0] ?? null;
  preview = null;
  error = null;
}

async function run(dryRun: boolean) {
  if (!file) {
    error = m.chooseFile;
    return;
  }
  if (outletId === "") {
    error = m.chooseOutlet;
    return;
  }
  busy = true;
  error = null;
  const r = await api.importFile(file, {
    outletId,
    dryRun,
    ...(variantId ? { variantId } : {}),
    ...(reference.trim() ? { reference: reference.trim() } : {}),
  });
  busy = false;
  if (!r.ok) {
    error = imeiProblemText(r.problem);
    return;
  }
  preview = r.data;
  if (!dryRun) {
    toast.success(fill(m.done, { n: r.data.created }));
    ondone();
    if (r.data.rows.every((x) => x.status === "ok")) open = false;
  }
}

const label = (v: ImeiVariant) => (v.variant_name ? `${v.product_name} · ${v.variant_name}` : v.product_name);
const bad = $derived(preview ? preview.rows.filter((r) => r.status !== "ok") : []);
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-w-[640px]">
    <Dialog.Header>
      <Dialog.Title>{m.title}</Dialog.Title>
      <Dialog.Description>{m.lead}</Dialog.Description>
    </Dialog.Header>
    <div class="grid gap-3">
      <div class="flex gap-2">
        <Button variant="outline" size="sm" onclick={() => template("xlsx")} data-testid="imei-template">{m.template}</Button>
        <Button variant="ghost" size="sm" onclick={() => template("csv")}>{m.templateCsv}</Button>
      </div>
      <label class="grid gap-1.5 text-[13px] font-medium">
        {m.file}
        <Input type="file" accept=".xlsx,.csv,text/csv" onchange={picked} data-testid="imei-import-file" />
      </label>
      <Select label={m.outlet} bind:value={outletId}>
        {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
      </Select>
      <Select label={m.variant} bind:value={variantId} onchange={() => (preview = null)}>
        <option value="">{m.variantNone}</option>
        {#each variants as v (v.variant_id)}<option value={v.variant_id}>{label(v)}</option>{/each}
      </Select>
      <label class="grid gap-1.5 text-[13px] font-medium">
        {m.reference}
        <Input bind:value={reference} maxlength={120} />
      </label>
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      {#if preview}
        <div class="grid gap-2" data-testid="imei-import-preview">
          <h3 class="text-[14px] font-medium">{m.previewTitle}</h3>
          <p class="text-[13px]">{preview.valid_rows === 0 ? m.nothing : fill(m.summary, { valid: preview.valid_rows, total: preview.total_rows })}</p>
          {#if bad.length > 0}
            <ul class="grid max-h-[200px] gap-1 overflow-auto text-[13px]">
              {#each bad as r (r.row)}
                <li><span class="num">{m.row} {r.row}</span> · <span class="num">{r.serial || "-"}</span> · {m.statuses[r.status as keyof typeof m.statuses] ?? r.status}{r.message ? `: ${r.message}` : ""}</li>
              {/each}
            </ul>
          {/if}
        </div>
      {/if}
    </div>
    <Dialog.Footer>
      <Button variant="outline" onclick={() => run(true)} disabled={busy || !file} data-testid="imei-import-check">{m.check}</Button>
      {#if preview?.dry_run && preview.valid_rows > 0}
        <Button onclick={() => run(false)} disabled={busy} data-testid="imei-import-save">{fill(m.save, { n: preview.valid_rows })}</Button>
      {/if}
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
