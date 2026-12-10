// What the open bills, voids, part payments, splits and refunds read from and write to the local store. Every
// write is the local row and its mutation in one transaction (offline-sync.md section 3); nothing is deleted.

import { settlePayments } from "@pos/contracts";
import type {
  Approval,
  LocalStore,
  Mutation,
  MutationType,
  NewMutation,
  OpenOrderOp,
  OrderSplitPayload,
  OrderVoidPayload,
  RefundCreatePayload,
  Row,
} from "@pos/sync";
import { activeLines, type Deps } from "./cart";
import { lineIn, OPEN_ORDERS_TABLE, type OpenBill, overlay, readOpenBill } from "./openbill";
import { chargeFields } from "./pricing";
import { nextReceiptNumber } from "./receipt-number";
import { REFUNDS_TABLE } from "./refund";
import { LOCK_NAME, type Locks, PAY_LOCK } from "./repository";
import { cartToRows } from "./rows";
import type { Cart, CashierSession, CashierSettings, DeviceIdentity, SalePayment } from "./types";

export const BILL_META = {
  /** The open bill on screen with its unsent edits (a reload keeps them). */
  edit: "cashier.open_edit",
  /** Answers about open bills, voids and refunds the cashier should read (stale, moved, rejected). */
  notices: "cashier.bill_notices",
} as const;

const MAX_NOTICES = 20;

export interface BillNotice {
  id: string;
  kind: "stale" | "moved" | "rejected" | "review";
  type: MutationType;
  code?: string;
  order_id?: string;
}

/** One push answer with what the server said besides the result (`stale_line_ids`, `moved_to_order_id`). */
export interface PushAnswer {
  mutation: Mutation;
  result: string;
  code?: string;
  stale_line_ids?: string[];
  moved_to_order_id?: string;
}

const BILL_TYPES: ReadonlyArray<MutationType> = [
  "order.save_open",
  "order.lines_changed",
  "order.add_payment",
  "order.split",
  "order.void",
  "refund.create",
];

const orderIdOf = (m: Mutation): string | undefined => {
  const p = (m.payload ?? {}) as Record<string, unknown>;
  const nested = (p.order ?? p.refund) as Record<string, unknown> | undefined;
  const id = p.order_id ?? nested?.order_id ?? nested?.id;
  return typeof id === "string" ? id : undefined;
};

/** Other mutations whose refusal the cashier must hear about (CORE-30, CORE-20: customers and kasbon). */
const NOTICE_TYPES: ReadonlyArray<MutationType> = [
  ...BILL_TYPES,
  "order.complete",
  "customer.upsert",
  "receivable.payment",
];

/** needs_review codes worth telling the cashier (the rest is for the owner only). */
const REVIEW_NOTICES = [
  "double_payment",
  "paid_after_close",
  "added_after_paid",
  "added_after_close",
  "order_closed",
  "line_voided",
  "receivable_over_limit",
  "customer_unknown",
  "phone_taken",
  "repayment_over",
  "receivable_closed",
  "customer_mismatch",
];

/** The answers a cashier must hear about: lost edits, lines moved to a follow-up bill, refusals. Pure. */
export function noticesFrom(answers: ReadonlyArray<PushAnswer>): BillNotice[] {
  const out: BillNotice[] = [];
  for (const a of answers) {
    const m = a.mutation;
    const shown = NOTICE_TYPES.includes(m.type);
    const base = { type: m.type, order_id: orderIdOf(m), ...(a.code ? { code: a.code } : {}) };
    if (a.result === "rejected" && shown) out.push({ id: `${m.mutation_id}:r`, kind: "rejected", ...base });
    else if (a.moved_to_order_id) out.push({ id: `${m.mutation_id}:m`, kind: "moved", ...base });
    else if ((a.stale_line_ids?.length ?? 0) > 0)
      out.push({ id: `${m.mutation_id}:s`, kind: "stale", ...base });
    else if (a.result === "needs_review" && shown && a.code && REVIEW_NOTICES.includes(a.code))
      out.push({ id: `${m.mutation_id}:v`, kind: "review", ...base });
  }
  return out;
}

export class BillRepository {
  constructor(
    private readonly store: LocalStore,
    private readonly locks: Locks,
  ) {}

  /** Open bills of the outlet as this device shows them: the stored row with the pending outbox over it. */
  async views(): Promise<OpenBill[]> {
    const [rows, pending, rejected] = await Promise.all([
      this.store.list<Row>(OPEN_ORDERS_TABLE),
      this.store.pendingMutations(10_000),
      this.store.rejectedMutations(),
    ]);
    const refused = new Set(
      rejected.filter((r) => r.mutation.type === "order.save_open").map((r) => orderIdOf(r.mutation)),
    );
    const out: OpenBill[] = [];
    for (const row of rows) {
      if (row.archived_at || (row.local === true && refused.has(row.id))) continue;
      const bill = readOpenBill(row);
      const shown = bill && overlay(bill, pending);
      if (shown && shown.lines.length > 0) out.push(shown);
    }
    return out.sort((a, b) => a.created_at.localeCompare(b.created_at));
  }

