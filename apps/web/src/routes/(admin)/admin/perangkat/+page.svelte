<script lang="ts">
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import DeviceTabletIcon from "phosphor-svelte/lib/DeviceTablet";
import PlusIcon from "phosphor-svelte/lib/Plus";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import {
  type Device,
  DevicesApi,
  PAIRABLE_ROLES,
  type PairableRole,
  type PairingCode,
} from "#lib/devices/api.js";
import { DevicesStore } from "#lib/devices/devices.svelte.js";
import { deviceProblemText } from "#lib/devices/errors.js";
import {
  countdown,
  groupCode,
  idleNotice,
  idleSummary,
  lastSeenText,
  msLeft,
  reinstalledNotice,
} from "#lib/devices/summary.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.devices;
const api = new DevicesApi(makeApiClient(), () => session.businessId);
const store = new DevicesStore(api);

let ready = $state(false);
let now = $state(Date.now());

// Pairing dialog
let pairOpen = $state(false);
let pairOutlet = $state("");
let pairing = $state(false);
let pairError = $state<string | null>(null);
let code = $state<PairingCode | null>(null);
let pairRole = $state<PairableRole>("cashier");
let pairPin = $state("");
const pinOk = $derived(pairRole !== "kiosk" || /^[0-9]{6}$/.test(pairPin));
const left = $derived(code ? msLeft(code.expires_at, now) : 0);
const expired = $derived(code !== null && left === 0);

// Revoke dialog
let revokeOpen = $state(false);
let revoking = $state<Device | null>(null);
let revokeError = $state<string | null>(null);
let working = $state(false);

onMount(() => {
  const tick = setInterval(() => {
    now = Date.now();
  }, 1000);
  if (session.businessId !== null) {
    ready = true;
    void store.load();
  }
  return () => clearInterval(tick);
});

// The list follows the outlet filter.
$effect(() => {
  void store.outletId;
  if (ready && store.loaded) void store.refresh();
});

// While a code is on screen a tablet may pair: look again every few seconds.
$effect(() => {
  if (!pairOpen || !code || expired) return;
  const timer = setInterval(() => void store.refresh(), 5000);
  return () => clearInterval(timer);
});

function openPairing() {
  code = null;
  pairError = null;
  pairRole = "cashier";
  pairPin = "";
  pairOutlet = store.outletId || store.outlets[0]?.id || "";
  pairOpen = true;
}

async function createCode() {
  if (!pairOutlet || pairing || !pinOk) return;
  pairing = true;
  pairError = null;
  const made = await api.createPairingCode(pairOutlet, pairRole, pairPin);
  pairing = false;
  if (!made.ok) {
    pairError = deviceProblemText(made.problem);
    return;
  }
  code = made.data;
  now = Date.now();
}

function closePairing() {
  pairOpen = false;
  code = null;
  void store.refresh();
}

function askRevoke(device: Device) {
  revoking = device;
  revokeError = null;
  revokeOpen = true;
}

async function revoke() {
  if (!revoking) return;
  working = true;
  const done = await api.revoke(revoking.id);
  working = false;
  if (!done.ok) {
    revokeError = deviceProblemText(done.problem);
    return;
  }
  revokeOpen = false;
  toast.success(m.revokeDialog.done);
  await store.refresh();
}

function pendingText(device: Device): string {
  return device.pending_mutations > 0
    ? fill(m.table.pendingSome, { n: device.pending_mutations })
    : m.table.pendingNone;
}

