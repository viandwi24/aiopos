<script lang="ts">
// Jadwal: the weekly roster. Staff down, seven days across; a cell holds a start and an end time, empty means a day
// off. "Salin minggu lalu" copies last week; one save writes the whole week.
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import { onMount } from "svelte";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import {
  type AttendanceShift,
  type AttendanceWeek,
  attendanceProblemText,
  mondayOf,
  shiftDay,
  weekDays,
  weekdayShort,
} from "#lib/attendance/api.js";
import BulkSheet from "#lib/attendance/bulk-sheet.svelte";
import Gate from "#lib/attendance/gate.svelte";
import { attendanceApi as api } from "#lib/attendance/instance.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { dayIn } from "#lib/home/summary.js";
import { businessStore } from "#lib/shell/instance.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";

const m = messages.attendance;
const s = m.schedule;
const canManage = $derived(session.can("attendance.manage"));

type Cell = { start: string; end: string };
let monday = $state("");
let week = $state<AttendanceWeek | null>(null);
let cells = $state<Record<string, Cell>>({});
let dirty = $state(false);
let loading = $state(true);
let busy = $state(false);
let problem = $state<ApiProblem | null>(null);
let confirmOpen = $state(false);
let confirmError = $state<string | null>(null);
let bulkOpen = $state(false);

const days = $derived(monday === "" ? [] : weekDays(monday));
const key = (staff: string, day: string) => `${staff}|${day}`;

onMount(() => {
  monday = mondayOf(dayIn(businessStore.timezone));
  void load();
});

function fillCells(w: AttendanceWeek) {
  const next: Record<string, Cell> = {};
  // Every cell exists before it is drawn: creating one while rendering is a state mutation Svelte refuses.
  for (const st of w.staff) for (const d of weekDays(monday)) next[key(st.id, d)] = { start: "", end: "" };
  for (const e of w.entries) next[key(e.membership_id, e.date)] = { start: e.start_time, end: e.end_time };
  cells = next;
  dirty = false;
}

async function load() {
  if (monday === "") return;
  loading = true;
  const r = await api.week(monday);
  loading = false;
  if (!r.ok) {
    week = null;
    problem = r.problem;
    return;
  }
  problem = null;
  week = r.data;
  fillCells(r.data);
}

function go(next: string) {
  if (dirty && !window.confirm(s.unsaved)) return;
  monday = next;
  void load();
}

function cell(staff: string, day: string): Cell {
  return cells[key(staff, day)] ?? { start: "", end: "" };
}

function invalid(c: Cell | undefined): boolean {
  if (!c) return false;
  return (c.start === "") !== (c.end === "") || (c.start !== "" && c.start === c.end);
}

const anyInvalid = $derived(Object.values(cells).some((c) => invalid(c)));

async function save() {
  if (!week || busy || anyInvalid) return;
  busy = true;
  const entries: AttendanceShift[] = [];
  for (const st of week.staff)
    for (const d of days) {
      const c = cells[key(st.id, d)];
      if (c && c.start !== "" && c.end !== "")
        entries.push({ membership_id: st.id, date: d, start_time: c.start, end_time: c.end });
    }
  const r = await api.saveWeek(monday, entries);
  busy = false;
  if (!r.ok) {
    toast.error(attendanceProblemText(r.problem));
    return;
  }
  week = r.data;
  fillCells(r.data);
  toast.success(s.saved);
}

async function copy(overwrite: boolean) {
  busy = true;
  confirmError = null;
  const r = await api.copyWeek(shiftDay(monday, -7), monday, overwrite);
  busy = false;
  if (!r.ok) {
    if (r.problem.code === "week_not_empty") {
      confirmOpen = true;
      return;
    }
    if (confirmOpen) confirmError = attendanceProblemText(r.problem);
    else toast.error(attendanceProblemText(r.problem));
    return;
  }
  confirmOpen = false;
  week = r.data;
  fillCells(r.data);
  toast.success(s.copied);
}

const time =
  "h-8 w-[84px] rounded-md border border-input bg-card px-1.5 font-mono text-[13px] outline-none focus-visible:border-ring aria-[invalid=true]:border-destructive";
</script>

<div class="flex flex-wrap items-center justify-between gap-3">
  <div class="flex items-center gap-1">
    <Button variant="outline" size="sm" onclick={() => go(shiftDay(monday, -7))} aria-label={s.prev} data-testid="week-prev">‹</Button>
    {#if monday !== ""}<span class="px-2 text-[14px] font-medium">{fill(s.weekOf, { from: weekdayShort(monday), to: weekdayShort(shiftDay(monday, 6)) })}</span>{/if}
    <Button variant="outline" size="sm" onclick={() => go(shiftDay(monday, 7))} aria-label={s.next} data-testid="week-next">›</Button>
  </div>
  {#if canManage && week && week.staff.length > 0}
    <div class="flex gap-2">
      <Button variant="outline" disabled={busy} onclick={() => (bulkOpen = true)} data-testid="week-bulk">{s.bulk.open}</Button>
      <Button variant="outline" disabled={busy} onclick={() => void copy(false)} data-testid="week-copy">{s.copy}</Button>
      <Button disabled={busy || !dirty || anyInvalid} onclick={() => void save()} data-testid="week-save">{s.save}</Button>
    </div>
  {/if}
</div>

{#if problem}
  <Gate {problem} />
{:else if loading || !week}
  <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
{:else if week.staff.length === 0}
  <EmptyState icon={UsersThreeIcon} title={s.empty} description={s.emptyLead} testid="week-empty" />
{:else}
  <p class="text-[13px] text-muted-foreground">{s.hint}</p>
  <div class="overflow-x-auto rounded-xl border border-border bg-card">
    <table class="w-full min-w-[920px] text-left text-[13px]" data-testid="week-grid">
      <thead class="bg-secondary text-[12px] font-medium text-muted-foreground">
        <tr>
          <th class="px-3 py-2">{s.staff}</th>
          {#each days as d (d)}<th class="px-2 py-2 whitespace-nowrap">{weekdayShort(d)}</th>{/each}
        </tr>
      </thead>
      <tbody>
        {#each week.staff as st (st.id)}
          <tr class="border-t border-border align-top" data-testid={`week-row-${st.id}`}>
            <th class="px-3 py-2 text-[14px] font-medium whitespace-nowrap">{st.name}</th>
            {#each days as d (d)}
              {@const c = cell(st.id, d)}
              <td class="px-2 py-2">
                <div class="grid gap-1">
                  <input type="time" class={time} aria-label={`${st.name} ${weekdayShort(d)} ${s.start}`} aria-invalid={invalid(c)} disabled={!canManage} bind:value={c.start} oninput={() => (dirty = true)} data-testid={`start-${st.id}-${d}`} />
                  <input type="time" class={time} aria-label={`${st.name} ${weekdayShort(d)} ${s.end}`} aria-invalid={invalid(c)} disabled={!canManage} bind:value={c.end} oninput={() => (dirty = true)} data-testid={`end-${st.id}-${d}`} />
                </div>
              </td>
            {/each}
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  {#if anyInvalid}<p class="text-[13px] text-destructive-text" role="alert">{s.invalid}</p>{/if}
{/if}

{#if week}
  <BulkSheet bind:open={bulkOpen} staff={week.staff} today={dayIn(businessStore.timezone)} {api} onapplied={() => void load()} />
{/if}

<ConfirmDialog bind:open={confirmOpen} title={s.copy} description={s.copyOverwrite} confirmLabel={s.copyOverwriteConfirm} destructive busy={busy} error={confirmError} onconfirm={() => void copy(true)} />
