<script lang="ts">
// Absen (MOD-08): one screen, one big button. The staff member signed in on this tablet (PIN) sees their status and
// taps "Absen masuk" or "Absen pulang"; a break button appears only when the owner switched breaks on. It reads the
// local tables (pull and live stream keep them fresh) and writes through the outbox, so it works offline.
// Touch sizes as the cashier: buttons 48, the main action 56 (DESIGN.md 3.1 and 5).

import { Button } from "@pos/ui/ui/button";
import XIcon from "phosphor-svelte/lib/X";
import { onMount } from "svelte";
import { toast } from "#lib/toast.svelte.js";
import type { ModuleHost } from "../../cashier/module-host.svelte";
import type { CashierSession } from "../../cashier/types";
import { clock } from "./actions.js";
import { browserLocator, measure, outletPoint } from "./location.js";
import { attendanceMessages as m } from "./messages.js";
import { SETTINGS_TABLE, type SettingsRow, STATUS_TABLE, type StatusRow } from "./rows.js";
import { actionsFor, breaksEnabled, type ClockKind, clockText, presentNow } from "./view.js";

interface Props {
  host: ModuleHost;
  onclose: () => void;
}

let { host, onclose }: Props = $props();

const POLL_MS = 2000;
let session = $state.raw<CashierSession | undefined>(undefined);
let rows = $state.raw<StatusRow[]>([]);
let settings = $state.raw<SettingsRow[]>([]);
let now = $state(new Date());
let busy = $state(false);

const zone = $derived(host.state().settings?.timezone ?? "Asia/Jakarta");
const mine = $derived(rows.find((r) => r.id === session?.membership_id && !r.archived_at));
const buttons = $derived(actionsFor(mine?.status, breaksEnabled(settings)));
const present = $derived(presentNow(rows, now));

async function load(): Promise<void> {
  const [s, r, st] = await Promise.all([
    host.session(),
    host.store.list<StatusRow>(STATUS_TABLE),
    host.store.list<SettingsRow>(SETTINGS_TABLE),
  ]);
  session = s;
  rows = r;
  settings = st;
}

onMount(() => {
  void load();
  const poll = setInterval(() => void load(), POLL_MS);
  const tick = setInterval(() => {
    now = new Date();
  }, 15000);
  return () => {
    clearInterval(poll);
    clearInterval(tick);
  };
});

const label: Record<ClockKind, string> = {
  clock_in: m.clockIn,
  clock_out: m.clockOut,
  break_start: m.breakStart,
  break_end: m.breakEnd,
};
const done: Record<ClockKind, string> = {
  clock_in: m.doneIn,
  clock_out: m.doneOut,
  break_start: m.doneBreakStart,
  break_end: m.doneBreakEnd,
};

async function tap(kind: ClockKind): Promise<void> {
  if (busy) return;
  busy = true;
  try {
    // The distance is read before the clock time so a slow fix never shifts the recorded time; no fix in 5 s
    // (or no permission) means the clock is recorded without it.
    const distance = await measure(settings, browserLocator());
    const at = new Date();
    const next = await clock(host, mine, kind, at, distance);
    rows = [...rows.filter((r) => r.id !== next.id), next];
    toast.success(done[kind].replace("{at}", clockText(at.toISOString(), zone)));
  } catch {
    toast.error(m.failed);
  } finally {
    busy = false;
  }
}

function statusText(r: StatusRow | undefined): string {
  if (!r || r.status === "out")
    return r?.since ? m.lastOut.replace("{at}", clockText(r.since, zone)) : m.statusOut;
  const at = clockText(r.since, zone);
  return (r.status === "break" ? m.statusBreak : m.statusIn).replace("{at}", at);
}
</script>

<div class="fixed inset-0 z-[60] flex flex-col bg-background" role="dialog" aria-modal="true" aria-label={m.title} data-testid="attendance-screen">
  <header class="flex items-center gap-3 border-b border-border px-4">
    <h2 class="me-2 flex-1 py-3 text-[17px] font-semibold">{m.title}</h2>
    <Button variant="outline" class="h-[48px] gap-2" onclick={onclose} data-testid="attendance-close">
      <XIcon aria-hidden="true" class="size-5" />{m.close}
    </Button>
  </header>

  <div class="min-h-0 flex-1 overflow-y-auto p-4">
    <div class="mx-auto grid max-w-md gap-4">
      {#if !session}
        <p class="py-10 text-center text-[15px] text-foreground-2" data-testid="attendance-no-session">{m.noSession}</p>
      {:else}
        <section class="grid gap-1 rounded-lg border border-border bg-card p-4 text-center">
          <p class="text-[20px] font-semibold" data-testid="attendance-name">{session.display_name}</p>
          <p class="text-[15px] text-foreground-2" data-testid="attendance-status" data-status={mine?.status ?? "out"}>{statusText(mine)}</p>
          <p class="num text-[13px] text-muted-foreground" data-testid="attendance-shift">
            {#if mine?.shift_start && mine.shift_end}{m.shift.replace("{start}", mine.shift_start).replace("{end}", mine.shift_end)}{:else}{m.noShift}{/if}
          </p>
        </section>

        <div class="grid gap-2">
          {#each buttons as kind, i (kind)}
            <Button
              variant={i === 0 ? "default" : "outline"}
              class={i === 0 ? "h-[56px] text-[17px] font-semibold" : "h-[48px] text-[15px]"}
              disabled={busy}
              onclick={() => void tap(kind)}
              data-testid={`attendance-${kind}`}
            >
              {label[kind]}
            </Button>
          {/each}
          <p class="text-center text-[12px] text-muted-foreground">{m.offlineNote}</p>
          {#if outletPoint(settings)}<p class="text-center text-[12px] text-muted-foreground" data-testid="attendance-location-note">{m.locationNote}</p>{/if}
        </div>

        <section class="grid gap-2">
          <h3 class="text-[14px] font-semibold">{m.whoIsIn}</h3>
          {#if present.length === 0}
            <p class="text-[14px] text-foreground-2">{m.nobodyIn}</p>
          {:else}
            <ul class="grid gap-1" data-testid="attendance-present">
              {#each present as r (r.id)}
                <li class="flex items-center justify-between rounded-md bg-secondary px-3 py-2 text-[14px]">
                  <span class="font-medium">{r.name}{#if r.status === "break"} <span class="text-muted-foreground">({m.onBreak})</span>{/if}</span>
                  <span class="num text-foreground-2">{clockText(r.since, zone)}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </section>
      {/if}
    </div>
  </div>
</div>
