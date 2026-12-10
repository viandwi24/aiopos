<script lang="ts">
// QRIS payments (CORE-17, US-064): orphan payments (money the provider took that no sale uses) with "link to an
// order" and "refunded outside the app", and the list of QRIS intents made by the tablets. Reading needs
// report.view, settling settings.manage; the server checks both. The mock simulator buttons work only where the
// server runs PAYMENT_PROVIDER=mock (dev, staging) and answer 404 elsewhere.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { OrdersApi } from "#lib/orders/api.js";
import { type AdminIntent, type IntentStatus, type OrphanPayment, PaymentsApi } from "#lib/payments/api.js";
import {
  canSimulate,
  isOrderId,
  linkError,
  MAX_NOTE,
  problemTextOf,
  reasonText,
  refundError,
  statusText,
} from "#lib/payments/rules.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.payments;
const api = new PaymentsApi(makeApiClient(), () => session.businessId);
const ordersApi = new OrdersApi(makeApiClient(), () => session.businessId);
const intents = new CursorList<AdminIntent>(problemTextOf);
const STATUSES: IntentStatus[] = ["pending", "captured", "expired", "cancelled", "failed"];

let tab = $state<"orphans" | "intents">("orphans");
let resolved = $state(false);
let status = $state<IntentStatus | "">("");
let orphans = $state<OrphanPayment[]>([]);
let orphansLoaded = $state(false);
let orphansError = $state<string | null>(null);
let orderIds = $state<Record<string, string>>({});
let notes = $state<Record<string, string>>({});
let busy = $state<Record<string, boolean>>({});
let rowError = $state<Record<string, string>>({});

const tz = $derived(businessStore.timezone);

$effect(() => {
  if (!businessStore.ready || !session.businessId) return;
  const current = { tab, resolved, status };
  untrack(() => load(current));
});

function load(current: { tab: string; resolved: boolean; status: IntentStatus | "" }) {
  rowError = {};
  if (current.tab === "orphans") void loadOrphans(current.resolved);
  else void intents.refresh((cursor) => api.intents(current.status, cursor));
}

async function loadOrphans(res: boolean) {
  orphansLoaded = false;
  orphansError = null;
  const r = await api.orphans(res);
  orphansLoaded = true;
  if (!r.ok) {
    orphans = [];
    orphansError = problemTextOf(r.problem);
    return;
  }
  orphans = r.data.items;
}

async function settle(id: string, run: () => ReturnType<PaymentsApi["link"]>) {
  busy = { ...busy, [id]: true };
  rowError = { ...rowError, [id]: "" };
  const r = await run();
  busy = { ...busy, [id]: false };
  if (!r.ok) {
    rowError = { ...rowError, [id]: problemTextOf(r.problem) };
    return;
  }
  orphans = orphans.filter((o) => o.intent.id !== id);
}

function link(o: OrphanPayment) {
  const id = o.intent.id;
  const order = (orderIds[id] ?? "").trim();
  const note = notes[id] ?? "";
  const bad = linkError(order, note);
  if (bad) {
    rowError = { ...rowError, [id]: bad };
    return;
  }
  void linkResolved(id, order, note);
}

async function linkResolved(id: string, ref: string, note: string) {
  busy = { ...busy, [id]: true };
  const orderId = await resolveOrder(ref);
  busy = { ...busy, [id]: false };
  if (orderId === null) {
    rowError = { ...rowError, [id]: m.orphans.orderNotFound };
    return;
  }
  void settle(id, () => api.link(id, orderId, note));
}

