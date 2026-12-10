<script lang="ts">
// Slot cashier.line_actions: "Nomor 1/2" under a cart line of a serialized variant; a tap opens the choice of numbers
// (tap one of the numbers the outlet holds, or type / scan one). Nothing shows for a plain variant, so the sale screen
// stays as quiet as without the module. The component also keeps the serialized variants and the sellable numbers in
// memory for the sale hook.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill } from "#lib";
import { type CameraErrorKind, type CameraHandle, cameraSupported, startCamera } from "../../cashier/camera";
import { getModuleHost } from "../../cashier/module-host.svelte";
import type { CartLine } from "../../cashier/types";
import "./hook";
import { pickSerial, serialsNeeded } from "./logic";
import { imeiMessages as m } from "./messages";
import { IMEI_UNIT_TABLE, IMEI_VARIANT_TABLE, type ImeiUnitRow, type ImeiVariantRow } from "./rows";
import {
  availableOf,
  clearImei,
  isFlagged,
  kindOf,
  onFlagChange,
  picksOf,
  setImei,
  setPicks,
  takenElsewhere,
} from "./state";

let { line }: { line: CartLine } = $props();

const host = $derived(getModuleHost());
let loaded = $state(0);
let picks = $state<string[]>([]);
let open = $state(false);
let typed = $state("");
let problem = $state<string | null>(null);
let scanning = $state(false);
let video = $state<HTMLVideoElement | null>(null);
let cameraProblem = $state<CameraErrorKind | null>(null);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void Promise.all([
    host.store.list<ImeiVariantRow>(IMEI_VARIANT_TABLE),
    host.store.list<ImeiUnitRow>(IMEI_UNIT_TABLE),
  ]).then(([variants, units]) => {
    setImei(variants, units);
    loaded += 1;
  });
});

// The module going off (this component leaves the slot) empties what the sale hook can ask.
$effect(() => () => clearImei());

const kind = $derived.by(() => {
  void loaded;
  return kindOf(line.variant_id);
});
const need = $derived(serialsNeeded(line.qty_milli));
const available = $derived.by(() => {
  void loaded;
  void picks;
  return [...availableOf(line.variant_id)]
    .filter((s) => !picks.includes(s) && !takenElsewhere(line.id).has(s))
    .sort();
});
const name = $derived(line.variant_name ? `${line.product_name} ${line.variant_name}` : line.product_name);
const kindWord = $derived(kind === "imei" ? m.kindImei : m.kindSerial);

$effect(() => {
  picks = [...picksOf(line.id)];
});

// The pay guard outlines this line while its numbers are missing.
let flagTick = $state(0);
$effect(() => onFlagChange(() => (flagTick += 1)));
const flagged = $derived.by(() => {
  void flagTick;
  return isFlagged(line.id) && picks.length < need;
});

function pick(raw: string): void {
  if (!kind) return;
  const r = pickSerial(kind, raw, picks, need, availableOf(line.variant_id), takenElsewhere(line.id));
  if (!r.ok) {
    problem = m.problems[r.why];
    return;
  }
  problem = null;
  picks = r.serials;
  setPicks(line.id, picks);
  typed = "";
}

function release(serial: string): void {
  picks = picks.filter((s) => s !== serial);
  setPicks(line.id, picks);
  problem = null;
}

$effect(() => {
  if (!scanning) {
    cameraProblem = null;
    return;
  }
  if (!video) return;
  if (!cameraSupported()) {
    cameraProblem = "unsupported";
    return;
  }
  let handle: CameraHandle | null = null;
  let gone = false;
  startCamera(video, (code) => pick(code)).then(
    (h) => {
      if (gone) h.stop();
      else handle = h;
    },
    (e: CameraErrorKind) => {
      cameraProblem = e;
    },
  );
  return () => {
    gone = true;
    handle?.stop();
  };
});
</script>

{#if kind && line.status === "active"}
  <button
    type="button"
    class="h-[48px] justify-self-start rounded-md px-2 text-[14px] font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring {flagged ? 'ring-2 ring-destructive' : ''} {picks.length >= need && need > 0 ? 'text-accent-strong' : 'text-destructive'}"
    onclick={() => (open = true)}
    aria-label={fill(m.needLabel, { kind: kindWord, name })}
    data-testid="imei-open"
  >{need === 0 ? m.fractional : fill(m.need, { have: picks.length, need })}</button>

  <Dialog.Root bind:open onOpenChange={(o) => { if (!o) scanning = false; }}>
    <Dialog.Content>
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { kind: kindWord, name })}</Dialog.Title>
        <Dialog.Description>{fill(m.description, { need })}</Dialog.Description>
      </Dialog.Header>
      <form class="flex gap-2" onsubmit={(e) => { e.preventDefault(); pick(typed); }}>
        <input
          type="text"
          inputmode={kind === "imei" ? "numeric" : "text"}
          class="h-[48px] min-w-0 flex-1 rounded-md border border-input bg-muted px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
          aria-label={m.inputLabel}
          placeholder={m.inputPlaceholder}
          data-no-scan
          data-testid="imei-input"
          bind:value={typed}
        />
        <Button type="submit" class="h-[48px]">{m.add}</Button>
      </form>
      {#if problem}
        <Alert variant="warning" role="alert"><AlertDescription>{problem}</AlertDescription></Alert>
      {/if}
      <Button variant="outline" class="h-[48px]" onclick={() => (scanning = !scanning)}>{scanning ? m.scanClose : m.scan}</Button>
      {#if scanning}
        {#if cameraProblem}
          <Alert variant="warning" role="alert"><AlertDescription>{cameraProblem === "denied" ? m.cameraDenied : m.cameraUnsupported}</AlertDescription></Alert>
        {:else}
          <!-- svelte-ignore a11y_media_has_caption -->
          <video bind:this={video} class="aspect-video w-full rounded-lg bg-secondary" playsinline muted></video>
        {/if}
      {/if}
      {#if picks.length > 0}
        <h3 class="text-[13px] font-medium text-muted-foreground">{m.picked}</h3>
        <ul class="grid gap-1">
          {#each picks as s (s)}
            <li class="flex items-center justify-between rounded-md border border-border px-3 py-2" data-testid="imei-picked">
              <span class="num">{s}</span>
              <Button variant="ghost" size="sm" onclick={() => release(s)}>{m.remove}</Button>
            </li>
          {/each}
        </ul>
      {/if}
      <h3 class="text-[13px] font-medium text-muted-foreground">{m.available}</h3>
      <ul class="grid max-h-[240px] gap-1 overflow-y-auto">
        {#each available.slice(0, 100) as s (s)}
          <li><Button variant="outline" class="h-[48px] w-full justify-start" onclick={() => pick(s)} data-testid="imei-option"><span class="num">{s}</span></Button></li>
        {:else}
          <li class="text-[13px] text-muted-foreground">{m.noneAvailable}</li>
        {/each}
      </ul>
      <Dialog.Footer>
        <Button class="h-[48px]" onclick={() => (open = false)}>{m.done}</Button>
      </Dialog.Footer>
    </Dialog.Content>
  </Dialog.Root>
{/if}
