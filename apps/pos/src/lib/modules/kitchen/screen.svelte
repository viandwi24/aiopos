<script lang="ts">
// Layar dapur (MOD-02): the tickets of the kitchen and the bar on one full screen. It reads the local tables (the pull
// and the live stream keep them fresh) and writes through the outbox, so it works offline with the tickets that
// already arrived. Touch sizes as the cashier: buttons 48, the main action 56 (DESIGN.md 3.1 and 5).

import { kitchenQty } from "@pos/ui/print";
import { Button } from "@pos/ui/ui/button";
import PrinterIcon from "phosphor-svelte/lib/Printer";
import XIcon from "phosphor-svelte/lib/X";
import { onMount } from "svelte";
import { toast } from "#lib/toast.svelte.js";
import type { ModuleHost } from "../../cashier/module-host.svelte";
import { setTicketStatus } from "./actions.js";
import { printerOf, timeZone } from "./host.js";
import { kitchenMessages as m } from "./messages.js";
import { printTicket, ticketData } from "./print.js";
import { STATIONS_TABLE, type StationRow, TICKETS_TABLE, type TicketRow } from "./rows.js";
import {
  board,
  elapsedSeconds,
  formatElapsed,
  isAddition,
  liveStations,
  urgency,
  waitingByStation,
} from "./view.js";

interface Props {
  host: ModuleHost;
  onclose: () => void;
}

let { host, onclose }: Props = $props();

const PRINTED_KEY = "kitchen.printed";
const POLL_MS = 2000;

let tickets = $state.raw<TicketRow[]>([]);
let stations = $state.raw<StationRow[]>([]);
let now = $state(new Date());
let selected = $state<string | null>(null); // null: every station
let busy = $state<string | null>(null);
let printerNote = $state(false);
// Tickets already auto printed (or already there when the screen opened): never printed twice from here.
let printed = new Set<string>();
let primed = false;

const list = $derived(liveStations(stations));
const byId = $derived(new Map(list.map((s) => [s.id, s])));
const view = $derived(board(tickets, selected, now));
const counts = $derived(waitingByStation(tickets));
const totalWaiting = $derived([...counts.values()].reduce((a, b) => a + b, 0));

async function load(): Promise<void> {
  const [t, s] = await Promise.all([
    host.store.list<TicketRow>(TICKETS_TABLE),
    host.store.list<StationRow>(STATIONS_TABLE),
  ]);
  tickets = t;
  stations = s;
  if (selected && !s.some((x) => x.id === selected && !x.archived_at)) selected = null;
  await autoPrint(t, s);
}

async function autoPrint(all: TicketRow[], sts: StationRow[]): Promise<void> {
  const live = all.filter((t) => !t.archived_at && t.status === "new");
  if (!primed) {
    // The tickets that were already waiting when the screen opened were printed (or not wanted) before.
    const saved = (await host.store.getMeta<string[]>(PRINTED_KEY)) ?? [];
    printed = new Set([...saved, ...live.map((t) => t.id)]);
    primed = true;
    return;
  }
  const fresh = live.filter((t) => !printed.has(t.id) && sts.find((s) => s.id === t.station_id)?.auto_print);
  for (const t of fresh) {
    printed.add(t.id);
    const outcome = await printTicket(
      () => printerOf(host),
      ticketData(
        t,
        sts.find((s) => s.id === t.station_id),
        timeZone(host),
        isAddition(t, all),
      ),
    );
    if (outcome === "no_printer") printerNote = true;
  }
  if (fresh.length > 0) await host.store.setMeta(PRINTED_KEY, [...printed].slice(-200));
}

onMount(() => {
  void load();
  const poll = setInterval(() => void load(), POLL_MS);
  const tick = setInterval(() => {
    now = new Date();
  }, 1000);
  return () => {
    clearInterval(poll);
    clearInterval(tick);
  };
});

async function change(t: TicketRow, status: "ready" | "done" | "new"): Promise<void> {
  busy = t.id;
  try {
    const next = await setTicketStatus(host, t, status);
    tickets = tickets.map((x) => (x.id === t.id ? next : x));
  } catch (e) {
    toast.error(e instanceof Error ? e.message : String(e));
  } finally {
    busy = null;
  }
}

async function print(t: TicketRow): Promise<void> {
  const outcome = await printTicket(
    () => printerOf(host),
    ticketData(t, byId.get(t.station_id), timeZone(host), isAddition(t, tickets)),
  );
  if (outcome === "printed") toast.success(m.printed);
  else if (outcome === "no_printer") toast.message(m.noPrinter);
  else toast.error(m.printFailed);
}

const tone = {
  ok: "text-foreground",
  late: "text-warning-text",
  very_late: "text-destructive-text",
} as const;
const edge = { ok: "border-border", late: "border-warning", very_late: "border-destructive" } as const;
const tab =
  "h-[48px] shrink-0 border-b-2 px-4 text-[15px] font-medium focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring";
</script>

