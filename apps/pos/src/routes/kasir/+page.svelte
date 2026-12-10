<script lang="ts">
// K-04 sale screen, and the screens in front of it: one tab only (#132), loading, blocked (not paired, revoked,
// no settings), PIN (no one signed in or locked). Layout (DESIGN.md section 5): header, products (the rest of the
// width), cart on the right; only the product grid and the cart lines scroll. No fetch here: writes go through the
// engine to the outbox (apps/pos/AGENTS.md).

import { receiptUrl } from "@pos/contracts";
import { OVER_LIMIT_PERMISSION, REFUND_PERMISSION, uuidv7 } from "@pos/sync";
import { formatIDR } from "@pos/ui";
import { Slot } from "@pos/ui/modules";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import BarcodeIcon from "phosphor-svelte/lib/Barcode";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import CopyIcon from "phosphor-svelte/lib/Copy";
import DeviceTabletIcon from "phosphor-svelte/lib/DeviceTablet";
import GearSixIcon from "phosphor-svelte/lib/GearSix";
import MagnifyingGlassIcon from "phosphor-svelte/lib/MagnifyingGlass";
import ProhibitIcon from "phosphor-svelte/lib/Prohibit";
import WarningCircleIcon from "phosphor-svelte/lib/WarningCircle";
import XIcon from "phosphor-svelte/lib/X";
import { onMount } from "svelte";
import { fill, messages } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { WEB_BASE_URL } from "../../lib/api/web-url";
import { APPROVAL_PERM, type ApprovalGrant, type ApprovalNeed } from "../../lib/cashier/approval";
import { cameraSupported } from "../../lib/cashier/camera";
import { activeLines, totals as cartTotals } from "../../lib/cashier/cart";
import { type Cashier, openCashier } from "../../lib/cashier/cashier.svelte";
import { filterProducts } from "../../lib/cashier/catalog";
import BillBar from "../../lib/cashier/components/bill-bar.svelte";
import BillLayer from "../../lib/cashier/components/bill-layer.svelte";
import CartPanel from "../../lib/cashier/components/cart-panel.svelte";
import CashierHeader from "../../lib/cashier/components/cashier-header.svelte";
import CategoryTabs from "../../lib/cashier/components/category-tabs.svelte";
import CustomerBar from "../../lib/cashier/components/customer-bar.svelte";
import CustomerLayer from "../../lib/cashier/components/customer-layer.svelte";
import DemoPrinterPanel from "../../lib/cashier/components/demo-printer-panel.svelte";
import Lazy from "../../lib/cashier/components/lazy.svelte";
import PaymentDialog from "../../lib/cashier/components/payment-dialog.svelte";
import PinScreen from "../../lib/cashier/components/pin-screen.svelte";
import PrintBanner from "../../lib/cashier/components/print-banner.svelte";
import ProductGrid from "../../lib/cashier/components/product-grid.svelte";
import ShiftDialog, { type ShiftView } from "../../lib/cashier/components/shift-dialog.svelte";
import SyncIndicator from "../../lib/cashier/components/sync-indicator.svelte";
import TrainingBanner from "../../lib/cashier/components/training-banner.svelte";
import { kasbonView } from "../../lib/cashier/customers";
import {
  type DiscountInput,
  type DiscountTarget,
  discountBase,
  percentText,
  presetsFor,
} from "../../lib/cashier/discounts";
import type { RefundInput } from "../../lib/cashier/engine-refund";
import type { CartAction } from "../../lib/cashier/extensions";
import type { HistoryEntry } from "../../lib/cashier/history";
import { historyReceipt } from "../../lib/cashier/history";
import { findByMemberHash, memberHash, memberToken } from "../../lib/cashier/member-card";
import { CASH_METHOD } from "../../lib/cashier/methods";
import { GOOD, noticeText } from "../../lib/cashier/notice-text";
import { billDirty } from "../../lib/cashier/openbill";
import { buildReceipt, paperOf } from "../../lib/cashier/print/receipt";
import { attachScanner } from "../../lib/cashier/scan";
import type { StaffChoice } from "../../lib/cashier/staff";
import { type LeaseState, TabLease } from "../../lib/cashier/tab-lock";
import { canTrain } from "../../lib/cashier/training";
import { openTrainingCashier, type TrainingCashier } from "../../lib/cashier/training-cashier.svelte";
import type { PaymentMethod } from "../../lib/cashier/types";
import StaleQueueBanner from "../../lib/device/stale-queue-banner.svelte";
import { registry } from "../../lib/modules/index";
import ModuleScreens from "../../lib/modules/module-screens.svelte";

const m = messages.kasir;

