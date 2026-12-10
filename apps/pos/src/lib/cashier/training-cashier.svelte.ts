// The Svelte side of training mode (training.ts has the rules). It makes a second `Cashier` over the practice
// store and lends the module slots (tables, kitchen, loyalty) the practice store while it lives, then gives the
// real host back. The real cashier is not touched: it keeps its cart, its session and its sync.

import { Cashier } from "./cashier.svelte";
import { IdleLock } from "./idle";
import { getModuleHost, setModuleHost } from "./module-host.svelte";
import { PinLogin } from "./pin/login";
import { createPinVerifier } from "./pin/worker-client";
import { browserLocks } from "./repository";
import { NoPrintService, startTraining } from "./training";

export interface TrainingCashier {
  cashier: Cashier;
  /** Close the practice screen, delete its data and give the real module host back. */
  end(): Promise<void>;
}

/** Null when there is no real cashier to copy from. Browser only. */
export async function openTrainingCashier(): Promise<TrainingCashier | null> {
  const realHost = getModuleHost();
  if (!realHost) return null;
  const locks = browserLocks();
  const session = await startTraining(realHost.store, {
    locks,
    login: (store) => new PinLogin(store, createPinVerifier(), { locks }),
  });
  const { engine } = session;
  // No idle lock in practice: the PIN screen of practice would only get in the way of learning.
  const cashier = new Cashier(
    engine,
    new NoPrintService(),
    null,
    new IdleLock({ onIdle: async () => false }),
  );
  setModuleHost({
    store: session.store,
    state: () => cashier.state,
    syncTick: () => null,
    session: () => session.repo.session(),
    openBill: (id) => engine.openBill(id),
    kick: () => undefined,
    printer: () => undefined,
    discount: {
      apply: (target, input) => engine.applyModuleDiscount(target, input),
      remove: (target) => engine.removeDiscount(target),
    },
  });
  return {
    cashier,
    async end() {
      cashier.close();
      setModuleHost(realHost);
      await session.end();
    },
  };
}