function clockOf(iso: string): string {
  return new Date(iso).toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit" });
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      <Button onclick={openPairing} disabled={!ready || store.outlets.length === 0}><PlusIcon aria-hidden="true" />{m.newCode}</Button>
    {/snippet}
  </PageHeader>

  {#if !ready}
    <Alert><AlertDescription>{messages.catalog.session.noBusiness}</AlertDescription></Alert>
  {:else}
    {#if store.outlets.length > 1}
      <label class="flex items-center gap-2 text-sm">
        {m.outlet}
        <select
          class="h-9 rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring"
          bind:value={store.outletId}
        >
          <option value="">{m.allOutlets}</option>
          {#each store.outlets as outlet (outlet.id)}
            <option value={outlet.id}>{outlet.name}</option>
          {/each}
        </select>
      </label>
    {/if}

    {#if store.error}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex items-center justify-between gap-3">
          {store.error}
          <Button size="sm" variant="outline" onclick={() => store.load()}>{m.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if idleSummary(store.devices)}
      <Alert data-testid="idle-summary"><AlertDescription>{idleSummary(store.devices)}</AlertDescription></Alert>
    {/if}

    {#if !store.loaded && store.loading}
      <div class="grid gap-2" role="status" aria-label={m.loading}>
        {#each [0, 1, 2] as n (n)}<Skeleton class="h-12 w-full" />{/each}
      </div>
    {:else if store.loaded && store.devices.length === 0}
      <EmptyState icon={DeviceTabletIcon} title={m.emptyTitle} description={m.empty}>
        {#snippet action()}
          {#if store.outlets.length > 0}<Button variant="outline" onclick={openPairing}><PlusIcon aria-hidden="true" />{m.newCode}</Button>{/if}
        {/snippet}
      </EmptyState>
    {:else if store.devices.length > 0}
      <div class="overflow-x-auto rounded-xl border border-border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{m.table.code}</TableHead>
              <TableHead>{m.table.name}</TableHead>
              <TableHead>{m.table.outlet}</TableHead>
              <TableHead>{m.table.lastSeen}</TableHead>
              <TableHead>{m.table.pending}</TableHead>
              <TableHead>{m.table.status}</TableHead>
              <TableHead class="text-end">{m.table.actions}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each store.devices as device (device.id)}
              <TableRow data-testid="device-row" class={device.status === "revoked" ? "opacity-60" : ""}>
                <TableCell class="font-mono text-sm font-medium">{device.code}</TableCell>
                <TableCell>
                  <p>{device.name}</p>
                  {#if device.role !== "cashier"}
                    <p class="mt-1 text-xs text-muted-foreground" data-testid="device-role">{m.roles[device.role]}</p>
                  {/if}
                  {#if device.idle}
                    <p class="mt-1 max-w-80 text-xs text-muted-foreground" data-testid="device-idle-notice">{idleNotice(device, store.idleAfterDays, now)}</p>
                  {/if}
                  {#if reinstalledNotice(device, store.devices)}
                    <p class="mt-1 max-w-80 text-xs text-muted-foreground" data-testid="device-reinstalled-notice">{reinstalledNotice(device, store.devices)}</p>
                  {/if}
                </TableCell>
                <TableCell>{store.outletName(device.outlet_id)}</TableCell>
                <TableCell>{lastSeenText(device.last_seen_at, now)}</TableCell>
                <TableCell class={device.pending_mutations > 0 ? "font-medium text-foreground" : "text-muted-foreground"}>{pendingText(device)}</TableCell>
                <TableCell>
                  <div class="flex flex-wrap gap-1">
                    <Badge variant={device.status === "revoked" ? "secondary" : "success"}>{device.status === "revoked" ? m.table.revoked : m.table.active}</Badge>
                    {#if device.idle}<Badge variant="warning" data-testid="device-idle">{m.idle.badge}</Badge>{/if}
                    {#if device.replaced_by_device_id}<Badge variant="warning" data-testid="device-reinstalled">{m.reinstalled.badge}</Badge>{/if}
                  </div>
                </TableCell>
                <TableCell class="text-end">
                  {#if device.status === "active"}
                    <Button size="sm" variant="ghost" onclick={() => askRevoke(device)} aria-label={`${m.table.revoke} ${device.code}`}>{m.table.revoke}</Button>
                  {/if}
                </TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
    {/if}
  {/if}
</main>

<Dialog bind:open={pairOpen} onOpenChange={(open) => { if (!open) closePairing(); }}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{m.pairing.title}</DialogTitle>
      <DialogDescription>{code ? m.pairing.howTo : m.pairing.intro}</DialogDescription>
    </DialogHeader>

    {#if pairError}
      <Alert variant="destructive" role="alert"><AlertDescription>{pairError}</AlertDescription></Alert>
    {/if}

    {#if code}
      <div class="grid justify-items-center gap-2 rounded-lg border border-border bg-card p-6">
        <p class="text-xs text-muted-foreground">{m.pairing.yourCode}</p>
        <p class="font-mono text-[44px] font-semibold tracking-[0.12em]" data-testid="pairing-code" aria-label={code.code.split("").join(" ")}>{groupCode(code.code)}</p>
        {#if expired}
          <p class="text-sm text-destructive" role="status">{m.pairing.expired}</p>
        {:else}
          <p class="text-sm text-foreground-2" data-testid="pairing-left">{fill(m.pairing.validFor, { time: countdown(left) })}</p>
          <p class="text-xs text-muted-foreground">{fill(m.pairing.validUntil, { clock: clockOf(code.expires_at) })}</p>
        {/if}
      </div>
    {:else if store.outlets.length > 1}
      <label class="grid gap-1 text-sm">
        {m.outlet}
        <select
          class="h-10 rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring"
          bind:value={pairOutlet}
        >
          {#each store.outlets as outlet (outlet.id)}
            <option value={outlet.id}>{outlet.name}</option>
          {/each}
        </select>
      </label>
    {:else if store.outlets[0]}
      <p class="text-sm">{m.outlet}: <span class="font-medium">{store.outlets[0].name}</span></p>
    {/if}
    {#if !code}
      <!-- Almost every tablet is a cashier: the role (customer display, queue display, kiosk, kitchen) stays folded. -->
      <details class="grid gap-3 text-sm" data-testid="pairing-more" open={pairRole !== "cashier"}>
        <summary class="w-fit cursor-pointer font-medium text-primary-strong hover:text-primary-hover">{m.pairing.moreOptions}</summary>
        <div class="mt-3 grid gap-3">
        <label class="grid gap-1 text-sm">
          {m.pairing.role}
          <select
            class="h-10 rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring"
            bind:value={pairRole}
            data-testid="pairing-role"
          >
            {#each PAIRABLE_ROLES as r (r)}
              <option value={r}>{m.roles[r]}</option>
            {/each}
          </select>
          <span class="text-xs text-muted-foreground">{m.pairing.roleHint}</span>
        </label>
        {#if pairRole === "kiosk"}
          <label class="grid gap-1 text-sm">
            {m.pairing.exitPin}
            <input
              class="h-10 rounded-md border border-input bg-card px-3 font-mono text-sm tracking-[0.3em] text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring"
              type="password"
              inputmode="numeric"
              autocomplete="off"
              maxlength="6"
              pattern="[0-9]{6}"
              bind:value={pairPin}
              data-testid="pairing-exit-pin"
            />
            <span class="text-xs text-muted-foreground">{m.pairing.exitPinHint}</span>
          </label>
        {/if}
        </div>
      </details>
    {/if}

    <DialogFooter>
      {#if code}
        {#if expired}<Button variant="outline" onclick={createCode} disabled={pairing}>{m.pairing.again}</Button>{/if}
        <Button onclick={closePairing}>{m.pairing.done}</Button>
      {:else}
        <Button variant="outline" onclick={closePairing}>{m.pairing.cancel}</Button>
        <Button onclick={createCode} disabled={pairing || !pairOutlet || !pinOk}>{pairing ? m.pairing.creating : m.pairing.create}</Button>
      {/if}
    </DialogFooter>
  </DialogContent>
</Dialog>

<Dialog bind:open={revokeOpen}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{fill(m.revokeDialog.title, { name: revoking?.name ?? "", code: revoking?.code ?? "" })}</DialogTitle>
      <DialogDescription>{m.revokeDialog.body}</DialogDescription>
    </DialogHeader>
    {#if revokeError}
      <Alert variant="destructive" role="alert"><AlertDescription>{revokeError}</AlertDescription></Alert>
    {/if}
    <DialogFooter>
      <Button variant="outline" onclick={() => (revokeOpen = false)}>{m.revokeDialog.cancel}</Button>
      <Button variant="destructive" disabled={working} onclick={revoke}>{m.revokeDialog.confirm}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
