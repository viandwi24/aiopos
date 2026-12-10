<script lang="ts">
// Rekap: hours and days per staff for a period, ready for payroll (no wage is computed), with Excel/CSV export and
// the module's settings (tolerance, breaks).
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import { onMount } from "svelte";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import {
  type AttendanceRecap,
  type AttendanceSettings,
  attendanceProblemText,
  type ExportFormat,
  hoursText,
  monthRange,
  shiftDay,
} from "#lib/attendance/api.js";
import Gate from "#lib/attendance/gate.svelte";
import { attendanceApi as api } from "#lib/attendance/instance.js";
import LocationPanel from "#lib/attendance/location-panel.svelte";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { dayIn } from "#lib/home/summary.js";
import { businessStore } from "#lib/shell/instance.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";
import SwitchRow from "#lib/ui/switch-row.svelte";

const m = messages.attendance;
const r = m.recap;
const canManage = $derived(session.can("attendance.manage"));

let from = $state("");
let to = $state("");
let data = $state<AttendanceRecap | null>(null);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let exporting = $state<ExportFormat | null>(null);
let settings = $state<AttendanceSettings | null>(null);
let late = $state("10");
let early = $state("10");
let breaks = $state(false);
let maxOffline = $state("12");
let radius = $state("100");
let savingSettings = $state(false);
let settingsError = $state<string | null>(null);

onMount(() => {
  const today = dayIn(businessStore.timezone);
  ({ from, to } = monthRange(today));
  to = [to, today].sort()[0] ?? to;
  void load();
  void loadSettings();
});

const rangeOk = $derived(from !== "" && to !== "" && from <= to && from >= shiftDay(to, -92));

async function load() {
  if (!rangeOk) {
    problem = null;
    data = null;
    loading = false;
    return;
  }
  loading = true;
  const a = await api.recap(from, to);
  loading = false;
  if (!a.ok) {
    data = null;
    problem = a.problem;
    return;
  }
  problem = null;
  data = a.data;
}

async function loadSettings() {
  const a = await api.settings();
  if (!a.ok) return;
  settings = a.data;
  late = String(a.data.late_tolerance_min);
  early = String(a.data.early_tolerance_min);
  breaks = a.data.breaks_enabled;
  maxOffline = String(a.data.max_offline_hours);
  radius = String(a.data.radius_m);
}

function preset(kind: "month" | "lastMonth" | "week") {
  const today = dayIn(businessStore.timezone);
  if (kind === "week") {
    from = shiftDay(today, -6);
    to = today;
  } else {
    const range = monthRange(today, kind === "month" ? 0 : 1);
    from = range.from;
    to = [range.to, today].sort()[0] ?? range.to;
  }
  void load();
}

