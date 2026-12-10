// State shapes of the cashier engine and the narrow context its feature modules (engine-pay.ts,
// engine-supervisor.ts) work through. No Svelte, no storage of its own.

import type { Approval } from "@pos/sync";
import type { ApprovalGrant } from "./approval";
import type { Deps } from "./cart";
import type { TenderInput } from "./checkout";
import type { Customer, Kasbon } from "./customers";
import type { DiscountProblem } from "./discounts";
import { CASH_METHOD } from "./methods";
import type { BillClaim, OpenBill } from "./openbill";
import type { BillNotice, BillRepository } from "./openbill-repo";
import type { LoginResult, PinLogin } from "./pin/login";
import type { SaleForPrint } from "./print/receipt";
import type { PartPaid } from "./print/slips";
import type { CashierRepository, NoteRequest } from "./repository";
import type { StaffChoice } from "./staff";
import type { Cart, CashierSettings, Catalog, DiscountPreset, PaymentMethod, Sale, Shift } from "./types";

/** `revoked`: the server stopped accepting this device. `locked`: the screen is locked (see `LockReason`). */
export type Blocked = "not_paired" | "revoked" | "no_session" | "locked" | "no_settings";
/** Why the screen asks for a PIN again: idle for too long, the person was removed, or someone tapped "Kunci". */
export type LockReason = "idle" | "removed" | "manual";
export type SaveState = "saved" | "saving" | "error";

export type Notice =
  | { kind: "added"; name: string }
  | { kind: "unknown_code"; code: string }
  /** A discount grew past what was approved (fewer items under an amount discount): set it again before paying. */
  | { kind: "discount_uncovered" }
  /** A module's pre-pay check (pay-guards.ts) stopped "Bayar": its message is shown as it is. */
  | { kind: "pay_blocked"; message: string }
  /** Open bills (CORE-14): saved, closed elsewhere, held by another device, edits to send before paying. */
  | { kind: "bill_saved"; label: string }
  | { kind: "bill_closed"; label: string }
  | { kind: "bill_held"; device: string }
  | { kind: "bill_save_first" }
  | { kind: "bill_voided"; label: string }
  | { kind: "bill_split"; count: number }
  | { kind: "part_paid"; amount: number }
  | { kind: "refunded"; amount: number }
  /** The customer on the cart was archived by the admin and left the cart (CORE-30). */
  | { kind: "customer_archived"; name: string };

/**
 * The payment flow: closed, asking for the opening cash, taking the payments (`cash` is the tender screen, for
 * every method), or showing the change.
 */
export type PayStep = "closed" | "shift" | "cash" | "done";
/** `over`: a non-cash amount above what is still due (only cash may give change, CORE-19 rule 2). */
export type PayError = "short" | "failed" | "shift_failed" | "over" | "too_many" | "invalid";

/** One payment entered on the tender screen and not yet written (all are written together, CORE-19 rule 4). */
export interface PayTender extends TenderInput {
  id: string;
  /** A supervisor's approval this tender needs (kasbon over the limit), sent in the envelope of `order.complete`. */
  approval?: Approval;
}

export interface PayState {
  step: PayStep;
  busy: boolean;
  error: PayError | null;
  /** The finished sale, while step is `done`. */
  sale: Sale | null;
  /** Partial payments entered so far (mixed payment). Empty for a one-tender sale. */
  tenders: PayTender[];
}

export const PAY_CLOSED: PayState = { step: "closed", busy: false, error: null, sale: null, tenders: [] };

/** Result of setting a discount. `needs_approval`: ask a supervisor whose limit reaches `minBp`. */
export type DiscountResult =
  | { ok: true }
  | { ok: false; reason: "needs_approval"; minBp: number }
  | { ok: false; reason: DiscountProblem | "expired" | "not_allowed" | "busy" };

/** Result of a supervisor PIN. Wrong PIN and lock answers are the same as signing in. */
export type ApproveResult =
  | { ok: true; grant: ApprovalGrant }
  | Exclude<LoginResult, { ok: true }>
  | { ok: false; reason: "not_allowed" };