  async view(id: string): Promise<OpenBill | null> {
    return (await this.views()).find((b) => b.id === id) ?? null;
  }

  /** Keep the claim the server answered or streamed on the stored row (shown in the list). */
  async setClaim(orderId: string, claim: OpenBill["claim"]): Promise<boolean> {
    const row = await this.store.get<Row>(OPEN_ORDERS_TABLE, orderId);
    if (!row || row.archived_at) return false;
    await this.store.write({ puts: [{ table: OPEN_ORDERS_TABLE, row: { ...row, claim } }] });
    return true;
  }

  /**
   * "Simpan" on a new cart (CORE-14 rule 1): the cart becomes an open bill with a label. The order row keeps
   * the receipt number taken; the `open_orders` row shows the bill here until the server sends its own.
   */
  saveNew(
    cart: Cart,
    label: string,
    session: CashierSession,
    /** More rows and mutations written in the same local transaction, queued after `order.save_open` (a module's). */
    extra?: { puts?: { table: string; row: Row }[]; mutations?: NewMutation[] },
  ): Promise<void> {
    return this.locks.request(PAY_LOCK, async () => {
      const { order } = cartToRows(cart);
      const lines = activeLines(cart).map(lineIn);
      const { line_ids: _l, ext: _e, ...orderBase } = order;
      const payload = {
        order: {
          ...orderBase,
          status: "open",
          label,
          shift_id: null,
          service_order_types: [...cart.pricing.service_order_types],
          ...chargeFields(cart.pricing),
        },
        lines,
      };
      const local: Row = {
        ...orderBase,
        status: "open",
        label,
        local: true,
        service_order_types: [...cart.pricing.service_order_types],
        ...chargeFields(cart.pricing),
        rounding_adjust: 0,
        paid_total: 0,
        payments: [],
        claim: null,
        lines,
      };
      await this.store.write({
        puts: [
          { table: "orders", row: { ...order, status: "open", label } },
          { table: OPEN_ORDERS_TABLE, row: local },
          ...(extra?.puts ?? []),
        ],
        mutations: [
          { type: "order.save_open", actor_id: session.membership_id, payload },
          ...(extra?.mutations ?? []),
        ],
      });
    });
  }

  /** Per-line operations (`order.lines_changed`); approvals for decreases name the line (`target_id`). */
  async sendChanges(orderId: string, ops: OpenOrderOp[], session: CashierSession, approvals: Approval[]) {
    await this.store.write({
      mutations: [
        {
          type: "order.lines_changed",
          actor_id: session.membership_id,
          payload: { order_id: orderId, ops },
          ...(approvals.length > 0 ? { approvals } : {}),
        },
      ],
    });
  }

  /** `order.void`: the whole unpaid bill or some of its lines (CORE-23). The local order row is marked. */
  voidOrder(payload: OrderVoidPayload, session: CashierSession, approvals: Approval[]): Promise<void> {
    return this.locks.request(PAY_LOCK, async () => {
      const order = await this.store.get<Row>("orders", payload.order_id);
      const whole = !payload.line_ids;
      await this.store.write({
        puts:
          whole && order && order.status !== "paid"
            ? [{ table: "orders", row: { ...order, status: "voided", voided_at: payload.voided_at } }]
            : [],
        mutations: [
          {
            type: "order.void",
            actor_id: session.membership_id,
            payload,
            ...(approvals.length > 0 ? { approvals } : {}),
          },
        ],
      });
    });
  }

  /**
   * One part payment of an open bill (`order.add_payment`, CORE-15 rule 3), to the shift open now. Cash may be
   * handed over in excess; the change comes from `settlePayments` and is not part of the amount.
   */
  addPayment(
    bill: OpenBill,
    shiftId: string | null,
    session: CashierSession,
    tender: {
      method_code: string;
      method_name: string;
      kind: "cash" | "manual" | "qris";
      amount: number;
      tendered: number;
      reference?: string;
      /** QRIS: the paid bill (CORE-17 server rule 7). */
      intent_id?: string;
    },
    deps: Deps,
    identity: DeviceIdentity,
  ): Promise<SalePayment | { error: "over" | "short" }> {
    return this.locks.request(PAY_LOCK, async () => {
      const cash = tender.kind === "cash";
      const settled = settlePayments(tender.amount, [
        { kind: cash ? "cash" : "other", tendered: tender.tendered },
      ]);
      if (settled.excess > 0) return { error: "over" as const };
      if (settled.remaining > 0) return { error: "short" as const };
      const at = deps.now().toISOString();
      const id = deps.id();
      const reference = (tender.reference ?? "").trim();
      const payment = {
        id,
        method_code: tender.method_code,
        amount: tender.amount,
        ...(cash ? { tendered: tender.tendered, change_due: settled.change_total } : {}),
        ...(!cash && reference ? { reference } : {}),
        ...(tender.intent_id ? { intent_id: tender.intent_id } : {}),
        created_at: at,
      };
      await this.store.write({
        puts: [
          {
            table: "payments",
            row: {
              ...payment,
              business_id: identity.business_id,
              outlet_id: identity.outlet_id,
              device_id: identity.device_id,
              shift_id: shiftId,
              order_id: bill.id,
              status: "captured",
              created_by: session.membership_id,
            },
          },
        ],
        mutations: [
          {
            type: "order.add_payment",
            actor_id: session.membership_id,
            payload: { order_id: bill.id, shift_id: shiftId, payment },
          },
        ],
      });
      return {
        id,
        method_code: tender.method_code,
        method_name: tender.method_name,
        kind: tender.kind,
        amount: tender.amount,
        ...(cash ? { tendered: tender.tendered, change_due: settled.change_total } : {}),
        ...(!cash && reference ? { reference } : {}),
        ...(tender.intent_id ? { intent_id: tender.intent_id } : {}),
      };
    });
  }

