<script lang="ts">
// Jurnal: every entry, newest first, filtered by day, source and account; manual entry, reverse, backfill.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import BooksIcon from "phosphor-svelte/lib/Books";
import { onMount } from "svelte";
import { messages } from "#lib";
import {
  type Account,
  AccountingApi,
  accountingProblemText,
  type Entry,
  monthStart,
  rangeOk,
  type SourceType,
  todayIn,
} from "#lib/accounting/api.js";
import ExportButtons from "#lib/accounting/export-buttons.svelte";
import ManualSheet from "#lib/accounting/manual-sheet.svelte";
import RangeBar from "#lib/accounting/range-bar.svelte";
import SectionNav from "#lib/accounting/section-nav.svelte";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateIn } from "#lib/time.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.accounting;
const j = m.journal;
const PAGE = 50;
const api = new AccountingApi(makeApiClient(), () => session.businessId);

const tz = $derived(businessStore.timezone);
const today = todayIn(businessStore.timezone);
let from = $state(monthStart(today));
let to = $state(today);
let source = $state("");
let account = $state("");
let accounts = $state<Account[]>([]);
let items = $state<Entry[]>([]);
let total = $state(0);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let sheet = $state(false);
let reversing = $state<Entry | null>(null);
let reverseOpen = $state(false);
let reverseBusy = $state(false);
let reverseError = $state<string | null>(null);
let since = $state<{ at: string; caught: boolean } | null>(null);
let backfilling = $state(false);
let run = 0;

