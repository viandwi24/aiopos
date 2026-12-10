<script lang="ts">
// Retur ke supplier (PAR-13): drafts and sent returns, and the credit notes they leave. A draft touches nothing; sending
// lowers stock and either takes the value off the supplier's open bills or keeps it as a credit note. Nothing is deleted:
// a draft is cancelled, a sent return stays.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowUUpLeftIcon from "phosphor-svelte/lib/ArrowUUpLeft";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import {
  type Credit,
  PurchasingApi,
  purchasingProblemText,
  type Return,
  type ReturnStatus,
  type Supplier,
} from "#lib/purchasing/api.js";
import ReturnForm from "#lib/purchasing/return-form.svelte";
import ReturnSendDialog from "#lib/purchasing/return-send-dialog.svelte";
import SectionNav from "#lib/purchasing/section-nav.svelte";
import { businessStore } from "#lib/shell/instance.js";
import { formatQty } from "#lib/stock/qty.js";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.purchasing;
const t = m.returns;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);
const PAGE = 50;
const FILTERS: ("all" | ReturnStatus)[] = ["all", "draft", "sent", "cancelled"];
const tone = { draft: "secondary", sent: "success", cancelled: "outline" } as const;

let items = $state<Return[]>([]);
let credits = $state<Credit[]>([]);
let suppliers = $state<Supplier[]>([]);
let filter = $state<"all" | ReturnStatus>("all");
let more = $state(false);
let loading = $state(true);
let loaded = $state(false);
let problem = $state<ApiProblem | null>(null);
let formOpen = $state(false);
let editing = $state<Return | null>(null);
let sendOpen = $state(false);
let sending = $state<Return | null>(null);
let expanded = $state<string | null>(null);
let run = 0;

const tz = $derived(businessStore.timezone);
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const canCreate = $derived(suppliers.some((s) => !s.archived));

onMount(() => {
  void api.suppliers(true).then((r) => {
    if (r.ok) suppliers = r.data.items;
  });
  void refresh();
});

async function refresh() {
  void api.credits({ only_open: true, offset: 0, limit: 200 }).then((r) => {
    if (r.ok) credits = r.data.items;
  });
  await load(false);
}

