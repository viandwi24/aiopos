<script lang="ts">
// K1 without a code (US-013): the owner signs in on this tablet, picks the business and outlet, and the tablet is
// paired as the outlet's first cashier device. The owner session ends right after (the tablet keeps only the
// device token). The calls are in lib/api/enroll.ts; this screen never sees HTTP.
import { SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { onDestroy, onMount } from "svelte";
import { pasang } from "#lib/messages/pasang.js";
import type {
  EnrollFailure,
  OwnerBusiness,
  OwnerEnrollment,
  OwnerOutlet,
  PinFailure,
  SignInFailure,
} from "../api/enroll";
import type { PairOutcome } from "../api/pair";
import type { DevicePlatform } from "./platform";

const m = pasang.owner;

interface Props {
  enrollment: OwnerEnrollment;
  deviceName: string;
  platform: DevicePlatform;
  /** Save the pairing and move on; false when saving failed. */
  onpaired: (outcome: Extract<PairOutcome, { ok: true }>) => Promise<boolean>;
}

let { enrollment, deviceName, platform, onpaired }: Props = $props();

let login = $state("");
let password = $state("");
let busy = $state(false);
let error = $state<string | null>(null);
let businesses = $state<OwnerBusiness[] | null>(null);
let businessId = $state<string | null>(null);
let outlets = $state<OwnerOutlet[] | null>(null);
let outletId = $state<string | null>(null);
// The owner's own PIN, so the cashier PIN screen lists them as soon as the tablet syncs (flows F1 step 5).
// Asked only when the account has none yet; set before pairing, so a failed pairing never loses a token.
const PIN_LEN = 6;
let pin = $state("");
let pin2 = $state("");
let pinKnown = $state<"yes" | "no" | "unknown">("no");
let pinSaved = $state(false);

// A session an earlier closed screen could not end is ended now; leaving the screen ends this one too.
onMount(() => void enrollment.clearStale());
onDestroy(() => void enrollment.signOut());

const business = $derived(businesses?.find((b) => b.id === businessId) ?? null);
const needsPin = $derived(pinKnown === "no" && !pinSaved);
const digits = (v: string) => v.replace(/\D/g, "").slice(0, PIN_LEN);
const pinMismatch = $derived(pin2.length === PIN_LEN && pin !== pin2);
const pinReady = $derived(pinKnown !== "unknown" && (!needsPin || (pin.length === PIN_LEN && pin === pin2)));

const fail = (r: SignInFailure | EnrollFailure | PinFailure | string) =>
  (m.errors as Record<string, string>)[r] ?? m.errors.unexpected;

async function signIn(): Promise<void> {
  if (busy || login.trim() === "" || password === "") return;
  busy = true;
  error = null;
  const r = await enrollment.signIn(login.trim(), password);
  password = "";
  busy = false;
  if (!r.ok) {
    error = fail(r.reason);
    return;
  }
  businesses = r.businesses;
  if (r.businesses.length === 1) await pickBusiness(r.businesses[0].id);
}

async function pickBusiness(id: string): Promise<void> {
  businessId = id;
  outlets = null;
  outletId = null;
  pin = "";
  pin2 = "";
  pinSaved = false; // a PIN saved for another business does not cover this one
  pinKnown = "no";
  busy = true;
  error = null;
  const r = await enrollment.outlets(id);
  busy = false;
  if (!r.ok) {
    error = fail(r.reason);
    return;
  }
  outlets = r.outlets;
  if (r.outlets.length === 1) outletId = r.outlets[0].id;
  await checkPin();
}

async function checkPin(): Promise<void> {
  const memberId = business?.memberId;
  if (!businessId || !memberId) {
    pinKnown = "unknown";
    return;
  }
  busy = true;
  pinKnown = await enrollment.hasPin(businessId, memberId);
  busy = false;
}

async function enroll(): Promise<void> {
  if (busy || !businessId || !outletId) return;
  busy = true;
  error = null;
  if (needsPin) {
    const memberId = business?.memberId;
    if (!memberId) {
      busy = false;
      error = m.errors.unexpected;
      return;
    }
    const saved = await enrollment.setPin(businessId, memberId, pin);
    if (!saved.ok) {
      busy = false;
      error = fail(
        saved.reason === "length" ? "pin_length" : saved.reason === "taken" ? "pin_taken" : saved.reason,
      );
      return;
    }
    pinSaved = true;
    pin = "";
    pin2 = "";
  }
  const r = await enrollment.enroll(businessId, {
    outlet_id: outletId,
    name: deviceName.trim() || "Tablet kasir",
    platform,
  });
  if (!r.ok) {
    busy = false;
    error = fail(r.reason);
    return;
  }
  await enrollment.signOut();
  if (!(await onpaired(r))) {
    busy = false;
    error = pasang.errors.save;
  }
}
</script>

<section class="grid gap-4" data-testid="owner-enroll">
  <header class="grid gap-1">
    <h2 class="text-[17px] font-semibold">{m.title}</h2>
    <p class="text-[14px] text-foreground-2">{m.lead}</p>
  </header>
  {#if businesses === null}
    <form class="grid gap-3" onsubmit={(e) => { e.preventDefault(); void signIn(); }}>
      <label class="grid gap-1.5">
        <span class="text-[13px] text-foreground-2">{m.login}</span>
        <Input bind:value={login} autocomplete="username" disabled={busy} data-no-scan data-testid="owner-login" />
      </label>
      <label class="grid gap-1.5">
        <span class="text-[13px] text-foreground-2">{m.password}</span>
        <Input type="password" bind:value={password} autocomplete="current-password" disabled={busy} data-no-scan data-testid="owner-password" />
      </label>
      <Button type="submit" size="lg" disabled={busy || login.trim() === "" || password === ""} data-testid="owner-signin">{busy ? m.signingIn : m.signIn}</Button>
    </form>
  {:else if businesses.length === 0}
    <Alert variant="warning"><AlertDescription>{m.noBusiness}</AlertDescription></Alert>
  {:else}
    {#if businesses.length > 1}
      <div class="grid gap-1.5">
        <span class="text-[13px] text-foreground-2">{m.business}</span>
        <SegmentedControl class="w-full flex-wrap [&>button]:flex-1" options={businesses.map((b) => ({ value: b.id, label: b.name }))} value={businessId} label={m.business} onchange={(id) => void pickBusiness(id)} />
      </div>
    {/if}
    {#if outlets !== null}
      {#if outlets.length === 0}
        <Alert variant="warning"><AlertDescription>{m.noOutlet}</AlertDescription></Alert>
      {:else}
        <div class="grid gap-1.5">
          <span class="text-[13px] text-foreground-2">{m.outlet}</span>
          <SegmentedControl class="w-full flex-wrap [&>button]:flex-1" options={outlets.map((o) => ({ value: o.id, label: `${o.name} (${o.code})` }))} value={outletId} label={m.outlet} testid="owner-outlet" onchange={(id) => (outletId = id)} />
        </div>
        {#if needsPin}
          <div class="grid gap-2 rounded-md border border-border p-3" data-testid="owner-pin">
            <span class="text-[14px] font-medium">{m.pin.title}</span>
            <p class="text-[13px] text-foreground-2">{m.pin.lead}</p>
            <label class="grid gap-1.5">
              <span class="text-[13px] text-foreground-2">{m.pin.label}</span>
              <Input type="password" inputmode="numeric" autocomplete="off" maxlength={PIN_LEN} value={pin} oninput={(e) => (pin = digits(e.currentTarget.value))} disabled={busy} data-no-scan data-testid="owner-pin-1" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-[13px] text-foreground-2">{m.pin.again}</span>
              <Input type="password" inputmode="numeric" autocomplete="off" maxlength={PIN_LEN} value={pin2} oninput={(e) => (pin2 = digits(e.currentTarget.value))} disabled={busy} data-no-scan data-testid="owner-pin-2" />
            </label>
            {#if pinMismatch}
              <p class="text-[13px] text-destructive-text" role="alert">{m.pin.mismatch}</p>
            {/if}
          </div>
        {:else if pinKnown === "unknown"}
          <p class="text-[13px] text-foreground-2" role="alert" data-testid="owner-pin-unknown">{m.pin.unknown}</p>
          <Button variant="outline" size="lg" disabled={busy} data-testid="owner-pin-retry" onclick={() => void checkPin()}>{m.pin.retry}</Button>
        {:else if pinKnown === "yes"}
          <p class="text-[13px] text-foreground-2" data-testid="owner-pin-known">{m.pin.known}</p>
        {/if}
        <Button size="lg" disabled={busy || !outletId || !pinReady} data-testid="owner-enroll-submit" onclick={() => void enroll()}>{busy ? m.enrolling : m.enroll}</Button>
      {/if}
    {/if}
  {/if}
  {#if error}
    <Alert variant="destructive" data-testid="owner-error"><AlertDescription>{error}</AlertDescription></Alert>
  {/if}
</section>
