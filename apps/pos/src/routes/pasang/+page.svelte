<script lang="ts">
import type { LocalStore } from "@pos/sync";
import { Numpad } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { onMount } from "svelte";
import { fill, messages } from "#lib";
import { pasang } from "#lib/messages/pasang.js";
import { goto } from "$app/navigation";
import { API_BASE_URL } from "../../lib/api/base-url";
import { makeOwnerClient, OwnerEnrollment } from "../../lib/api/enroll";
import {
  CODE_LENGTH,
  makePublicClient,
  type PairFailure,
  type PairOutcome,
  pairDevice,
} from "../../lib/api/pair";
import { openCashierStore } from "../../lib/cashier/store";
import type { DeviceIdentity } from "../../lib/cashier/types";
import { currentInstallEnv, needsHomeScreen } from "../../lib/device/install";
import OwnerEnroll from "../../lib/device/owner-enroll.svelte";
import { currentPlatform } from "../../lib/device/platform";
import { type DeviceState, deviceState, readIdentity, savePairing } from "../../lib/device/storage";
import { rolePath } from "../../lib/roles/role";

const m = pasang;
const h = messages.perangkat.homeScreen;

let store = $state<LocalStore | null>(null);
let device = $state<DeviceState | null>(null);
let identity = $state<DeviceIdentity | null>(null);
let failed = $state(false);
// iPad and iPhone: pairing waits until the app is opened from the Home Screen (issue #128).
let homeScreen = $state(false);

let code = $state("");
let name = $state(m.name.fallback);
let busy = $state(false);
let error = $state<string | null>(null);
// US-013: the owner's own tablet becomes K1 without a code.
let ownerMode = $state(false);
let enrollment = $state.raw<OwnerEnrollment | null>(null);

function useOwner(on: boolean): void {
  ownerMode = on;
  error = null;
  enrollment = on ? new OwnerEnrollment(makeOwnerClient(API_BASE_URL)) : null;
}

async function enrolled(outcome: Extract<PairOutcome, { ok: true }>): Promise<boolean> {
  if (!store) return false;
  try {
    await savePairing(store, { identity: outcome.identity, token: outcome.token });
  } catch {
    return false;
  }
  await goto("/kasir");
  return true;
}

const filled = $derived(code.length);
const ready = $derived(code.length === CODE_LENGTH && name.trim() !== "" && !busy);

onMount(() => {
  homeScreen = needsHomeScreen(currentInstallEnv());
  openCashierStore().then(
    async (s) => {
      store = s;
      device = await deviceState(s);
      identity = (await readIdentity(s)) ?? null;
    },
    () => {
      failed = true;
    },
  );
});

function message(reason: PairFailure, retryAfter?: number): string {
  const e = m.errors;
  switch (reason) {
    case "invalid":
      return e.invalid;
    case "expired":
      return e.expired;
    case "used":
      return e.used;
    case "limit":
      return e.limit;
    case "too_many":
      return retryAfter ? fill(e.tooManyIn, { minutes: Math.max(1, Math.ceil(retryAfter / 60)) }) : e.tooMany;
    case "offline":
      return e.offline;
    case "server":
      return e.server;
    default:
      return e.unexpected;
  }
}

