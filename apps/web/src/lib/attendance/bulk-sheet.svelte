<script lang="ts">
// Jadwal massal (PAR-14): one shift pattern for many staff at once (`POST /staff-attendance/schedules/bulk`).
// Applying it twice changes nothing, so a double tap is safe.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { type AttendanceApi, type AttendanceStaff, attendanceProblemText, shiftDay } from "./api.js";

type Props = {
  open: boolean;
  staff: AttendanceStaff[];
  /** Today in the business zone: the first day that can still be scheduled. */
  today: string;
  api: AttendanceApi;
  onapplied: () => void;
};
let { open = $bindable(), staff, today, api, onapplied }: Props = $props();

const m = messages.attendance.schedule.bulk;
// ISO weekday numbers, Monday first.
const DAYS = [
  [1, "Sen"],
  [2, "Sel"],
  [3, "Rab"],
  [4, "Kam"],
  [5, "Jum"],
  [6, "Sab"],
  [7, "Min"],
] as const;

let picked = $state<Record<string, boolean>>({});
let weekdays = $state<Record<number, boolean>>({});
let from = $state("");
let to = $state("");
let start = $state("08:00");
let end = $state("16:00");
let error = $state<string | null>(null);
let busy = $state(false);

$effect(() => {
  if (!open) return;
  picked = {};
  weekdays = { 1: true, 2: true, 3: true, 4: true, 5: true };
  from = today;
  to = shiftDay(today, 6);
  error = null;
});

const chosen = $derived(staff.filter((s) => picked[s.id]).map((s) => s.id));
const days = $derived(DAYS.filter(([n]) => weekdays[n]).map(([n]) => n));
const span = $derived(from !== "" && to !== "" ? (Date.parse(to) - Date.parse(from)) / 86400000 + 1 : 0);
const valid = $derived(
  chosen.length > 0 &&
    days.length > 0 &&
    from >= today &&
    to >= from &&
    span <= 93 &&
    start !== "" &&
    end !== "" &&
    start !== end,
);

function all(on: boolean) {
  picked = Object.fromEntries(staff.map((s) => [s.id, on]));
}

async function submit(e: SubmitEvent) {
  e.preventDefault();
  if (busy) return;
  if (!valid) {
    error = m.invalid;
    return;
  }
  error = null;
  busy = true;
  const r = await api.bulkSchedule({
    staff_ids: chosen,
    from,
    to,
    weekdays: days,
    start_time: start,
    end_time: end,
  });
  busy = false;
  if (!r.ok) {
    error = attendanceProblemText(r.problem);
    return;
  }
  toast.success(fill(m.done, { ...r.data }));
  open = false;
  onapplied();
}

const control =
  "h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm outline-none focus-visible:border-ring";
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{m.title}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="bulk-form">
      <p class="text-[13px] text-foreground-2">{m.lead}</p>
      {#if error}
        <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
      {/if}
      <fieldset class="grid gap-2">
        <div class="flex items-center justify-between">
          <legend class="text-[13px] font-medium">{m.staff}</legend>
          <div class="flex gap-1">
            <Button type="button" size="sm" variant="ghost" onclick={() => all(true)} data-testid="bulk-all">{m.all}</Button>
            <Button type="button" size="sm" variant="ghost" onclick={() => all(false)}>{m.none}</Button>
          </div>
        </div>
        <ul class="grid max-h-56 gap-1 overflow-y-auto rounded-md border border-border p-2">
          {#each staff as s (s.id)}
            <li><label class="flex items-center gap-2 text-[14px]"><input type="checkbox" class="size-4" bind:checked={picked[s.id]} data-testid={`bulk-staff-${s.id}`} />{s.name}</label></li>
          {/each}
        </ul>
      </fieldset>
      <fieldset class="grid gap-2">
        <legend class="text-[13px] font-medium">{m.weekdays}</legend>
        <div class="flex flex-wrap gap-2">
          {#each DAYS as [n, label] (n)}
            <label class="flex items-center gap-1.5 text-[14px]"><input type="checkbox" class="size-4" bind:checked={weekdays[n]} data-testid={`bulk-day-${n}`} />{label}</label>
          {/each}
        </div>
      </fieldset>
      <div class="grid grid-cols-2 gap-3">
        <label class="grid gap-1.5 text-[13px] font-medium">{m.from}<input type="date" class={control} min={today} bind:value={from} data-testid="bulk-from" /></label>
        <label class="grid gap-1.5 text-[13px] font-medium">{m.to}<input type="date" class={control} min={from} bind:value={to} data-testid="bulk-to" /></label>
        <label class="grid gap-1.5 text-[13px] font-medium">{m.start}<input type="time" class={control} bind:value={start} data-testid="bulk-start" /></label>
        <label class="grid gap-1.5 text-[13px] font-medium">{m.end}<input type="time" class={control} bind:value={end} data-testid="bulk-end" /></label>
      </div>
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{m.cancel}</Button>
        <Button type="submit" disabled={busy || !valid} data-testid="bulk-submit">{busy ? m.applying : m.apply}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