let cashier = $state<Cashier | null>(null);
// Training mode (docs/specs/training-mode.md): `cashier` is the practice one while it runs; the real one waits here
// with its cart, its session and its sync untouched.
let realCashier = $state<Cashier | null>(null);
let training = $state.raw<TrainingCashier | null>(null);
let trainingAsk = $state(false);
let trainingBusy = $state(false);
let failed = $state(false);
// One active cashier tab per device (#132): only the tab that holds the lease runs the cashier.
let lease = $state.raw<TabLease | null>(null);
let leaseState = $state<LeaseState>("pending");
let cameraOpen = $state(false);
// Only the browser's own BarcodeDetector reads barcodes (no polyfill, decided by Arka on #78).
const canScan = cameraSupported();
let qtyOpen = $state(false);
let qtyLineId = $state<string | null>(null);
let variantProductId = $state<string | null>(null);
let menuOpen = $state(false);
let shiftOpen = $state(false);
let shiftStart = $state<ShiftView>("home");
let historyOpen = $state(false);
let queueOpen = $state(false);
let discountTarget = $state<DiscountTarget | null>(null);
let noteLater = $state(false);
// One approval dialog for every action that needs a supervisor PIN (CORE-07): discounts, cash out.
let approval = $state<{
  need: Omit<ApprovalNeed, "actorId">;
  text: string;
  resolve: (g: ApprovalGrant | null) => void;
} | null>(null);
let approvalChoices = $state<StaffChoice[]>([]);
let billLayer = $state<ReturnType<typeof BillLayer>>();
let customerLayer = $state<ReturnType<typeof CustomerLayer>>();
let kasbonError = $state<string | null>(null);
// Refund (CORE-24) of a paid order chosen in the history; the id stays the same across the approval.
let refunding = $state<{ entry: HistoryEntry; id: string } | null>(null);

const s = $derived(cashier?.state);
const sync = $derived(cashier?.syncState ?? null);
const emptyHint = $derived(
  sync === null ? "none" : sync.online ? (sync.lastSyncAt ? "none" : "waiting") : "offline",
);
$effect(() => {
  void cashier?.useLogo(s?.settings?.receipt?.logo_file_id ?? null);
});
const timeZone = $derived(s?.settings?.timezone ?? "Asia/Jakarta");
const engine = $derived(cashier?.engine);
const printing = $derived(cashier?.printState);
const paidOrder = $derived(s?.pay.sale ? (printing?.orders[s.pay.sale.order_id] ?? null) : null);
const cart = $derived(s?.cart ?? null);
const visible = $derived(s ? filterProducts(s.catalog.products, s.categoryId, s.query) : []);
const totals = $derived(cart ? cartTotals(cart) : null);
const inCart = $derived.by(() => {
  const map = new Map<string, number>();
  for (const l of cart ? activeLines(cart) : [])
    map.set(l.product_id, (map.get(l.product_id) ?? 0) + l.qty_milli);
  return map;
});
const qtyLine = $derived(cart?.lines.find((l) => l.id === qtyLineId && l.status === "active") ?? null);
const variantProduct = $derived(s?.catalog.products.find((p) => p.id === variantProductId) ?? null);
const shiftRequired = $derived(s?.settings?.shift_required ?? true);
const optionsProduct = $derived(
  s?.options ? (s.catalog.products.find((p) => p.id === s.options?.productId) ?? null) : null,
);
const discountLine = $derived(
  discountTarget && discountTarget !== "order"
    ? (cart?.lines.find((l) => l.id === (discountTarget as { line: string }).line) ?? null)
    : null,
);
const discountBaseAmount = $derived(cart && discountTarget ? (discountBase(cart, discountTarget) ?? 0) : 0);
const noteRequest = $derived(s?.noteRequests[0] ?? null);
const openBill = $derived(cart?.open ?? null);
const billActions = $derived.by(() => {
  if (!cart || !s) return [];
  const has = activeLines(cart).length > 0;
  const list: CartAction[] = [
    {
      id: "bills",
      label: s.bills.length > 0 ? fill(m.bills.openCount, { count: s.bills.length }) : m.bills.open,
      onselect: () => billLayer?.openList(),
    },
    {
      id: "save",
      label: openBill ? m.bills.sendBill : m.bills.save,
      disabled: !has,
      onselect: () => billLayer?.startSave(),
    },
  ];
  if (openBill)
    list.push(
      { id: "split", label: m.bills.split, disabled: !has, onselect: () => billLayer?.startSplit() },
      { id: "void", label: m.bills.voidBill, disabled: false, onselect: () => billLayer?.startVoidOrder() },
    );
  return list;
});
// The receipt preview on the paid screen is built from the same data the printer gets.
const receipt = $derived(
  s?.pay.step === "done" && s.pay.sale && cart && s.settings
    ? buildReceipt({
        cart,
        sale: s.pay.sale,
        settings: s.settings,
        cashierName: s.cashierName,
        receiptUrl: s.pay.sale.receipt_token ? receiptUrl(WEB_BASE_URL, s.pay.sale.receipt_token) : undefined,
      })
    : null,
);
const kasbon = $derived(
  s && cart ? kasbonView(s.customers, s.kasbon, cart.customer, new Date(), timeZone) : null,
);

