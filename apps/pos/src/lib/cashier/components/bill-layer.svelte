<script lang="ts">
// Everything open bills add to the sale screen (CORE-14, 15, 23): the list, the label and reason prompts, void,
// split, the "unsaved changes" question and the server's answers. The page calls the exported functions from its
// buttons; rules live in engine-bills.ts. Supervisor PINs go through the page's one approval dialog.
import { VOID_LINE_PERMISSION, VOID_ORDER_PERMISSION } from "@pos/sync";
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import WarningCircleIcon from "phosphor-svelte/lib/WarningCircle";
import XIcon from "phosphor-svelte/lib/X";
import { fill, messages } from "#lib";
import type { StreamState } from "../../api/stream";
import type { ApprovalGrant, ApprovalNeed } from "../approval";
import { nextBillName } from "../bill-names";
import type { CashierEngine, CashierState } from "../engine";
import type { VoidReason } from "../engine-bills";
import { announceBillSaved, billHooks } from "../module-host.svelte";
import { billDirty, MAX_LABEL } from "../openbill";
import type { BillNotice } from "../openbill-repo";
import type { QrisFlow } from "../qris";
import Lazy from "./lazy.svelte";

const m = messages.kasir.bills;

interface Props {
  engine: CashierEngine;
  s: CashierState;
  deviceId: string;
  online: boolean;
  live: StreamState;
  /** Dynamic QRIS (CORE-17) for part payments; null when the device has no connection to the server. */
  qris?: QrisFlow | null;
  askApproval: (need: Omit<ApprovalNeed, "actorId">, text: string) => Promise<ApprovalGrant | null>;
}

let { engine, s, deviceId, online, live, qris = null, askApproval }: Props = $props();

type Prompt = "label" | "rename" | "reason" | null;
let listOpen = $state(false);
let prompt = $state<Prompt>(null);
let voiding = $state<{ lineId: string | null; name: string } | null>(null);
let splitOpen = $state(false);
/** What to do once unsaved changes are answered: open another bill, or just close this one. */
let unsaved = $state<{ next: string | null } | null>(null);

const cart = $derived(s.cart);
const label = $derived(cart?.open?.label ?? "");

export function openList(): void {
  listOpen = true;
}
export function startSave(): void {
  if (cart?.open) {
    void send();
    return;
  }
  // A module (tables) may know the label already: then "Simpan" is one tap, with no typing.
  const hint = cart ? billHooks.labelFor?.(cart.id) : null;
  if (!hint) {
    prompt = "label";
    return;
  }
  // Saved without typing; if the server-side rules refuse it (a discount on the cart), ask the usual way.
  void saveAs(hint).then((problem) => {
    if (problem !== null) prompt = "label";
  });
}
export function startRename(): void {
  prompt = "rename";
}
export function voidLine(lineId: string): void {
  const line = cart?.lines.find((l) => l.id === lineId);
  if (line) voiding = { lineId, name: line.product_name };
}
export function startVoidOrder(): void {
  voiding = { lineId: null, name: label };
}
export function startSplit(): void {
  splitOpen = true;
}
export async function requestClose(): Promise<void> {
  if ((await engine.closeBill()) === "unsaved") unsaved = { next: null };
}

async function pick(id: string): Promise<void> {
  if ((await engine.openBill(id)) === "unsaved") unsaved = { next: id };
}

async function send(reason = ""): Promise<string | null> {
  let r = await engine.sendBill(reason);
  if (r === "needs_reason") {
    prompt = "reason";
    return null;
  }
  if (r === "needs_approval" || r === "expired") {
    const grant = await askApproval({ permission: VOID_LINE_PERMISSION }, m.approvalDecrease);
    if (!grant) return null;
    r = await engine.sendBill(reason, grant);
  }
  if (r === "ok" || r === "nothing") {
    prompt = null;
    if (unsaved?.next) await engine.openBill(unsaved.next);
    unsaved = null;
    return null;
  }
  return r === "failed" ? m.failed : null;
}

/** Save the cart on screen as an open bill; the answer is a text to show, or null when it is saved. */
async function saveAs(text: string): Promise<string | null> {
  const id = cart?.id;
  const r = await engine.saveBill(text);
  if (r === "ok") {
    prompt = null;
    if (id) announceBillSaved(id);
    return null;
  }
  return r === "invalid_label"
    ? m.labelRequired
    : r === "has_discount"
      ? m.hasDiscount
      : r === "empty"
        ? m.empty_cart
        : m.failed;
}

async function submitPrompt(text: string): Promise<string | null> {
  if (prompt === "label") return saveAs(text);
  if (prompt === "rename") {
    if (!engine.renameBill(text)) return m.labelRequired;
    prompt = null;
    return null;
  }
  return send(text);
}

async function doVoid(reason: VoidReason, note: string) {
  const input = { lineIds: voiding?.lineId ? [voiding.lineId] : undefined, reason, note };
  const r = await engine.voidBill(input);
  if (r !== "needs_approval" && r !== "expired") return r;
  const whole = !voiding?.lineId;
  const grant = await askApproval(
    { permission: whole ? VOID_ORDER_PERMISSION : VOID_LINE_PERMISSION },
    whole ? m.approvalVoid : m.approvalVoidLine,
  );
  return grant ? engine.voidBill(input, grant) : r;
}

