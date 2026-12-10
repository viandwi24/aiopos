// Customers and kasbon at the cashier (CORE-30, CORE-20; US-110, US-111, US-112). Functions over the engine
// context; CashierEngine exposes them as methods. Everything works offline: customers and kasbon are read from the
// local tables (sync entities `customer`, `receivable`) with the outbox over them, and every write is the local row
// and its mutation in one transaction (`customer.upsert`, `receivable.payment`).

import { settlePayments } from "@pos/contracts";
import { OVER_LIMIT_PERMISSION, RECEIVABLE_PAYMENT, type Row } from "@pos/sync";
import type { ReceiptData } from "@pos/ui/print";
import { type ApprovalGrant, isFresh, toApproval } from "./approval";
import { amountDue } from "./cart";
import {
  CUSTOMERS_TABLE,
  type Customer,
  type CustomerProblem,
  checkCustomer,
  checkDueDate,
  localDay,
  type NewCustomer,
  newCustomerRows,
  openKasbon,
  outstandingOf,
  overLimit,
  planRepayment,
  RECEIVABLES_TABLE,
  type RepayInput,
  type Repayment,
  type RepayProblem,
  readCustomers,
} from "./customers";
import { takeTender } from "./engine-pay";
import type { EngineCtx } from "./engine-state";
import { repaymentReceipt } from "./print/slips";
import { PAY_LOCK } from "./repository";
import type { Cart, PaymentMethod, Shift } from "./types";

/** Read customers and open kasbon again (after sync, a new customer, a kasbon sale or a repayment). */
export async function refreshCustomers(ctx: EngineCtx): Promise<void> {
  try {
    const store = ctx.repo.store;
    const [rows, kasbonRows, pending] = await Promise.all([
      store.list<Row>(CUSTOMERS_TABLE),
      store.list<Row>(RECEIVABLES_TABLE),
      store.pendingMutations(10_000),
    ]);
    ctx.set({ customers: readCustomers(rows), kasbon: openKasbon(kasbonRows, pending) });
    await dropArchived(ctx, rows);
  } catch {
    // A failed read keeps what is on screen; the next sync reads again.
  }
}

/**
 * The cart's customer was archived by the admin (a later pull): the server would refuse kasbon for them
 * (`customer_archived`), so they leave the cart before paying, with a notice. A kasbon tender for them goes too.
 */
async function dropArchived(ctx: EngineCtx, rows: ReadonlyArray<Row>): Promise<void> {
  const s = ctx.get();
  const cart = s.cart;
  const id = cart?.customer?.id;
  if (!cart?.customer || !id || s.pay.busy || s.pay.step === "done") return;
  const row = rows.find((r) => r.id === id);
  if (!row?.archived_at) return;
  const name = cart.customer.name;
  ctx.set({
    pay: { ...s.pay, tenders: s.pay.tenders.filter((t) => t.kind !== "receivable") },
    notice: { kind: "customer_archived", name },
  });
  await saveCart(ctx, { ...cart, customer: null });
}

async function saveCart(ctx: EngineCtx, next: Cart): Promise<void> {
  await ctx.flush();
  ctx.set({ cart: next });
  if (next.open) await ctx.bills.saveEdit(next);
  else await ctx.repo.save(next);
}

/**
 * The customer of the order on screen (CORE-30 rule 2), or none. Also while the payment screen is open, because
 * kasbon asks for a customer there; not once a kasbon tender for the chosen customer is entered.
 */
export async function setCustomer(
  ctx: EngineCtx,
  customer: Customer | null,
): Promise<"ok" | "locked" | "busy"> {
  const s = ctx.get();
  const cart = s.cart;
  if (!cart || s.pay.busy || s.pay.step === "done" || s.pay.step === "shift") return "busy";
  if (s.pay.tenders.some((t) => t.kind === "receivable")) return "locked";
  const next: Cart = {
    ...cart,
    customer: customer
      ? {
          id: customer.id,
          name: customer.name,
          phone: customer.phone,
          ...(customer.address ? { address: customer.address } : {}),
        }
      : null,
  };
  try {
    await saveCart(ctx, next);
    return "ok";
  } catch {
    ctx.set({ cart });
    return "busy";
  }
}

export type CreateCustomerResult =
  | { ok: true; customer: Customer }
  | { ok: false; reason: CustomerProblem | "failed" };

/** A new customer from the cashier (`customer.upsert`), usable at once, also offline. */
export async function createCustomer(ctx: EngineCtx, input: NewCustomer): Promise<CreateCustomerResult> {
  const problem = checkCustomer(input, ctx.get().customers);
  if (problem) return { ok: false, reason: problem };
  const session = await ctx.repo.session();
  if (!session) return { ok: false, reason: "failed" };
  const { row, payload, customer } = newCustomerRows(ctx.deps.id(), input);
  try {
    await ctx.repo.store.write({
      puts: [{ table: CUSTOMERS_TABLE, row }],
      mutations: [{ type: "customer.upsert", actor_id: session.membership_id, payload }],
    });
    ctx.drawerChanged(); // in the outbox: send soon
    await refreshCustomers(ctx);
    return { ok: true, customer };
  } catch {
    return { ok: false, reason: "failed" };
  }
}

export type KasbonResult =
  | "ok"
  | "no_customer"
  | "bad_date"
  | "past"
  | "too_far"
  | "multiple"
  | "over"
  | "needs_approval"
  | "expired"
  | "invalid"
  | "busy";

