// The shared state of the loyalty module on the cashier: program, promos and the customer's balance, read from the
// local store (pulled entities, with the outbox over the balance). No network (apps/pos/AGENTS.md). Two slot
// components use it, so it lives in one place.
import type { Mutation } from "@pos/sync";
import type { ModuleHost } from "../../cashier/module-host.svelte";
import "./hook";
import { availablePoints } from "./logic";
import {
  BALANCES_TABLE,
  type BalanceRow,
  PROGRAM_TABLE,
  PROMOS_TABLE,
  type ProgramRow,
  type PromoRow,
} from "./rows";

class LoyaltyUi {
  program = $state.raw<ProgramRow | undefined>(undefined);
  promos = $state.raw<PromoRow[]>([]);
  balances = $state.raw<Record<string, BalanceRow>>({});
  pending = $state.raw<Mutation[]>([]);

  /** Read again: after a sync run, and whenever the cart changes. */
  async reload(host: ModuleHost): Promise<void> {
    const [programs, promos, balances, pending] = await Promise.all([
      host.store.list<ProgramRow>(PROGRAM_TABLE),
      host.store.list<PromoRow>(PROMOS_TABLE),
      host.store.list<BalanceRow>(BALANCES_TABLE),
      host.store.pendingMutations(1000),
    ]);
    this.program = programs[0];
    this.promos = promos.filter((p) => !p.archived_at && p.active);
    this.balances = Object.fromEntries(balances.map((b) => [b.id, b]));
    this.pending = pending;
  }

  balanceOf(customerId: string): BalanceRow | undefined {
    return this.balances[customerId];
  }

  availableFor(customerId: string): number {
    return availablePoints(this.balances[customerId], customerId, this.pending, this.program?.rewards ?? []);
  }
}

export const loyaltyUi = new LoyaltyUi();
