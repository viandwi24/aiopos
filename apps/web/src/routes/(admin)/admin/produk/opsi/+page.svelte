<script lang="ts">
// Option groups (CORE-09, A-05): list, create, change, archive and restore. Attaching a group to a product is
// done from the product list ("Opsi" on a row).
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import ListChecksIcon from "phosphor-svelte/lib/ListChecks";
import PlusIcon from "phosphor-svelte/lib/Plus";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { ModifiersApi } from "#lib/modifiers/api.js";
import { modifierProblemText } from "#lib/modifiers/errors.js";
import { type ModifierGroup, ruleLabel } from "#lib/modifiers/form.js";
import GroupSheet from "#lib/modifiers/group-sheet.svelte";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.modifiers;
const api = new ModifiersApi(makeApiClient(), () => session.businessId);

let groups = $state<ModifierGroup[] | null>(null);
let error = $state<string | null>(null);
let showArchived = $state(false);
let sheetOpen = $state(false);
let editing = $state<ModifierGroup | null>(null);
let archiving = $state<ModifierGroup | null>(null);
let archiveOpen = $state(false);
let archiveError = $state<string | null>(null);
let working = $state(false);

const shown = $derived((groups ?? []).filter((g) => showArchived || !g.archived));

async function load() {
  error = null;
  const result = await api.list(true);
  if (!result.ok) {
    error = modifierProblemText(result.problem);
    return;
  }
  groups = result.data.items;
}

onMount(() => {
  if (session.businessId !== null) void load();
});

function put(group: ModifierGroup) {
  const list = groups ?? [];
  groups = list.some((g) => g.id === group.id)
    ? list.map((g) => (g.id === group.id ? group : g))
    : [...list, group];
}

function create() {
  editing = null;
  sheetOpen = true;
}

function edit(group: ModifierGroup) {
  editing = group;
  sheetOpen = true;
}

function askArchive(group: ModifierGroup) {
  archiving = group;
  archiveError = null;
  archiveOpen = true;
}

async function setArchived(group: ModifierGroup, archived: boolean) {
  working = true;
  const result = await api.update(group.id, { archived });
  working = false;
  if (!result.ok) {
    if (archived) archiveError = modifierProblemText(result.problem);
    else toast.error(modifierProblemText(result.problem));
    return;
  }
  put(result.data);
  archiveOpen = false;
  toast.success(archived ? m.archived : m.restored);
}

function optionsText(group: ModifierGroup): string {
  const active = group.options.filter((o) => !o.archived).sort((a, b) => a.sort - b.sort);
  const head = active
    .slice(0, 4)
    .map((o) => (o.price_delta > 0 ? `${o.name} +${formatIDR(o.price_delta)}` : o.name))
    .join(", ");
  return active.length > 4 ? `${head} ${fill(m.table.more, { n: active.length - 4 })}` : head;
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/produk" class="inline-flex items-center gap-1.5 justify-self-start text-[13px] text-brand-text hover:underline">
    <ArrowLeftIcon class="size-3.5" aria-hidden="true" />{m.back}
  </a>
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      <Button onclick={create} data-testid="new-group"><PlusIcon aria-hidden="true" />{m.add}</Button>
    {/snippet}
  </PageHeader>

  <label class="flex items-center gap-2 justify-self-start text-sm"><input type="checkbox" bind:checked={showArchived} />{m.showArchived}</label>

  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={load}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if groups === null}
    <div class="grid gap-2" role="status" aria-label={m.loading}>
      {#each [0, 1, 2] as n (n)}<Skeleton class="h-12 w-full" />{/each}
    </div>
  {:else if shown.length === 0}
    <EmptyState icon={ListChecksIcon} title={m.empty}>
      {#snippet action()}<Button variant="outline" onclick={create}><PlusIcon aria-hidden="true" />{m.add}</Button>{/snippet}
    </EmptyState>
  {:else}
    <div class="overflow-x-auto rounded-xl border border-border bg-card">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{m.table.name}</TableHead>
            <TableHead>{m.table.rule}</TableHead>
            <TableHead>{m.table.options}</TableHead>
            <TableHead>{m.table.status}</TableHead>
            <TableHead class="text-end">{m.table.actions}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each shown as group (group.id)}
            <TableRow data-testid="group-row" class={group.archived ? "opacity-60" : ""}>
              <TableCell class="font-medium">{group.name}</TableCell>
              <TableCell>
                <Badge variant={group.min_select > 0 ? "brand" : "secondary"}>{ruleLabel(group.min_select, group.max_select)}</Badge>
              </TableCell>
              <TableCell class="max-w-[360px] truncate text-foreground-2" title={optionsText(group)}>{optionsText(group)}</TableCell>
              <TableCell>
                <Badge variant={group.archived ? "secondary" : "success"}>{group.archived ? m.table.archived : m.table.active}</Badge>
              </TableCell>
              <TableCell class="text-end">
                <Button size="sm" variant="ghost" onclick={() => edit(group)} aria-label={`${m.actions.edit} ${group.name}`}>{m.actions.edit}</Button>
                {#if group.archived}
                  <Button size="sm" variant="ghost" disabled={working} onclick={() => setArchived(group, false)} aria-label={`${m.actions.restore} ${group.name}`}>{m.actions.restore}</Button>
                {:else}
                  <Button size="sm" variant="ghost" onclick={() => askArchive(group)} aria-label={`${m.actions.archive} ${group.name}`}>{m.actions.archive}</Button>
                {/if}
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    </div>
  {/if}
</main>

<GroupSheet bind:open={sheetOpen} group={editing} {api} onsaved={put} />

<ConfirmDialog
  bind:open={archiveOpen}
  title={fill(m.archiveDialog.title, { name: archiving?.name ?? "" })}
  description={m.archiveDialog.body}
  confirmLabel={m.archiveDialog.confirm}
  destructive
  busy={working}
  error={archiveError}
  onconfirm={() => archiving && setArchived(archiving, true)}
/>