export interface CashierState {
  status: "loading" | "ready" | "blocked" | "error";
  blocked: Blocked | null;
  catalog: Catalog;
  settings: CashierSettings | null;
  cashierName: string;
  deviceLabel: string;
  /** Permissions of the signed-in person on this device (staff row), e.g. `cash.pay_out`. */
  permissions: string[];
  /** Discount limit of the signed-in person in basis points (CORE-12 rule 3). */
  discountLimitBp: number;
  /** Enabled payment methods (cash alone before the first sync). */
  paymentMethods: PaymentMethod[];
  /** Enabled ready-made discounts by sort (PAR-02); none before the first sync. */
  discountPresets: DiscountPreset[];
  /** The product whose options (and variant) the cashier is choosing, if any (CORE-09). */
  options: { productId: string; variantId?: string } | null;
  /** The variant whose unit the cashier is choosing (module retail.units, slot cashier.product_unit_picker). */
  unitPick: { productId: string; variantId: string } | null;
  /** Closed shifts the server wants a note for (CORE-27 rule 3), that the signed-in person closed. */
  noteRequests: NoteRequest[];
  /** People the PIN screen offers (only while it can be shown). */
  staff: StaffChoice[];
  lockReason: LockReason | null;
  /** The "switch cashier" screen is open over the sale. */
  switching: boolean;
  cart: Cart | null;
  shift: Shift | null;
  pay: PayState;
  /** Open bills of the outlet as this device shows them (CORE-14), oldest first. */
  bills: OpenBill[];
  /** Who holds the bill on screen, when it is an open bill and someone does (CORE-14 rule 5). */
  billClaim: BillClaim | null;
  /** Server answers about open bills, voids and refunds the cashier should read. */
  billNotices: BillNotice[];
  /** Customers of the business on this device, by name (CORE-30). */
  customers: Customer[];
  /** Open kasbon with the outbox over them, oldest due first (CORE-20). */
  kasbon: Kasbon[];
  categoryId: string | null;
  query: string;
  notice: Notice | null;
  save: SaveState;
}

export const EMPTY: CashierState = {
  status: "loading",
  blocked: null,
  catalog: { categories: [], products: [] },
  settings: null,
  cashierName: "",
  deviceLabel: "",
  permissions: [],
  discountLimitBp: 0,
  paymentMethods: [CASH_METHOD],
  discountPresets: [],
  options: null,
  unitPick: null,
  noteRequests: [],
  staff: [],
  lockReason: null,
  switching: false,
  cart: null,
  shift: null,
  pay: PAY_CLOSED,
  bills: [],
  billClaim: null,
  billNotices: [],
  customers: [],
  kasbon: [],
  categoryId: null,
  query: "",
  notice: null,
  save: "saved",
};

/** What the screen can listen for. A listener never holds up or fails the sale. */
export interface CashierHooks {
  /** The payment is saved on the device; time to print (CORE-21). */
  onPaid?: (paid: SaleForPrint) => void;
  /** A part payment of an open bill is saved (CORE-15); time to print its slip. */
  onPartPaid?: (part: {
    cart: Cart;
    paid: PartPaid;
    before: number;
    settings: CashierSettings;
    cashierName: string;
  }) => void;
  /** A cash movement, a shift close or an open-bill change is in the outbox; time to send. */
  onDrawerChanged?: () => void;
  /** An open bill is on screen now (take and renew the hold), or no longer (release it). */
  onBillOpened?: (orderId: string) => void;
  onBillClosed?: (orderId: string) => void;
  /** Ask the server for the hold before paying; null when offline (paying goes on, CORE-14 rule 5). */
  claimBill?: (
    orderId: string,
  ) => Promise<
    { granted: boolean; device_code: string; device_id: string; expires_at: string } | "gone" | null
  >;
}

/** What a blocked or ready state forgets of the other one. */
export const GONE: Partial<CashierState> = {
  blocked: null,
  lockReason: null,
  switching: false,
  staff: [],
  cart: null,
  shift: null,
  pay: PAY_CLOSED,
  notice: null,
  options: null,
  unitPick: null,
  billClaim: null,
};

/** What the feature modules may use of the engine: its state, its store, and its few shared steps. */
export interface EngineCtx {
  readonly repo: CashierRepository;
  readonly bills: BillRepository;
  readonly hooks: CashierHooks;
  readonly deps: Deps;
  readonly login: PinLogin | null;
  get(): CashierState;
  set(patch: Partial<CashierState>): void;
  /** Change the open cart (ignored while a payment runs) and save it. */
  edit(fn: (c: Cart) => Cart): void;
  flush(): Promise<void>;
  newOrder(): Promise<void>;
  announcePaid(paid: Omit<SaleForPrint, "settings"> & { settings: CashierSettings | null }): void;
  drawerChanged(): void;
}
