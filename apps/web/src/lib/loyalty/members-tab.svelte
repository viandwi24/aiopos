<script lang="ts">
// Member: customers with points, newest balance first. One tap opens the history and the correction form.
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import UsersIcon from "phosphor-svelte/lib/Users";
import { onMount } from "svelte";
import { messages } from "#lib";
import EmptyState from "../ui/empty-state.svelte";
import { type LoyaltyApi, type Member } from "./api.js";
import BulkPanel from "./bulk-panel.svelte";
import MemberSheet from "./member-sheet.svelte";

let {
  api,
  canManage,
  canBulk = false,
  onproblem,
}: { api: LoyaltyApi; canManage: boolean; canBulk?: boolean; onproblem: (p: unknown) => void } = $props();
const s = messages.loyalty.members;

let items = $state<Member[]>([]);
let loading = $state(true);
let query = $state("");
let open = $state(false);
let current = $state<Member | null>(null);
let bulk = $state(false);
let run = 0;
let timer: ReturnType<typeof setTimeout> | undefined;

onMount(() => void load());

async function load() {
  const mine = ++run;
  loading = true;
  const result = await api.members(query);
  if (mine !== run) return;
  loading = false;
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  items = result.data.items;
}

function typed() {
  clearTimeout(timer);
  timer = setTimeout(() => void load(), 300);
}
</script>

<div class="grid gap-[14px]" data-testid="loyalty-members">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <p class="max-w-xl text-[14px] text-foreground-2">{s.lead}</p>
    <div class="flex flex-wrap items-center gap-2">
      {#if canBulk}<Button variant="outline" size="sm" aria-pressed={bulk} onclick={() => (bulk = !bulk)} data-testid="bulk-toggle">{messages.loyalty.bulk.open}</Button>{/if}
      <Input class="max-w-xs" placeholder={s.search} aria-label={s.search} bind:value={query} oninput={typed} data-testid="member-search" />
    </div>
  </div>
  {#if bulk && canBulk}<BulkPanel {api} shown={items} onchanged={load} />{/if}
  {#if loading}
    <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if items.length === 0}
    {#if query.trim() === ""}
      <EmptyState icon={UsersIcon} title={s.empty} description={s.emptyLead} testid="members-empty" />
    {:else}
      <p class="text-[14px] text-muted-foreground">{s.emptyFiltered}</p>
    {/if}
  {:else}
    <Table data-testid="member-table">
      <TableHeader>
        <TableRow><TableHead>{s.table.name}</TableHead><TableHead class="text-end">{s.table.points}</TableHead><TableHead>{s.table.tier}</TableHead><TableHead class="text-end">{s.table.lifetime}</TableHead></TableRow>
      </TableHeader>
      <TableBody>
        {#each items as m (m.customer_id)}
          <TableRow class="cursor-pointer" onclick={() => { current = m; open = true; }} data-testid="member-row">
            <TableCell class="font-medium">{m.name}{#if !m.active}<Badge variant="outline" class="ms-2">{messages.loyalty.bulk.inactive}</Badge>{/if}{#if m.phone}<span class="ms-2 text-[12px] text-muted-foreground">{m.phone}</span>{/if}</TableCell>
            <TableCell class="num text-end">{m.points}</TableCell>
            <TableCell>{m.tier?.name ?? s.noTier}</TableCell>
            <TableCell class="num text-end text-foreground-2">{m.lifetime_points}</TableCell>
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
</div>
<MemberSheet bind:open member={current} {api} {canManage} onchanged={load} />
