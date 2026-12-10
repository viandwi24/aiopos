// Everything the cashier screen reads from and writes to the local store. No network: the catalog,
// settings and identity were put in the store by pairing and pull; the cart is written here.

import type { Approval, LocalStore, Mutation, MutationType, Row } from "@pos/sync";
import { type ApprovalGrant, toApproval } from "./approval";
import type { Deps } from "./cart";
import { closeShiftRows, type MovementInput, movementPayload, movementRow } from "./cash";
import {
  normalizeCatalog,
  type RawCategory,
  type RawModifierGroup,
  type RawProduct,
  type RawVariant,
} from "./catalog";
import { type CompletionError, completeOrder, openShiftRow, PAID, type TenderInput } from "./checkout";
import { DISCOUNT_PRESETS_TABLE, readDiscountPresets } from "./discounts";
import { PAYMENT_METHODS_TABLE, readPaymentMethods } from "./methods";
import { copyPricing } from "./pricing";
import { nextReceiptNumber } from "./receipt-number";
import { cartToRows, DRAFT, rowsToCart } from "./rows";
import { STAFF_TABLE, type StaffRow } from "./staff";
import type {
  Cart,
  CashierSession,
  CashierSettings,
  Catalog,
  DeviceIdentity,
  DiscountPreset,
  PaymentMethod,
  Sale,
  SalePayment,
  Shift,
} from "./types";

/** A paid order stays sold after a refund (CORE-24): `partially_refunded` and `refunded` are set on this device. */
export const SOLD: ReadonlyArray<string> = [PAID, "partially_refunded", "refunded"];

export const META = {
  device: "device",
  session: "session",
  settings: "settings",
  active: "cashier.active_order",
  /** Pairing keeps the token and the revoked mark here too (device/storage.ts). */
  token: "device.token",
  revoked: "device.revoked",
  /** Why the screen is locked (`idle`, `removed`), or empty. A reload does not unlock. */
  lock: "cashier.lock",
  /** Wrong-PIN counts and lock times per staff on this device (pin/lockout.ts). */
  pinAttempts: "pin.attempts",
  /**
   * Shifts the server closed with `note_required` (CORE-27 rule 3): `{ [shift_id]: { closed_by } }`. Written by
   * the sync transport when it sees the answer (api/sync-transport.ts); cleared when `shift.note` is queued.
   */
  noteRequired: "cashier.note_required",
} as const;

/** One shift the server wants a note for, and who closed it (only the closer may send `shift.note`). */
export interface NoteRequest {
  shift_id: string;
  closed_by: string | null;
}

/**
 * Fills the fields a pulled settings entity may leave out. Never a stand-in for settings that were not pulled:
 * without a stored tax rate `settings()` returns null and the cashier does not sell (#142).
 */
export const DEFAULT_SETTINGS: CashierSettings = {
  timezone: "Asia/Jakarta",
  order_types_enabled: true,
  default_order_type: "dine_in",
  shift_required: true,
  tax_rate_bp: 0,
  tax_inclusive: false,
  tax_includes_service: false,
  service_charge_bp: 0,
  service_order_types: [],
  rounding_mode: "none",
  rounding_unit: 1,
};

export interface Locks {
  request<T>(name: string, callback: () => Promise<T>): Promise<T>;
}

/** Receipt numbers are read and taken inside this lock (all tabs). */
export const LOCK_NAME = "pos-cashier-receipt-number";
/** Paying, the drawer and open-bill writes share this lock. */
export const PAY_LOCK = "pos-cashier-pay";

/** Browser Web Locks (all tabs); without them, a queue inside this page. */
export function browserLocks(): Locks {
  const l = (
    globalThis as {
      navigator?: { locks?: { request: (n: string, cb: () => Promise<unknown>) => Promise<unknown> } };
    }
  ).navigator?.locks;
  if (l) return { request: <T>(n: string, cb: () => Promise<T>) => l.request(n, cb) as Promise<T> };
  return inPageLocks();
}

export function inPageLocks(): Locks {
  let tail: Promise<unknown> = Promise.resolve();
  return {
    request<T>(_name: string, callback: () => Promise<T>): Promise<T> {
      const run = tail.then(callback, callback);
      tail = run.catch(() => undefined);
      return run;
    },
  };
}

export class CashierRepository {
  constructor(
    readonly store: LocalStore,
    readonly locks: Locks = browserLocks(),
  ) {}

