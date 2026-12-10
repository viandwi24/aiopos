<script lang="ts">
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import IdentificationBadgeIcon from "phosphor-svelte/lib/IdentificationBadge";
import PlusIcon from "phosphor-svelte/lib/Plus";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { Reauth } from "#lib/auth/reauth.svelte.js";
import ReauthDialog from "#lib/auth/reauth-dialog.svelte";
import { fill } from "#lib/catalog/text.js";
import { type Person, StaffApi } from "#lib/staff/api.js";
import { staffProblemText } from "#lib/staff/errors.js";
import PinDialog from "#lib/staff/pin-dialog.svelte";
import { discountText } from "#lib/staff/rules.js";
import { StaffStore } from "#lib/staff/staff.svelte.js";
import StaffSheet from "#lib/staff/staff-sheet.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.staff;
const client = makeApiClient();
const reauth = new Reauth(new AuthApi(client));
const store = new StaffStore(new StaffApi(client, () => session.businessId), () => reauth.ask());

let ready = $state(false);

let sheetOpen = $state(false);
let editing = $state<Person | null>(null);
let pinOpen = $state(false);
let pinFor = $state<Person | null>(null);
let offOpen = $state(false);
let offFor = $state<Person | null>(null);
let offError = $state<string | null>(null);
let working = $state(false);

onMount(() => {
  if (session.businessId !== null) {
    ready = true;
    void store.load();
  }
});

function outletsText(person: Person): string {
  if (person.all_outlets) return m.allOutlets;
  const names = store.outletNames(person);
  return names.length > 0 ? names.join(", ") : m.noOutlet;
}

function openAdd() {
  editing = null;
  sheetOpen = true;
}

function openEdit(person: Person) {
  editing = person;
  sheetOpen = true;
}

function openPin(person: Person) {
  pinFor = person;
  pinOpen = true;
}

function askDeactivate(person: Person) {
  offFor = person;
  offError = null;
  offOpen = true;
}

async function deactivate() {
  if (!offFor || working) return;
  working = true;
  offError = null;
  const result = await store.update(offFor.id, { status: "disabled" });
  working = false;
  if (!result.ok) {
    offError = staffProblemText(result.problem);
    return;
  }
  offOpen = false;
  toast.success(m.deactivateDialog.done);
  await store.refresh();
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      <Button onclick={openAdd} disabled={!ready}><PlusIcon aria-hidden="true" />{m.add}</Button>
    {/snippet}
  </PageHeader>

  {#if !ready}
    <Alert><AlertDescription>{messages.catalog.session.noBusiness}</AlertDescription></Alert>
  {:else}
    {#if store.error}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex items-center justify-between gap-3">
          {store.error}
          <Button size="sm" variant="outline" onclick={() => store.load()}>{m.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if !store.loaded && store.loading}
      <div class="grid gap-2" role="status" aria-label={m.loading}>
        {#each [0, 1, 2] as n (n)}<Skeleton class="h-12 w-full" />{/each}
      </div>
    {:else if store.loaded && store.people.length === 0}
      <EmptyState icon={IdentificationBadgeIcon} title={m.empty}>
        {#snippet action()}<Button variant="outline" onclick={openAdd}><PlusIcon aria-hidden="true" />{m.add}</Button>{/snippet}
      </EmptyState>
    {:else if store.people.length > 0}
      <div class="overflow-x-auto rounded-xl border border-border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{m.table.name}</TableHead>
              <TableHead>{m.table.role}</TableHead>
              <TableHead class="hidden xl:table-cell">{m.table.outlets}</TableHead>
              <TableHead>{m.table.pin}</TableHead>
              <TableHead class="text-end">{m.table.discount}</TableHead>
              <TableHead>{m.table.status}</TableHead>
              <TableHead class="text-end">{m.table.actions}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each store.people as person (person.id)}
              <TableRow data-testid="staff-row" class={person.status === "disabled" ? "opacity-60" : ""}>
                <TableCell class="font-medium">{person.display_name}</TableCell>
                <TableCell>{m.roles[person.role]}</TableCell>
                <TableCell class="hidden xl:table-cell">{outletsText(person)}</TableCell>
                <TableCell class={person.has_pin ? "" : "text-muted-foreground"}>{person.has_pin ? m.table.pinSet : m.table.pinMissing}</TableCell>
                <TableCell numeric>{person.discount_limit_bp === null ? "–" : `${discountText(person.discount_limit_bp)}%`}</TableCell>
                <TableCell>
                  <Badge variant={person.status === "disabled" ? "secondary" : "success"}>{person.status === "disabled" ? m.table.disabled : m.table.active}</Badge>
                </TableCell>
                <TableCell class="text-end">
                  <div class="flex flex-nowrap justify-end gap-0.5 whitespace-nowrap">
                    <Button size="sm" variant="ghost" onclick={() => openEdit(person)} aria-label={`${m.table.edit} ${person.display_name}`}>{m.table.edit}</Button>
                    {#if person.status === "active"}
                      <Button size="sm" variant="ghost" onclick={() => openPin(person)} aria-label={`${m.table.setPin} ${person.display_name}`}>{m.table.setPin}</Button>
                      <Button size="sm" variant="ghost" onclick={() => askDeactivate(person)} aria-label={`${m.table.deactivate} ${person.display_name}`}>{m.table.deactivate}</Button>
                    {:else}
                      <Button size="sm" variant="ghost" onclick={() => openPin(person)} aria-label={`${m.table.activate} ${person.display_name}`}>{m.table.activate}</Button>
                    {/if}
                  </div>
                </TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
    {/if}
  {/if}
</main>

<StaffSheet bind:open={sheetOpen} person={editing} {store} onsaved={() => store.refresh()} />
<PinDialog bind:open={pinOpen} person={pinFor} {store} onsaved={() => store.refresh()} />
<Dialog bind:open={offOpen}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{fill(m.deactivateDialog.title, { name: offFor?.display_name ?? "" })}</DialogTitle>
      <DialogDescription>{m.deactivateDialog.body}</DialogDescription>
    </DialogHeader>
    {#if offError}
      <Alert variant="destructive" role="alert"><AlertDescription>{offError}</AlertDescription></Alert>
    {/if}
    <DialogFooter>
      <Button variant="outline" onclick={() => (offOpen = false)}>{m.deactivateDialog.cancel}</Button>
      <Button variant="destructive" disabled={working} onclick={deactivate}>{m.deactivateDialog.confirm}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<!-- Last, so it sits above the other dialogs when a sensitive call asks for the password. -->
<ReauthDialog {reauth} />
