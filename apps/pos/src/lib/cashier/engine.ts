// The cashier screen's brain, with no Svelte in it: state in, actions out, every change saved at once.
// The Svelte wrapper (cashier.svelte.ts) only mirrors `snapshot()` into a rune.

import type { Row } from "@pos/sync";
import type { ApprovalGrant, ApprovalNeed } from "./approval";
import {
  activeLines,
  addItem,
  clearLines,
  type Deps,
  lineIdAfterAdd,
  removeLine,
  repriceLines,
  setNote,
  setOrderType,
  setQty,
} from "./cart";
import { MAX_CASH, type MovementInput } from "./cash";
import { findByCode } from "./catalog";
import type { Customer, NewCustomer, RepayInput } from "./customers";
import type { DiscountInput, DiscountTarget } from "./discounts";
import * as billOps from "./engine-bills";
import * as people from "./engine-customers";
import * as pay from "./engine-pay";
import * as qris from "./engine-qris";
import * as refunds from "./engine-refund";
import * as shifts from "./engine-shift";
import {
  type ApproveResult,
  type CashierHooks,
  type CashierState,
  type DiscountResult,
  EMPTY,
  type EngineCtx,
  GONE,
  type LockReason,
  PAY_CLOSED,
} from "./engine-state";
import * as sup from "./engine-supervisor";
import { ownNoteRequests } from "./engine-supervisor";
import type { HistoryEntry } from "./history";
import { CASH_METHOD } from "./methods";
import { checkSelection, hasOptions, productGroups, type Selection, toLineModifiers } from "./modifiers";
import { BillRepository } from "./openbill-repo";
import { payStop } from "./pay-guards";
import type { LoginResult, PinLogin } from "./pin/login";
import { hookedPrice } from "./price-hooks";
import type { SaleForPrint } from "./print/receipt";
import type { CashierRepository } from "./repository";
import type { Assignment } from "./split";
import type { StaffChoice } from "./staff";
import type {
  Cart,
  CashierSession,
  CashierSettings,
  CatalogProduct,
  CatalogVariant,
  DeviceIdentity,
  LineUnit,
  OrderType,
  PaymentMethod,
} from "./types";
import { type UnitChoice, unitByBarcode, unitsOf } from "./unit-hooks";

export type {
  ApproveResult,
  Blocked,
  CashierHooks,
  CashierState,
  DiscountResult,
  LockReason,
  Notice,
  PayError,
  PayState,
  PayStep,
  PayTender,
  SaveState,
} from "./engine-state";

/** The variant as it is added to a cart: a module's price (MOD-06 online channel) replaces the catalog price. */
function priced(cartId: string, variant: CatalogVariant): CatalogVariant {
  const price = hookedPrice(cartId, variant.id);
  return price === null ? variant : { ...variant, price };
}

export class CashierEngine {
  private state: CashierState = EMPTY;
  /** What the feature modules (engine-pay.ts, engine-supervisor.ts) see of this engine. */
  private readonly ctx: EngineCtx;
  private readonly listeners = new Set<(s: CashierState) => void>();
  private dirty = false;
  private worker: Promise<void> | null = null;
  private readonly bills: BillRepository;

  constructor(
    private readonly repo: CashierRepository,
    private readonly deps: Deps,
    private readonly hooks: CashierHooks = {},
    /** Null in tests that do not sign in; then `signIn` answers "unavailable". */
    private readonly login: PinLogin | null = null,
  ) {
    this.bills = new BillRepository(repo.store, repo.locks);
    this.ctx = {
      repo,
      bills: this.bills,
      hooks,
      deps,
      login,
      get: () => this.state,
      set: (patch) => this.set(patch),
      edit: (fn) => this.edit(fn),
      flush: () => this.flush(),
      newOrder: () => this.newOrder(),
      announcePaid: (paid) => this.announcePaid(paid),
      drawerChanged: () => this.drawerChanged(),
    };
  }