/** An order id is used as typed; a receipt number is looked up (exact match, the last year). Null when none matches. */
async function resolveOrder(ref: string): Promise<string | null> {
  if (isOrderId(ref)) return ref;
  const number = ref.replace(/^#/, "");
  const from = new Date(Date.now() - 365 * 86_400_000).toISOString().slice(0, 10);
  const found = await ordersApi.list({ number, from }, null);
  if (!found.ok) return null;
  return found.data.items.find((x) => x.number.toLowerCase() === number.toLowerCase())?.id ?? null;
}

function refund(o: OrphanPayment) {
  const id = o.intent.id;
  const note = notes[id] ?? "";
  const bad = refundError(note);
  if (bad) {
    rowError = { ...rowError, [id]: bad };
    return;
  }
  void settle(id, () => api.refundedOutside(id, note));
}

async function simulate(it: AdminIntent, outcome: "paid" | "failed") {
  busy = { ...busy, [it.id]: true };
  const r = await api.simulate(it.id, outcome);
  busy = { ...busy, [it.id]: false };
  if (!r.ok) {
    rowError = { ...rowError, [it.id]: problemTextOf(r.problem) };
    return;
  }
  intents.items = intents.items.map((x) => (x.id === it.id ? r.data : x));
}

function amountLine(it: AdminIntent): string {
  const asked = fill(m.orphans.requested, { amount: formatIDR(it.amount) });
  return it.captured_amount == null
    ? asked
    : `${asked} · ${fill(m.orphans.received, { amount: formatIDR(it.captured_amount) })}`;
}

const selectClass =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  <section aria-label={m.title} class="flex flex-wrap items-end gap-3 rounded-xl border border-border bg-card p-3">
    <div class="flex gap-2" role="tablist">
      <Button size="sm" role="tab" aria-selected={tab === "orphans"} variant={tab === "orphans" ? "default" : "outline"}
        onclick={() => (tab = "orphans")} data-testid="tab-orphans">{m.tabs.orphans}</Button>
      <Button size="sm" role="tab" aria-selected={tab === "intents"} variant={tab === "intents" ? "default" : "outline"}
        onclick={() => (tab = "intents")} data-testid="tab-intents">{m.tabs.intents}</Button>
    </div>
    {#if tab === "orphans"}
      <select class={selectClass} bind:value={resolved} aria-label={m.tabs.orphans}>
        <option value={false}>{m.orphans.open}</option>
        <option value={true}>{m.orphans.resolved}</option>
      </select>
    {:else}
      <label class="grid gap-1 text-[13px] font-medium">
        {m.intents.status}
        <select class={selectClass} bind:value={status}>
          <option value="">{m.intents.all}</option>
          {#each STATUSES as s (s)}<option value={s}>{statusText(s)}</option>{/each}
        </select>
      </label>
    {/if}
  </section>

  {#if tab === "orphans"}
    {#if orphansError}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {orphansError}
          <Button size="sm" variant="outline" onclick={() => loadOrphans(resolved)}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {:else if !orphansLoaded}
      <div class="grid gap-2" role="status" aria-label={m.loading}>
        {#each [0, 1, 2] as n (n)}<Skeleton class="h-16 w-full" />{/each}
      </div>
    {:else if orphans.length === 0}
      <EmptyState icon={CheckCircleIcon} title={resolved ? m.orphans.emptyResolved : m.orphans.empty} />
    {:else}
      <ul class="grid gap-2" aria-label={m.tabs.orphans}>
        {#each orphans as o (o.intent.id)}
          {@const id = o.intent.id}
          <li class="grid gap-2 rounded-xl border border-border bg-card p-3" data-testid="orphan-row">
            <div class="flex flex-wrap items-center gap-2">
              <span class="num text-[14px] font-medium">{formatIDR(o.intent.captured_amount ?? o.intent.amount)}</span>
              <Badge variant="warning" shape="pill">{reasonText(o.reason)}</Badge>
            </div>
            <p class="num text-xs text-muted-foreground">
              {amountLine(o.intent)} · {dateTimeIn(o.intent.captured_at ?? o.intent.created_at, tz)}
              {#if o.intent.provider_ref} · <span class="font-mono">{o.intent.provider_ref}</span>{/if}
            </p>
            {#if o.resolution}
              <p class="text-[13px]">
                {o.resolution.action === "linked"
                  ? fill(m.orphans.linked, { order: o.resolution.order_id ?? "" })
                  : m.orphans.refundedDone}
                · {fill(m.orphans.resolvedAt, { when: dateTimeIn(o.resolution.resolved_at, tz) })}
              </p>
              {#if o.resolution.note}<p class="text-[13px] text-foreground-2">{o.resolution.note}</p>{/if}
            {:else}
              <div class="grid gap-2 border-t border-border pt-2 sm:grid-cols-2">
                <label class="grid gap-1 text-[13px] font-medium">
                  {m.orphans.orderId}
                  <Input
                    class="font-mono"
                    value={orderIds[id] ?? ""}
                    oninput={(e) => (orderIds = { ...orderIds, [id]: (e.currentTarget as HTMLInputElement).value })}
                  />
                  <span class="text-xs font-normal text-muted-foreground">
                    {m.orphans.orderHint} <a class="text-brand-text hover:underline" href="/admin/transaksi">{m.orphans.toOrders}</a>
                  </span>
                </label>
                <label class="grid gap-1 text-[13px] font-medium">
                  {m.orphans.note}
                  <Input
                    maxlength={MAX_NOTE}
                    placeholder={m.orphans.notePlaceholder}
                    value={notes[id] ?? ""}
                    oninput={(e) => (notes = { ...notes, [id]: (e.currentTarget as HTMLInputElement).value })}
                  />
                </label>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <Button size="sm" disabled={busy[id]} onclick={() => link(o)} data-testid="orphan-link">
                  {busy[id] ? m.orphans.linking : m.orphans.link}
                </Button>
                <Button size="sm" variant="outline" disabled={busy[id]} onclick={() => refund(o)} data-testid="orphan-refund">
                  {busy[id] ? m.orphans.refunding : m.orphans.refunded}
                </Button>
                {#if rowError[id]}<p class="text-[13px] text-destructive-text" role="alert">{rowError[id]}</p>{/if}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  {:else}
    {#if intents.error && !intents.loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {intents.error}
          <Button size="sm" variant="outline" onclick={() => load({ tab, resolved, status })}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
    {#if !intents.loaded || (intents.loading && intents.items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={m.loading}>
        {#each [0, 1, 2] as n (n)}<Skeleton class="h-12 w-full" />{/each}
      </div>
    {:else if intents.items.length === 0 && !intents.error}
      <EmptyState icon={CheckCircleIcon} title={m.intents.empty} />
    {:else}
      <ul class="grid gap-2" aria-label={m.tabs.intents}>
        {#each intents.items as it (it.id)}
          <li class="grid gap-1 rounded-xl border border-border bg-card p-3" data-testid="intent-row">
            <div class="flex flex-wrap items-center gap-2">
              <span class="num text-[14px] font-medium">{formatIDR(it.amount)}</span>
              <Badge variant={it.status === "captured" ? "success" : it.status === "pending" ? "info" : "warning"} shape="pill">
                {statusText(it.status)}
              </Badge>
              {#if it.late_capture}<Badge variant="warning" shape="pill">{m.intents.late}</Badge>{/if}
              {#if it.payment_id}<Badge variant="success" shape="pill">{m.intents.used}</Badge>{/if}
            </div>
            <p class="num text-xs text-muted-foreground">
              {fill(m.intents.created, { when: dateTimeIn(it.created_at, tz) })} · {amountLine(it)} · {it.provider_code}
            </p>
            {#if canSimulate(it)}
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-xs text-muted-foreground">{m.intents.simulate}</span>
                <Button size="sm" variant="outline" disabled={busy[it.id]} onclick={() => simulate(it, "paid")}>{m.intents.simulatePaid}</Button>
                {#if it.status === "pending"}
                  <Button size="sm" variant="ghost" disabled={busy[it.id]} onclick={() => simulate(it, "failed")}>{m.intents.simulateFailed}</Button>
                {/if}
                {#if rowError[it.id]}<p class="text-[13px] text-destructive-text" role="alert">{rowError[it.id]}</p>{/if}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if intents.next}
        <Button variant="outline" class="justify-self-center" disabled={intents.loading} onclick={() => intents.more()}>{messages.common.loadMore}</Button>
      {/if}
    {/if}
  {/if}
</main>
