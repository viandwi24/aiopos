<script lang="ts">
// Daftar akun: the chart. The owner adds accounts, renames them, archives the ones that are not built in.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { messages } from "#lib";
import { type Account, AccountingApi, type AccountType, accountingProblemText } from "#lib/accounting/api.js";
import ExportButtons from "#lib/accounting/export-buttons.svelte";
import SectionNav from "#lib/accounting/section-nav.svelte";
import { makeApiClient } from "#lib/api/client.js";
import { refusalKept } from "#lib/api/result.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { uuidv7 } from "#lib/ids.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.accounting;
const t = m.accounts;
const api = new AccountingApi(makeApiClient(), () => session.businessId);

let items = $state<Account[]>([]);
let showArchived = $state(false);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let open = $state(false);
let editing = $state<Account | null>(null);
let id = $state(uuidv7());
let code = $state("");
let name = $state("");
let type = $state<AccountType>("expense");
let formError = $state<string | null>(null);
let busy = $state(false);

const canManage = $derived(session.can("accounting.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const types = Object.keys(t.types) as AccountType[];

$effect(() => {
  void showArchived;
  void load();
});

async function load() {
  loading = true;
  const r = await api.accounts(showArchived);
  loading = false;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  items = r.data.items;
}

function openSheet(account: Account | null) {
  editing = account;
  id = uuidv7();
  code = account?.code ?? "";
  name = account?.name ?? "";
  type = account?.type ?? "expense";
  formError = null;
  open = true;
}

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  if (!code.trim() || !name.trim()) {
    formError = t.invalid;
    return;
  }
  busy = true;
  const r = editing
    ? await api.updateAccount(editing.id, { code: code.trim(), name: name.trim() })
    : await api.createAccount({ id, code: code.trim(), name: name.trim(), type });
  busy = false;
  if (!r.ok) {
    formError = accountingProblemText(r.problem);
    if (refusalKept(r.problem)) id = uuidv7();
    return;
  }
  toast.success(t.saved);
  open = false;
  void load();
}

async function archive(a: Account, archived: boolean) {
  const r = await api.updateAccount(a.id, { archived });
  if (!r.ok) {
    toast.error(accountingProblemText(r.problem));
    return;
  }
  void load();
}
</script>

<svelte:head><title>{t.type} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canManage && !notActive}<Button onclick={() => openSheet(null)} data-testid="account-add">{t.add}</Button>{/if}
    {/snippet}
  </PageHeader>
  <SectionNav current="accounts" />
  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{accountingProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <div class="flex flex-wrap items-center justify-between gap-3">
      <label class="flex items-center gap-2 text-[13px]"><input type="checkbox" bind:checked={showArchived} /> {t.includeArchived}</label>
      <ExportButtons {api} report="accounts" query={{}} />
    </div>
    {#if loading && items.length === 0}
      <div class="grid gap-2" aria-label={t.loading}><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
    {:else}
      <Table data-testid="accounts-table">
        <TableHeader>
          <TableRow>
            <TableHead>{t.code}</TableHead>
            <TableHead>{t.name}</TableHead>
            <TableHead>{t.type}</TableHead>
            <TableHead>{t.status}</TableHead>
            {#if canManage}<TableHead>{t.actions}</TableHead>{/if}
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each items as a (a.id)}
            <TableRow>
              <TableCell class="font-mono">{a.code}</TableCell>
              <TableCell class="font-medium">{a.name}</TableCell>
              <TableCell>{t.types[a.type]}</TableCell>
              <TableCell>
                {#if a.archived}<Badge variant="secondary">{t.archived}</Badge>
                {:else if a.system_key}<Badge variant="outline">{t.system}</Badge>
                {:else}<Badge variant="success">{t.active}</Badge>{/if}
              </TableCell>
              {#if canManage}
                <TableCell class="whitespace-nowrap">
                  <Button variant="ghost" size="sm" onclick={() => openSheet(a)}>{t.edit}</Button>
                  {#if !a.system_key}
                    <Button variant="ghost" size="sm" onclick={() => void archive(a, !a.archived)}>{a.archived ? t.unarchive : t.archive}</Button>
                  {/if}
                </TableCell>
              {/if}
            </TableRow>
          {/each}
        </TableBody>
      </Table>
      <p class="text-[12.5px] text-muted-foreground">{m.taxNote}</p>
    {/if}
  {/if}
</main>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{editing ? t.editTitle : t.addTitle}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={save} novalidate data-testid="account-form">
      {#if formError}<Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>{/if}
      <Field label={t.code} maxlength={20} autocomplete="off" class="[&_input]:font-mono" bind:value={code} data-testid="account-code" />
      <Field label={t.name} maxlength={80} autocomplete="off" bind:value={name} data-testid="account-name" />
      {#if !editing}
        <Select label={t.type} bind:value={type} data-testid="account-type">
          {#each types as k (k)}<option value={k}>{t.types[k]}</option>{/each}
        </Select>
      {/if}
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="account-submit">{busy ? messages.common.saving : t.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