onMount(() => {
  const tabLease = new TabLease();
  lease = tabLease;
  let opening = 0;
  // The lease moves the cashier: active opens it, losing it closes it (sync, idle timer, printing) and drops the screen.
  const follow = (next: LeaseState) => {
    leaseState = next;
    opening++;
    if (next === "active") {
      const mine = opening;
      openCashier().then(
        (c) => {
          if (mine === opening) cashier = c;
          else c.close(); // the lease moved again while it was opening
        },
        () => {
          if (mine === opening) failed = true;
        },
      );
    } else if (next === "other") {
      void training?.end().catch(() => undefined);
      training = null;
      realCashier?.close();
      realCashier = null;
      cashier?.close();
      cashier = null;
      failed = false;
    }
  };
  tabLease.subscribe(follow);
  void tabLease.start();
  // Any touch or key counts as activity for the 10-minute lock; the browser's online events feed sync.
  const touch = () => {
    cashier?.touch();
    realCashier?.touch(); // practice time is not idle time of the real session
  };
  const online = () => (realCashier ?? cashier)?.setOnline(true);
  const offline = () => (realCashier ?? cashier)?.setOnline(false);
  const events = ["pointerdown", "keydown", "touchstart"] as const;
  for (const e of events) window.addEventListener(e, touch, { capture: true, passive: true });
  window.addEventListener("online", online);
  window.addEventListener("offline", offline);
  // Scanner keys belong to the person while a dialog or a note field has focus.
  const detachScanner = attachScanner(
    window,
    (code) => {
      const e = cashier?.engine;
      if (!e) return;
      if (memberToken(code) !== null) void pickByCard(code);
      else e.scan(code);
      if (e.snapshot().query.includes(code)) e.setQuery(""); // the scanner also typed into the search box
    },
    {
      enabled: () =>
        !cameraOpen &&
        !menuOpen &&
        !shiftOpen &&
        cashier?.state.pay.step === "closed" &&
        !cashier?.state.switching &&
        !qtyOpen &&
        !historyOpen &&
        discountTarget === null &&
        approval === null &&
        !customerLayer?.isOpen() &&
        !cashier?.state.options &&
        refunding === null &&
        variantProductId === null &&
        !document.activeElement?.hasAttribute("data-no-scan"),
    },
  );
  return () => {
    detachScanner();
    for (const e of events) window.removeEventListener(e, touch, { capture: true });
    window.removeEventListener("online", online);
    window.removeEventListener("offline", offline);
    opening++;
    void training?.end().catch(() => undefined);
    realCashier?.close();
    cashier?.close();
    tabLease.stop();
  };
});

// A kasbon refusal belongs to the tender screen it was shown on.
$effect(() => {
  void s?.pay.step;
  kasbonError = null;
});

/** A member card QR (PAR-23): matched offline by hash, then chosen like the customer picker does. */
async function pickByCard(code: string) {
  const e = cashier?.engine;
  const token = memberToken(code);
  if (!e || token === null) return;
  const found = findByMemberHash(cashier?.state.customers ?? [], await memberHash(token));
  if (!found) {
    toast.error(m.scan.memberUnknown);
    return;
  }
  await e.setCustomer(found);
  toast.success(fill(m.scan.memberPicked, { name: found.name }));
}

// A notice goes away by itself.
$effect(() => {
  if (!s?.notice) return;
  const t = setTimeout(() => engine?.dismissNotice(), 4000);
  return () => clearTimeout(t);
});

function pick(productId: string) {
  if (engine?.tap(productId) === "choose_variant") variantProductId = productId;
}

function step(lineId: string, delta: number) {
  const line = cart?.lines.find((l) => l.id === lineId);
  if (!line) return;
  // A saved line of an open bill is taken off only through a void with a reason (CORE-23 rule 2).
  if (line.qty_milli + delta <= 0 && engine?.savedLine(lineId)) billLayer?.voidLine(lineId);
  else engine?.setQty(lineId, line.qty_milli + delta);
}

function removeLine(lineId: string) {
  if (engine?.savedLine(lineId)) billLayer?.voidLine(lineId);
  else engine?.remove(lineId);
}

