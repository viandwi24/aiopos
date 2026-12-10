<script lang="ts">
// Absensi, daily list: every staff member for one day with their shift, what they did, late/early flags against the
// schedule, and the trail of rows (original and corrections). A manager corrects from here.
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import { onMount } from "svelte";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import {
  type AttendanceDay,
  type AttendanceDayRow,
  type AttendanceEvent,
  hoursText,
  shiftDay,
} from "#lib/attendance/api.js";
import CorrectionSheet from "#lib/attendance/correction-sheet.svelte";
import Gate from "#lib/attendance/gate.svelte";
import { attendanceApi as api } from "#lib/attendance/instance.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { dayIn, longDay } from "#lib/home/summary.js";
import { businessStore } from "#lib/shell/instance.js";
import { clockIn, dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";

const m = messages.attendance;
const tz = $derived(businessStore.timezone);
const canManage = $derived(session.can("attendance.manage"));

let date = $state("");
let data = $state<AttendanceDay | null>(null);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let sheetOpen = $state(false);
let target = $state<{ id: string; name: string } | null>(null);
let editing = $state<AttendanceEvent | null>(null);

onMount(() => {
  date = dayIn(tz);
  void load();
});

async function load() {
  if (date === "") return;
  loading = true;
  const r = await api.day(date);
  loading = false;
  if (!r.ok) {
    data = null;
    problem = r.problem;
    return;
  }
  problem = null;
  data = r.data;
}

function go(next: string) {
  date = next;
  void load();
}

function openCorrection(row: AttendanceDayRow, event: AttendanceEvent | null) {
  target = { id: row.staff.id, name: row.staff.name };
  editing = event;
  sheetOpen = true;
}

const stateVariant = (s: AttendanceDayRow["state"]) =>
  s === "present" || s === "ongoing" ? "success" : s === "absent" ? "destructive" : "secondary";

function shiftText(row: AttendanceDayRow): string {
  return row.shift ? `${row.shift.start_time}–${row.shift.end_time}` : m.day.noShift;
}
</script>

<div class="flex flex-wrap items-end gap-3">
  <div class="flex items-center gap-1">
    <Button variant="outline" size="sm" onclick={() => go(shiftDay(date, -1))} aria-label={m.day.prev} data-testid="day-prev">‹</Button>
    <input type="date" class="h-8 rounded-md border border-input bg-card px-2.5 font-mono text-sm" aria-label={m.day.label} bind:value={date} onchange={() => void load()} data-testid="day-input" />
    <Button variant="outline" size="sm" onclick={() => go(shiftDay(date, 1))} aria-label={m.day.next} data-testid="day-next">›</Button>
    <Button variant="ghost" size="sm" onclick={() => go(dayIn(tz))}>{m.day.today}</Button>
  </div>
  {#if date !== ""}<p class="text-[14px] text-foreground-2">{longDay(date)}</p>{/if}
</div>

{#if problem}
  <Gate {problem} />
{:else if loading || !data}
  <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
{:else if data.items.length === 0}
  <EmptyState icon={UsersThreeIcon} title={m.day.empty} description={m.day.emptyLead} testid="day-empty" />
{:else}
  <ul class="grid gap-2" data-testid="day-list">
    {#each data.items as row (row.staff.id)}
      <li class="grid gap-2 rounded-lg border border-border bg-card p-4" data-testid={`day-row-${row.staff.id}`}>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="grid gap-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-[15px] font-medium">{row.staff.name}</span>
              <Badge variant={stateVariant(row.state)}>{m.state[row.state]}</Badge>
              {#if row.late}<Badge variant="warning">{fill(m.day.late, { min: row.late_min })}</Badge>{/if}
              {#if row.early}<Badge variant="warning">{fill(m.day.early, { min: row.early_min })}</Badge>{/if}
              {#if row.needs_fix}<Badge variant="destructive">{m.day.needsFix}</Badge>{/if}
              {#if row.overtime_min > 0}<Badge variant="secondary" data-testid={`overtime-${row.staff.id}`}>{fill(m.day.overtime, { min: row.overtime_min })}</Badge>{/if}
            </div>
            <p class="font-mono text-[13px] text-foreground-2">
              {m.day.shift} {shiftText(row)} · {m.day.clockIn} {clockIn(row.first_in, data.timezone) || "-"} · {m.day.clockOut} {clockIn(row.last_out, data.timezone) || "-"} · {hoursText(row.worked_min)}
            </p>
          </div>
          {#if canManage}
            <Button size="sm" variant="outline" onclick={() => openCorrection(row, null)} data-testid={`day-add-${row.staff.id}`}>{m.day.addEntry}</Button>
          {/if}
        </div>
        {#if row.events.length > 0}
          <details class="text-[13px]">
            <summary class="cursor-pointer text-foreground-2">{m.day.trail} ({row.events.length})</summary>
            <ul class="mt-2 grid gap-1.5">
              {#each row.events as e (e.id)}
                <li class="flex flex-wrap items-center justify-between gap-2 rounded-md bg-secondary px-3 py-2" data-testid={`event-${e.id}`}>
                  <div class="grid gap-0.5">
                    <span class={e.superseded || e.voided ? "line-through text-muted-foreground" : "font-medium"}>
                      {m.kind[e.kind]} <span class="font-mono">{clockIn(e.effective_at, data.timezone)}</span>
                    </span>
                    <span class="text-muted-foreground">
                      {#if e.source === "manager"}{fill(m.day.byManager, { name: e.created_by_name ?? "" })} · {e.reason}{:else}{fill(m.day.deviceTime, { at: dateTimeIn(e.device_time, data.timezone) })} · {fill(m.day.receivedAt, { at: dateTimeIn(e.received_at, data.timezone) })}{#if e.device_name} · {fill(m.day.device, { name: e.device_name })}{/if}{/if}
                      {#if e.source === "device"}{#if e.outside_radius === true} · <span class="font-medium text-warning-text" data-testid={`outside-${e.id}`}>{fill(m.day.outsideRadius, { m: e.distance_m ?? 0 })}</span>{:else if e.outside_radius === false} · <span data-testid={`inside-${e.id}`}>{fill(m.day.insideRadius, { m: e.distance_m ?? 0 })}</span>{:else} · <span data-testid={`unchecked-${e.id}`}>{m.day.locationUnchecked}</span>{/if}{/if}
                      {#if e.flag} · <span class="font-medium text-warning-text" data-testid={`flag-${e.id}`}>{m.day.flagOld}</span>{/if}
                      {#if e.superseded} · {m.day.superseded}{/if}{#if e.voided} · {m.day.voided}{/if}
                    </span>
                  </div>
                  {#if canManage && !e.superseded && !e.voided}
                    <Button size="sm" variant="ghost" onclick={() => openCorrection(row, e)} data-testid={`event-correct-${e.id}`}>{m.day.correct}</Button>
                  {/if}
                </li>
              {/each}
            </ul>
          </details>
        {:else}
          <p class="text-[13px] text-muted-foreground">{m.day.trailNone}</p>
        {/if}
      </li>
    {/each}
  </ul>
{/if}

<CorrectionSheet bind:open={sheetOpen} staff={target} event={editing} day={date} timezone={data?.timezone ?? tz} {api} onsaved={() => void load()} />
