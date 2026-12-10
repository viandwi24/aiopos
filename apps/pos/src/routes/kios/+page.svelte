<script lang="ts">
// Kiosk (PKG-02): self-order. Catalog from the local store (offline-capable), a cart, and one mutation,
// `kiosk.order.submit`, through the outbox: no `fetch` here. The order lands as an open bill for the cashier to
// accept; there is no payment on the kiosk. "Pesanan terkirim" shows only after the server said `applied`; a refusal
// is shown in words and the cart comes back. It goes back to the welcome screen after 20 s untouched, and leaves
// only with the exit PIN of this kiosk (the small "Petugas" button; it holds no staff rows). Docs: docs/specs/device-roles.md.

import { uuidv7 } from "@pos/sync";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { onMount } from "svelte";
import { peran } from "#lib/messages/peran.js";
import { goto } from "$app/navigation";
import { API_BASE_URL } from "../../lib/api/base-url";
import { makeSyncTransport } from "../../lib/api/sync-transport";
import PinScreen from "../../lib/cashier/components/pin-screen.svelte";
import { createPinVerifier } from "../../lib/cashier/pin/worker-client";
import { browserLocks, CashierRepository } from "../../lib/cashier/repository";
import type { StaffChoice } from "../../lib/cashier/staff";
import type { Catalog } from "../../lib/cashier/types";
import { activeModuleIds, MODULES_TABLE } from "../../lib/modules/active";
import { bootRole } from "../../lib/roles/boot";
import { KioskExit } from "../../lib/roles/exit";
import {
  type Counter,
  DONE_MS,
  EMPTY_CART,
  expired,
  type KioskCart,
  nextLabel,
  submitMutation,
} from "../../lib/roles/kiosk";
import KioskScreen from "../../lib/roles/kiosk-screen.svelte";
import {
  slow as isSlow,
  canSend as moduleOn,
  type Outcome,
  outcomeOf,
  rejectKey,
} from "../../lib/roles/kiosk-submit";
import { createSyncRunner, type SyncRunner } from "../../lib/sync/runner";

const m = peran.kiosk;
const COUNTER_META = "kiosk.counter";

let ready = $state(false);
let catalog = $state.raw<Catalog>({ categories: [], products: [] });
let cart = $state.raw<KioskCart>(EMPTY_CART);
let phase = $state<"welcome" | "menu" | "waiting" | "done">("welcome");
let notice = $state<string | null>(null);
let modules = $state.raw<string[]>([]);
let slow = $state(false);
let label = $state("");
let sending = $state(false);
let online = $state(true);
let staffOpen = $state(false);
let staff = $state.raw<StaffChoice[]>([]);
let lastTouch = Date.now();
let doneAt = 0;
let exitPin: KioskExit | null = null;
// The order sent and not yet answered: its id, the cart to give back if it is refused, the number to show.
let inflight: { id: string; cart: KioskCart; label: string; since: number } | null = null;
let touch = (): void => {
  lastTouch = Date.now();
};
let submit = async (): Promise<void> => {};