async function answerUnsaved(save: boolean): Promise<void> {
  const then = unsaved?.next ?? null;
  if (save) {
    await send();
    return;
  }
  unsaved = null;
  await engine.closeBill(true);
  if (then) await engine.openBill(then);
}

function noticeText(n: BillNotice): string {
  const name = s.bills.find((b) => b.id === n.order_id)?.label ?? m.notices.unknown;
  const kind = m.kinds[n.type] ?? n.type;
  return fill(m.notices[n.kind], { name, kind });
}
</script>

{#if s.billNotices.length > 0}
  <div class="fixed end-4 top-20 z-40 grid w-[min(420px,calc(100vw-2rem))] gap-2" data-testid="bill-notices">
    {#each s.billNotices.slice(-3) as n (n.id)}
      <p class="flex items-start gap-2 rounded-lg border border-transparent bg-warning-soft px-3 py-2 text-[13px] text-warning-text" role="status">
        <WarningCircleIcon aria-hidden="true" class="mt-0.5 size-5 shrink-0" weight="fill" />
        <span class="flex-1">{noticeText(n)}</span>
        <button type="button" class="grid size-[44px] shrink-0 place-items-center rounded-md hover:bg-accent" aria-label={m.notices.dismiss} onclick={() => engine.dismissBillNotice(n.id)}><XIcon aria-hidden="true" class="size-4" /></button>
      </p>
    {/each}
  </div>
{/if}

<Lazy
  load={() => import("./open-bills-dialog.svelte")}
  when={listOpen}
  props={{
    get open() {
      return listOpen;
    },
    set open(v) {
      listOpen = v;
    },
    bills: s.bills,
    deviceId,
    currentId: cart?.open ? cart.id : null,
    online,
    live,
    onpick: pick,
  }}
/>

<Lazy
  load={() => import("./text-prompt-dialog.svelte")}
  when={prompt !== null}
  props={{
    open: prompt !== null,
    title: prompt === "reason" ? m.reasonTitle : prompt === "rename" ? m.renameTitle : m.saveTitle,
    lead: prompt === "reason" ? m.reasonLead : m.saveLead,
    label: prompt === "reason" ? m.reasonField : m.labelField,
    placeholder: prompt === "reason" ? m.reasonPlaceholder : m.labelPlaceholder,
    confirm: prompt === "reason" ? m.reasonConfirm : prompt === "rename" ? m.renameConfirm : m.saveConfirm,
    cancel: m.cancel,
    initial: prompt === "rename" ? label : prompt === "label" && cart ? (billHooks.labelFor?.(cart.id) ?? nextBillName(s.bills.map((b) => b.label))) : "",
    maxlength: MAX_LABEL,
    testid: prompt === "reason" ? "bill-reason" : "bill-label",
    onsubmit: submitPrompt,
    onclose: () => (prompt = null),
  }}
/>

<Lazy
  load={() => import("./void-dialog.svelte")}
  when={voiding !== null}
  props={{
    open: voiding !== null,
    title: voiding?.lineId ? fill(messages.kasir.voids.titleLine, { name: voiding.name }) : fill(messages.kasir.voids.titleOrder, { name: voiding?.name ?? "" }),
    onvoid: doVoid,
    onclose: () => (voiding = null),
  }}
/>

{#if cart?.open}
  <Lazy
    load={() => import("./split-dialog.svelte")}
    when={splitOpen}
    props={{
      open: splitOpen,
      cart,
      methods: s.paymentMethods,
      dirty: billDirty(cart),
      onsplit: (a, n) => engine.splitBill(a, n),
      onpart: (method, amount, tendered, ref) => engine.payPart(method, amount, tendered, ref),
      qris,
      online,
      onqris: (method, c) => engine.payPart(method, c.amount, c.amount, "", c.intent_id),
      onpayrest: () => engine.startPay(),
      onclose: () => (splitOpen = false),
    }}
  />
{/if}

<Dialog.Root open={unsaved !== null} onOpenChange={(o) => !o && (unsaved = null)}>
  <Dialog.Content showCloseButton={false} class="sm:max-w-[460px]" data-testid="bill-unsaved">
    <Dialog.Header>
      <Dialog.Title>{m.unsavedTitle}</Dialog.Title>
      <Dialog.Description>{m.unsavedBody}</Dialog.Description>
    </Dialog.Header>
    <Dialog.Footer class="gap-2">
      <Button variant="ghost" class="h-[48px]" onclick={() => (unsaved = null)}>{m.cancel}</Button>
      <Button variant="outline" class="h-[48px]" data-testid="bill-discard" onclick={() => answerUnsaved(false)}>{m.discard}</Button>
      <Button class="h-[48px]" data-testid="bill-save-now" onclick={() => answerUnsaved(true)}>{m.saveNow}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>

{#if cart?.open && (cart.open.paid_total > 0)}
  <span class="sr-only" role="status">{fill(m.paid, { amount: formatIDR(cart.open.paid_total) })}</span>
{/if}
