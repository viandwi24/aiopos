<script lang="ts">
// Lokasi outlet (PAR-14): the coordinates the radius check measures against. These are business data, not staff
// locations: the tablet measures the distance itself and only that number is stored (spec "Lokasi").
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import Panel from "../ui/panel.svelte";
import { type AttendanceApi, type AttendanceOutletLocation, attendanceProblemText } from "./api.js";

let { api }: { api: AttendanceApi } = $props();
const m = messages.attendance.settings.location;

type Draft = { lat: string; lng: string; error: string | null; busy: boolean };
let items = $state<AttendanceOutletLocation[]>([]);
let drafts = $state<Record<string, Draft>>({});

const control =
  "h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm outline-none focus-visible:border-ring";

function draftOf(l: AttendanceOutletLocation): Draft {
  return {
    lat: l.latitude == null ? "" : String(l.latitude),
    lng: l.longitude == null ? "" : String(l.longitude),
    error: null,
    busy: false,
  };
}

onMount(async () => {
  const r = await api.locations();
  if (!r.ok) return;
  items = r.data.items;
  drafts = Object.fromEntries(r.data.items.map((l) => [l.outlet_id, draftOf(l)]));
});

function parse(d: Draft): { lat: number; lng: number } | null {
  const lat = Number(d.lat.trim().replace(",", "."));
  const lng = Number(d.lng.trim().replace(",", "."));
  if (d.lat.trim() === "" || d.lng.trim() === "") return null;
  if (!Number.isFinite(lat) || !Number.isFinite(lng) || Math.abs(lat) > 90 || Math.abs(lng) > 180)
    return null;
  return { lat, lng };
}

async function write(id: string, lat: number | null, lng: number | null, done: string) {
  const d = drafts[id];
  if (!d) return;
  d.busy = true;
  const r = await api.setLocation(id, lat, lng);
  d.busy = false;
  if (!r.ok) {
    d.error = attendanceProblemText(r.problem);
    return;
  }
  d.error = null;
  items = items.map((x) => (x.outlet_id === id ? r.data : x));
  drafts[id] = draftOf(r.data);
  toast.success(done);
}

function save(id: string) {
  const d = drafts[id];
  if (!d) return;
  const p = parse(d);
  if (!p) {
    d.error = m.invalid;
    return;
  }
  void write(id, p.lat, p.lng, m.saved);
}

function useMine(id: string) {
  const d = drafts[id];
  if (!d) return;
  if (!("geolocation" in navigator)) {
    d.error = m.unavailable;
    return;
  }
  navigator.geolocation.getCurrentPosition(
    (pos) => {
      d.lat = pos.coords.latitude.toFixed(6);
      d.lng = pos.coords.longitude.toFixed(6);
      d.error = null;
    },
    () => {
      d.error = m.unavailable;
    },
    { enableHighAccuracy: true, timeout: 10000 },
  );
}
</script>

{#if items.length > 0}
  <Panel title={m.title}>
    <div class="grid max-w-xl gap-4" data-testid="attendance-locations">
      <p class="text-[13px] text-foreground-2">{m.lead}</p>
      {#each items as l (l.outlet_id)}
        {@const d = drafts[l.outlet_id]}
        {#if d}
          <div class="grid gap-2 rounded-lg border border-border p-3" data-testid={`location-${l.outlet_id}`}>
            <div class="flex items-center justify-between gap-2">
              <span class="text-[14px] font-medium">{l.name}</span>
              {#if l.latitude == null}<span class="text-[12px] text-muted-foreground">{m.notSet}</span>{/if}
            </div>
            <div class="grid grid-cols-2 gap-3">
              <label class="grid gap-1.5 text-[13px] font-medium">{m.latitude}<input class={control} inputmode="decimal" bind:value={d.lat} data-testid={`location-lat-${l.outlet_id}`} /></label>
              <label class="grid gap-1.5 text-[13px] font-medium">{m.longitude}<input class={control} inputmode="decimal" bind:value={d.lng} data-testid={`location-lng-${l.outlet_id}`} /></label>
            </div>
            {#if d.error}<p class="text-[13px] text-destructive-text" role="alert">{d.error}</p>{/if}
            <div class="flex flex-wrap gap-2">
              <Button type="button" size="sm" variant="outline" onclick={() => useMine(l.outlet_id)}>{m.useMine}</Button>
              <Button type="button" size="sm" disabled={d.busy} onclick={() => save(l.outlet_id)} data-testid={`location-save-${l.outlet_id}`}>{m.save}</Button>
              {#if l.latitude != null}
                <Button type="button" size="sm" variant="ghost" disabled={d.busy} onclick={() => void write(l.outlet_id, null, null, m.cleared)}>{m.clear}</Button>
              {/if}
            </div>
          </div>
        {/if}
      {/each}
    </div>
  </Panel>
{/if}