async function download(format: ExportFormat) {
  if (exporting || !rangeOk) return;
  exporting = format;
  const a = await api.export(from, to, format);
  exporting = null;
  if (!a.ok) {
    toast.error(fill(r.failed, { reason: attendanceProblemText(a.problem) }));
    return;
  }
  const url = URL.createObjectURL(a.data.blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = a.data.filename ?? `rekap-absensi-${from}-${to}.${format}`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function saveSettings(event: SubmitEvent) {
  event.preventDefault();
  const l = Number(late.trim());
  const e = Number(early.trim());
  const ok = (n: number) => Number.isInteger(n) && n >= 0 && n <= 120;
  const h = Number(maxOffline.trim());
  if (!ok(l) || !ok(e) || !Number.isInteger(h) || h < 1 || h > 168) {
    settingsError = m.settings.invalid;
    return;
  }
  settingsError = null;
  savingSettings = true;
  const a = await api.updateSettings({
    late_tolerance_min: l,
    early_tolerance_min: e,
    breaks_enabled: breaks,
    max_offline_hours: h,
    radius_m: Number(radius),
  });
  savingSettings = false;
  if (!a.ok) {
    settingsError = attendanceProblemText(a.problem);
    return;
  }
  settings = a.data;
  toast.success(m.settings.saved);
  void load();
}

const RADIUS_PRESETS = [20, 50, 100, 150, 200, 250, 300];
// The saved radius stays selectable even when it is not one of the presets.
const radiusOptions = $derived(
  [...new Set([...RADIUS_PRESETS, Number(radius)])].filter((n) => Number.isFinite(n)).sort((a, b) => a - b),
);

const cellClass = "px-3 py-2 text-right font-mono whitespace-nowrap";
const control =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring";
</script>

<div class="flex flex-wrap items-end gap-3">
  <label class="grid gap-1 text-[13px] font-medium">{r.from}<input type="date" class={`${control} font-mono`} bind:value={from} onchange={() => void load()} data-testid="recap-from" /></label>
  <label class="grid gap-1 text-[13px] font-medium">{r.to}<input type="date" class={`${control} font-mono`} bind:value={to} onchange={() => void load()} data-testid="recap-to" /></label>
  <div class="flex gap-1">
    <Button size="sm" variant="outline" onclick={() => preset("month")}>{r.presets.month}</Button>
    <Button size="sm" variant="outline" onclick={() => preset("lastMonth")}>{r.presets.lastMonth}</Button>
    <Button size="sm" variant="outline" onclick={() => preset("week")}>{r.presets.week}</Button>
  </div>
  {#if canManage}
    <div class="ml-auto flex gap-2">
      {#each ["xlsx", "csv"] as const as format (format)}
        <Button size="sm" variant="outline" disabled={!rangeOk || exporting !== null || problem !== null} onclick={() => void download(format)} data-testid={`recap-export-${format}`}>
          <DownloadSimpleIcon class="size-4" aria-hidden="true" />{exporting === format ? r.working : r[format]}
        </Button>
      {/each}
    </div>
  {/if}
</div>

{#if !rangeOk}
  <p class="text-[13px] text-destructive-text" role="alert">{r.rangeInvalid}</p>
{:else if problem}
  <Gate {problem} />
{:else if loading || !data}
  <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
{:else if data.items.length === 0}
  <EmptyState icon={UsersThreeIcon} title={r.empty} description={r.emptyLead} testid="recap-empty" />
{:else}
  <div class="overflow-x-auto rounded-xl border border-border bg-card">
    <table class="w-full min-w-[1000px] text-left text-[13px]" data-testid="recap-table">
      <thead class="bg-secondary text-[12px] font-medium text-muted-foreground">
        <tr>
          <th class="px-3 py-2">{r.staff}</th>
          <th class="px-3 py-2 text-right">{r.scheduled}</th>
          <th class="px-3 py-2 text-right">{r.present}</th>
          <th class="px-3 py-2 text-right">{r.absent}</th>
          <th class="px-3 py-2 text-right">{r.worked}</th>
          <th class="px-3 py-2 text-right">{r.late}</th>
          <th class="px-3 py-2 text-right">{r.early}</th>
          <th class="px-3 py-2 text-right">{r.needsFix}</th>
          <th class="px-3 py-2 text-right">{r.overtime}</th>
          <th class="px-3 py-2 text-right">{r.outside}</th>
          <th class="px-3 py-2 text-right">{r.maxDistance}</th>
        </tr>
      </thead>
      <tbody>
        {#each data.items as it (it.staff.id)}
          <tr class="border-t border-border" data-testid={`recap-row-${it.staff.id}`}>
            <th class="px-3 py-2 text-[14px] font-medium whitespace-nowrap">{it.staff.name}</th>
            <td class={cellClass}>{it.scheduled_days}</td>
            <td class={cellClass}>{it.days_present}</td>
            <td class={cellClass}>{it.absent_days}</td>
            <td class={cellClass}>{hoursText(it.worked_min)}</td>
            <td class={cellClass}>{it.late_count === 0 ? "-" : fill(r.timesMin, { n: it.late_count, min: it.late_min })}</td>
            <td class={cellClass}>{it.early_count === 0 ? "-" : fill(r.timesMin, { n: it.early_count, min: it.early_min })}</td>
            <td class={cellClass}>{it.needs_fix_days === 0 ? "-" : fill(r.times, { n: it.needs_fix_days })}</td>
            <td class={cellClass}>{it.overtime_min === 0 ? "-" : hoursText(it.overtime_min)}</td>
            <td class={cellClass}>{it.outside_radius_count === 0 ? "-" : fill(r.times, { n: it.outside_radius_count })}</td>
            <td class={cellClass}>{it.max_distance_m == null ? "-" : fill(r.meters, { m: it.max_distance_m })}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  <p class="text-[13px] text-muted-foreground">{r.note}</p>
{/if}

{#if canManage && settings && !problem}
  <Panel title={m.settings.title}>
    <form class="grid max-w-md gap-3" onsubmit={saveSettings} novalidate data-testid="attendance-settings">
      <div class="grid grid-cols-2 gap-3">
        <label class="grid gap-1.5 text-[13px] font-medium">{m.settings.late}<input class={`${control} font-mono`} inputmode="numeric" bind:value={late} data-testid="settings-late" /></label>
        <label class="grid gap-1.5 text-[13px] font-medium">{m.settings.early}<input class={`${control} font-mono`} inputmode="numeric" bind:value={early} data-testid="settings-early" /></label>
      </div>
      <label class="grid gap-1.5 text-[13px] font-medium">{m.settings.maxOffline}<input class={`${control} font-mono`} inputmode="numeric" bind:value={maxOffline} data-testid="settings-max-offline" /><span class="text-[12px] font-normal text-muted-foreground">{m.settings.maxOfflineHint}</span></label>
      <div class="grid gap-1.5">
        <Select label={m.settings.radius} bind:value={radius} data-testid="settings-radius">
          {#each radiusOptions as o (o)}<option value={String(o)}>{o} m</option>{/each}
        </Select>
        <span class="text-[12px] font-normal text-muted-foreground">{m.settings.radiusHint}</span>
      </div>
      <SwitchRow label={m.settings.breaks} hint={m.settings.breaksHint} bind:checked={breaks} testid="settings-breaks" />
      {#if settingsError}<p class="text-[13px] text-destructive-text" role="alert">{settingsError}</p>{/if}
      <div><Button type="submit" disabled={savingSettings} data-testid="settings-save">{m.settings.save}</Button></div>
    </form>
  </Panel>
{/if}

{#if canManage && settings && !problem}
  <LocationPanel {api} />
{/if}