  identity(): Promise<DeviceIdentity | undefined> {
    return this.store.getMeta<DeviceIdentity>(META.device);
  }

  session(): Promise<CashierSession | undefined> {
    return this.store.getMeta<CashierSession>(META.session);
  }

  /** The server refused this device's token. */
  async revoked(): Promise<boolean> {
    return Boolean(await this.store.getMeta<string | null>(META.revoked));
  }

  /** Why the screen is locked, if it is. A reload does not unlock it. */
  async lockReason(): Promise<"idle" | "removed" | "manual" | null> {
    const v = await this.store.getMeta<string | null>(META.lock);
    return v === "idle" || v === "removed" || v === "manual" ? v : null;
  }

  setLock(reason: "idle" | "removed" | "manual" | null): Promise<void> {
    return this.store.setMeta(META.lock, reason);
  }

  /** True when this person is on the device's staff list but no longer allowed (archived or without a PIN). */
  async staffRemoved(id: string): Promise<boolean> {
    const row = await this.store.get<StaffRow>(STAFF_TABLE, id);
    return row !== undefined && (Boolean(row.archived_at) || row.pin_hash === "");
  }

  /** The staff rows on this device (also archived ones; callers filter). */
  staffRows(): Promise<StaffRow[]> {
    return this.store.list<StaffRow>(STAFF_TABLE);
  }

  /** Discount limit of a person in basis points (CORE-12 rule 3); 0 when unknown. */
  async discountLimit(id: string): Promise<number> {
    const row = await this.store.get<StaffRow>(STAFF_TABLE, id);
    const v = row?.discount_limit_bp;
    return typeof v === "number" && Number.isSafeInteger(v) && v >= 0 && !row?.archived_at ? v : 0;
  }

  /** Enabled payment methods of the business by `sort` (sync entity `payment_method`); cash alone before the first sync. */
  async paymentMethods(): Promise<PaymentMethod[]> {
    return readPaymentMethods(await this.store.list<Row>(PAYMENT_METHODS_TABLE));
  }

  /** Enabled ready-made discounts by `sort` (sync entity `discount_preset`); none before the first sync (PAR-02). */
  async discountPresets(): Promise<DiscountPreset[]> {
    return readDiscountPresets(await this.store.list<Row>(DISCOUNT_PRESETS_TABLE));
  }

  /** Permissions of a person on this device's staff list (empty when the row is missing). */
  async permissions(id: string): Promise<string[]> {
    const row = await this.store.get<StaffRow>(STAFF_TABLE, id);
    return Array.isArray(row?.permissions) ? row.permissions.filter((p) => typeof p === "string") : [];
  }

  /** The business settings pulled from the server, or null while there are none (the cashier must not guess a tax rate). */
  async settings(): Promise<CashierSettings | null> {
    const stored = await this.store.getMeta<Partial<CashierSettings>>(META.settings);
    if (!stored || !Number.isSafeInteger(stored.tax_rate_bp)) return null;
    return { ...DEFAULT_SETTINGS, ...stored };
  }

  async catalog(): Promise<Catalog> {
    const [categories, products, variants, groups] = await Promise.all([
      this.store.list<Row & RawCategory>("categories"),
      this.store.list<Row & RawProduct>("products"),
      this.store.list<Row & RawVariant>("product_variants"),
      this.store.list<Row & RawModifierGroup>("modifier_groups").catch(() => []),
    ]);
    return normalizeCatalog(categories, products, variants, groups);
  }

  /** The draft the cashier was working on, also after the app was closed or crashed. */
  async loadActive(identity: DeviceIdentity): Promise<Cart | null> {
    const pointer = await this.store.getMeta<string>(META.active);
    if (pointer) {
      const cart = await this.read(pointer);
      if (cart && cart.identity.device_id === identity.device_id) return cart;
    }
    // Pointer lost or already paid: the newest draft of this device, if any.
    const orders = await this.store.list<Row>("orders");
    const drafts = orders
      .filter((o) => o.status === DRAFT && o.device_id === identity.device_id)
      .sort((a, b) => String(b.created_at).localeCompare(String(a.created_at)));
    for (const d of drafts) {
      const cart = await this.read(d.id);
      if (cart) return cart;
    }
    return null;
  }

  private async read(orderId: string): Promise<Cart | null> {
    const order = await this.store.get("orders", orderId);
    if (!order) return null;
    const ids = Array.isArray(order.line_ids) ? (order.line_ids as string[]) : [];
    const lines = await Promise.all(ids.map((id) => this.store.get("order_lines", id)));
    return rowsToCart(order, lines);
  }

