<script lang="ts">
// Faktur dari foto (PAR-22): upload a photo or PDF of a supplier invoice, a reader turns it into lines, the owner
// reviews and maps each line to an item, and only then makes a DRAFT purchase order. Reading and mapping change no stock;
// the reader is a mock in test environments and says so ("Mode uji (tiruan)"). A person always confirms.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ReceiptIcon from "phosphor-svelte/lib/Receipt";
import { onDestroy, onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { formatBytes } from "#lib/files/rules.js";
import { uuidv7 } from "#lib/ids.js";
import {
  type InvoiceConfig,
  type InvoiceScan,
  type InvoiceStatus,
  PurchasingApi,
  purchasingProblemText,
  type Supplier,
} from "#lib/purchasing/api.js";
import {
  checkInvoiceFile,
  type DraftLine,
  draftTotal,
  firstBadLine,
  lineSum,
  reviewBody,
  toDraft,
  unmappedCount,
} from "#lib/purchasing/invoice.js";
import SectionNav from "#lib/purchasing/section-nav.svelte";
import { businessStore } from "#lib/shell/instance.js";
import { StockApi, type StockLevel } from "#lib/stock/api.js";
import { itemName } from "#lib/stock/levels.js";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.purchasing;
const t = m.invoice;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);
const stock = new StockApi(makeApiClient(), () => session.businessId);
const PAGE = 20;
const FILTERS: ("all" | InvoiceStatus)[] = ["all", "ready", "failed", "converted", "discarded"];
const tone = {
  ready: "secondary",
  failed: "destructive",
  converted: "success",
  discarded: "outline",
} as const;

let config = $state<InvoiceConfig | null>(null);
let items = $state<InvoiceScan[]>([]);
let suppliers = $state<Supplier[]>([]);
let levels = $state<StockLevel[]>([]);
let levelsFor = "";
let levelsError = $state(false);
let filter = $state<"all" | InvoiceStatus>("all");
let more = $state(false);
let loading = $state(true);
let loaded = $state(false);
let problem = $state<ApiProblem | null>(null);
let uploading = $state(false);
let fileInput = $state<HTMLInputElement | null>(null);
let uploadError = $state<string | null>(null);
let run = 0;

// The scan under review and its typed copy.
let current = $state<InvoiceScan | null>(null);
let lines = $state<DraftLine[]>([]);
let supplierId = $state("");
let invoiceNo = $state("");
let invoiceDate = $state("");
let outletId = $state("");
let reviewError = $state<string | null>(null);
let badLine = $state<number | null>(null);
let busy = $state(false);
let preview = $state<string | null>(null);

const tz = $derived(businessStore.timezone);
const outlets = $derived(businessStore.outlets);
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const locked = $derived(current !== null && current.status !== "ready" && current.status !== "failed");
const total = $derived(draftTotal(lines));
const unmapped = $derived(unmappedCount(lines));
const itemOptions = $derived(
  levels
    .map((l) => ({ id: l.variant_id, name: itemName(l) }))
    .sort((a, b) => a.name.localeCompare(b.name, "id")),
);

onMount(() => {
  void api.invoiceConfig().then((r) => {
    if (r.ok) config = r.data;
  });
  void api.suppliers(false).then((r) => {
    if (r.ok) suppliers = r.data.items;
  });
  void load(false);
});

onDestroy(() => revoke());

function revoke() {
  if (preview) URL.revokeObjectURL(preview);
  preview = null;
}

async function load(append: boolean) {
  const mine = ++run;
  loading = true;
  const r = await api.invoiceScans({
    ...(filter === "all" ? {} : { status: filter }),
    offset: append ? items.length : 0,
    limit: PAGE,
  });
  if (mine !== run) return;
  loading = false;
  loaded = true;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  items = append ? [...items, ...r.data.items] : r.data.items;
  more = r.data.items.length === PAGE;
}

