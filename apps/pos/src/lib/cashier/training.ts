// Training mode ("Mode latihan", docs/specs/training-mode.md). A new cashier practices on a second local database
// that is filled with the catalog, staff and settings of the real one when practice starts, and is deleted when it
// ends. The real store is only read. Nothing practised reaches the real outbox, the real receipt numbers, the
// drawer, the printer, the kitchen, kasbon, points or the server: the practice engine has no sync runner, no token,
// no print transport and no hooks.

import { copyForTraining, deleteIndexedDbStore, type LocalStore, uuidv7 } from "@pos/sync";
import { MemoryJobStore, type PaperWidth, PrintQueue, type ReceiptData } from "@pos/ui/print";
import { MODULES_TABLE } from "../modules/active";
import { STATIONS_TABLE } from "../modules/kitchen/rows";
import { PROGRAM_TABLE, PROMOS_TABLE } from "../modules/loyalty/rows";
import { TABLES_TABLE } from "../modules/tables/rows";
import type { Deps } from "./cart";
import { CATALOG_TABLES } from "./catalog";
import { DISCOUNT_PRESETS_TABLE } from "./discounts";
import { CashierEngine } from "./engine";
import { PAYMENT_METHODS_TABLE } from "./methods";
import type { PinLogin } from "./pin/login";
import { PrintService } from "./print/printing";
import type { SaleForPrint } from "./print/receipt";
import { browserLocks, CashierRepository, type Locks, META } from "./repository";
import { STAFF_TABLE } from "./staff";
import { openCashierStore } from "./store";
import type { DeviceIdentity } from "./types";

export const TRAINING_DB_NAME = "pos-training";
/** Permission code (docs/architecture/auth-and-roles.md): default on for every role, the owner can remove it per person. */
export const TRAINING_PERMISSION = "training.use";
/** Outlet code of practice receipts: `LAT-K1-261209-0001` can never be mistaken for, or collide with, a real number. */
export const TRAINING_OUTLET = "LAT";
export const TRAINING_RECEIPT_NAME = "LATIHAN";

/**
 * What is copied: setup only. An allow-list on purpose, so a new transactional table is never copied by default.
 * Not copied: orders, lines, payments, shifts, cash movements, refunds, open bills, customers, kasbon, kitchen
 * tickets, loyalty balances; and from meta not the token, the pull cursor, the lock, the PIN counters or the cart.
 */
export const TRAINING_TABLES: ReadonlyArray<string> = [
  ...CATALOG_TABLES,
  STAFF_TABLE,
  PAYMENT_METHODS_TABLE,
  DISCOUNT_PRESETS_TABLE,
  MODULES_TABLE,
  TABLES_TABLE,
  STATIONS_TABLE,
  PROGRAM_TABLE,
  PROMOS_TABLE,
];

const asObject = (v: unknown): Record<string, unknown> =>
  v && typeof v === "object" ? { ...(v as object) } : {};

export const TRAINING_META: Readonly<Record<string, (value: unknown) => unknown>> = {
  [META.device]: (v) => ({ ...asObject(v), outlet_code: TRAINING_OUTLET }) satisfies Partial<DeviceIdentity>,
  [META.session]: (v) => v,
  [META.settings]: (v) => {
    const s = asObject(v);
    const r = asObject(s.receipt);
    return {
      ...s,
      receipt: {
        ...r,
        business_name: `${TRAINING_RECEIPT_NAME} - ${String(r.business_name ?? "")}`.replace(/ - $/, ""),
        show_qr: false, // no digital receipt link: there is no receipt on the server
      },
    };
  },
};

/** Who may start practice: the permission is in the person's effective permissions (state.permissions). */
export function canTrain(permissions: ReadonlyArray<string>): boolean {
  return permissions.includes(TRAINING_PERMISSION);
}

/** A print service that prints nothing and queues nothing: practice sales never touch the printer or the drawer. */
export class NoPrintService extends PrintService {
  constructor() {
    const store = new MemoryJobStore();
    super({ store, queue: new PrintQueue({ store, transport: () => undefined }), hasPrinter: () => false });
  }
  override async start(): Promise<void> {}
  override async printSale(_input: SaleForPrint): Promise<void> {}
  override async printNow(): Promise<void> {}
  override async copy(): Promise<void> {}
  override async reprint(_id: string, _receipt: ReceiptData, _paper: PaperWidth): Promise<boolean> {
    return true;
  }
  override async printRefund(): Promise<boolean> {
    return true;
  }
  override async openDrawer(): Promise<void> {}
  override async printSlip(
    _key: string,
    _id: string,
    _receipt: ReceiptData,
    _paper: PaperWidth,
  ): Promise<boolean> {
    return true;
  }
  override async retry(): Promise<void> {}
  override async retryAll(): Promise<void> {}
}

export interface TrainingSession {
  store: LocalStore;
  repo: CashierRepository;
  engine: CashierEngine;
  /** Throw the practice data away (the real store is untouched). */
  end(): Promise<void>;
}

export interface StartTrainingOptions {
  factory?: IDBFactory;
  deps?: Deps;
  locks?: Locks;
  /** The PIN check for the practice engine (switch cashier, lock): over the practice store. Null: no PIN screen. */
  login?: (store: LocalStore) => PinLogin | null;
}

/**
 * Open a fresh practice database, copy the setup into it and start an engine on it. The engine gets no hooks, so
 * nothing is printed, kicked to sync, claimed or sent. `real` is only read.
 */
export async function startTraining(
  real: LocalStore,
  o: StartTrainingOptions = {},
): Promise<TrainingSession> {
  const factory = o.factory ?? indexedDB;
  await deleteIndexedDbStore(TRAINING_DB_NAME, factory); // never resume an older practice
  const store = await openCashierStore(factory, TRAINING_DB_NAME);
  try {
    await copyForTraining(real, store, { tables: TRAINING_TABLES, meta: TRAINING_META });
    const repo = new CashierRepository(store, o.locks ?? browserLocks());
    const engine = new CashierEngine(
      repo,
      o.deps ?? { id: () => uuidv7(), now: () => new Date() },
      {},
      o.login?.(store) ?? null,
    );
    await engine.init();
    return {
      store,
      repo,
      engine,
      async end() {
        store.close();
        await deleteIndexedDbStore(TRAINING_DB_NAME, factory);
      },
    };
  } catch (e) {
    store.close();
    await deleteIndexedDbStore(TRAINING_DB_NAME, factory).catch(() => undefined);
    throw e;
  }
}
