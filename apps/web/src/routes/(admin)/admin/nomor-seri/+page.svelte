<script lang="ts">
// IMEI dan nomor seri (PAR-20): the goods sold one numbered unit at a time, with their counts; receive numbers; the
// units with their status and a history for each. Without any flagged goods the cashier is as without the module.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { CatalogApi } from "#lib/catalog/api.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { ImeiApi, type ImeiUnit, type ImeiVariant, imeiProblemText } from "#lib/imei/api.js";
import GapSection from "#lib/imei/gap-section.svelte";
import HistoryDialog from "#lib/imei/history-dialog.svelte";
import ImportDialog from "#lib/imei/import-dialog.svelte";
import ReceiveDialog from "#lib/imei/receive-dialog.svelte";
import TransferDialog from "#lib/imei/transfer-dialog.svelte";
import { SettingsApi } from "#lib/settings/api.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.imei;
const client = makeApiClient();
const api = new ImeiApi(client, () => session.businessId);
const catalog = new CatalogApi(client, () => session.businessId);
const settings = new SettingsApi(client, () => session.businessId);

let variants = $state<ImeiVariant[]>([]);
let units = $state<ImeiUnit[]>([]);
let nextBefore = $state<string | null>(null);
let outlets = $state<{ id: string; name: string }[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let picking = $state(false);
let query = $state("");
let kind = $state<"imei" | "serial">("imei");
let found = $state<{ variantId: string; label: string }[]>([]);
let receiving = $state<ImeiVariant | null>(null);
let receiveOpen = $state(false);
let historyOpen = $state(false);
let historyUnit = $state<string | null>(null);
let filterVariant = $state("");
let filterStatus = $state("");
let filterQ = $state("");
let importOpen = $state(false);
let transferOpen = $state(false);
let picked = $state<string[]>([]);
let gap = $state<{ load: () => Promise<void> } | null>(null);

const canManage = $derived(session.can("imei.manage"));
const pickedUnits = $derived(units.filter((u) => picked.includes(u.id)));
const movable = (u: ImeiUnit) => u.status === "in_stock" || u.status === "returned";
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);

onMount(() => {
  void loadVariants();
  void loadUnits(false);
  void settings.outlets().then((r) => {
    if (r.ok) outlets = r.data.map((o) => ({ id: o.id, name: o.name }));
  });
});

async function loadVariants() {
  loading = true;
  const result = await api.variants();
  loading = false;
  if (!result.ok) {
    problem = result.problem;
    return;
  }
  variants = result.data.items;
}

async function loadUnits(more: boolean) {
  const result = await api.units({
    ...(filterVariant ? { variant_id: filterVariant } : {}),
    ...(filterStatus ? { status: filterStatus as "in_stock" | "sold" | "returned" } : {}),
    ...(filterQ.trim() ? { q: filterQ.trim() } : {}),
    ...(more && nextBefore ? { before: nextBefore } : {}),
  });
  if (!result.ok) {
    if (!problem) problem = result.problem;
    return;
  }
  units = more ? [...units, ...result.data.items] : result.data.items;
  picked = picked.filter((id) => units.some((u) => u.id === id));
  nextBefore = result.data.next_before ?? null;
}

async function search() {
  const result = await catalog.listProducts({ q: query.trim() });
  if (!result.ok) return;
  found = (result.data.items ?? []).flatMap((p) =>
    p.variants
      .filter((v) => !v.archived)
      .map((v) => ({ variantId: v.id, label: p.variants.length > 1 ? `${p.name} · ${v.name}` : p.name })),
  );
}

async function flag(variantId: string, label: string) {
  const result = await api.flag(variantId, kind);
  if (!result.ok) {
    toast.error(imeiProblemText(result.problem));
    return;
  }
  toast.success(fill(m.variants.flagged, { name: label }));
  picking = false;
  await loadVariants();
}

async function unflag(v: ImeiVariant) {
  const result = await api.unflag(v.variant_id);
  if (!result.ok) {
    toast.error(imeiProblemText(result.problem));
    return;
  }
  toast.success(fill(m.variants.unflagged, { name: v.product_name }));
  await loadVariants();
}

function receive(v: ImeiVariant) {
  receiving = v;
  receiveOpen = true;
}

function toggle(id: string) {
  picked = picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id];
}

function refresh() {
  void loadVariants();
  void loadUnits(false);
  void gap?.load();
}

function show(v: ImeiVariant) {
  filterVariant = v.variant_id;
  void loadUnits(false);
}

