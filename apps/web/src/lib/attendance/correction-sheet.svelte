<script lang="ts">
// A manager's correction (rule 6 of docs/specs/modules/staff-attendance.md): add a missing row, replace a row, or void
// one. The original stays; the reason is required. The id is made when the sheet opens and is the Idempotency-Key.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { uuidv7 } from "../ids.js";
import { businessStore } from "../shell/instance.js";
import Select from "../ui/select.svelte";
import {
  type AttendanceApi,
  type AttendanceEvent,
  attendanceProblemText,
  dayOfInstant,
  localToIso,
  timeInput,
} from "./api.js";

type Props = {
  open: boolean;
  /** The staff member the row is about. */
  staff: { id: string; name: string } | null;
  /** The row to correct; null adds a new row. */
  event: AttendanceEvent | null;
  /** The day shown, the default day of a new row. */
  day: string;
  timezone: string;
  api: AttendanceApi;
  onsaved: () => void;
};
let { open = $bindable(), staff, event, day, timezone, api, onsaved }: Props = $props();

const m = messages.attendance;
const c = m.correction;
const KINDS = ["clock_in", "clock_out", "break_start", "break_end"] as const;

let kind = $state<(typeof KINDS)[number]>("clock_out");
let date = $state("");
let time = $state("");
let reason = $state("");
let voidIt = $state(false);
let outlet = $state("");
let errors = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let id = $state(uuidv7());

$effect(() => {
  if (!open) return;
  kind = (event?.kind as (typeof KINDS)[number] | undefined) ?? "clock_out";
  date = event ? dayOfInstant(event.effective_at, timezone) : day;
  time = event ? timeInput(event.effective_at, timezone) : "";
  reason = "";
  voidIt = false;
  outlet = event?.outlet_id ?? businessStore.outlets[0]?.id ?? "";
  errors = {};
  formError = null;
  id = uuidv7();
});

async function submit(e: SubmitEvent) {
  e.preventDefault();
  if (busy || !staff) return;
  formError = null;
  const bad: Record<string, string> = {};
  const why = reason.trim();
  if (why === "" || [...why].length > 200) bad.reason = c.invalidReason;
  if (!voidIt && !/^([01]\d|2[0-3]):[0-5]\d$/.test(time)) bad.time = c.invalidTime;
  errors = bad;
  if (Object.keys(bad).length > 0) return;
  busy = true;
  const result = await api.correct({
    id,
    membership_id: staff.id,
    corrects_id: event?.id ?? null,
    outlet_id: event ? null : outlet,
    void: voidIt,
    ...(voidIt ? {} : { kind, time: localToIso(date, time, timezone) }),
    reason: why,
  });
  busy = false;
  if (!result.ok) {
    formError = attendanceProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  toast.success(c.saved);
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{event ? c.replaceTitle : c.addTitle}{staff ? ` · ${staff.name}` : ""}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="correction-form">
      <p class="text-[13px] text-foreground-2">{c.lead}</p>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      {#if event}
        <label class="flex items-start gap-2 text-[14px]">
          <input type="checkbox" class="mt-1 size-4" bind:checked={voidIt} data-testid="correction-void" />
          <span class="grid gap-0.5"><span class="font-medium">{c.voidIt}</span><span class="text-[13px] text-muted-foreground">{c.voidHint}</span></span>
        </label>
      {/if}
      {#if !voidIt}
        <Select label={c.kind} bind:value={kind} data-testid="correction-kind">
          {#each KINDS as k (k)}<option value={k}>{m.kind[k]}</option>{/each}
        </Select>
        <div class="grid grid-cols-2 gap-3">
          <label class="grid gap-1.5 text-[13px] font-medium">
            {m.day.label}
            <input type="date" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm" bind:value={date} data-testid="correction-date" />
          </label>
          <label class="grid gap-1.5 text-[13px] font-medium">
            {c.time}
            <input type="time" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm" aria-invalid={errors.time ? true : undefined} bind:value={time} data-testid="correction-time" />
            {#if errors.time}<span class="text-xs text-destructive-text">{errors.time}</span>{/if}
          </label>
        </div>
        {#if !event && businessStore.outlets.length > 1}
          <Select label={c.outlet} bind:value={outlet} data-testid="correction-outlet">
            {#each businessStore.outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
          </Select>
        {/if}
      {/if}
      <Field label={c.reason} placeholder={c.reasonPlaceholder} error={errors.reason} maxlength={200} autocomplete="off" bind:value={reason} data-testid="correction-reason" />
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{c.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="correction-submit">{busy ? messages.common.saving : c.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
