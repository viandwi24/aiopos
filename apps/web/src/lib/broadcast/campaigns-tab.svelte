<script lang="ts">
// Kampanye: the summary of consent and the list of campaigns, newest first.
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import MegaphoneIcon from "phosphor-svelte/lib/Megaphone";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { businessStore } from "../shell/instance.js";
import { dateTimeIn } from "../time.js";
import EmptyState from "../ui/empty-state.svelte";
import type { BroadcastApi, Campaign, Summary } from "./api.js";
import { resultText } from "./pure.js";

let { api, onproblem }: { api: BroadcastApi; onproblem: (p: unknown) => void } = $props();
const m = messages.broadcast;

let items = $state<Campaign[]>([]);
let summary = $state<Summary | null>(null);
let loading = $state(true);

onMount(() => void load());

async function load() {
  loading = true;
  const [list, sum] = await Promise.all([api.campaigns(), api.summary()]);
  loading = false;
  if (!list.ok) return onproblem(list.problem);
  if (!sum.ok) return onproblem(sum.problem);
  items = list.data.items;
  summary = sum.data;
}

const tone = (status: Campaign["status"]) =>
  status === "done" ? "secondary" : status === "cancelled" ? "outline" : "default";
</script>

<div class="grid gap-[14px]" data-testid="broadcast-campaigns">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div class="grid gap-1">
      {#if summary}
        <p class="text-[14px] font-medium" data-testid="broadcast-summary">
          {fill(m.summary.optedIn, { count: summary.opted_in })} · {fill(m.summary.optedOut, { count: summary.opted_out })} · {fill(m.summary.withPhone, { count: summary.with_phone })}
        </p>
      {/if}
      <p class="max-w-xl text-[13px] text-muted-foreground">{m.summary.hint}</p>
    </div>
    <Button href="/admin/broadcast/baru" data-testid="broadcast-new">{m.list.add}</Button>
  </div>
  {#if loading}
    <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if items.length === 0}
    <EmptyState icon={MegaphoneIcon} title={m.list.empty} description={m.list.emptyLead} testid="broadcast-empty">
      {#snippet action()}<Button href="/admin/broadcast/baru">{m.list.add}</Button>{/snippet}
    </EmptyState>
  {:else}
    <Table data-testid="broadcast-table">
      <TableHeader>
        <TableRow>
          <TableHead>{m.list.name}</TableHead><TableHead>{m.list.status}</TableHead>
          <TableHead class="text-end">{m.list.recipients}</TableHead><TableHead>{m.list.date}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {#each items as c (c.id)}
          <TableRow data-testid="broadcast-row">
            <TableCell class="font-medium">
              <a class="hover:underline" href={`/admin/broadcast/${c.id}`}>{c.name}</a>
              <span class="block text-[12px] font-normal text-muted-foreground">{m.list.mode[c.mode]}</span>
            </TableCell>
            <TableCell><Badge variant={tone(c.status)}>{m.status[c.status]}</Badge></TableCell>
            <TableCell class="num text-end">{c.stats.total}<span class="block text-[12px] text-muted-foreground">{resultText(c)}</span></TableCell>
            <TableCell class="text-foreground-2">{dateTimeIn(c.created_at, businessStore.timezone)}</TableCell>
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
</div>