onMount(() => {
  let runner: SyncRunner | null = null;
  let timer: ReturnType<typeof setInterval> | undefined;
  let gone = false;
  void bootRole("kiosk").then(async (boot) => {
    if (gone) return;
    if (!boot.ok) {
      void goto(boot.to, { replaceState: true });
      return;
    }
    const { store, identity } = boot;
    const locks = browserLocks();
    const repo = new CashierRepository(store, locks);
    exitPin = new KioskExit(store, createPinVerifier(), { locks });
    const reload = async (): Promise<void> => {
      catalog = await repo.catalog();
      modules = activeModuleIds(await store.list(MODULES_TABLE).catch(() => []), new Date());
    };
    await reload();
    runner = await createSyncRunner(
      {
        store,
        onChanged: reload,
        onRevoked: () => void goto("/pasang", { replaceState: true }),
      },
      () =>
        makeSyncTransport({
          baseUrl: API_BASE_URL,
          readToken: boot.token,
          // The server's answer to the order decides what the customer sees (review P2).
          onAnswers: (answers) => {
            for (const a of answers) settle(a);
          },
        }),
    );
    runner?.subscribe((s) => {
      online = s.online;
    });
    runner?.start();
    submit = async () => {
      if (sending || cart.lines.length === 0) return;
      sending = true;
      try {
        const prev = (await store.getMeta<Counter>(COUNTER_META)) ?? null;
        const next = nextLabel(prev, identity.device_code, new Date());
        const id = uuidv7();
        await store.write({ mutations: [submitMutation(cart, id, next.label, identity.device_id)] });
        await store.setMeta(COUNTER_META, next.counter);
        inflight = { id, cart, label: next.label, since: Date.now() };
        notice = null;
        slow = false;
        cart = EMPTY_CART;
        phase = "waiting"; // "terkirim" only after `applied`
        runner?.kick();
      } finally {
        sending = false;
      }
    };
    ready = true;
    timer = setInterval(() => {
      const now = Date.now();
      if (phase === "waiting" && inflight) {
        const wait: Outcome = { kind: "waiting", label: inflight.label, since: inflight.since };
        slow = isSlow(wait, now);
      }
      if (phase === "done" && now - doneAt >= DONE_MS) phase = "welcome";
      else if (phase === "menu" && expired(lastTouch, now)) {
        cart = EMPTY_CART;
        phase = "welcome";
      }
    }, 1000);
  });
  return () => {
    gone = true;
    runner?.stop();
    if (timer) clearInterval(timer);
  };
});

// An answer of the server about the order on screen: success only for `applied`, else the words and the cart back.
function settle(a: Parameters<typeof outcomeOf>[0]): void {
  const waiting = inflight;
  if (!waiting) return;
  const out = outcomeOf(a, waiting.id, waiting.label);
  if (!out) return;
  inflight = null;
  if (out.kind === "applied") {
    label = out.label;
    phase = "done";
    doneAt = Date.now();
  } else if (out.kind === "rejected") {
    cart = waiting.cart;
    notice = m.rejects[rejectKey(out.code)];
    phase = "menu";
    lastTouch = Date.now();
  }
}

async function openStaff(): Promise<void> {
  staff = exitPin ? await exitPin.choices() : [];
  staffOpen = true;
}

// The exit: the right PIN of this kiosk leaves for the device page.
async function exit(_id: string, pin: string) {
  const result = exitPin ? await exitPin.attempt(pin) : ({ ok: false, reason: "unavailable" } as const);
  if (result.ok) void goto("/perangkat");
  return result;
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

{#if ready}
  <KioskScreen
    {catalog}
    {cart}
    {phase}
    {notice}
    canSend={moduleOn(modules) && online}
    {slow}
    {label}
    {sending}
    {online}
    ontouch={touch}
    onstart={() => {
      touch();
      phase = "menu";
    }}
    oncart={(next) => {
      touch();
      notice = null;
      cart = next;
    }}
    onsend={() => void submit()}
    onagain={() => {
      touch();
      phase = "menu";
    }}
    onstaff={() => void openStaff()}
  />
  <Dialog.Root bind:open={staffOpen}>
    <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[560px]" data-testid="kiosk-staff-dialog">
      <Dialog.Header>
        <Dialog.Title>{m.staffTitle}</Dialog.Title>
        <Dialog.Description>{m.staffLead}</Dialog.Description>
      </Dialog.Header>
      {#if staff.length === 0}
        <p class="py-4 text-[15px] text-foreground-2" role="status">{m.noExitPin}</p>
      {:else}
        <PinScreen {staff} empty="none" onsignin={exit} />
      {/if}
      <Dialog.Footer>
        <Button variant="outline" class="h-[48px]" onclick={() => (staffOpen = false)}>{m.staffBack}</Button>
      </Dialog.Footer>
    </Dialog.Content>
  </Dialog.Root>
{/if}