async function pick(e: Event) {
  const input = e.currentTarget as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file || !config) return;
  uploadError = null;
  const bad = checkInvoiceFile(file, config);
  if (bad === "type") {
    uploadError = t.upload.type;
    return;
  }
  if (bad === "tooLarge") {
    const max = file.type === "application/pdf" ? config.max_pdf_bytes : config.max_image_bytes;
    uploadError = fill(t.upload.tooLarge, { max: formatBytes(max) });
    return;
  }
  uploading = true;
  const r = await api.uploadInvoice(file, uuidv7());
  uploading = false;
  if (!r.ok) {
    uploadError = purchasingProblemText(r.problem);
    return;
  }
  toast.success(r.data.status === "failed" ? t.upload.failedRead : t.upload.done);
  await load(false);
  void open(r.data);
}

async function open(scan: InvoiceScan) {
  const r = await api.invoiceScan(scan.id);
  const s = r.ok ? r.data : scan;
  current = s;
  lines = s.lines.map(toDraft);
  supplierId = s.supplier_id ?? "";
  invoiceNo = s.invoice_no ?? "";
  invoiceDate = s.invoice_date ?? "";
  outletId = outletId || outlets[0]?.id || "";
  reviewError = null;
  badLine = null;
  revoke();
  void api.invoiceFileUrl(s.id, true).then((u) => {
    if (current?.id === s.id && s.has_thumb) preview = u;
    else if (u) URL.revokeObjectURL(u);
  });
}

// The items to map to are the tracked variants of the outlet the purchase goes to.
$effect(() => {
  if (!current || !outletId || outletId === levelsFor) return;
  levelsFor = outletId;
  levelsError = false;
  void stock.allLevels(outletId).then((r) => {
    if (levelsFor !== outletId) return;
    if (r.ok) levels = r.data.items;
    else {
      levels = [];
      levelsError = true;
    }
  });
});

function head() {
  return {
    supplierId,
    supplierText: current?.supplier_text ?? "",
    invoiceNo,
    invoiceDate,
  };
}

function addLine() {
  lines = [
    ...lines,
    { id: uuidv7(), name: "", qty: "1", unit: "", cost: "0", itemId: "", suggested: false, skip: false },
  ];
}

async function save(quiet = false): Promise<InvoiceScan | null> {
  if (!current) return null;
  reviewError = null;
  badLine = firstBadLine(lines);
  if (badLine !== null) {
    reviewError = fill(t.review.badLine, { n: badLine });
    badLine -= 1;
    return null;
  }
  busy = true;
  const r = await api.saveInvoice(current.id, reviewBody(head(), lines));
  busy = false;
  if (!r.ok) {
    reviewError = purchasingProblemText(r.problem);
    return null;
  }
  current = r.data;
  lines = r.data.lines.map(toDraft);
  if (!quiet) toast.success(t.review.saved);
  void load(false);
  return r.data;
}

async function convert() {
  if (!current) return;
  if (!supplierId) {
    reviewError = t.review.needSupplier;
    return;
  }
  if (!outletId) {
    reviewError = t.review.needOutlet;
    return;
  }
  if (lines.filter((l) => !l.skip).length === 0) {
    reviewError = t.review.needLines;
    return;
  }
  if (unmapped > 0) {
    reviewError = fill(t.review.unmapped, { count: unmapped });
    return;
  }
  const saved = await save(true);
  if (!saved) return;
  busy = true;
  const r = await api.convertInvoice(saved.id, { order_id: uuidv7(), outlet_id: outletId });
  busy = false;
  if (!r.ok) {
    reviewError = purchasingProblemText(r.problem);
    return;
  }
  toast.success(fill(t.review.converted, { number: r.data.order.number }));
  current = r.data.scan;
  void load(false);
}

async function discard() {
  if (!current || !confirm(t.review.discardConfirm)) return;
  busy = true;
  const r = await api.discardInvoice(current.id);
  busy = false;
  if (!r.ok) {
    reviewError = purchasingProblemText(r.problem);
    return;
  }
  toast.success(t.review.discarded);
  close();
  void load(false);
}

function close() {
  current = null;
  lines = [];
  revoke();
}