  /**
   * A new empty draft with the next receipt number of this device and day. The numbers in use are read and
   * the draft written inside one lock, so two tabs cannot take the same number.
   */
  startOrder(
    identity: DeviceIdentity,
    session: CashierSession,
    settings: CashierSettings,
    deps: Deps,
  ): Promise<Cart> {
    return this.locks.request(LOCK_NAME, async () => {
      const cart = await this.makeCart(identity, session, settings, deps);
      await this.writeDraft(cart);
      await this.store.setMeta(META.active, cart.id);
      return cart;
    });
  }

  /**
   * An empty cart with the next receipt number, written nowhere and not made the active draft: for a bill that
   * does not come from the cashier's own cart (a guest's QR order the cashier accepted, MOD-04). The caller saves it
   * at once (`saveNew`), which stores the number, so the next cart does not take it again.
   */
  detachedCart(
    identity: DeviceIdentity,
    session: CashierSession,
    settings: CashierSettings,
    deps: Deps,
  ): Promise<Cart> {
    return this.locks.request(LOCK_NAME, () => this.makeCart(identity, session, settings, deps));
  }

  private async makeCart(
    identity: DeviceIdentity,
    session: CashierSession,
    settings: CashierSettings,
    deps: Deps,
  ): Promise<Cart> {
    const used = (await this.store.list<Row>("orders")).map((o) => String(o.number));
    const now = deps.now();
    return {
      id: deps.id(),
      number: nextReceiptNumber(
        used,
        { outlet: identity.outlet_code, device: identity.device_code },
        now,
        settings.timezone,
      ),
      identity,
      created_by: session.membership_id,
      created_at: now.toISOString(),
      order_type: settings.order_types_enabled ? settings.default_order_type : null,
      pricing: copyPricing(settings),
      lines: [],
    };
  }

  /**
   * Order and lines in one local transaction. No mutation: a cart is not sent anywhere. The status is read
   * again inside the lock: a tab that still shows an order which another tab paid must not turn it back
   * into a draft (it would be paid twice).
   */
  save(cart: Cart): Promise<void> {
    return this.locks.request(PAY_LOCK, async () => {
      const stored = await this.store.get("orders", cart.id);
      if (stored && stored.status !== DRAFT) throw new Error("order_not_draft");
      await this.writeDraft(cart);
    });
  }

  /** The unguarded write. Callers already hold the lock (a nested request would wait for itself). */
  private async writeDraft(cart: Cart): Promise<void> {
    const { order, lines } = cartToRows(cart);
    await this.store.write({
      puts: [{ table: "orders", row: order }, ...lines.map((row) => ({ table: "order_lines", row }))],
    });
  }

  /** The open shift of this device's drawer, if any (CORE-25: one open shift per drawer). */
  async currentShift(identity: DeviceIdentity): Promise<Shift | null> {
    const shifts = await this.store.list<Row>("shifts");
    const open = shifts
      .filter((s) => s.status === "open" && s.device_id === identity.device_id)
      .sort((a, b) => String(b.opened_at).localeCompare(String(a.opened_at)));
    return (open[0] as unknown as Shift | undefined) ?? null;
  }

  /**
   * Open the drawer with the starting cash. The check and the write share one lock, so two tabs cannot open
   * two shifts; a second call returns the shift that is already open.
   */
  openShift(
    identity: DeviceIdentity,
    session: CashierSession,
    openingCash: number,
    deps: Deps,
  ): Promise<Shift> {
    return this.locks.request(PAY_LOCK, async () => {
      const existing = await this.currentShift(identity);
      if (existing) return existing;
      const shift = openShiftRow(identity, session, openingCash, deps);
      await this.store.write({
        puts: [{ table: "shifts", row: { ...shift } }],
        mutations: [{ type: "shift.open", actor_id: session.membership_id, payload: { shift } }],
      });
      return shift;
    });
  }

