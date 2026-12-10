<script lang="ts">
// Buku besar: one account over a range with the running balance on its natural side.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import {
  type Account,
  AccountingApi,
  accountingProblemText,
  type Ledger,
  monthStart,
  rangeOk,
  todayIn,
} from "#lib/accounting/api.js";
import ExportButtons from "#lib/accounting/export-buttons.svelte";
import RangeBar from "#lib/accounting/range-bar.svelte";
import SectionNav from "#lib/accounting/section-nav.svelte";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import Amount from "#lib/reports/amount.svelte";
import { businessStore } from "#lib/shell/instance.js";
import { dateIn } from "#lib/time.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.accounting;
const t = m.ledger;
const PAGE = 100;
const api = new AccountingApi(makeApiClient(), () => session.businessId);

const tz = $derived(businessStore.timezone);
const today = todayIn(businessStore.timezone);
let from = $state(monthStart(today));
let to = $state(today);
let account = $state("");
let accounts = $state<Account[]>([]);
let ledger = $state<Ledger | null>(null);
let problem = $state<ApiProblem | null>(null);
let loading = $state(false);
let run = 0;

const valid = $derived(rangeOk(from, to));
const notActive = $derived(problem?.code === "module_not_active");

onMount(() => {
  void api.accounts(true).then((r) => {
    if (r.ok) accounts = r.data.items;
    else problem = r.problem;
  });
});

$effect(() => {
  void [from, to, account];
  void load(false);
});

async function load(append: boolean) {
  if (!valid || !account) {
    ledger = null;
    return;
  }
  const mine = ++run;
  loading = true;
  const offset = append && ledger ? ledger.lines.length : 0;
  const r = await api.ledger({ account_id: account, from, to, offset, limit: PAGE });
  if (mine !== run) return;
  loading = false;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  ledger = append && ledger ? { ...r.data, lines: [...ledger.lines, ...r.data.lines] } : r.data;
}
</script>

<svelte:head><title>{m.tabs.ledger} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <SectionNav current="ledger" />
  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{accountingProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <div class="flex flex-wrap items-end justify-between gap-3">
      <div class="flex flex-wrap items-end gap-3">
        <Select label={messages.accounting.journal.account} bind:value={account} data-testid="ledger-account">
          <option value="">{t.pick}</option>
          {#each accounts as a (a.id)}<option value={a.id}>{a.code} {a.name}</option>{/each}
        </Select>
        <RangeBar bind:from bind:to invalid={!valid} />
      </div>
      <ExportButtons {api} report="ledger" query={{ from, to, account_id: account }} disabled={!valid || !account} />
    </div>
    {#if !account}
      <p class="text-[13.5px] text-muted-foreground">{t.pick}</p>
    {:else if ledger}
      <div class="flex flex-wrap gap-6 text-[13.5px]" data-testid="ledger-totals">
        <span>{t.opening}: <Amount value={ledger.opening} class="font-mono" /></span>
        <span>{m.amount.debit}: <Amount value={ledger.debit} class="font-mono" /></span>
        <span>{m.amount.credit}: <Amount value={ledger.credit} class="font-mono" /></span>
        <span class="font-semibold">{t.closing}: <Amount value={ledger.closing} class="font-mono" /></span>
      </div>
      {#if ledger.lines.length === 0}
        <p class="text-[13.5px] text-muted-foreground" data-testid="ledger-empty">{t.empty}</p>
      {:else}
        <Table data-testid="ledger-table">
          <TableHeader>
            <TableRow>
              <TableHead>{m.journal.table.date}</TableHead>
              <TableHead>{m.journal.table.memo}</TableHead>
              <TableHead class="text-right">{m.amount.debit}</TableHead>
              <TableHead class="text-right">{m.amount.credit}</TableHead>
              <TableHead class="text-right">{m.amount.balance}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each ledger.lines as l, i (`${l.entry_id}-${i}`)}
              <TableRow>
                <TableCell class="whitespace-nowrap">{dateIn(`${l.date}T12:00:00Z`, "UTC")}</TableCell>
                <TableCell>{l.memo || m.sources[l.source_type]}</TableCell>
                <TableCell class="text-right font-mono"><Amount value={l.debit || null} /></TableCell>
                <TableCell class="text-right font-mono"><Amount value={l.credit || null} /></TableCell>
                <TableCell class="text-right font-mono"><Amount value={l.balance} /></TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
        {#if ledger.lines.length < ledger.total}
          <div><Button variant="outline" disabled={loading} onclick={() => void load(true)}>{t.more}</Button></div>
        {/if}
      {/if}
    {/if}
  {/if}
</main>