/** Kasbon on the tender screen; above the customer's limit a supervisor PIN first (CORE-20 rule 4). */
async function payKasbon(method: PaymentMethod, amount: number, due: string) {
  if (!engine) return;
  kasbonError = null;
  let r = await engine.payKasbon(method, amount, due);
  if (r === "needs_approval" || r === "expired") {
    const grant = await askApproval(
      { permission: OVER_LIMIT_PERMISSION },
      fill(m.kasbon.approval, { amount: formatIDR(amount), name: cart?.customer?.name ?? "" }),
    );
    if (!grant) return;
    r = await engine.payKasbon(method, amount, due, grant);
  }
  if (r !== "ok") kasbonError = m.kasbon.errors[r] ?? m.kasbon.errors.invalid;
}

/** "Simpan sebagai pelanggan" after sending the receipt to a typed number (receipts.md CORE-22 rule 3). */
async function saveSharedPhone(name: string, phone: string): Promise<string | null> {
  if (!engine) return m.customers.problems.failed;
  const r = await engine.createCustomer({ name, phone, note: "" });
  return r.ok ? null : (m.customers.problems[r.reason] ?? m.customers.problems.failed);
}

/** Refund with a supervisor when needed; then the "REFUND" slip goes to the printer. */
async function refund(input: RefundInput) {
  if (!engine || !refunding || !cashier) return { ok: false as const, reason: "failed" as const };
  const { id } = refunding;
  const number = refunding.entry.number;
  let r = await engine.refund(id, input);
  if (!r.ok && (r.reason === "needs_approval" || r.reason === "expired")) {
    const amount = input.out.reduce((sum, o) => sum + o.amount, 0);
    const grant = await askApproval(
      { permission: REFUND_PERMISSION },
      fill(m.refund.approval, { amount: formatIDR(amount), number }),
    );
    if (!grant) return r;
    r = await engine.refund(id, input, grant);
  }
  if (r.ok && r.receipt && s?.settings) {
    const printed = await cashier.print.printRefund(r.id, r.receipt, paperOf(s.settings));
    if (!printed) toast.error(m.refund.printFailed);
  }
  return r;
}

function edit(lineId: string) {
  qtyLineId = lineId;
  qtyOpen = true;
}

/** Switch to the practice cashier. No network: the practice data is copied from this device's own store. */
async function startTraining() {
  if (trainingBusy || training || !cashier) return;
  trainingBusy = true;
  try {
    const t = await openTrainingCashier();
    if (!t) throw new Error("no cashier");
    realCashier = cashier;
    training = t;
    cashier = t.cashier;
    trainingAsk = false;
    discountTarget = null;
    qtyOpen = false;
  } catch {
    toast.error(m.training.failed);
  } finally {
    trainingBusy = false;
  }
}

/** Back to the real cashier; the practice data is deleted. */
async function endTraining() {
  const t = training;
  if (!t || trainingBusy) return;
  trainingBusy = true;
  try {
    cashier = realCashier;
    realCashier = null;
    training = null;
    discountTarget = null;
    qtyOpen = false;
    await t.end();
  } finally {
    trainingBusy = false;
  }
}

function askTraining() {
  if (s?.pay.step !== "closed") toast.error(m.training.busy);
  else trainingAsk = true;
}

function openShift(view: ShiftView = "home") {
  shiftStart = view;
  shiftOpen = true;
}

/** Opens the approval PIN and resolves with the grant, or null when cancelled. */
async function askApproval(need: Omit<ApprovalNeed, "actorId">, text: string): Promise<ApprovalGrant | null> {
  if (!engine) return null;
  approvalChoices = await engine.approvalChoices(need);
  return new Promise((resolve) => {
    approval = { need, text, resolve };
  });
}

function endApproval(grant: ApprovalGrant | null) {
  approval?.resolve(grant);
  approval = null;
}

/** Set a discount; above the limit ask a supervisor, then try once more with the grant. */
async function applyDiscount(target: DiscountTarget, input: DiscountInput) {
  if (!engine) return { ok: false as const, reason: "busy" as const };
  const first = await engine.applyDiscount(target, input);
  if (first.ok || first.reason !== "needs_approval") return first;
  const grant = await askApproval(
    { permission: APPROVAL_PERM.discount, minDiscountBp: first.minBp },
    fill(m.approval.discount, { percent: percentText(first.minBp) }),
  );
  if (!grant) return first;
  return engine.applyDiscount(target, input, grant);
}