/**
 * Kasbon as a payment (CORE-20 rule 1): needs the order's customer and a due date (not before today, at most two
 * years on). Above the customer's limit (rule 4) the person needs `receivable.over_limit`, or a supervisor's grant
 * whose approval names the kasbon id (= the id of this payment). An amount below what is due is a part of a mixed
 * payment; the rest is paid with another method.
 */
export async function payKasbon(
  ctx: EngineCtx,
  method: PaymentMethod,
  amount: number,
  dueDate: string,
  grant?: ApprovalGrant,
): Promise<KasbonResult> {
  const s = ctx.get();
  const cart = s.cart;
  if (!cart || s.pay.step !== "cash" || s.pay.busy) return "busy";
  if (method.kind !== "receivable") return "invalid";
  if (!cart.customer) return "no_customer";
  if (s.pay.tenders.some((t) => t.kind === "receivable")) return "multiple";
  if (!Number.isSafeInteger(amount) || amount <= 0) return "invalid";
  const due = checkDueDate(dueDate, localDay(ctx.deps.now(), s.settings?.timezone ?? "Asia/Jakarta"));
  if (due !== "ok") return due === "invalid" ? "bad_date" : due;
  const remaining = settlePayments(
    amountDue(cart),
    s.pay.tenders.map((t) => ({ kind: t.kind === "cash" ? "cash" : "other", tendered: t.tendered })),
  ).remaining;
  if (amount > remaining) return "over";
  const known = s.customers.find((c) => c.id === cart.customer?.id);
  const over = known !== undefined && overLimit(known, outstandingOf(s.kasbon, known.id), amount);
  const session = await ctx.repo.session();
  if (!session) return "busy";
  let approval: ReturnType<typeof toApproval> | undefined;
  const id = ctx.deps.id();
  if (over && !s.permissions.includes(OVER_LIMIT_PERMISSION)) {
    if (!grant || grant.permission !== OVER_LIMIT_PERMISSION || grant.approver_id === session.membership_id)
      return "needs_approval";
    if (!isFresh(grant, ctx.deps.now())) return "expired";
    approval = toApproval(grant, id, ctx.deps.id());
  }
  await takeTender(
    ctx,
    {
      id,
      payment_id: id,
      method_code: method.code,
      method_name: method.name,
      kind: "receivable",
      tendered: amount,
      due_date: dueDate,
      ...(approval ? { approval } : {}),
    },
    amount < remaining,
  );
  return ctx.get().pay.error ? "invalid" : "ok";
}

export type RepayResult =
  | { ok: true; repayment: Repayment; receipt: ReceiptData | null }
  | { ok: false; reason: RepayProblem | "no_shift" | "busy" | "failed" };

/**
 * "Bayar kasbon" (US-112): a repayment of part or all of a customer's open kasbon, oldest due first. Cash goes to
 * the shift open now (CORE-20 rule 3) with its change; other methods carry an optional reference. Offline: the
 * outbox keeps `receivable.payment` and the list shows the new balance at once.
 */
export async function repayKasbon(ctx: EngineCtx, input: RepayInput): Promise<RepayResult> {
  const s = ctx.get();
  if (s.status !== "ready" || s.pay.step !== "closed") return { ok: false, reason: "busy" };
  const [identity, session] = await Promise.all([ctx.repo.identity(), ctx.repo.session()]);
  if (!identity || !session) return { ok: false, reason: "failed" };
  const customer = s.customers.find((c) => c.id === input.customerId);
  try {
    type Done = { error: RepayProblem | "no_shift" } | { plan: Repayment; shift: Shift | null; at: string };
    const done = await ctx.repo.locks.request(PAY_LOCK, async (): Promise<Done> => {
      const shift = await ctx.repo.currentShift(identity);
      if (input.kind === "cash" && (s.settings?.shift_required ?? true) && !shift)
        return { error: "no_shift" as const };
      const store = ctx.repo.store;
      const open = openKasbon(await store.list<Row>(RECEIVABLES_TABLE), await store.pendingMutations(10_000));
      const at = ctx.deps.now().toISOString();
      const plan = planRepayment(open, input, ctx.deps.id, at, shift?.id ?? null);
      if ("error" in plan) return { error: plan.error };
      await store.write({
        puts: plan.payload.payments.map((p) => ({
          table: "payments",
          row: {
            ...p,
            business_id: identity.business_id,
            outlet_id: identity.outlet_id,
            device_id: identity.device_id,
            shift_id: plan.payload.shift_id ?? null,
            customer_id: input.customerId,
            status: "captured",
            created_by: session.membership_id,
          },
        })),
        mutations: [{ type: RECEIVABLE_PAYMENT, actor_id: session.membership_id, payload: plan.payload }],
      });
      return { plan, shift, at };
    });
    if (!("plan" in done)) return { ok: false, reason: done.error };
    ctx.set({ shift: done.shift });
    ctx.drawerChanged();
    await refreshCustomers(ctx);
    const settings = ctx.get().settings;
    return {
      ok: true,
      repayment: done.plan,
      receipt: settings
        ? repaymentReceipt(
            done.plan,
            {
              customerName: customer?.name ?? "",
              method_name: input.method_name,
              tendered: input.kind === "cash" ? input.tendered : input.amount,
              at: done.at,
            },
            settings,
            identity.outlet_code,
            session.display_name,
          )
        : null,
    };
  } catch {
    return { ok: false, reason: "failed" };
  }
}