<div class="fixed inset-0 z-[60] flex flex-col bg-background" role="dialog" aria-modal="true" aria-label={m.title} data-testid="kitchen-screen">
  <header class="flex items-center gap-3 border-b border-border px-4">
    <h2 class="me-2 py-3 text-[17px] font-semibold">{m.title}</h2>
    {#if list.length > 1}
      <div class="flex min-w-0 flex-1 overflow-x-auto" role="tablist" aria-label={m.stations}>
        <button type="button" role="tab" aria-selected={selected === null} class="{tab} {selected === null ? 'border-primary text-foreground' : 'border-transparent text-foreground-2'}" onclick={() => (selected = null)}>
          {m.allStations}<span class="num ms-2 text-[12px] text-muted-foreground">{totalWaiting}</span>
        </button>
        {#each list as s (s.id)}
          <button type="button" role="tab" aria-selected={selected === s.id} class="{tab} {selected === s.id ? 'border-primary text-foreground' : 'border-transparent text-foreground-2'}" onclick={() => (selected = s.id)} data-testid="kitchen-tab">
            {s.name}<span class="num ms-2 text-[12px] text-muted-foreground">{counts.get(s.id) ?? 0}</span>
          </button>
        {/each}
      </div>
    {:else}
      <div class="flex-1"></div>
    {/if}
    <Button variant="outline" class="h-[48px] gap-2" onclick={onclose} data-testid="kitchen-close">
      <XIcon aria-hidden="true" class="size-5" />{m.close}
    </Button>
  </header>

  {#if printerNote}
    <p class="border-b border-border bg-warning-soft px-4 py-2 text-[13px] text-warning-text" role="status" data-testid="kitchen-no-printer">{m.noPrinter}</p>
  {/if}

  <div class="min-h-0 flex-1 overflow-y-auto p-4">
    {#if view.waiting.length === 0 && view.ready.length === 0}
      <div class="grid h-full place-items-center text-center" data-testid="kitchen-empty">
        <div>
          <p class="text-[17px] font-medium">{m.empty}</p>
          <p class="mt-1 text-[14px] text-foreground-2">{m.emptyHint}</p>
        </div>
      </div>
    {/if}

    {#if view.waiting.length > 0}
      <ul class="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(270px,1fr))]" data-testid="kitchen-new">
        {#each view.waiting as t (t.id)}
          {@const secs = elapsedSeconds(t.created_at, now)}
          {@const u = urgency(secs, byId.get(t.station_id)?.late_after_min ?? 15)}
          <li class="flex flex-col rounded-lg border-2 bg-card {edge[u]}" data-testid="kitchen-ticket" data-urgency={u}>
            <div class="flex items-start justify-between gap-2 border-b border-border-2 px-3 py-2.5">
              <div class="min-w-0">
                <p class="truncate text-[16px] font-semibold">{t.label || t.order_number}</p>
                <p class="truncate text-[12px] text-foreground-2">
                  {#if list.length > 1}{byId.get(t.station_id)?.name ?? ""} · {/if}{m.orderTypes[t.order_type] ?? ""}{#if t.label} · {t.order_number.slice(-4)}{/if}
                </p>
                {#if t.resend}
                  <p class="text-[12px] font-medium text-warning-text">{m.resendBadge}</p>
                {:else if isAddition(t, tickets)}
                  <p class="text-[12px] font-medium text-info-text">{m.addition}</p>
                {/if}
              </div>
              <p class="num shrink-0 text-[20px] font-semibold {tone[u]}" data-testid="kitchen-elapsed">{formatElapsed(secs)}</p>
            </div>
            <ul class="grid gap-1.5 px-3 py-2.5">
              {#each t.lines as l (l.order_line_id)}
                <li class="text-[15px] leading-snug">
                  <span class="num font-semibold">{kitchenQty(l.qty)}x</span> <span class="font-medium">{l.name}</span>
                  {#if l.options}<span class="block text-[13px] text-foreground-2">+ {l.options}</span>{/if}
                  {#if l.note}<span class="block text-[13px] text-foreground-2">{l.note}</span>{/if}
                </li>
              {/each}
            </ul>
            <div class="mt-auto flex gap-2 p-3 pt-0">
              <Button class="h-[56px] flex-1 text-[16px]" disabled={busy === t.id} onclick={() => change(t, "ready")} data-testid="kitchen-ready">{m.ready}</Button>
              <Button variant="outline" class="h-[56px] w-[56px] shrink-0 p-0" aria-label={m.print} onclick={() => print(t)}>
                <PrinterIcon aria-hidden="true" class="size-5" />
              </Button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}

    {#if view.ready.length > 0}
      <h3 class="mt-5 mb-2 text-[14px] font-semibold text-foreground-2">{m.readyTitle} <span class="num">{view.ready.length}</span></h3>
      <ul class="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(270px,1fr))]" data-testid="kitchen-ready-list">
        {#each view.ready as t (t.id)}
          <li class="flex items-center gap-2 rounded-lg border border-border bg-success-soft px-3 py-2" data-testid="kitchen-ready-ticket">
            <div class="min-w-0 flex-1">
              <p class="truncate text-[15px] font-semibold">{t.label || t.order_number}</p>
              <p class="truncate text-[12px] text-foreground-2">{t.lines.map((l) => `${kitchenQty(l.qty)}x ${l.name}`).join(", ")}</p>
            </div>
            <Button variant="outline" class="h-[48px]" disabled={busy === t.id} onclick={() => change(t, "new")}>{m.undoReady}</Button>
            <Button class="h-[48px]" disabled={busy === t.id} onclick={() => change(t, "done")} data-testid="kitchen-done">{m.done}</Button>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
</div>