async function reprint(entry: HistoryEntry): Promise<boolean> {
  if (!cashier || !s?.settings || !cart) return false;
  return cashier.print.reprint(
    entry.id,
    historyReceipt(entry, s.settings, cart.identity.outlet_code, WEB_BASE_URL),
    paperOf(s.settings),
  );
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

{#snippet notice(icon: "device" | "revoked" | "settings" | "tab" | "error", title: string, body: string, testid: string, action?: { label: string; href?: string; onclick?: () => void; testid?: string })}
  <main class="grid min-h-dvh place-items-center bg-background p-6" data-testid={testid}>
    <section class="grid w-full max-w-[460px] justify-items-start gap-3 rounded-xl border border-border bg-card p-6">
      <span class="grid size-12 place-items-center rounded-xl border border-border bg-background text-foreground-2" aria-hidden="true">
        {#if icon === "device"}<DeviceTabletIcon class="size-6" />{:else if icon === "revoked"}<ProhibitIcon class="size-6" />{:else if icon === "settings"}<GearSixIcon class="size-6" />{:else if icon === "tab"}<CopyIcon class="size-6" />{:else}<WarningCircleIcon class="size-6" />{/if}
      </span>
      <h1 class="text-[22px] font-medium tracking-[-0.5px]">{title}</h1>
      <p class="text-[15px] leading-relaxed text-foreground-2">{body}</p>
      {#if action}
        <Button class="mt-2 h-[48px] px-5 text-[15px]" href={action.href} onclick={action.onclick} data-testid={action.testid}>{action.label}</Button>
      {/if}
    </section>
  </main>
{/snippet}

{#if leaseState === "other"}
  {@render notice("tab", m.blocked.otherTab.title, m.blocked.otherTab.body, "blocked-other-tab", { label: m.blocked.otherTab.action, onclick: () => lease?.take(), testid: "take-tab" })}
{:else if failed || s?.status === "error"}
  {@render notice("error", m.title, m.error, "cashier-error", { label: m.reload, onclick: () => location.reload(), testid: "cashier-reload" })}
{:else if !s || s.status === "loading"}
  <main class="grid min-h-dvh place-items-center bg-background p-6 text-[15px] text-foreground-2" role="status">{m.loading}</main>
{:else if s.status === "blocked" && (s.blocked === "no_session" || s.blocked === "locked") && engine}
  <main class="grid min-h-dvh place-items-center bg-background p-6" data-testid="pin-page">
    <section class="grid w-full max-w-[560px] gap-5 rounded-xl border border-border bg-card p-6">
      <header class="flex items-start justify-between gap-3">
        <div class="grid gap-1">
          <h1 class="text-[22px] font-medium tracking-[-0.5px]">{messages.pin.title}</h1>
          <p class="text-[14px] text-foreground-2">{messages.pin.lead}</p>
          <p class="num text-[12px] text-foreground-2">{s.deviceLabel}</p>
        </div>
        <SyncIndicator status={sync} {timeZone} />
      </header>
      <StaleQueueBanner status={sync} />
      <PinScreen staff={s.staff} reason={s.lockReason} empty={emptyHint} onsignin={(id, pin) => engine.signIn(id, pin)} />
    </section>
  </main>
{:else if s.status === "blocked"}
  {#if s.blocked === "not_paired"}
    {@render notice("device", m.blocked.device.title, m.blocked.device.body, "blocked-not_paired", { label: m.pairLink, href: "/pasang" })}
  {:else if s.blocked === "revoked"}
    {@render notice("revoked", m.blocked.revoked.title, m.blocked.revoked.body, "blocked-revoked", { label: m.blocked.revoked.action, href: "/pasang" })}
  {:else if s.blocked === "no_settings"}
    {@render notice("settings", m.blocked.settings.title, m.blocked.settings.body, "blocked-no_settings")}
  {:else}
    {@render notice("device", m.blocked.cashier.title, m.blocked.cashier.body, `blocked-${s.blocked}`)}
  {/if}
{:else if cart && totals && engine}
  <div class="flex h-dvh flex-col bg-background">
    {#if training}
      <TrainingBanner ending={trainingBusy} onexit={endTraining} />
    {/if}
    <CashierHeader
      deviceLabel={s.deviceLabel}
      cashierName={s.cashierName}
      {sync}
      live={cashier?.liveState ?? "off"}
      shift={s.shift}
      {shiftRequired}
      {timeZone}
      onswitch={() => engine.openSwitch()}
      onlock={() => engine.lock("manual")}
      onshift={() => openShift()}
      onmenu={() => (menuOpen = true)}
    >
      {#snippet tools()}
        {#if cashier?.demoPrinter}
          <DemoPrinterPanel demo={cashier.demoPrinter} version={printing} />
        {/if}
      {/snippet}
    </CashierHeader>

    <div class="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_minmax(360px,400px)]">
      <main class="flex min-h-0 flex-col">
        <div class="flex shrink-0 gap-2 bg-card px-3 pt-3 pb-2">
          <label class="relative flex-1">
            <span class="sr-only">{m.search.label}</span>
            <MagnifyingGlassIcon aria-hidden="true" class="pointer-events-none absolute start-3 top-1/2 size-5 -translate-y-1/2 text-muted-foreground" />
            <input
              type="search"
              class="h-[48px] w-full rounded-lg border border-border bg-muted ps-10 pe-12 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring [&::-webkit-search-cancel-button]:hidden"
              placeholder={m.search.placeholder}
              value={s.query}
              oninput={(e) => engine.setQuery(e.currentTarget.value)}
              data-testid="search"
            />
            {#if s.query}
              <button
                type="button"
                class="absolute end-0 top-0 grid size-[48px] place-items-center rounded-lg text-foreground-2 hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
                aria-label={m.search.clear}
                onclick={() => engine.setQuery("")}
              ><XIcon aria-hidden="true" class="size-5" /></button>
            {/if}
          </label>
          {#if canScan}
            <Button variant="outline" class="h-[48px] px-4 text-[15px]" aria-label={m.header.scanLabel} onclick={() => (cameraOpen = true)} data-testid="scan-camera">
              <BarcodeIcon aria-hidden="true" class="size-5" />{m.header.scan}
            </Button>
          {:else}
            <p class="hidden max-w-[220px] self-center text-[12px] leading-tight text-muted-foreground lg:block" data-testid="scan-camera-hidden">{m.scan.cameraHidden}</p>
          {/if}
        </div>

        <CategoryTabs categories={s.catalog.categories} products={s.catalog.products} selected={s.categoryId} onselect={(id) => engine.setCategory(id)} />

        {#if printing && cashier}
          <PrintBanner count={printing.unprinted} onretry={() => cashier?.print.retryAll()} />
        {/if}
        <StaleQueueBanner status={sync} />
        {#if noteRequest && noteLater}
          <div class="mx-3 mb-2 flex items-center justify-between gap-3 rounded-lg border border-brand-soft-border bg-brand-soft px-4 py-2 text-[14px] text-brand-soft-text" role="status" data-testid="shift-note-banner">
            <span>{m.shiftNote.banner}</span>
            <Button variant="outline" class="h-[44px]" onclick={() => (noteLater = false)}>{m.shiftNote.open}</Button>
          </div>
        {/if}

        <div class="relative min-h-0 flex-1 overflow-y-auto">
          <ProductGrid products={visible} {inCart} catalogEmpty={s.catalog.products.length === 0} query={s.query} onpick={pick} images={cashier?.images} />
        </div>
      </main>

      <CartPanel
        {cart}
        {totals}
        save={s.save}
        orderTypes={s.settings?.order_types_enabled ?? false}
        onordertype={(t) => engine.setOrderType(t)}
        onpay={() => engine.startPay()}
        onstep={step}
        onedit={edit}
        onremove={removeLine}
        onnote={(id, note) => engine.setNote(id, note)}
        onclear={() => engine.clear()}
        onretry={() => engine.retrySave()}
        onlinediscount={openBill ? undefined : (id) => (discountTarget = { line: id })}
        onorderdiscount={openBill ? undefined : () => (discountTarget = "order")}
        paid={openBill?.paid_total ?? 0}
        payBlocked={s.billClaim !== null}
        actions={billActions}
      >
        {#snippet banner()}
          <CustomerBar customer={cart.customer} debt={kasbon?.outstanding ?? 0} onpick={() => customerLayer?.openPick()} onclear={() => engine.setCustomer(null)} />
          {#if openBill}
            <BillBar label={openBill.label} claim={s.billClaim} dirty={billDirty(cart)} onrename={() => billLayer?.startRename()} onclose={() => billLayer?.requestClose()} />
          {/if}
        {/snippet}
      </CartPanel>
    </div>

    {#if s.notice}
      <div class="pointer-events-none fixed start-4 bottom-4 z-40 max-w-[min(520px,calc(100vw-440px))]" role="status" data-testid="notice">
        <p
          class="flex items-center gap-2 rounded-lg border px-4 py-3 text-[14px] font-medium {GOOD.includes(s.notice.kind)
            ? 'border-success-border bg-success-soft text-success-text'
            : 'border-transparent bg-warning-soft text-warning-text'}"
        >
          {#if GOOD.includes(s.notice.kind)}
            <CheckCircleIcon aria-hidden="true" class="size-5 shrink-0" weight="fill" />
          {:else}
            <WarningCircleIcon aria-hidden="true" class="size-5 shrink-0" weight="fill" />
          {/if}
          {noticeText(s.notice)}
        </p>
      </div>
    {/if}
  </div>

  <PaymentDialog
    pay={s.pay}
    total={Math.max(totals.total - (openBill?.paid_total ?? 0), 0)}
    methods={s.paymentMethods}
    onopenshift={(cash) => engine.openShift(cash)}
    onpay={(method, amount, opts) => engine.payWith(method, amount, opts)}
    onremovetender={(id) => engine.removeTender(id)}
    onclose={() => engine.closePay()}
    print={paidOrder}
    onretryprint={(id) => cashier?.print.retry(id)}
    onprintnow={(id) => cashier?.print.printNow(id)}
    oncopy={(id) => cashier?.print.copy(id)}
    {receipt}
    paper={s.settings ? paperOf(s.settings) : 58}
    {kasbon}
    {kasbonError}
    onkasbon={(method, amount, due) => payKasbon(method, amount, due)}
    onpickcustomer={() => customerLayer?.openPick()}
    qris={cashier?.qris ?? null}
    online={sync?.online ?? true}
    onqris={(method, c) => engine.payQris(method, c)}
    share={{ webBase: WEB_BASE_URL, businessName: s.settings?.receipt?.business_name || cart.identity.outlet_code, online: sync?.online ?? true, onsave: saveSharedPhone }}
  />
  <CustomerLayer bind:this={customerLayer} {engine} {s} print={cashier?.print ?? null} />
  <ShiftDialog
    bind:open={shiftOpen}
    start={shiftStart}
    shift={s.shift}
    {timeZone}
    onstart={(cash) => engine.startShift(cash)}
    onrecord={(input, grant) => engine.recordCash(input, grant)}
    askApproval={(amount) => askApproval({ permission: APPROVAL_PERM.payOut }, fill(m.approval.payOut, { amount: formatIDR(amount) }))}
    onclose={(counted, note) => engine.closeShift(counted, note)}
    loadMovements={() => engine.shiftMovements()}
  />
  <Lazy
    load={() => import("../../lib/cashier/components/cashier-menu.svelte")}
    when={menuOpen}
    props={{
      get open() { return menuOpen; },
      set open(v) { menuOpen = v; },
      shiftRequired,
      onshift: () => openShift(),
      onswitch: () => engine.openSwitch(),
      onlock: () => engine.lock("manual"),
      onhistory: () => (historyOpen = true),
      items: [
        { id: "bills", label: m.bills.title, onselect: () => billLayer?.openList() },
        { id: "customers", label: m.customers.title, onselect: () => customerLayer?.openBrowse() },
        ...(registry.isActive("fnb.kitchen") ? [{ id: "queue", label: m.queueMenu, onselect: () => (queueOpen = true) }] : []),
        ...(!training && canTrain(s.permissions) ? [{ id: "training", label: m.training.menu, onselect: askTraining }] : []),
      ],
    }}
  />
  {#if s.settings}
    <Lazy load={() => import("../../lib/cashier/components/history-dialog.svelte")} when={historyOpen} props={{
      get open() { return historyOpen; }, set open(v) { historyOpen = v; },
      settings: s.settings,
      outletCode: cart.identity.outlet_code,
      shiftId: s.shift?.id ?? null,
      load: () => engine.history(),
      onreprint: reprint,
      onrefund: (entry) => {
        historyOpen = false;
        refunding = { entry, id: uuidv7() };
      }
    }} />
  {/if}
  {#if engine}<Lazy load={() => import("../../lib/roles/queue-panel.svelte")} when={queueOpen} props={{ get open() { return queueOpen; }, set open(v) { queueOpen = v; }, load: () => engine.history() }} />{/if}
  <Lazy load={() => import("../../lib/cashier/components/refund-dialog.svelte")} when={refunding !== null} props={{
    open: refunding !== null,
    orderId: refunding?.entry.id ?? null,
    number: refunding?.entry.number ?? "",
    shiftId: s.shift?.id ?? null,
    cash: s.paymentMethods.find((x) => x.kind === "cash") ?? CASH_METHOD,
    load: (id) => engine.refundBasis(id),
    onrefund: refund,
    onclose: () => (refunding = null)
  }} />
  <BillLayer
    bind:this={billLayer}
    {engine}
    {s}
    deviceId={cart.identity.device_id}
    online={sync?.online ?? true}
    live={cashier?.liveState ?? "off"}
    qris={cashier?.qris ?? null}
    {askApproval}
  />
  <Lazy load={() => import("../../lib/cashier/components/options-dialog.svelte")} when={optionsProduct !== null} props={{
    product: optionsProduct,
    catalog: s.catalog,
    variantId: s.options?.variantId,
    onadd: (p, v, sel) => engine.addWithOptions(p, v, sel),
    onclose: () => engine.closeOptions()
  }} />
  <Lazy load={() => import("../../lib/cashier/components/discount-dialog.svelte")} when={discountTarget !== null} props={{
    open: discountTarget !== null && (discountTarget === "order" || discountLine !== null),
    title: discountTarget === "order" ? m.discount.titleOrder : fill(m.discount.titleLine, { name: discountLine?.product_name ?? "" }),
    base: discountBaseAmount,
    limitBp: s.discountLimitBp,
    presets: discountTarget ? presetsFor(s.discountPresets, discountTarget) : [],
    current: discountTarget === "order" ? (cart.discount ?? null) : (discountLine?.discount ?? null),
    onapply: (input) => (discountTarget ? applyDiscount(discountTarget, input) : Promise.resolve({ ok: false as const, reason: "busy" as const })),
    onremove: () => discountTarget && engine.removeDiscount(discountTarget),
    onclose: () => (discountTarget = null)
  }} />
  <Lazy load={() => import("../../lib/cashier/components/approval-dialog.svelte")} when={approval !== null} props={{
    open: approval !== null,
    text: approval?.text ?? "",
    choices: approvalChoices,
    onapprove: (id, pin) => (approval ? engine.approve(id, pin, approval.need) : Promise.resolve({ ok: false as const, reason: "not_allowed" as const })),
    ongrant: (g) => endApproval(g),
    oncancel: () => endApproval(null)
  }} />
  <Lazy load={() => import("../../lib/cashier/components/shift-note-dialog.svelte")} when={noteRequest !== null} props={{
    open: noteRequest !== null && !noteLater && !shiftOpen && s.pay.step === "closed",
    onsend: (note) => (noteRequest ? engine.sendShiftNote(noteRequest.shift_id, note) : Promise.resolve("failed" as const)),
    onlater: () => (noteLater = true)
  }} />
  <Dialog.Root open={trainingAsk} onOpenChange={(o) => !o && (trainingAsk = false)}>
    <Dialog.Content showCloseButton={false} class="sm:max-w-[480px]" data-testid="training-confirm">
      <Dialog.Header>
        <Dialog.Title>{m.training.startTitle}</Dialog.Title>
        <Dialog.Description>{m.training.startBody}</Dialog.Description>
      </Dialog.Header>
      <Dialog.Footer>
        <Button variant="outline" class="h-[48px]" onclick={() => (trainingAsk = false)}>{m.training.cancel}</Button>
        <Button class="h-[48px]" disabled={trainingBusy} onclick={startTraining} data-testid="training-start">
          {trainingBusy ? m.training.starting : m.training.start}
        </Button>
      </Dialog.Footer>
    </Dialog.Content>
  </Dialog.Root>
  <ModuleScreens />
  <Lazy load={() => import("../../lib/cashier/components/camera-dialog.svelte")} when={cameraOpen} props={{
    get open() { return cameraOpen; }, set open(v) { cameraOpen = v; },
    oncode: (code) => (memberToken(code) !== null ? void pickByCard(code) : engine.scan(code))
  }} />
  <Lazy load={() => import("../../lib/cashier/components/qty-dialog.svelte")} when={qtyOpen} props={{
    get open() { return qtyOpen; }, set open(v) { qtyOpen = v; },
    name: qtyLine?.product_name ?? "",
    qtyMilli: qtyLine?.qty_milli ?? 1000,
    onsave: (q) => qtyLineId && engine.setQty(qtyLineId, q)
  }} />
  <Slot
    name="cashier.product_unit_picker"
    props={{
      pick: s.unitPick,
      onchoose: (p: string, v: string, unitId: string | null) => engine.addWithUnit(p, v, unitId),
      onclose: () => engine.closeUnitPick(),
    }}
  />
  <Lazy load={() => import("../../lib/cashier/components/variant-dialog.svelte")} when={variantProduct !== null} props={{
    product: variantProduct,
    onpick: (p, v) => {
      engine.addVariant(p, v);
      variantProductId = null;
    },
    onclose: () => (variantProductId = null)
  }} />

  <Dialog.Root open={s.switching} onOpenChange={(o) => !o && engine.closeSwitch()}>
    <Dialog.Content showCloseButton={false} class="sm:max-w-[520px]">
      {#if s.switching}
        <Dialog.Header>
          <Dialog.Title>{messages.pin.switch.title}</Dialog.Title>
          <Dialog.Description>{messages.pin.switch.lead}</Dialog.Description>
        </Dialog.Header>
        <PinScreen staff={s.staff} empty={emptyHint} onsignin={(id, pin) => engine.signIn(id, pin)} />
        <Dialog.Footer>
          <Button variant="outline" class="h-[48px]" onclick={() => engine.closeSwitch()}>{messages.pin.switch.cancel}</Button>
        </Dialog.Footer>
      {/if}
    </Dialog.Content>
  </Dialog.Root>
{/if}