const label = (v: { product_name: string; variant_name: string }) =>
  v.variant_name ? `${v.product_name} · ${v.variant_name}` : v.product_name;
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canManage && !notActive && !forbidden}
        <Button variant="outline" onclick={() => (importOpen = true)} data-testid="imei-import">{m.importFile.open}</Button>
        <Button onclick={() => (picking = !picking)} data-testid="imei-add">{m.variants.add}</Button>
      {/if}
    {/snippet}
  </PageHeader>
  {#if notActive}
    <Alert data-testid="imei-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{imeiProblemText(problem)}</AlertDescription></Alert>
  {:else}
    {#if picking}
      <section class="grid gap-2 rounded-lg border border-border p-3" data-testid="imei-picker">
        <h2 class="text-[14px] font-medium">{m.pick.title}</h2>
        <Select label={m.pick.kind} bind:value={kind}>
          <option value="imei">{m.kinds.imei}</option>
          <option value="serial">{m.kinds.serial}</option>
        </Select>
        <form onsubmit={(e) => { e.preventDefault(); void search(); }}>
          <Input placeholder={m.pick.search} bind:value={query} />
        </form>
        <ul class="grid gap-1">
          {#each found as f (f.variantId)}
            <li><Button variant="ghost" class="w-full justify-start" onclick={() => flag(f.variantId, f.label)}>{f.label}</Button></li>
          {:else}
            <li class="text-[13px] text-muted-foreground">{m.pick.none}</li>
          {/each}
        </ul>
      </section>
    {/if}
    <h2 class="text-[16px] font-medium">{m.variants.title}</h2>
    {#if loading}
      <Skeleton class="h-24 w-full" />
    {:else if variants.length === 0}
      <EmptyState title={m.variants.empty} description={m.variants.emptyLead} />
    {:else}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{m.variants.product}</TableHead>
            <TableHead>{m.variants.kind}</TableHead>
            <TableHead class="text-right">{m.variants.inStock}</TableHead>
            <TableHead class="text-right">{m.variants.returned}</TableHead>
            <TableHead class="text-right">{m.variants.sold}</TableHead>
            <TableHead></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each variants as v (v.variant_id)}
            <TableRow data-testid="imei-variant-row">
              <TableCell>{label(v)}</TableCell>
              <TableCell>{m.kinds[v.kind]}</TableCell>
              <TableCell class="num text-right">{v.in_stock}</TableCell>
              <TableCell class="num text-right">{v.returned}</TableCell>
              <TableCell class="num text-right">{v.sold}</TableCell>
              <TableCell class="text-right">
                {#if canManage}<Button variant="ghost" size="sm" onclick={() => receive(v)}>{m.variants.receive}</Button>{/if}
                <Button variant="ghost" size="sm" onclick={() => show(v)}>{m.variants.show}</Button>
                {#if canManage}<Button variant="ghost" size="sm" onclick={() => unflag(v)}>{m.variants.unflag}</Button>{/if}
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    {/if}

    <GapSection {api} bind:this={gap} />

    <h2 class="text-[16px] font-medium">{m.units.title}</h2>
    {#if canManage}
      <div class="flex items-center gap-2">
        <Button variant="outline" size="sm" disabled={pickedUnits.length === 0} onclick={() => (transferOpen = true)} data-testid="imei-transfer">
          {fill(m.transfer.open, { n: pickedUnits.length })}
        </Button>
      </div>
    {/if}
    <form class="flex flex-wrap items-end gap-2" onsubmit={(e) => { e.preventDefault(); void loadUnits(false); }}>
      <Select bind:value={filterVariant} onchange={() => void loadUnits(false)} aria-label={m.units.all}>
        <option value="">{m.units.all}</option>
        {#each variants as v (v.variant_id)}<option value={v.variant_id}>{label(v)}</option>{/each}
      </Select>
      <Select bind:value={filterStatus} onchange={() => void loadUnits(false)} aria-label={m.units.allStatuses}>
        <option value="">{m.units.allStatuses}</option>
        <option value="in_stock">{m.statuses.in_stock}</option>
        <option value="sold">{m.statuses.sold}</option>
        <option value="returned">{m.statuses.returned}</option>
      </Select>
      <Input class="w-[220px]" placeholder={m.units.search} bind:value={filterQ} data-testid="imei-search" />
    </form>
    {#if units.length === 0}
      <p class="text-[13px] text-muted-foreground">{m.units.empty}</p>
    {:else}
      <Table>
        <TableHeader>
          <TableRow>
            {#if canManage}<TableHead class="w-8"><span class="sr-only">{m.transfer.select}</span></TableHead>{/if}
            <TableHead>{m.units.serial}</TableHead>
            <TableHead>{m.units.product}</TableHead>
            <TableHead>{m.units.status}</TableHead>
            <TableHead>{m.units.reference}</TableHead>
            <TableHead></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each units as u (u.id)}
            <TableRow data-testid="imei-unit-row">
              {#if canManage}
                <TableCell>
                  {#if movable(u)}<input type="checkbox" checked={picked.includes(u.id)} onchange={() => toggle(u.id)} aria-label={`${m.transfer.select} ${u.serial}`} />{/if}
                </TableCell>
              {/if}
              <TableCell class="num">{u.serial}</TableCell>
              <TableCell>{label(u)}</TableCell>
              <TableCell>{m.statuses[u.status]}</TableCell>
              <TableCell>{u.reference ?? ""}</TableCell>
              <TableCell class="text-right"><Button variant="ghost" size="sm" onclick={() => { historyUnit = u.id; historyOpen = true; }}>{m.units.history}</Button></TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
      {#if nextBefore}<Button variant="outline" class="justify-self-start" onclick={() => void loadUnits(true)}>{m.units.more}</Button>{/if}
    {/if}
  {/if}
</main>

<ReceiveDialog bind:open={receiveOpen} variant={receiving} {outlets} {api} ondone={refresh} />
<HistoryDialog bind:open={historyOpen} unitId={historyUnit} {api} onchanged={refresh} />
<ImportDialog bind:open={importOpen} {variants} {outlets} {api} ondone={refresh} />
<TransferDialog bind:open={transferOpen} units={pickedUnits} {outlets} {api} ondone={() => { picked = []; refresh(); }} />
