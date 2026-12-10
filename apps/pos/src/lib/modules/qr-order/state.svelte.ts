// The shared state of the QR-order module on the cashier: orders pulled from the server (entity fnb_qr_order), read
// from the local store; accepting and rejecting write to the outbox (apps/pos/AGENTS.md: the cashier never calls fetch).
import type { ModuleHost } from "../../cashier/module-host.svelte";
import { playChime } from "./chime";
import { shared } from "./hook";
import { acceptBill, decidedRow, rejectMutation, waiting } from "./logic";
import { QR_ORDERS_TABLE, type QrOrderRow } from "./rows";

class QrOrderUi {
  orders = $state.raw<QrOrderRow[]>([]);
  open = $state(false);
  #seen = new Set<string>();
  #first = true;

  /** Read the device's copy again; returns the orders that were not there at the previous read (to tell the cashier). */
  async reload(host: ModuleHost, now: Date = new Date()): Promise<QrOrderRow[]> {
    shared.read = () => host.store.list<QrOrderRow>(QR_ORDERS_TABLE);
    const rows = await host.store.list<QrOrderRow>(QR_ORDERS_TABLE);
    this.orders = waiting(rows, now);
    const fresh = this.orders.filter((o) => !this.#seen.has(o.id));
    for (const o of this.orders) this.#seen.add(o.id);
    // The first read after the page opens is not news: only orders that arrive while the cashier works are.
    if (this.#first) {
      this.#first = false;
      return [];
    }
    if (fresh.length > 0) playChime();
    return fresh;
  }

  /** "Terima": the bill, its table and the decision in one local transaction. */
  async accept(host: ModuleHost, o: QrOrderRow): Promise<boolean> {
    try {
      if (!host.saveExternalBill) return false;
      const saved = await host.saveExternalBill(acceptBill(o, new Date()));
      if (!saved) return false;
      host.kick();
      await this.reload(host);
      // A paid order: put its bill on screen, so "Bayar" is the one tap left (the paid QRIS is taken there, hook.ts).
      if (o.pay) await host.openBill(saved.order_id).catch(() => undefined);
      return true;
    } catch {
      return false;
    }
  }

  /** "Tolak": the decision alone. */
  async reject(host: ModuleHost, o: QrOrderRow, reason = ""): Promise<boolean> {
    try {
      const session = await host.session();
      if (!session) return false;
      const now = new Date();
      const done = decidedRow(o, now);
      await host.store.write({
        puts: [done],
        mutations: [rejectMutation(o, session.membership_id, reason)],
      });
      host.kick();
      await this.reload(host, now);
      return true;
    } catch {
      return false;
    }
  }
}

export const qrOrderUi = new QrOrderUi();