async function load(append: boolean) {
  const mine = ++run;
  loading = true;
  const r = await api.returns({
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

async function toggle(r: Return) {
  if (expanded === r.id) {
    expanded = null;
    return;
  }
  const res = await api.return(r.id);
  if (res.ok) items = items.map((x) => (x.id === r.id ? res.data : x));
  expanded = r.id;
}

async function edit(r: Return) {
  const res = await api.return(r.id);
  editing = res.ok ? res.data : r;
  formOpen = true;
}

function create() {
  editing = null;
  formOpen = true;
}

async function cancel(r: Return) {
  if (!confirm(`${t.cancelDialog.title}\n${t.cancelDialog.body}`)) return;
  const res = await api.cancelReturn(r.id);
  if (!res.ok) {
    toast.error(purchasingProblemText(res.problem));
    return;
  }
  toast.success(t.cancelDialog.done);
  await refresh();
}
</script>

<svelte:head><title>{m.tabs.returns}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canCreate && items.length > 0}<Button onclick={create} data-testid="return-add">{t.create}</Button>{/if}
    {/snippet}
  </PageHeader>
  <SectionNav current="returns" />

  {#if notActive}
    <Alert><AlertDescription class="flex flex-wrap items-center justify-between gap-3">{m.notActive}<Button size="sm" variant="outline" href="/admin/modul">{m.toModules}</Button></AlertDescription></Alert>
  {:else if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    {#if problem && !loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {purchasingProblemText(problem)}
          <Button size="sm" variant="outline" onclick={() => load(false)}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
    <p class="text-[13.5px] text-foreground-2">{t.lead}</p>

    {#if !loaded || (loading && items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={t.loading}>{#each [0, 1, 2] as n (n)}<Skeleton class="h-11 w-full" />{/each}</div>
    {:else if items.length === 0 && !problem && filter === "all"}
      <EmptyState icon={ArrowUUpLeftIcon} title={t.empty} description={canCreate ? t.emptyLead : t.emptyNoSupplier} testid="returns-empty">
        {#snippet action()}{#if canCreate}<Button onclick={create}>{t.create}</Button>{/if}{/snippet}
      </EmptyState>
    {:else}
      <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label={t.table.status}>
        {#each FILTERS as f (f)}
          <Button size="sm" variant={filter === f ? "default" : "outline"} onclick={() => { filter = f; void load(false); }}>{f === "all" ? t.filterAll : t.status[f]}</Button>
        {/each}
      </div>
      {#if items.length === 0}
        <p class="text-[14px] text-muted-foreground">{t.emptyFiltered}</p>
      {:else}
        <div class="overflow-x-auto rounded-xl border border-border bg-card">
          <Table data-testid="return-table">
            <TableHeader>
              <TableRow>
                <TableHead>{t.table.number}</TableHead>
                <TableHead>{t.table.supplier}</TableHead>
                <TableHead>{t.table.outlet}</TableHead>
                <TableHead>{t.table.status}</TableHead>
                <TableHead class="text-end">{t.table.total}</TableHead>
                <TableHead>{t.table.settled}</TableHead>
                <TableHead class="text-end"><span class="sr-only">{t.table.actions}</span></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {#each items as r (r.id)}
                <TableRow data-testid="return-row">
                  <TableCell class="num text-[13px]">{r.number}</TableCell>
                  <TableCell class="text-[13px]">{r.supplier_name}</TableCell>
                  <TableCell class="text-[13px] text-foreground-2">{r.outlet_name}</TableCell>
                  <TableCell><Badge variant={tone[r.status]}>{t.status[r.status]}</Badge></TableCell>
                  <TableCell numeric>{formatIDR(r.total)}</TableCell>
                  <TableCell class="text-[13px] text-foreground-2">{r.settlement === "bill" ? t.settledBill : r.settlement === "credit" ? t.settledCredit : ""}</TableCell>
                  <TableCell class="text-end whitespace-nowrap">
                    <Button size="sm" variant="ghost" onclick={() => toggle(r)}>{t.open}</Button>
                    {#if r.status === "draft"}
                      <Button size="sm" variant="ghost" onclick={() => edit(r)}>{t.edit}</Button>
                      <Button size="sm" variant="ghost" onclick={() => cancel(r)}>{t.cancel}</Button>
                      <Button size="sm" onclick={() => { sending = r; sendOpen = true; }} data-testid="return-send">{t.send}</Button>
                    {/if}
                  </TableCell>
                </TableRow>
                {#if expanded === r.id}
                  <TableRow>
                    <TableCell colspan={7} class="bg-muted/40 text-[13px]">
                      <p class="num text-xs text-muted-foreground">{dateTimeIn(r.sent_at ?? r.created_at, tz)}{r.note ? ` · ${r.note}` : ""}</p>
                      <ul class="mt-1 grid gap-1">
                        {#each r.lines ?? [] as l (l.id)}
                          <li class="num">{l.name} · {formatQty(l.qty)} × {formatIDR(l.unit_cost)} = {formatIDR(l.line_total)}</li>
                        {/each}
                      </ul>
                    </TableCell>
                  </TableRow>
                {/if}
              {/each}
            </TableBody>
          </Table>
        </div>
        {#if more}<Button variant="outline" class="justify-self-center" disabled={loading} onclick={() => load(true)}>{t.more}</Button>{/if}
      {/if}

      <section class="grid gap-2" aria-labelledby="credits-title">
        <h2 id="credits-title" class="text-[15px] font-semibold">{t.credits.title}</h2>
        {#if credits.length === 0}
          <p class="text-[13.5px] text-muted-foreground">{t.credits.empty}</p>
        {:else}
          <div class="overflow-x-auto rounded-xl border border-border bg-card">
            <Table data-testid="credit-table">
              <TableHeader>
                <TableRow>
                  <TableHead>{t.credits.table.number}</TableHead>
                  <TableHead>{t.credits.table.supplier}</TableHead>
                  <TableHead class="text-end">{t.credits.table.amount}</TableHead>
                  <TableHead class="text-end">{t.credits.table.used}</TableHead>
                  <TableHead class="text-end">{t.credits.table.left}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {#each credits as c (c.id)}
                  <TableRow data-testid="credit-row">
                    <TableCell class="num text-[13px]">{c.number}</TableCell>
                    <TableCell class="text-[13px]">{c.supplier_name}</TableCell>
                    <TableCell numeric>{formatIDR(c.amount)}</TableCell>
                    <TableCell numeric>{formatIDR(c.used)}</TableCell>
                    <TableCell numeric>{formatIDR(c.balance)}</TableCell>
                  </TableRow>
                {/each}
              </TableBody>
            </Table>
          </div>
        {/if}
      </section>
    {/if}
  {/if}
</main>

<ReturnForm bind:open={formOpen} draft={editing} {suppliers} onsaved={() => refresh()} />
<ReturnSendDialog bind:open={sendOpen} ret={sending} {api} onsent={() => refresh()} />