  snapshot(): CashierState {
    return this.state;
  }

  subscribe(fn: (s: CashierState) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private set(patch: Partial<CashierState>): void {
    this.state = { ...this.state, ...patch };
    for (const fn of this.listeners) fn(this.state);
  }

  /** Read identity, session, settings and catalog; restore the open cart or start a new one. */
  async init(): Promise<void> {
    try {
      const identity = await this.repo.identity();
      if (!identity) return this.set({ ...GONE, status: "blocked", blocked: "not_paired" });
      // A revoked device sells nothing; what is already saved stays on it for the next pairing.
      if (await this.repo.revoked()) return this.set({ ...GONE, status: "blocked", blocked: "revoked" });
      const session = await this.repo.session();
      let lockReason = await this.repo.lockReason();
      // The archive may have arrived while a payment was open or while the app was closed; it will not come again
      // (the sync cursor has moved on), so every start looks at the local staff rows.
      if (session && !lockReason && (await this.repo.staffRemoved(session.membership_id))) {
        await this.repo.setLock("removed");
        lockReason = "removed";
      }
      if (!session || lockReason) {
        const staff = (await this.login?.choices()) ?? [];
        return this.set({
          ...GONE,
          status: "blocked",
          blocked: session ? "locked" : "no_session",
          lockReason: session ? lockReason : null,
          staff,
        });
      }
      const [settings, catalog] = await Promise.all([this.repo.settings(), this.repo.catalog()]);
      // No pulled settings means no tax rate: selling now would undercharge without a word (#142). Sync calls
      // `refreshData`, which starts the sale as soon as the settings are on the device.
      if (!settings) {
        return this.set({
          ...GONE,
          status: "blocked",
          blocked: "no_settings",
          cashierName: session.display_name,
          deviceLabel: `${identity.outlet_code} ${identity.device_code}`,
        });
      }
      const shift = await this.repo.currentShift(identity);
      const permissions = await this.repo.permissions(session.membership_id);
      const discountLimitBp = await this.repo.discountLimit(session.membership_id);
      const paymentMethods = await this.repo.paymentMethods();
      const discountPresets = await this.repo.discountPresets();
      const noteRequests = await ownNoteRequests(this.ctx, session.membership_id);
      // An open bill that was on screen comes back with its unsent edits (CORE-14).
      const editing = await this.bills.loadEdit().catch(() => null);
      const cart =
        editing ??
        (await this.repo.loadActive(identity)) ??
        (await this.repo.startOrder(identity, session, settings, this.deps));
      this.set({
        ...GONE,
        status: "ready",
        settings,
        catalog,
        cart,
        shift,
        permissions,
        discountLimitBp,
        paymentMethods,
        discountPresets,
        noteRequests,
        cashierName: session.display_name,
        deviceLabel: `${identity.outlet_code} ${identity.device_code}`,
      });
      if (editing) this.hooks.onBillOpened?.(editing.id);
      await billOps.refreshBills(this.ctx);
      await people.refreshCustomers(this.ctx);
    } catch {
      this.set({ status: "error" });
    }
  }

  // --- who is signed in (CORE-05, CORE-06) ---

  /** Name first, then the PIN. From a blocked screen this starts the sale; from the switch screen the cart stays. */
  async signIn(staffId: string, pin: string): Promise<LoginResult> {
    if (!this.login) return { ok: false, reason: "unavailable" };
    const result = await this.login.attempt(staffId, pin);
    if (result.ok) {
      if (this.state.status === "ready") {
        // The open order stays as it is, with the person who started it as `created_by`.
        const id = result.session.membership_id;
        const permissions = await this.repo.permissions(id).catch(() => []);
        const discountLimitBp = await this.repo.discountLimit(id).catch(() => 0);
        const noteRequests = await ownNoteRequests(this.ctx, id);
        this.set({
          cashierName: result.session.display_name,
          permissions,
          discountLimitBp,
          noteRequests,
          switching: false,
          lockReason: null,
        });
      } else {
        await this.init();
      }
    }
    // A lock or a removal may have changed who is on the list.
    if (this.state.status === "blocked" || this.state.switching) await this.reloadStaff();
    return result;
  }

  /** Opens the switch screen. Not while a payment is running: that order is being paid by this person. */
  async openSwitch(): Promise<void> {
    if (this.state.status !== "ready" || this.state.pay.step !== "closed" || this.state.switching) return;
    await this.flush();
    this.set({ switching: true, staff: (await this.login?.choices()) ?? [] });
  }

  closeSwitch(): void {
    if (this.state.switching) this.set({ switching: false });
  }

  /** Back to the PIN screen. The cart is saved first and stays; it is not shown while locked. */
  async lock(reason: LockReason): Promise<boolean> {
    if (this.state.status !== "ready" || this.state.pay.step !== "closed") return false;
    await this.flush();
    await this.repo.setLock(reason);
    await this.init();
    return true;
  }

  /** Sync brought new rows: read the catalog and the staff again; lock if the signed-in person is gone. */
  async refreshData(): Promise<void> {
    // A tablet waiting at the PIN screen gets its first list of staff here.
    if (
      this.state.status === "blocked" &&
      (this.state.blocked === "no_session" || this.state.blocked === "locked")
    ) {
      return this.reloadStaff().catch(() => undefined);
    }
    if (this.state.status === "blocked" && this.state.blocked === "no_settings") {
      return this.init().catch(() => undefined);
    }
    if (this.state.status !== "ready") return;
    try {
      const [catalog, settings, paymentMethods, discountPresets, session] = await Promise.all([
        this.repo.catalog(),
        this.repo.settings(),
        this.repo.paymentMethods(),
        this.repo.discountPresets(),
        this.repo.session(),
      ]);
      const mine = session
        ? {
            permissions: await this.repo.permissions(session.membership_id),
            discountLimitBp: await this.repo.discountLimit(session.membership_id),
            noteRequests: await ownNoteRequests(this.ctx, session.membership_id),
          }
        : {};
      // New settings apply to the next order; the open one keeps the rates it was started with (CORE-13 rule 6).
      this.set(
        settings
          ? { catalog, settings, paymentMethods, discountPresets, ...mine }
          : { catalog, paymentMethods, discountPresets, ...mine },
      );
      await billOps.refreshBills(this.ctx);
      await people.refreshCustomers(this.ctx);
      if (!(await this.lockIfRemoved()) && this.state.switching) await this.reloadStaff();
    } catch {
      // A failed read keeps what is on screen; the next sync tries again.
    }
  }

  /**
   * Locks out the signed-in person if they were removed. While a payment is open `lock` says no, so this is asked
   * again whenever the payment ends (`closePay`, `newOrder`) and at every start (`init`): the removal is not lost.
   */
  private async lockIfRemoved(): Promise<boolean> {
    try {
      const session = await this.repo.session();
      if (!session || !(await this.repo.staffRemoved(session.membership_id))) return false;
      return await this.lock("removed");
    } catch {
      return false; // a failed read keeps the screen; the next sync or start asks again
    }
  }

  /** The server refused this device: stop selling at once. */
  async deviceRevoked(): Promise<void> {
    await this.flush();
    await this.init();
  }

  private async reloadStaff(): Promise<void> {
    this.set({ staff: (await this.login?.choices()) ?? [] });
  }

  /** A fresh empty order, for after a payment or when the cashier starts over. */
  newOrder(): Promise<void> {
    // The payment dialog can ask twice (its button, then its close event) before the first call is done; a
    // second call would start a second draft and burn a receipt number for nothing.
    this.startingOrder ??= this.startNewOrder().finally(() => {
      this.startingOrder = null;
    });
    return this.startingOrder;
  }

  private startingOrder: Promise<void> | null = null;

  private async startNewOrder(): Promise<void> {
    await this.flush();
    const identity = await this.repo.identity();
    const session = await this.repo.session();
    if (!identity || !session || !this.state.settings) return;
    const cart = await this.repo.startOrder(identity, session, this.state.settings, this.deps);
    this.set({ cart, notice: null, pay: PAY_CLOSED });
    await people.refreshCustomers(this.ctx); // a kasbon sale is an open kasbon now
    await this.lockIfRemoved();
  }

  // --- payment (CORE-16) ---

  /** "Bayar": asks for the opening cash first when the business needs a shift and none is open. */
  async startPay(): Promise<void> {
    if (this.state.pay.step !== "closed" || !this.state.cart || activeLines(this.state.cart).length === 0)
      return;
    await this.flush();
    if (!(await billOps.readyToPay(this.ctx))) return;
    await people.refreshCustomers(this.ctx); // an archived customer leaves the cart before paying
    // A discount that grew past what was approved is caught here, not by the server after the money moved.
    const limits = new Map<string, number>();
    for (const d of [...activeLines(this.state.cart).map((l) => l.discount), this.state.cart.discount])
      if (d && !limits.has(d.created_by))
        limits.set(d.created_by, await this.repo.discountLimit(d.created_by));
    const stop = payStop(this.state.cart, limits);
    if (stop) return this.set({ notice: stop });
    const needsShift = (this.state.settings?.shift_required ?? true) && this.state.shift === null;
    this.set({ pay: { ...PAY_CLOSED, step: needsShift ? "shift" : "cash" } });
    // A QR order paid by QRIS on the guest's phone brings its paid intent along (prepaid-hooks.ts); else nothing.
    if (!needsShift) await qris.applyPrepaid(this.ctx);
  }

  async openShift(openingCash: number): Promise<void> {
    const { identity, session } = await this.who();
    if (!identity || !session || this.state.pay.step !== "shift" || this.state.pay.busy) return;
    // Over the server's cap the shift.open would be rejected while sales are already bound to the shift.
    if (!Number.isSafeInteger(openingCash) || openingCash < 0 || openingCash > MAX_CASH) return;
    this.set({ pay: { ...this.state.pay, busy: true, error: null } });
    try {
      const shift = await this.repo.openShift(identity, session, openingCash, this.deps);
      this.set({ shift, pay: { ...PAY_CLOSED, step: "cash", tenders: this.state.pay.tenders } });
    } catch {
      this.set({ pay: { ...this.state.pay, busy: false, error: "shift_failed" } });
      return;
    }
    await qris.applyPrepaid(this.ctx);
  }

  // --- shift and drawer outside a sale (CORE-25, 26, 27); see engine-shift.ts ---

  startShift = (openingCash: number) => shifts.startShift(this.ctx, openingCash);
  recordCash = (input: MovementInput, grant?: ApprovalGrant) => shifts.recordCash(this.ctx, input, grant);
  closeShift = (counted: number, note = "") => shifts.closeShift(this.ctx, counted, note);
  shiftMovements = (): Promise<Row[]> => shifts.shiftMovements(this.ctx);

  /** The note the server asked for after a blind close (CORE-27 rule 3), sent as `shift.note`. */
  sendShiftNote(shiftId: string, note: string): Promise<"ok" | "invalid" | "failed"> {
    return sup.sendShiftNote(this.ctx, shiftId, note);
  }

  /** Sync saw a `note_required` answer: read the list again. */
  refreshNoteRequests(): Promise<void> {
    return sup.refreshNoteRequests(this.ctx);
  }

  /** Paid orders of this device, newest first (CORE-34, local only). */
  history(limit?: number): Promise<HistoryEntry[]> {
    return sup.history(this.ctx, limit);
  }

  /** People who may approve `need` on this device (CORE-07), never the person asking. */
  approvalChoices(need: Omit<ApprovalNeed, "actorId">): Promise<StaffChoice[]> {
    return sup.approvalChoices(this.ctx, need);
  }

  /** A supervisor's PIN for one action; the grant is good for 60 s. */
  approve(staffId: string, pin: string, need: Omit<ApprovalNeed, "actorId">): Promise<ApproveResult> {
    return sup.approve(this.ctx, staffId, pin, need);
  }

  /** A line or order discount (CORE-12); above the limit it answers `needs_approval` until called with a grant. */
  applyDiscount(
    target: DiscountTarget,
    input: DiscountInput,
    grant?: ApprovalGrant,
  ): Promise<DiscountResult> {
    return sup.applyDiscount(this.ctx, target, input, grant);
  }

  /** A discount of a module's own rules, only for `ModuleHost.discount`; the manual sheet never reaches this. */
  applyModuleDiscount(target: DiscountTarget, input: DiscountInput): Promise<DiscountResult> {
    return sup.applyDiscount(this.ctx, target, input, undefined, true);
  }

  removeDiscount(target: DiscountTarget): void {
    sup.removeDiscount(this.ctx, target);
  }

  private drawerChanged(): void {
    try {
      this.hooks.onDrawerChanged?.();
    } catch {
      // sending is a separate concern; the rows are already saved
    }
  }

  /** Cash received for the whole order. A second tap while the first is running does nothing. */
  async payCash(tendered: number): Promise<void> {
    const cash = this.state.paymentMethods.find((m) => m.kind === "cash") ?? CASH_METHOD;
    return this.payWith(cash, tendered);
  }

  /** One payment on the tender screen (CORE-18, CORE-19); see engine-pay.ts. */
  payWith(
    method: PaymentMethod,
    amount: number,
    options: { partial?: boolean; reference?: string } = {},
  ): Promise<void> {
    return pay.payWith(this.ctx, method, amount, options);
  }

  /** Take back a partial payment entered by mistake. */
  removeTender(id: string): void {
    pay.removeTender(this.ctx, id);
  }

  /** Not awaited and never throws: the sale is already saved, printing is a separate concern. */
  private announcePaid(paid: Omit<SaleForPrint, "settings"> & { settings: CashierSettings | null }): void {
    if (!paid.settings) return;
    try {
      this.hooks.onPaid?.({ ...paid, settings: paid.settings });
    } catch {
      // see above
    }
  }

  /** Back to the cart from the amount screen, or on to a new order from the "paid" screen. */
  async closePay(): Promise<void> {
    if (this.state.pay.busy) return;
    if (this.state.pay.step === "done") {
      // A paid open bill gives the screen back to the draft that was there before it was opened.
      if (this.state.cart?.open) {
        this.set({ pay: PAY_CLOSED, notice: null });
        await people.refreshCustomers(this.ctx);
        return billOps.resumeAfterBill(this.ctx);
      }
      return this.newOrder();
    }
    this.set({ pay: PAY_CLOSED });
    await this.lockIfRemoved();
  }

  private async who(): Promise<{ identity?: DeviceIdentity; session?: CashierSession }> {
    return { identity: await this.repo.identity(), session: await this.repo.session() };
  }

  // --- open bills (CORE-14), void (CORE-23), split (CORE-15), refund (CORE-24); see engine-bills.ts ---

  refreshBills = (): Promise<void> => billOps.refreshBills(this.ctx);
  claimChanged = (orderId: string, claim: Parameters<typeof billOps.claimChanged>[2]) =>
    billOps.claimChanged(this.ctx, orderId, claim);
  saveBill = (label: string) => billOps.saveBill(this.ctx, label);
  /** A bill from lines that did not come from the cart (a QR order accepted at the till, MOD-04). */
  saveExternalBill = (input: billOps.ExternalBill) => billOps.saveExternalBill(this.ctx, input);
  openBill = (id: string) => billOps.openBill(this.ctx, id);
  closeBill = (discard = false) => billOps.closeBill(this.ctx, discard);
  renameBill = (label: string) => billOps.renameBill(this.ctx, label);
  sendBill = (reason = "", grant?: ApprovalGrant) => billOps.sendBill(this.ctx, reason, grant);
  voidBill = (input: Parameters<typeof billOps.voidBill>[1], grant?: ApprovalGrant) =>
    billOps.voidBill(this.ctx, input, grant);
  payPart = (method: PaymentMethod, amount: number, tendered: number, reference = "", intentId?: string) =>
    billOps.payPart(this.ctx, method, amount, tendered, reference, intentId);
  /** The order on screen and the signed-in cashier, for a new QRIS bill (CORE-17). */
  qrisTarget = () => qris.qrisTarget(this.ctx);
  /** A paid QRIS bill as a payment of the sale on the pay screen. */
  payQris = (method: PaymentMethod, captured: { intent_id: string; amount: number }) =>
    qris.takeQris(this.ctx, method, captured);
  splitBill = (a: Assignment, n: number) => billOps.splitBill(this.ctx, a, n);
  dismissBillNotice = (id: string) => billOps.dismissBillNotice(this.ctx, id);
  refundBasis = (orderId: string) => refunds.basisFor(this.ctx, orderId);
  refund = (id: string, input: refunds.RefundInput, grant?: ApprovalGrant) =>
    refunds.createRefund(this.ctx, id, input, grant);

  // --- customers (CORE-30) and kasbon (CORE-20); see engine-customers.ts ---

  refreshCustomers = () => people.refreshCustomers(this.ctx);
  setCustomer = (c: Customer | null) => people.setCustomer(this.ctx, c);
  createCustomer = (input: NewCustomer) => people.createCustomer(this.ctx, input);
  payKasbon = (method: PaymentMethod, amount: number, due: string, grant?: ApprovalGrant) =>
    people.payKasbon(this.ctx, method, amount, due, grant);
  repayKasbon = (input: RepayInput) => people.repayKasbon(this.ctx, input);

  // --- filters ---

  setCategory(id: string | null): void {
    this.set({ categoryId: id });
  }

  setQuery(query: string): void {
    this.set({ query });
  }

  dismissNotice(): void {
    if (this.state.notice) this.set({ notice: null });
  }

  // --- cart ---

  /**
   * One tap on a product. Several variants need a choice first; the screen asks, then calls `add`. A product
   * with option groups opens the options sheet (`state.options`), which also asks the variant (CORE-09).
   */
  tap(productId: string): "added" | "choose_variant" | "choose_options" | "choose_unit" | "unknown" {
    const product = this.state.catalog.products.find((p) => p.id === productId);
    if (!product) return "unknown";
    if (hasOptions(product, this.state.catalog)) {
      if (this.state.pay.step === "closed" && this.state.cart) this.set({ options: { productId } });
      return "choose_options";
    }
    if (product.variants.length > 1) return "choose_variant";
    return this.addVariant(productId, product.variants[0].id) ? "choose_unit" : "added";
  }

  /**
   * One tap on a variant (the product's only one, or the one picked in the variant sheet). A variant with extra
   * units (module retail.units) opens the unit picker and returns true; any other is added at once.
   */
  addVariant(productId: string, variantId: string): boolean {
    if (this.pickableUnits(variantId) && this.state.pay.step === "closed" && this.state.cart) {
      this.set({ unitPick: { productId, variantId } });
      return true;
    }
    this.add(productId, variantId);
    return false;
  }

  /** The unit picker's choice: `unitId` null is the base unit. */
  addWithUnit(productId: string, variantId: string, unitId: string | null): void {
    this.set({ unitPick: null });
    const product = this.state.catalog.products.find((p) => p.id === productId);
    const variant = product?.variants.find((v) => v.id === variantId);
    if (!product || !variant) return;
    this.edit((c) => this.addWithUnitTo(c, product, variant, unitId, 1000));
  }

  closeUnitPick(): void {
    if (this.state.unitPick) this.set({ unitPick: null });
  }

  /** True when a variant can be sold in an extra unit, so the cashier must choose. */
  private pickableUnits(variantId: string): boolean {
    return (unitsOf(variantId)?.units.length ?? 0) > 0;
  }

  /** The line unit of a variant's chosen unit; undefined for a variant without unit settings (as without the module). */
  private lineUnit(
    variantId: string,
    unitId: string | null,
  ): { unit: LineUnit; price: number | null } | undefined {
    const setup = unitsOf(variantId);
    if (!setup) return undefined;
    if (unitId === null)
      return { unit: { id: null, name: setup.base_name, factor_milli: 1000 }, price: null };
    const u: UnitChoice | undefined = setup.units.find((x) => x.id === unitId);
    return u ? { unit: { id: u.id, name: u.name, factor_milli: u.factor_milli }, price: u.price } : undefined;
  }

  private addWithUnitTo(
    c: Cart,
    product: CatalogProduct,
    variant: CatalogVariant,
    unitId: string | null,
    qtyMilli: number,
    separate = false,
  ): Cart {
    const chosen = this.lineUnit(variant.id, unitId);
    const base = priced(c.id, variant);
    if (!chosen) return addItem(c, product, base, this.deps, qtyMilli, [], undefined, separate);
    // An extra unit is priced by its own price, not the variant's (or a module's variant-level) price.
    const v = chosen.price === null ? base : { ...variant, price: chosen.price };
    return addItem(c, product, v, this.deps, qtyMilli, [], chosen.unit, separate);
  }

  /**
   * Put a variant on the cart. With `separate` it always starts a new line (a loyalty reward); the id of the line that
   * took it (new or merged) comes back, or null when nothing was added (no cart, payment open, unknown product).
   */
  add(
    productId: string,
    variantId: string,
    qtyMilli = 1000,
    opts: { separate?: boolean } = {},
  ): string | null {
    const product = this.state.catalog.products.find((p) => p.id === productId);
    const variant = product?.variants.find((v) => v.id === variantId);
    if (!product || !variant) return null;
    let id: string | null = null;
    this.edit((c) => {
      const next = this.addWithUnitTo(c, product, variant, null, qtyMilli, opts.separate === true);
      id = lineIdAfterAdd(c, next);
      return next;
    });
    return id;
  }

  /**
   * The options sheet's "Tambah": the variant and the options, checked against each group's min and max. A
   * required group without a choice keeps the product out of the cart (CORE-09 criterion 1).
   */
  addWithOptions(productId: string, variantId: string, selection: Selection): "added" | "invalid" {
    const product = this.state.catalog.products.find((p) => p.id === productId);
    const variant = product?.variants.find((v) => v.id === variantId);
    if (!product || !variant || !this.state.cart || this.state.pay.step !== "closed") return "invalid";
    const groups = productGroups(product, this.state.catalog);
    if (Object.keys(checkSelection(groups, selection)).length > 0) return "invalid";
    const mods = toLineModifiers(groups, selection);
    if (!mods) return "invalid";
    this.edit((c) => addItem(c, product, priced(c.id, variant), this.deps, 1000, mods));
    this.set({ options: null });
    return "added";
  }

  closeOptions(): void {
    if (this.state.options) this.set({ options: null });
  }

  /** A code from the keyboard scanner or the camera. An unknown code adds nothing (CORE-11 rule 5). */
  scan(code: string): "added" | "unknown" {
    if (this.state.pay.step !== "closed") return "unknown";
    // A code printed on an extra unit (a dus barcode, module retail.units) adds that variant in that unit.
    const byUnit = unitByBarcode(code);
    if (byUnit && this.state.cart) {
      const product = this.state.catalog.products.find((p) =>
        p.variants.some((v) => v.id === byUnit.variant_id),
      );
      const variant = product?.variants.find((v) => v.id === byUnit.variant_id);
      if (product && variant) {
        this.edit((c) => this.addWithUnitTo(c, product, variant, byUnit.unit.id, 1000));
        this.set({ notice: { kind: "added", name: product.name } });
        return "added";
      }
    }
    const hit = findByCode(this.state.catalog.products, code);
    if (!hit || !this.state.cart) {
      this.set({ notice: { kind: "unknown_code", code: code.trim() } });
      return "unknown";
    }
    if (hasOptions(hit.product, this.state.catalog)) {
      this.set({ options: { productId: hit.product.id, variantId: hit.variant.id } });
      return "added";
    }
    this.edit((c) => addItem(c, hit.product, priced(c.id, hit.variant), this.deps));
    this.set({ notice: { kind: "added", name: hit.product.name } });
    return "added";
  }

  setQty(lineId: string, qtyMilli: number): void {
    // A saved line of an open bill goes away only through a void with a reason (CORE-23 rule 2).
    if (qtyMilli <= 0 && this.savedLine(lineId)) return;
    this.edit((c) => setQty(c, lineId, qtyMilli));
  }

  remove(lineId: string): void {
    if (this.savedLine(lineId)) return;
    this.edit((c) => removeLine(c, lineId));
  }

  /**
   * A module changed which price list the cart uses (the online channel, MOD-06): lines not saved yet take the
   * module's price, or the catalog price when it has none. Saved lines of an open bill keep theirs.
   */
  reprice(): void {
    const catalogPrice = (variantId: string): number | undefined => {
      for (const p of this.state.catalog.products) {
        const v = p.variants.find((x) => x.id === variantId);
        if (v) return v.price;
      }
      return undefined;
    };
    this.edit((c) =>
      repriceLines(
        c,
        // A line in an extra unit keeps the price of its unit; the others take the variant-level price.
        (l) =>
          l.unit && l.unit.id !== null
            ? (l.base_price ?? l.unit_price)
            : (hookedPrice(c.id, l.variant_id) ?? catalogPrice(l.variant_id) ?? l.unit_price),
        (id) => this.savedLine(id),
      ),
    );
  }

  /** True for a line the open bill on screen already had when it was opened. */
  savedLine(lineId: string): boolean {
    const open = this.state.cart?.open;
    return open !== undefined && lineId in open.base;
  }

  setNote(lineId: string, note: string): void {
    this.edit((c) => setNote(c, lineId, note));
  }

  setOrderType(type: OrderType): void {
    this.edit((c) => setOrderType(c, type));
  }

  clear(): void {
    // On an open bill only the lines not yet saved are cleared; saved ones need a void.
    this.edit((c) =>
      c.open
        ? {
            ...c,
            lines: c.lines.map((l) => (this.savedLine(l.id) ? l : { ...l, status: "removed" as const })),
          }
        : clearLines(c),
    );
  }

  private edit(fn: (c: Cart) => Cart): void {
    const cart = this.state.cart;
    // While the payment screen is open the cart is not for editing: what is paid is what was shown.
    if (!cart || this.state.pay.step !== "closed") return;
    const next = fn(cart);
    if (next === cart) return;
    this.set({ cart: next, save: "saving" });
    this.dirty = true;
    this.worker ??= this.drain();
  }

  // --- saving ---

  /** Writes the latest cart; changes made while a write runs are folded into one more write. */
  private async drain(): Promise<void> {
    try {
      while (this.dirty) {
        this.dirty = false;
        const cart = this.state.cart;
        if (!cart) break;
        try {
          if (cart.open) await this.bills.saveEdit(cart);
          else await this.repo.save(cart);
          if (!this.dirty) this.set({ save: "saved" });
        } catch {
          this.set({ save: "error" });
          this.dirty = false;
        }
      }
    } finally {
      this.worker = null;
    }
  }

  /** Resolves when everything changed so far is on disk. */
  async flush(): Promise<void> {
    while (this.worker) await this.worker;
  }

  /** Try again after a failed save, with the cart as it is now. */
  retrySave(): void {
    if (!this.state.cart) return;
    this.set({ save: "saving" });
    this.dirty = true;
    this.worker ??= this.drain();
  }
}