  /**
   * Pay the order: the paid order, its payments and the `order.complete` mutation (with the discount approvals in
   * its envelope) are written in one local transaction, so there is never a paid order without its mutation.
   * Inside the lock the order status and the open shift are read again: an order already paid in another tab is
   * not paid twice, and the payment goes to the shift that is open now (CORE-16 rule 3, "a payment belongs to
   * the shift open when it was paid"), not to the one the screen last showed. Another tab may have closed it.
   */
  complete(
    cart: Cart,
    session: CashierSession,
    tenders: ReadonlyArray<TenderInput>,
    deps: Deps,
    options: {
      shiftRequired: boolean;
      /** Digital receipt token (CORE-22): kept on the order and sent as `receipt.link` after `order.complete`. */
      receiptToken?: string;
      /** More envelope approvals, e.g. a kasbon over the limit (`receivable.over_limit`, target = kasbon id). */
      approvals?: Approval[];
      /** Mutations of modules (sale-hooks.ts), written right after the sale in the same transaction. */
      extra?: ReadonlyArray<{ type: MutationType; payload: Mutation["payload"] }>;
    },
  ): Promise<(Sale & { shift: Shift | null }) | { error: CompletionError | "already_paid" | "no_shift" }> {
    return this.locks.request(PAY_LOCK, async () => {
      const stored = await this.store.get("orders", cart.id);
      if (stored && stored.status === PAID) return { error: "already_paid" as const };
      const shift = await this.currentShift(cart.identity);
      if (options.shiftRequired && !shift) return { error: "no_shift" as const };
      // An open bill's part payments (CORE-15) count toward the total; the server already has them.
      const names = new Map((await this.paymentMethods()).map((m) => [m.code, m.name]));
      const prior: SalePayment[] = (cart.open?.payments ?? []).map((p) => ({
        id: p.id,
        method_code: p.method_code,
        method_name: names.get(p.method_code) ?? p.method_code,
        kind: p.method_code === "cash" ? "cash" : "manual",
        amount: p.amount,
      }));
      const done = completeOrder(cart, shift, session, tenders, deps, prior);
      if ("error" in done) return done;
      const token = options.receiptToken;
      const approvals = [...done.approvals, ...(options.approvals ?? [])];
      const puts = token
        ? done.puts.map((p) => (p.table === "orders" ? { ...p, row: { ...p.row, receipt_token: token } } : p))
        : done.puts;
      await this.store.write({
        puts: [...cartToRows(cart).lines.map((row) => ({ table: "order_lines", row })), ...puts],
        mutations: [
          {
            type: "order.complete",
            actor_id: session.membership_id,
            payload: done.payload,
            ...(approvals.length > 0 ? { approvals } : {}),
          },
          // After the mutation that paid the order (receipts.md, token flow step 2): same transaction, next seq.
          ...(token
            ? [
                {
                  type: "receipt.link" as const,
                  actor_id: session.membership_id,
                  payload: { order_id: cart.id, token },
                },
              ]
            : []),
          ...(options.extra ?? []).map((m) => ({ ...m, actor_id: session.membership_id })),
        ],
      });
      return { ...done.sale, ...(token ? { receipt_token: token } : {}), shift };
    });
  }

  /** Paid orders of this device (also refunded ones), newest first (CORE-34: the history is local, US-102). */
  async paidOrders(identity: DeviceIdentity): Promise<Row[]> {
    const orders = await this.store.list<Row>("orders");
    return orders
      .filter((o) => SOLD.includes(String(o.status)) && o.device_id === identity.device_id)
      .sort((a, b) => String(b.closed_at ?? b.created_at).localeCompare(String(a.closed_at ?? a.created_at)));
  }

  /** The lines of a stored order, in the order they were added. */
  async orderLines(order: Row): Promise<Row[]> {
    const ids = Array.isArray(order.line_ids) ? (order.line_ids as string[]) : [];
    const rows = await Promise.all(ids.map((id) => this.store.get("order_lines", id)));
    return rows.filter((r): r is Row => r !== undefined);
  }

  /** The payment rows of a stored order. */
  async orderPayments(order: Row): Promise<Row[]> {
    const ids = Array.isArray(order.payment_ids) ? (order.payment_ids as string[]) : [];
    const rows = await Promise.all(ids.map((id) => this.store.get("payments", id)));
    return rows.filter((r): r is Row => r !== undefined);
  }