  /**
   * Per-item split (`order.split`): `n` receipt numbers of this device are taken and kept as order rows (so the
   * next sale does not reuse them) in the same lock and transaction as the mutation.
   */
  split(
    identity: DeviceIdentity,
    settings: CashierSettings,
    session: CashierSession,
    n: number,
    now: Date,
    build: (numbers: string[]) => OrderSplitPayload,
  ): Promise<OrderSplitPayload> {
    return this.locks.request(LOCK_NAME, async () => {
      const used = (await this.store.list<Row>("orders")).map((o) => String(o.number));
      const numbers: string[] = [];
      for (let i = 0; i < n; i++) {
        const next = nextReceiptNumber(
          [...used, ...numbers],
          { outlet: identity.outlet_code, device: identity.device_code },
          now,
          settings.timezone,
        );
        numbers.push(next);
      }
      const payload = build(numbers);
      await this.store.write({
        puts: payload.children.map((c) => ({
          table: "orders",
          row: {
            id: c.id,
            number: c.number,
            business_id: identity.business_id,
            outlet_id: identity.outlet_id,
            device_id: identity.device_id,
            status: "open",
            parent_order_id: payload.order_id,
            created_by: session.membership_id,
            created_at: now.toISOString(),
          },
        })),
        mutations: [{ type: "order.split", actor_id: session.membership_id, payload }],
      });
      return payload;
    });
  }

  // --- refunds (CORE-24) ---

  /** Refunds this device made for an order, oldest first. */
  async refundsOf(orderId: string): Promise<Row[]> {
    const rows = await this.store.list<Row>(REFUNDS_TABLE);
    return rows
      .filter((r) => r.order_id === orderId)
      .sort((a, b) => String(a.created_at).localeCompare(String(b.created_at)));
  }

  /** The refund row and its `refund.create` (with the `order.refund` approval) in one transaction. */
  createRefund(
    payload: RefundCreatePayload,
    row: Row,
    session: CashierSession,
    approvals: Approval[],
    /** The refunded order with its new status and `refunded_total`, written in the same transaction. */
    order?: Row,
  ): Promise<void> {
    return this.locks.request(PAY_LOCK, async () => {
      await this.store.write({
        puts: [
          { table: REFUNDS_TABLE, row: { ...row, created_by: session.membership_id } },
          ...(order ? [{ table: "orders", row: order }] : []),
        ],
        mutations: [
          {
            type: "refund.create",
            actor_id: session.membership_id,
            payload,
            ...(approvals.length > 0 ? { approvals } : {}),
          },
        ],
      });
    });
  }

  // --- the bill on screen, and notices ---

  saveEdit(cart: Cart | null): Promise<void> {
    return this.store.setMeta(BILL_META.edit, cart);
  }

  async loadEdit(): Promise<Cart | null> {
    const c = await this.store.getMeta<Cart | null>(BILL_META.edit);
    return c?.open && Array.isArray(c.lines) ? c : null;
  }

  async notices(): Promise<BillNotice[]> {
    return (await this.store.getMeta<BillNotice[]>(BILL_META.notices)) ?? [];
  }

  addNotices(list: ReadonlyArray<BillNotice>): Promise<void> {
    if (list.length === 0) return Promise.resolve();
    return this.locks.request(PAY_LOCK, async () => {
      const old = await this.notices();
      const seen = new Set(old.map((n) => n.id));
      const next = [...old, ...list.filter((n) => !seen.has(n.id))].slice(-MAX_NOTICES);
      await this.store.setMeta(BILL_META.notices, next);
    });
  }

  dismissNotice(id: string): Promise<void> {
    return this.locks.request(PAY_LOCK, async () => {
      await this.store.setMeta(
        BILL_META.notices,
        (await this.notices()).filter((n) => n.id !== id),
      );
    });
  }
}
