<script lang="ts">
// Integrasi: connect an external accounting service, map the accounts, push the journal, see what failed and retry it.
// The provider here is a sandbox ("Mode uji (tiruan)"): testers switch it between accepting and refusing pushes.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import PlugsIcon from "phosphor-svelte/lib/PlugsConnected";
import { messages } from "#lib";
import {
  AccountingApi,
  accountingProblemText,
  type SyncMapping,
  type SyncPush,
  type SyncPushStatus,
  type SyncStatus,
} from "#lib/accounting/api.js";
import SectionNav from "#lib/accounting/section-nav.svelte";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateIn } from "#lib/time.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.accounting;
const t = m.sync;
const api = new AccountingApi(makeApiClient(), () => session.businessId);
const tz = $derived(businessStore.timezone);

let status = $state<SyncStatus | null>(null);
let mappings = $state<SyncMapping[]>([]);
let codes = $state<Record<string, string>>({});
let pushes = $state<SyncPush[]>([]);
let filter = $state<"" | SyncPushStatus>("");
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let key = $state("");
let label = $state("");
let busy = $state(false);
let confirmOpen = $state(false);
let confirmError = $state<string | null>(null);

const canManage = $derived(session.can("accounting.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const connection = $derived(status?.connection ?? null);
const dirty = $derived(mappings.some((x) => (codes[x.account_id] ?? "") !== x.external_code));

async function load() {
  const s = await api.syncStatus();
  loading = false;
  if (!s.ok) {
    problem = s.problem;
    return;
  }
  problem = null;
  status = s.data;
  if (!s.data.available) return;
  const [mp, ps] = await Promise.all([api.syncMappings(), api.syncPushes(filter || undefined)]);
  if (mp.ok) setMappings(mp.data.items);
  if (ps.ok) pushes = ps.data.items;
}

function setMappings(items: SyncMapping[]) {
  mappings = items;
  codes = Object.fromEntries(items.map((x) => [x.account_id, x.external_code]));
}

$effect(() => {
  void filter;
  void load();
});

async function act<T>(
  run: () => Promise<{ ok: true; data: T } | { ok: false; problem: ApiProblem }>,
  done: (d: T) => string | null,
) {
  if (busy) return;
  busy = true;
  const r = await run();
  busy = false;
  if (!r.ok) {
    toast.error(accountingProblemText(r.problem));
    return;
  }
  const msg = done(r.data);
  if (msg) toast.success(msg);
  await load();
}

const connect = (e: SubmitEvent) => {
  e.preventDefault();
  if (!key.trim()) return;
  void act(
    () => api.syncConnect({ key: key.trim(), label: label.trim() }),
    (c) => {
      key = "";
      return c.last_test_ok === false ? (c.last_test_error ?? t.testFailed) : t.saved;
    },
  );
};
const test = () =>
  void act(
    () => api.syncTest(),
    (c) => (c.last_test_ok ? t.testedOk : (c.last_test_error ?? t.testFailed)),
  );
const pushNow = () => void act(() => api.syncPush(), runText);
const retryAll = () => void act(() => api.syncRetryAll(), runText);
const retryOne = (id: string) => void act(() => api.syncRetry(id), runText);
const simulate = (mode: "ok" | "fail") =>
  void act(
    () => api.syncSimulate(mode),
    () => t.simulateSet,
  );
const saveMappings = () =>
  void act(
    () =>
      api.syncSetMappings(
        mappings
          .filter((x) => (codes[x.account_id] ?? "") !== x.external_code)
          .map((x) => ({ account_id: x.account_id, external_code: (codes[x.account_id] ?? "").trim() })),
      ),
    () => t.mappingSaved,
  );

function runText(r: { sent: number; failed: number }) {
  return r.sent + r.failed === 0
    ? t.pushedNothing
    : fill(t.pushed, { sent: String(r.sent), failed: String(r.failed) });
}

async function disconnect() {
  if (busy) return;
  busy = true;
  confirmError = null;
  const r = await api.syncDisconnect();
  busy = false;
  if (!r.ok) {
    confirmError = accountingProblemText(r.problem);
    return;
  }
  confirmOpen = false;
  toast.success(t.disconnected);
  await load();
}
</script>

<svelte:head><title>{m.tabs.integration} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={t.title} lead={t.lead} />
  <SectionNav current="integration" />

  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{accountingProblemText(problem)}</AlertDescription></Alert>
  {:else if loading || !status}
    <div class="grid gap-2" aria-label={t.loading}><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if !status.available}
    <EmptyState icon={PlugsIcon} title={t.unavailable} testid="sync-unavailable" />
  {:else}
    {#if status.mock}
      <Alert data-testid="sync-test-mode">
        <AlertDescription><Badge variant="secondary">{t.testMode}</Badge> {t.testModeLead}</AlertDescription>
      </Alert>
    {/if}
    {#if !canManage}<p class="text-[13px] text-muted-foreground">{t.readOnly}</p>{/if}

    <section class="grid gap-3 rounded-lg border border-border p-4" aria-label={t.connection}>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-[15px] font-semibold">{t.connection}</h2>
        {#if connection}
          <Badge variant={connection.last_test_ok === false ? "destructive" : "success"} data-testid="sync-connection-state">
            {connection.last_test_ok === false ? t.testFailed : t.connected}
          </Badge>
        {:else}
          <Badge variant="secondary" data-testid="sync-connection-state">{t.notConnected}</Badge>
        {/if}
      </div>
      {#if connection}
        <p class="text-[13px] text-muted-foreground">
          {connection.label || "-"} · {fill(t.keyHint, { hint: connection.key_hint })} · {fill(t.pushFrom, { date: dateIn(connection.push_from, tz) })}
        </p>
        {#if connection.last_test_ok === false && connection.last_test_error}
          <Alert variant="destructive" role="alert"><AlertDescription>{connection.last_test_error}</AlertDescription></Alert>
        {/if}
      {/if}
      {#if canManage}
        <form class="grid max-w-md gap-3" onsubmit={connect} novalidate data-testid="sync-connect-form">
          <Field label={t.label} placeholder={t.labelPlaceholder} maxlength={80} autocomplete="off" bind:value={label} data-testid="sync-label" />
          <Field label={t.key} placeholder={t.keyPlaceholder} hint={t.keyNote} type="password" maxlength={200} autocomplete="off" bind:value={key} data-testid="sync-key" />
          <div class="flex flex-wrap gap-2">
            <Button type="submit" disabled={busy || !key.trim()} data-testid="sync-connect">{connection ? t.replace : t.connect}</Button>
            {#if connection}
              <Button type="button" variant="outline" disabled={busy} onclick={test} data-testid="sync-test">{t.test}</Button>
              <Button type="button" variant="ghost" disabled={busy} onclick={() => { confirmError = null; confirmOpen = true; }} data-testid="sync-disconnect">{t.disconnect}</Button>
            {/if}
          </div>
        </form>
      {/if}
    </section>

    {#if connection}
      {#if status.mock && canManage}
        <section class="grid gap-2 rounded-lg border border-dashed border-border p-4" aria-label={t.simulate}>
          <h2 class="text-[15px] font-semibold">{t.simulate}</h2>
          <p class="text-[13px] text-muted-foreground" data-testid="sync-mock-mode">{fill(t.simulateNow, { mode: t.modes[connection.mock_mode] })}</p>
          <div class="flex flex-wrap gap-2">
            <Button variant={connection.mock_mode === "fail" ? "default" : "outline"} disabled={busy} onclick={() => simulate("fail")} data-testid="sync-simulate-fail">{t.simulateFail}</Button>
            <Button variant={connection.mock_mode === "ok" ? "default" : "outline"} disabled={busy} onclick={() => simulate("ok")} data-testid="sync-simulate-ok">{t.simulateOk}</Button>
          </div>
        </section>
      {/if}

      <section class="grid gap-3" aria-label={t.mapping}>
        <div>
          <h2 class="text-[15px] font-semibold">{t.mapping}</h2>
          <p class="text-[13px] text-muted-foreground">{t.mappingLead}</p>
          <p class="text-[13px] {status.unmapped_accounts > 0 ? 'text-destructive' : 'text-muted-foreground'}" data-testid="sync-unmapped">
            {status.unmapped_accounts > 0 ? fill(t.unmapped, { count: String(status.unmapped_accounts) }) : t.allMapped}
          </p>
        </div>
        <Table data-testid="sync-mapping-table">
          <TableHeader>
            <TableRow><TableHead>{t.accountCol}</TableHead><TableHead>{t.externalCol}</TableHead></TableRow>
          </TableHeader>
          <TableBody>
            {#each mappings as x (x.account_id)}
              <TableRow>
                <TableCell><span class="font-mono text-muted-foreground">{x.code}</span> {x.name}</TableCell>
                <TableCell>
                  {#if canManage}
                    <input
                      class="h-8 w-full max-w-56 rounded-md border border-input bg-background px-2 font-mono text-[13px]"
                      maxlength="60"
                      aria-label={`${t.externalCol} ${x.code}`}
                      bind:value={codes[x.account_id]}
                      data-testid={`sync-map-${x.code}`}
                    />
                  {:else}
                    <span class="font-mono">{x.external_code || "-"}</span>
                  {/if}
                </TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
        {#if canManage}
          <div><Button disabled={busy || !dirty} onclick={saveMappings} data-testid="sync-save-mapping">{t.saveMapping}</Button></div>
        {/if}
      </section>

      <section class="grid gap-3" aria-label={t.history}>
        <div class="flex flex-wrap items-end justify-between gap-3">
          <div class="flex flex-wrap items-center gap-2" data-testid="sync-counts">
            <h2 class="text-[15px] font-semibold">{t.history}</h2>
            <Badge variant="secondary">{t.counts.pending} {status.pending}</Badge>
            {#if status.sending > 0}<Badge variant="secondary">{t.counts.sending} {status.sending}</Badge>{/if}
            <Badge variant="success">{t.counts.sent} {status.sent}</Badge>
            <Badge variant={status.failed > 0 ? "destructive" : "secondary"}>{t.counts.failed} {status.failed}</Badge>
          </div>
          <div class="flex flex-wrap items-end gap-2">
            <Select label={t.table.status} bind:value={filter} data-testid="sync-filter">
              <option value="">{t.allStatuses}</option>
              {#each Object.entries(t.statuses) as [k, v] (k)}<option value={k}>{v}</option>{/each}
            </Select>
            {#if canManage}
              <Button variant="outline" disabled={busy} onclick={pushNow} data-testid="sync-push">{t.pushNow}</Button>
              {#if status.failed > 0}
                <Button variant="outline" disabled={busy} onclick={retryAll} data-testid="sync-retry-all">{t.retryAll}</Button>
              {/if}
            {/if}
          </div>
        </div>
        {#if pushes.length === 0}
          <EmptyState icon={PlugsIcon} title={t.historyEmpty} description={t.historyEmptyLead} testid="sync-empty" />
        {:else}
          <Table data-testid="sync-pushes-table">
            <TableHeader>
              <TableRow>
                <TableHead>{t.table.date}</TableHead>
                <TableHead>{t.table.memo}</TableHead>
                <TableHead class="text-right">{t.table.total}</TableHead>
                <TableHead>{t.table.status}</TableHead>
                <TableHead>{t.table.ref}</TableHead>
                <TableHead>{t.table.error}</TableHead>
                {#if canManage}<TableHead>{t.table.actions}</TableHead>{/if}
              </TableRow>
            </TableHeader>
            <TableBody>
              {#each pushes as p (p.id)}
                <TableRow data-testid={`sync-push-${p.status}`}>
                  <TableCell class="whitespace-nowrap">{dateIn(p.date, tz)}</TableCell>
                  <TableCell>{p.memo || m.sources[p.source_type]}</TableCell>
                  <TableCell class="text-right font-mono">{formatIDR(p.total)}</TableCell>
                  <TableCell>
                    <Badge variant={p.status === "sent" ? "success" : p.status === "failed" ? "destructive" : "secondary"}>{t.statuses[p.status]}</Badge>
                    <span class="text-[12px] text-muted-foreground">{fill(t.attempts, { count: String(p.attempts) })}</span>
                  </TableCell>
                  <TableCell class="font-mono text-[12.5px]">{p.external_ref ?? ""}</TableCell>
                  <TableCell class="text-[13px]">{p.last_error ?? ""}</TableCell>
                  {#if canManage}
                    <TableCell>
                      {#if p.status === "failed"}
                        <Button variant="ghost" size="sm" disabled={busy} onclick={() => retryOne(p.id)} data-testid="sync-retry">{t.retry}</Button>
                      {/if}
                    </TableCell>
                  {/if}
                </TableRow>
              {/each}
            </TableBody>
          </Table>
        {/if}
      </section>
    {/if}
  {/if}
</main>

<ConfirmDialog
  bind:open={confirmOpen}
  title={t.disconnectTitle}
  description={t.disconnectBody}
  confirmLabel={t.disconnect}
  destructive
  {busy}
  error={confirmError}
  onconfirm={() => void disconnect()}
/>
