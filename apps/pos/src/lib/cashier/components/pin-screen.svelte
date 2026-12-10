<script lang="ts">
import { Numpad } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import LockIcon from "phosphor-svelte/lib/Lock";
import { fill, messages } from "#lib";
import type { LockReason } from "../engine";
import { countdown } from "../pin/format";
import type { LoginResult } from "../pin/login";
import type { StaffChoice } from "../staff";

const m = messages.pin;

interface Props {
  staff: StaffChoice[];
  /** Why the screen is asking again (idle, removed), if it is. */
  reason?: LockReason | null;
  /** What to say when the list is empty. */
  empty?: "offline" | "waiting" | "none";
  /** Sign in, or (approval dialog) check a supervisor's PIN; `not_allowed`: right PIN, no right to approve. */
  onsignin: (staffId: string, pin: string) => Promise<LoginResult | { ok: false; reason: "not_allowed" }>;
}

let { staff, reason = null, empty = "waiting", onsignin }: Props = $props();

let selectedId = $state<string | null>(null);
let pin = $state("");
let busy = $state(false);
let error = $state<string | null>(null);
let now = $state(Date.now());

const selected = $derived(staff.find((s) => s.id === selectedId) ?? null);
const isLocked = (s: StaffChoice) => s.locked_until !== null && s.locked_until > now;
const anyLocked = $derived(staff.some(isLocked));
const selectedLocked = $derived(selected ? isLocked(selected) : false);

// A person removed by sync while the pad is open: back to the names.
$effect(() => {
  if (selectedId && !selected) {
    selectedId = null;
    pin = "";
  }
});

// The lock countdown ticks only while someone is locked.
$effect(() => {
  if (!anyLocked) return;
  now = Date.now();
  const t = setInterval(() => (now = Date.now()), 1000);
  return () => clearInterval(t);
});

// The last digit checks the PIN; no extra tap.
$effect(() => {
  if (selected && !busy && !selectedLocked && pin.length === selected.pin_length) void submit();
});

function choose(s: StaffChoice) {
  selectedId = s.id;
  pin = "";
  error = null;
}

function back() {
  selectedId = null;
  pin = "";
  error = null;
}

async function submit() {
  const who = selected;
  if (!who || busy) return;
  busy = true;
  error = null;
  let result: LoginResult | { ok: false; reason: "not_allowed" };
  try {
    result = await onsignin(who.id, pin);
  } finally {
    busy = false;
    pin = "";
  }
  if (result.ok) return; // the screen moves on by itself
  now = Date.now();
  switch (result.reason) {
    case "wrong":
      error =
        result.remaining <= 1 ? m.errors.wrongLast : fill(m.errors.wrong, { remaining: result.remaining });
      break;
    case "locked":
      error = result.fresh
        ? m.errors.lockedNow
        : fill(m.errors.lockedStill, { name: who.display_name, time: countdown(result.until - now) });
      selectedId = null; // the names show who is locked
      break;
    case "unknown":
      error = m.errors.unknown;
      selectedId = null;
      break;
    case "unusable":
      error = m.errors.unusable;
      break;
    case "not_allowed":
      error = m.errors.notAllowed;
      selectedId = null;
      break;
    default:
      error = m.errors.unavailable;
  }
}
</script>

<div class="grid gap-4" data-testid="pin-screen">
  {#if reason}
    <Alert variant="warning" data-testid="pin-reason"><AlertDescription>{m.reasons[reason]}</AlertDescription></Alert>
  {/if}

  {#if selected}
    <div class="grid justify-items-center gap-3">
      <div class="flex w-full items-center gap-2">
        <Button variant="ghost" class="h-[48px] px-3 text-[15px]" onclick={back} disabled={busy} data-testid="pin-back">
          <ArrowLeftIcon aria-hidden="true" class="size-5" />{m.back}
        </Button>
      </div>
      <h2 class="text-[18px] font-semibold" data-testid="pin-who">{fill(m.pinTitle, { name: selected.display_name })}</h2>
      <div
        class="flex gap-2"
        role="img"
        aria-label={`${m.pinLabel}: ${fill(m.digits, { filled: pin.length, total: selected.pin_length })}`}
        data-testid="pin-dots"
      >
        {#each Array.from({ length: selected.pin_length }, (_, i) => i) as i (i)}
          <span class="grid h-12 w-10 place-items-center rounded-md border border-border bg-card text-[26px]" aria-hidden="true">{i < pin.length ? "•" : ""}</span>
        {/each}
      </div>
      {#if selectedLocked && selected.locked_until}
        <Alert variant="destructive" data-testid="pin-locked">
          <AlertDescription>{fill(m.errors.lockedStill, { name: selected.display_name, time: countdown(selected.locked_until - now) })}</AlertDescription>
        </Alert>
      {:else if busy}
        <p class="text-[14px] text-foreground-2" role="status">{m.checking}</p>
      {/if}
      <Numpad
        bind:value={pin}
        mode="pin"
        maxLength={selected.pin_length}
        disabled={busy || selectedLocked}
        showSubmit={false}
        labels={{ group: m.pad.group, clear: m.pad.clear, back: m.pad.back }}
      />
    </div>
  {:else if staff.length === 0}
    <div class="grid gap-1" data-testid="pin-empty">
      <p class="text-[17px] font-semibold">{m.empty.title}</p>
      <p class="text-[15px] text-foreground-2">{m.empty[empty]}</p>
    </div>
  {:else}
    <ul class="grid grid-cols-2 gap-2" aria-label={m.list}>
      {#each staff as s (s.id)}
        <li>
          <Button
            variant="outline"
            class="h-[64px] w-full justify-between gap-2 px-4 text-[16px]"
            onclick={() => choose(s)}
            data-testid="pin-staff"
          >
            <span class="truncate">{s.display_name}</span>
            {#if isLocked(s) && s.locked_until}
              <span class="flex shrink-0 items-center gap-1 text-[13px] text-destructive"><LockIcon aria-hidden="true" class="size-4" /><span class="num">{countdown(s.locked_until - now)}</span></span>
            {/if}
          </Button>
        </li>
      {/each}
    </ul>
  {/if}

  {#if error}
    <Alert variant="destructive" data-testid="pin-error"><AlertDescription>{error}</AlertDescription></Alert>
  {/if}
</div>