async function download() {
  if (!current) return;
  const u = await api.invoiceFileUrl(current.id, false);
  if (!u) {
    toast.error(m.errors.not_found);
    return;
  }
  const a = document.createElement("a");
  a.href = u;
  a.download = current.file_name ?? "faktur";
  a.click();
  setTimeout(() => URL.revokeObjectURL(u), 10_000);
}
</script>

<svelte:head><title>{m.tabs.invoices}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <SectionNav current="invoices" />

  {#if notActive}
    <Alert><AlertDescription class="flex flex-wrap items-center justify-between gap-3">{m.notActive}<Button size="sm" variant="outline" href="/admin/modul">{m.toModules}</Button></AlertDescription></Alert>
  {:else if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    <p class="text-[13.5px] text-foreground-2">{t.lead}</p>

    {#if config?.mock}
      <Alert data-testid="invoice-mock-banner">
        <AlertDescription class="flex flex-wrap items-center gap-2">
          <Badge variant="secondary" data-testid="invoice-mock-label">{t.mockLabel}</Badge>
          <span>{t.mockNote}</span>
        </AlertDescription>
      </Alert>
    {/if}

    {#if config && !config.enabled}
      <Alert data-testid="invoice-disabled"><AlertDescription>{t.disabled}</AlertDescription></Alert>
    {:else if config}
      <section class="grid gap-2 rounded-xl border border-border bg-card p-4" aria-labelledby="invoice-upload-title">
        <h2 id="invoice-upload-title" class="text-[15px] font-semibold">{t.upload.title}</h2>
        <p class="text-[13px] text-muted-foreground">{fill(t.upload.hint, { image: formatBytes(config.max_image_bytes), pdf: formatBytes(config.max_pdf_bytes) })}</p>
        <div class="flex flex-wrap items-center gap-3">
          <input bind:this={fileInput} type="file" accept="image/jpeg,image/png,application/pdf" class="sr-only" onchange={pick} data-testid="invoice-file" />
          <Button disabled={uploading} onclick={() => fileInput?.click()} data-testid="invoice-choose">{uploading ? t.upload.uploading : t.upload.choose}</Button>
        </div>
        {#if uploadError}<p class="text-[13px] text-destructive-text" role="alert" data-testid="invoice-upload-error">{uploadError}</p>{/if}
      </section>
    {/if}

    {#if current}
      <section class="grid gap-3 rounded-xl border border-border bg-card p-4" aria-labelledby="invoice-review-title" data-testid="invoice-review">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 id="invoice-review-title" class="text-[15px] font-semibold">{t.review.title}</h2>
          <span class="flex items-center gap-2">
            <Badge variant={tone[current.status]}>{t.status[current.status]}</Badge>
            {#if current.mock}<Badge variant="outline">{t.mockLabel}</Badge>{/if}
          </span>
        </div>
        {#if current.error}<Alert><AlertDescription>{current.error}</AlertDescription></Alert>{/if}
        {#if current.duplicate_of}<p class="text-[13px] text-foreground-2">{t.list.duplicate}</p>{/if}
        {#if locked}<p class="text-[13px] text-foreground-2">{t.review.converterLocked}</p>{:else}<p class="text-[13px] text-foreground-2">{t.review.lead}</p>{/if}
        {#if reviewError}<Alert variant="destructive" role="alert"><AlertDescription data-testid="invoice-review-error">{reviewError}</AlertDescription></Alert>{/if}

        <div class="grid gap-3 sm:grid-cols-[minmax(0,160px)_1fr]">
          <div class="grid content-start gap-1.5">
            <span class="text-[13px] font-medium">{t.review.file}</span>
            {#if preview}
              <img src={preview} alt={t.review.file} class="max-h-40 rounded-md border border-border object-contain" />
            {/if}
            <span class="truncate text-xs text-muted-foreground">{current.file_name ?? ""}</span>
            {#if current.content_type === "application/pdf"}
              <Button type="button" size="sm" variant="outline" onclick={download}>{t.review.download}</Button>
            {/if}
          </div>
          <div class="grid gap-3 sm:grid-cols-2">
            <div class="grid gap-1">
              <Select label={t.review.supplier} bind:value={supplierId} disabled={locked} data-testid="invoice-supplier">
                <option value="">{t.review.supplierPick}</option>
                {#each suppliers.filter((s) => !s.archived || s.id === supplierId) as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
              </Select>
              {#if current.supplier_text}<span class="text-xs text-muted-foreground">{fill(t.review.supplierWritten, { name: current.supplier_text })}</span>{/if}
              {#if suppliers.length === 0}<span class="text-xs text-muted-foreground">{t.review.noSuppliers}</span>{/if}
            </div>
            <Select label={t.review.outlet} bind:value={outletId} disabled={locked} data-testid="invoice-outlet">
              {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
            </Select>
            <label class="grid gap-1.5 text-[13px] font-medium">{t.review.invoiceNo}<Input maxlength={60} autocomplete="off" disabled={locked} bind:value={invoiceNo} /></label>
            <label class="grid gap-1.5 text-[13px] font-medium">{t.review.invoiceDate}<input type="date" disabled={locked} class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm" bind:value={invoiceDate} /></label>
          </div>
        </div>

        <div class="grid gap-2">
          <h3 class="text-[13px] font-medium">{t.review.lines}</h3>
          {#if levelsError}<p class="text-[13px] text-destructive-text" role="alert">{t.review.itemsLoadFailed}</p>{:else if levels.length === 0 && !locked}<p class="text-[13px] text-muted-foreground">{t.review.itemsEmpty}</p>{/if}
          {#if lines.length === 0}
            <p class="text-[13px] text-muted-foreground">{t.review.noLines}</p>
          {:else}
            <ul class="grid divide-y divide-border-2 rounded-lg border border-border" data-testid="invoice-lines">
              {#each lines as line, i (line.id)}
                {@const sub = lineSum(line)}
                <li class="grid gap-2 px-3 py-2 {line.skip ? 'opacity-60' : ''}" data-testid="invoice-line">
                  <div class="grid gap-2 sm:grid-cols-[1fr_auto_auto_auto]">
                    <Input aria-label={t.review.lineName} aria-invalid={badLine === i ? true : undefined} disabled={locked} maxlength={200} bind:value={lines[i]!.name} />
                    <Input class="num w-20 text-end" inputmode="decimal" aria-label={`${t.review.qty} ${line.name}`} aria-invalid={badLine === i ? true : undefined} disabled={locked} bind:value={lines[i]!.qty} />
                    <Input class="w-20" aria-label={`${t.review.unit} ${line.name}`} disabled={locked} maxlength={30} bind:value={lines[i]!.unit} />
                    <Input class="num w-28 text-end" inputmode="numeric" aria-label={`${t.review.cost} ${line.name}`} aria-invalid={badLine === i ? true : undefined} disabled={locked} bind:value={lines[i]!.cost} />
                  </div>
                  <div class="flex flex-wrap items-center gap-2">
                    <select
                      class="h-9 min-w-0 flex-1 rounded-md border border-input bg-card px-2.5 text-sm"
                      aria-label={`${t.review.item} ${line.name}`}
                      disabled={locked || line.skip}
                      value={lines[i]!.itemId}
                      onchange={(e) => {
                        lines[i]!.itemId = e.currentTarget.value;
                        lines[i]!.suggested = false;
                      }}
                      data-testid="invoice-line-item"
                    >
                      <option value="">{t.review.itemPick}</option>
                      {#each itemOptions as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
                      {#if line.itemId !== "" && !itemOptions.some((o) => o.id === line.itemId)}<option value={line.itemId}>{current.lines.find((x) => x.id === line.id)?.item_name ?? line.itemId}</option>{/if}
                    </select>
                    {#if line.suggested && !line.skip}<Badge variant="secondary">{t.review.suggested}</Badge>{/if}
                    <label class="flex items-center gap-1.5 text-[13px]"><input type="checkbox" disabled={locked} bind:checked={lines[i]!.skip} />{t.review.skip}</label>
                    <span class="num ms-auto text-[13px] text-foreground-2">{sub === null ? "–" : formatIDR(sub)}</span>
                    {#if !locked}<Button type="button" size="sm" variant="ghost" onclick={() => (lines = lines.filter((_, j) => j !== i))}>{t.review.removeLine}</Button>{/if}
                  </div>
                </li>
              {/each}
            </ul>
          {/if}
          {#if !locked}<Button type="button" size="sm" variant="outline" class="justify-self-start" onclick={addLine}>{t.review.addLine}</Button>{/if}
          <p class="text-end text-[14px] font-medium">{t.review.total}: <span class="num" data-testid="invoice-total">{formatIDR(total)}</span></p>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <p class="text-xs text-muted-foreground">{t.review.convertNote}</p>
          <span class="flex flex-wrap items-center gap-2">
            {#if current.order_id}
              <Button size="sm" variant="outline" href={`/admin/pembelian/${current.order_id}`} data-testid="invoice-to-order">{t.review.toOrder}</Button>
            {/if}
            {#if !locked}
              <Button size="sm" variant="ghost" disabled={busy} onclick={discard}>{t.review.discard}</Button>
              <Button size="sm" variant="outline" disabled={busy} onclick={() => save()} data-testid="invoice-save">{t.review.save}</Button>
              <Button size="sm" disabled={busy} onclick={convert} data-testid="invoice-convert">{t.review.convert}</Button>
            {/if}
            <Button size="sm" variant="ghost" onclick={close}>{t.review.close}</Button>
          </span>
        </div>
      </section>
    {/if}

    {#if problem && !loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {purchasingProblemText(problem)}
          <Button size="sm" variant="outline" onclick={() => load(false)}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if !loaded || (loading && items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={t.list.loading}>{#each [0, 1, 2] as n (n)}<Skeleton class="h-11 w-full" />{/each}</div>
    {:else if items.length === 0 && !problem && filter === "all"}
      <EmptyState icon={ReceiptIcon} title={t.list.empty} description={t.list.emptyLead} testid="invoice-empty" />
    {:else}
      <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label={t.list.table.status}>
        {#each FILTERS as f (f)}
          <Button size="sm" variant={filter === f ? "default" : "outline"} onclick={() => { filter = f; void load(false); }}>{f === "all" ? t.list.filterAll : t.status[f]}</Button>
        {/each}
      </div>
      <div class="overflow-x-auto rounded-xl border border-border bg-card">
        <Table data-testid="invoice-table">
          <TableHeader>
            <TableRow>
              <TableHead>{t.list.table.file}</TableHead>
              <TableHead>{t.list.table.supplier}</TableHead>
              <TableHead>{t.list.table.status}</TableHead>
              <TableHead class="text-end">{t.list.table.total}</TableHead>
              <TableHead>{t.list.table.when}</TableHead>
              <TableHead class="text-end"><span class="sr-only">{t.list.table.actions}</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each items as s (s.id)}
              <TableRow data-testid="invoice-row">
                <TableCell class="max-w-[220px] truncate text-[13px]">{s.file_name ?? s.invoice_no ?? s.id.slice(0, 8)}</TableCell>
                <TableCell class="text-[13px] text-foreground-2">{s.supplier_text ?? ""}</TableCell>
                <TableCell>
                  <span class="flex items-center gap-1.5"><Badge variant={tone[s.status]}>{t.status[s.status]}</Badge>{#if s.mock}<Badge variant="outline">{t.mockLabel}</Badge>{/if}</span>
                </TableCell>
                <TableCell numeric>{formatIDR(s.total)}</TableCell>
                <TableCell class="text-[13px] text-foreground-2">{dateTimeIn(s.created_at, tz)}</TableCell>
                <TableCell class="text-end whitespace-nowrap">
                  <Button size="sm" variant="ghost" onclick={() => open(s)} data-testid="invoice-open">{s.status === "ready" || s.status === "failed" ? t.list.open : t.list.view}</Button>
                </TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
      {#if items.length === 0}<p class="text-[14px] text-muted-foreground">{t.list.empty}</p>{/if}
      {#if more}<Button variant="outline" class="justify-self-center" disabled={loading} onclick={() => load(true)}>{t.list.more}</Button>{/if}
    {/if}
  {/if}
</main>
