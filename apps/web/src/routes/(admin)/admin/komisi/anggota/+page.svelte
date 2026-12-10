<script lang="ts">
// Anggota: staff in a group for a range of local dates. Ranges of one person never overlap (the server says so).
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { type CommissionGroup, type CommissionMember, commissionProblemText } from "#lib/commission/api.js";
import Gate from "#lib/commission/gate.svelte";
import { commissionApi as api } from "#lib/commission/instance.js";
import { dayIn } from "#lib/home/summary.js";
import { uuidv7 } from "#lib/ids.js";
import { day as dayText } from "#lib/reports/format.js";
import { businessStore } from "#lib/shell/instance.js";
import { type Person, StaffApi } from "#lib/staff/api.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.commission;
const t = m.members;
const staffApi = new StaffApi(makeApiClient(), () => session.businessId);

let items = $state<CommissionMember[]>([]);
let groups = $state<CommissionGroup[]>([]);
let people = $state<Person[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);

let open = $state(false);
let editing = $state<CommissionMember | null>(null);
let id = $state(uuidv7());
let staff = $state("");
let group = $state("");
let validFrom = $state("");
let validTo = $state("");
let busy = $state(false);
let formError = $state<string | null>(null);
let removing = $state<CommissionMember | null>(null);

onMount(() => {
  void load();
  void staffApi.list().then((a) => {
    if (a.ok) people = a.data.items.filter((p) => p.status === "active");
  });
});

async function load() {
  loading = true;
  const [a, g] = await Promise.all([api.members(), api.groups()]);
  loading = false;
  if (!a.ok) {
    problem = a.problem;
    return;
  }
  problem = null;
  items = a.data.items;
  if (g.ok) groups = g.data.items;
}

function openNew() {
  editing = null;
  id = uuidv7();
  staff = "";
  group = groups[0]?.id ?? "";
  validFrom = dayIn(businessStore.timezone);
  validTo = "";
  formError = null;
  open = true;
}

function openEdit(x: CommissionMember) {
  editing = x;
  staff = x.membership_id;
  group = x.group_id;
  validFrom = x.valid_from;
  validTo = x.valid_to ?? "";
  formError = null;
  open = true;
}

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  if (!staff || !group || !validFrom || (validTo !== "" && validTo < validFrom)) {
    formError = t.invalid;
    return;
  }
  formError = null;
  busy = true;
  const body = {
    id: editing?.id ?? id,
    membership_id: staff,
    group_id: group,
    valid_from: validFrom,
    valid_to: validTo === "" ? null : validTo,
  };
  const a = editing ? await api.updateMember(editing.id, body) : await api.createMember(body);
  busy = false;
  if (!a.ok) {
    formError = commissionProblemText(a.problem);
    return;
  }
  toast.success(t.saved);
  open = false;
  void load();
}

async function remove() {
  const x = removing;
  if (!x) return;
  const a = await api.deleteMember(x.id);
  removing = null;
  if (!a.ok) {
    toast.error(commissionProblemText(a.problem));
    return;
  }
  toast.success(t.removed);
  void load();
}
</script>

<div class="flex flex-wrap items-center justify-between gap-3">
  <p class="max-w-2xl text-[14px] text-foreground-2">{t.lead}</p>
  <Button onclick={openNew} disabled={groups.length === 0} data-testid="commission-member-add">{t.add}</Button>
</div>

{#if problem}
  <Gate {problem} />
{:else if loading}
  <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
{:else if groups.length === 0}
  <EmptyState icon={UsersThreeIcon} title={t.empty} description={t.needGroup} testid="commission-members-nogroup" />
{:else if items.length === 0}
  <EmptyState icon={UsersThreeIcon} title={t.empty} description={t.emptyLead} testid="commission-members-empty" />
{:else}
  <div class="overflow-x-auto rounded-xl border border-border bg-card">
    <table class="w-full min-w-[640px] text-left text-[13px]" data-testid="commission-members">
      <thead class="bg-secondary text-[12px] font-medium text-muted-foreground">
        <tr><th class="px-3 py-2">{t.staff}</th><th class="px-3 py-2">{t.group}</th><th class="px-3 py-2">{t.from}</th><th class="px-3 py-2">{t.to}</th><th class="px-3 py-2"></th></tr>
      </thead>
      <tbody>
        {#each items as x (x.id)}
          <tr class="border-t border-border" data-testid={`commission-member-${x.id}`}>
            <th class="px-3 py-2 text-[14px] font-medium">{x.staff_name}{#if !x.staff_active} <Badge variant="secondary">{t.inactive}</Badge>{/if}</th>
            <td class="px-3 py-2">{x.group_name}</td>
            <td class="px-3 py-2 whitespace-nowrap">{dayText(x.valid_from)}</td>
            <td class="px-3 py-2 whitespace-nowrap">{x.valid_to ? dayText(x.valid_to) : t.open}</td>
            <td class="px-3 py-2 text-right whitespace-nowrap">
              <Button size="sm" variant="outline" onclick={() => openEdit(x)}>{t.sheetEdit}</Button>
              <Button size="sm" variant="ghost" onclick={() => (removing = x)}>{t.remove}</Button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{editing ? t.sheetEdit : t.sheetNew}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={save} novalidate data-testid="commission-member-form">
      {#if formError}<Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>{/if}
      <Select label={t.staff} bind:value={staff} disabled={editing !== null} hint={editing ? t.staffLocked : undefined} data-testid="commission-member-staff">
        <option value="">{t.pickStaff}</option>
        {#each people as p (p.id)}<option value={p.id}>{p.display_name}</option>{/each}
      </Select>
      <Select label={t.group} bind:value={group} data-testid="commission-member-group">
        <option value="">{t.pickGroup}</option>
        {#each groups as gr (gr.id)}<option value={gr.id}>{gr.name}</option>{/each}
      </Select>
      <label class="grid gap-1.5 text-[13px] font-medium">{t.validFrom}<input type="date" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm" bind:value={validFrom} data-testid="commission-member-from" /></label>
      <label class="grid gap-1.5 text-[13px] font-medium">{t.validTo}<input type="date" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm" bind:value={validTo} data-testid="commission-member-to" /></label>
      <div><Button type="submit" disabled={busy} data-testid="commission-member-save">{t.save}</Button></div>
    </form>
  </SheetContent>
</Sheet>

<ConfirmDialog
  open={removing !== null}
  title={removing ? fill(t.removeTitle, { name: removing.staff_name, group: removing.group_name }) : ""}
  description={t.removeBody}
  confirmLabel={t.removeConfirm}
  destructive
  onconfirm={() => void remove()}
/>