const canManage = $derived(session.can("accounting.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const valid = $derived(rangeOk(from, to));

onMount(() => {
  void api.accounts(true).then((r) => {
    if (r.ok) accounts = r.data.items;
  });
  void api.settings().then((r) => {
    if (r.ok) since = { at: r.data.start_at, caught: r.data.backfilled_at != null };
  });
});

$effect(() => {
  void [from, to, source, account];
  void load(false);
});

async function load(append: boolean) {
  if (!valid) return;
  const mine = ++run;
  loading = true;
  const result = await api.journal({
    from,
    to,
    ...(source ? { source_type: source as SourceType } : {}),
    ...(account ? { account_id: account } : {}),
    offset: append ? items.length : 0,
    limit: PAGE,
  });
  if (mine !== run) return;
  loading = false;
  if (!result.ok) {
    problem = result.problem;
    return;
  }
  problem = null;
  items = append ? [...items, ...result.data.items] : result.data.items;
  total = result.data.total;
}

async function backfill() {
  if (backfilling) return;
  backfilling = true;
  const r = await api.backfill(uuidv7());
  backfilling = false;
  if (!r.ok) {
    toast.error(accountingProblemText(r.problem));
    return;
  }
  const c = String(r.data.posted);
  toast.success(
    r.data.posted === 0
      ? j.backfillNothing
      : fill(r.data.more ? j.backfillMore : j.backfillDone, { count: c }),
  );
  void load(false);
  void api.settings().then((s) => {
    if (s.ok) since = { at: s.data.start_at, caught: s.data.backfilled_at != null };
  });
}

async function confirmReverse() {
  if (!reversing || reverseBusy) return;
  reverseBusy = true;
  reverseError = null;
  const r = await api.reverse(reversing.id, uuidv7());
  reverseBusy = false;
  if (!r.ok) {
    reverseError = accountingProblemText(r.problem);
    return;
  }
  reverseOpen = false;
  toast.success(j.reversed);
  void load(false);
}
</script>

<svelte:head><title>{m.tabs.journal} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canManage && !notActive}
        <Button variant="outline" disabled={backfilling} onclick={() => void backfill()} data-testid="accounting-backfill">{j.backfill}</Button>
        <Button onclick={() => (sheet = true)} data-testid="accounting-manual">{j.manual}</Button>
      {/if}
    {/snippet}
  </PageHeader>
  <SectionNav current="journal" />

  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{accountingProblemText(problem)}</AlertDescription></Alert>
  {:else}
    {#if since}<p class="text-[13px] text-muted-foreground">{fill(since.caught ? j.sinceCaught : j.since, { date: dateIn(since.at, tz) })}</p>{/if}
    {#if !canManage}<p class="text-[13px] text-muted-foreground">{m.readOnly}</p>{/if}
    <div class="flex flex-wrap items-end justify-between gap-3">
      <div class="flex flex-wrap items-end gap-3">
        <RangeBar bind:from bind:to invalid={!valid} />
        <Select label={j.source} bind:value={source} data-testid="journal-source">
          <option value="">{j.allSources}</option>
          {#each Object.entries(m.sources) as [key, label] (key)}<option value={key}>{label}</option>{/each}
        </Select>
        <Select label={j.account} bind:value={account} data-testid="journal-account">
          <option value="">{j.allAccounts}</option>
          {#each accounts as a (a.id)}<option value={a.id}>{a.code} {a.name}</option>{/each}
        </Select>
      </div>
      <ExportButtons {api} report="journal" query={{ from, to }} disabled={!valid} />
    </div>

    {#if loading && items.length === 0}
      <div class="grid gap-2" aria-label={j.loading}><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
    {:else if items.length === 0}
      <EmptyState icon={BooksIcon} title={j.empty} description={j.emptyLead} testid="journal-empty" />
    {:else}
      <Table data-testid="journal-table">
        <TableHeader>
          <TableRow>
            <TableHead>{j.table.date}</TableHead>
            <TableHead>{j.table.memo}</TableHead>
            <TableHead>{j.table.account}</TableHead>
            <TableHead class="text-right">{j.table.debit}</TableHead>
            <TableHead class="text-right">{j.table.credit}</TableHead>
            {#if canManage}<TableHead>{j.table.actions}</TableHead>{/if}
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each items as e (e.id)}
            {#each e.lines as l, i (l.line_no)}
              <TableRow class={i === 0 ? "border-t-2" : ""}>
                <TableCell class="whitespace-nowrap align-top">{i === 0 ? dateIn(e.occurred_at, tz) : ""}</TableCell>
                <TableCell class="align-top">
                  {#if i === 0}
                    <span class="font-medium">{e.memo || m.sources[e.source_type]}</span>
                    <Badge variant={e.kind === "reversal" ? "secondary" : "outline"}>{e.kind === "reversal" ? j.reversal : m.sources[e.source_type]}</Badge>
                  {/if}
                </TableCell>
                <TableCell><span class="font-mono text-muted-foreground">{l.account_code}</span> {l.account_name}</TableCell>
                <TableCell class="text-right font-mono">{l.debit ? formatIDR(l.debit) : ""}</TableCell>
                <TableCell class="text-right font-mono">{l.credit ? formatIDR(l.credit) : ""}</TableCell>
                {#if canManage}
                  <TableCell>
                    {#if i === 0 && e.kind === "post"}
                      <Button variant="ghost" size="sm" onclick={() => { reversing = e; reverseError = null; reverseOpen = true; }} data-testid="journal-reverse">{j.reverse}</Button>
                    {/if}
                  </TableCell>
                {/if}
              </TableRow>
            {/each}
          {/each}
        </TableBody>
      </Table>
      {#if items.length < total}
        <div><Button variant="outline" disabled={loading} onclick={() => void load(true)}>{j.more}</Button></div>
      {/if}
    {/if}
  {/if}
</main>

<ManualSheet bind:open={sheet} {accounts} {today} {api} onsaved={() => void load(false)} />
<ConfirmDialog
  bind:open={reverseOpen}
  title={j.reverseTitle}
  description={j.reverseBody}
  confirmLabel={j.reverse}
  busy={reverseBusy}
  error={reverseError}
  onconfirm={() => void confirmReverse()}
/>