  /**
   * Cash in or out of the drawer (CORE-26): the row and its `cash.movement` mutation in one local transaction.
   * Written only while `shiftId` is still the open shift of this device, so a movement never lands on a shift
   * another tab just closed (the server would reject it as `shift_closed`).
   */
  recordMovement(
    identity: DeviceIdentity,
    session: CashierSession,
    shiftId: string,
    input: MovementInput,
    deps: Deps,
    /** A supervisor's PIN for a pay out without `cash.pay_out` (CORE-26 rule 2); target = the movement id. */
    grant?: ApprovalGrant,
  ): Promise<Row | { error: "no_shift" }> {
    return this.locks.request(PAY_LOCK, async () => {
      const shift = await this.currentShift(identity);
      if (!shift || shift.id !== shiftId) return { error: "no_shift" as const };
      const row = movementRow(shift, session, input, deps);
      const approval = grant ? toApproval(grant, row.id, deps.id()) : null;
      await this.store.write({
        puts: [
          { table: "cash_movements", row: approval ? { ...row, approved_by: approval.approver_id } : row },
        ],
        mutations: [
          {
            type: "cash.movement",
            actor_id: session.membership_id,
            payload: movementPayload(row),
            ...(approval ? { approvals: [approval] } : {}),
          },
        ],
      });
      return row;
    });
  }

  /** Cash in and out of one shift, newest first (shown on the shift sheet). */
  async movements(shiftId: string): Promise<Row[]> {
    const rows = await this.store.list<Row>("cash_movements");
    return rows
      .filter((r) => r.shift_id === shiftId)
      .sort((a, b) => String(b.created_at).localeCompare(String(a.created_at)));
  }

  /**
   * Blind close (CORE-27): the shift is marked closed here and `shift.close` carries only the counted cash. The
   * server computes expected cash and variance and tells only those allowed to see them.
   */
  closeShift(
    identity: DeviceIdentity,
    session: CashierSession,
    shiftId: string,
    counted: number,
    note: string,
    deps: Deps,
  ): Promise<{ ok: true } | { error: "no_shift" }> {
    return this.locks.request(PAY_LOCK, async () => {
      const shift = await this.currentShift(identity);
      if (!shift || shift.id !== shiftId) return { error: "no_shift" as const };
      const { row, payload } = closeShiftRows(shift, session, counted, note, deps);
      await this.store.write({
        puts: [{ table: "shifts", row }],
        mutations: [{ type: "shift.close", actor_id: session.membership_id, payload }],
      });
      return { ok: true as const };
    });
  }

  /** Keep the shifts the server answered `note_required` for, until the closer sends the note. */
  recordNoteRequests(requests: ReadonlyArray<NoteRequest>): Promise<void> {
    return this.locks.request(PAY_LOCK, async () => {
      const map = { ...((await this.store.getMeta<Record<string, unknown>>(META.noteRequired)) ?? {}) };
      for (const r of requests) {
        // Already answered with a note on this device: a repeated answer (duplicate) does not ask again.
        const shift = await this.store.get("shifts", r.shift_id);
        if (shift && typeof shift.close_note === "string" && shift.close_note !== "") continue;
        map[r.shift_id] = { closed_by: r.closed_by };
      }
      await this.store.setMeta(META.noteRequired, map);
    });
  }

  /** Shifts the server asked a note for, oldest first (see `META.noteRequired`). */
  async noteRequests(): Promise<NoteRequest[]> {
    const map = (await this.store.getMeta<Record<string, { closed_by?: unknown }>>(META.noteRequired)) ?? {};
    return Object.entries(map).map(([shift_id, v]) => ({
      shift_id,
      closed_by: typeof v?.closed_by === "string" ? v.closed_by : null,
    }));
  }

  /**
   * The note the server asked for after a blind close (`shift.note`, docs/specs/cash.md). Only the person who
   * closed the shift may send it (`not_closer`), so the caller passes the signed-in session. The local shift row
   * keeps the note too, and the request is dropped from the list in the same step.
   */
  sendShiftNote(
    session: CashierSession,
    shiftId: string,
    note: string,
  ): Promise<{ ok: true } | { error: "not_requested" }> {
    return this.locks.request(PAY_LOCK, async () => {
      const map = { ...((await this.store.getMeta<Record<string, unknown>>(META.noteRequired)) ?? {}) };
      if (!(shiftId in map)) return { error: "not_requested" as const };
      const shift = await this.store.get("shifts", shiftId);
      await this.store.write({
        puts: shift ? [{ table: "shifts", row: { ...shift, close_note: note.trim() } }] : [],
        mutations: [
          {
            type: "shift.note",
            actor_id: session.membership_id,
            payload: { shift_id: shiftId, close_note: note.trim() },
          },
        ],
      });
      delete map[shiftId];
      await this.store.setMeta(META.noteRequired, map);
      return { ok: true as const };
    });
  }
}