async function submit(): Promise<void> {
  if (!ready || !store) return;
  busy = true;
  error = null;
  const outcome = await pairDevice(makePublicClient(API_BASE_URL), {
    code,
    name: name.trim(),
    platform: currentPlatform(),
  });
  if (!outcome.ok) {
    error = message(outcome.reason, outcome.retryAfter);
    // A code the server named wrong, old or used cannot be fixed by editing it; the other failures keep it.
    if (["invalid", "expired", "used"].includes(outcome.reason)) code = "";
    busy = false;
    return;
  }
  try {
    await savePairing(store, {
      identity: outcome.identity,
      token: outcome.token,
      ...(outcome.exitPinHash ? { exitPinHash: outcome.exitPinHash } : {}),
    });
  } catch {
    error = m.errors.save;
    code = "";
    busy = false;
    return;
  }
  await goto(rolePath(outcome.identity.role));
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

{#if failed}
  <main class="grid min-h-dvh place-items-center p-6 text-foreground-2" role="alert">{messages.kasir.error}</main>
{:else if device === null}
  <main class="grid min-h-dvh place-items-center p-6 text-foreground-2" role="status">{m.loading}</main>
{:else if device === "paired" && identity}
  <main class="mx-auto grid max-w-md gap-3 p-6" data-testid="already-paired">
    <h1 class="text-[22px] font-semibold">{m.paired.title}</h1>
    <p class="text-[15px] text-foreground-2">
      {fill(m.paired.body, { outlet: identity.outlet_code, device: identity.device_code })}
    </p>
    <div class="flex flex-wrap gap-2">
      <Button href="/kasir">{m.paired.toKasir}</Button>
      <Button href="/perangkat" variant="outline">{messages.perangkat.info.title}</Button>
    </div>
  </main>
{:else if homeScreen}
  <main class="mx-auto grid max-w-md gap-4 p-6" data-testid="home-screen-guide">
    <h1 class="text-[22px] font-semibold">{h.title}</h1>
    <p class="text-[15px] text-foreground-2">{h.lead}</p>
    <Alert variant="warning"><AlertDescription>{h.why}</AlertDescription></Alert>
    <section class="grid gap-2">
      <h2 class="text-[15px] font-semibold">{h.stepsTitle}</h2>
      <ol class="grid list-decimal gap-1.5 pl-5 text-[15px]">
        {#each h.steps as step (step)}<li>{step}</li>{/each}
      </ol>
    </section>
  </main>
{:else}
  <main class="mx-auto grid max-w-md gap-5 p-6">
    <header class="grid gap-2">
      <h1 class="text-[22px] font-semibold">{m.title}</h1>
      <p class="text-[15px] text-foreground-2">{m.lead}</p>
    </header>

    {#if device === "revoked"}
      <Alert variant="destructive" data-testid="revoked">
        <AlertDescription><strong>{m.revoked.title}.</strong> {m.revoked.body}</AlertDescription>
      </Alert>
    {/if}

    {#if ownerMode && enrollment}
      <label class="grid gap-1.5">
        <span class="text-[13px] text-foreground-2">{m.name.label}</span>
        <Input bind:value={name} maxlength={60} data-no-scan data-testid="device-name" />
      </label>
      <OwnerEnroll {enrollment} deviceName={name} platform={currentPlatform()} onpaired={enrolled} />
      <Button variant="ghost" class="h-[48px]" onclick={() => useOwner(false)} data-testid="use-code">{m.owner.back}</Button>
    {:else}
    <form class="grid gap-5" onsubmit={(e) => { e.preventDefault(); void submit(); }}>
      <label class="grid gap-1.5">
        <span class="text-[13px] text-foreground-2">{m.name.label}</span>
        <Input bind:value={name} maxlength={60} disabled={busy} data-no-scan data-testid="device-name" />
        <span class="text-[13px] text-foreground-2">{m.name.hint}</span>
      </label>

      <div class="grid justify-items-center gap-3">
        <p class="self-start text-[13px] text-foreground-2">{m.code.label}</p>
        <div
          class="flex gap-2"
          role="img"
          aria-label={`${m.code.label}: ${fill(m.code.digits, { filled, total: CODE_LENGTH })}`}
          data-testid="code-boxes"
        >
          {#each Array.from({ length: CODE_LENGTH }, (_, i) => i) as i (i)}
            <span class="num grid h-14 w-11 place-items-center rounded-md border border-border bg-card text-[26px] font-semibold">
              {code[i] ?? ""}
            </span>
          {/each}
        </div>
        <Numpad
          bind:value={code}
          mode="pin"
          maxLength={CODE_LENGTH}
          disabled={busy}
          showSubmit={false}
          labels={{ group: m.code.pad }}
          onsubmit={() => void submit()}
        />
      </div>

      {#if error}
        <Alert variant="destructive" data-testid="pair-error"><AlertDescription>{error}</AlertDescription></Alert>
      {/if}

      <Button type="submit" size="lg" disabled={!ready}>{busy ? m.busy : m.submit}</Button>
    </form>
    {#if device !== "revoked"}
      <Button variant="ghost" class="h-[48px]" onclick={() => useOwner(true)} data-testid="use-owner">{m.owner.switch}</Button>
    {/if}
    {/if}
  </main>
{/if}
