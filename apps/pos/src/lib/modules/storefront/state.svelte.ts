// The shared state of the storefront module on the cashier: orders pulled from the server (entity storefront_order), read
// from the local store; making a bill writes to the outbox (apps/pos/AGENTS.md: the cashier never calls fetch).
import type { ModuleHost } from "../../cashier/module-host.svelte";
import { shared } from "./hook";
import { acceptBill, waiting } from "./logic";
import { STOREFRONT_ORDERS_TABLE, type StorefrontOrderRow } from "./rows";

class StorefrontUi {
  orders = $state.raw<StorefrontOrderRow[]>([]);

  async reload(host: ModuleHost): Promise<void> {
    shared.read = () => host.store.list<StorefrontOrderRow>(STOREFRONT_ORDERS_TABLE);
    this.orders = waiting(await shared.read());
  }

  /** "Buat tagihan": the bill and its link in one local transaction; a paid order's bill goes on screen for "Bayar". */
  async makeBill(host: ModuleHost, o: StorefrontOrderRow): Promise<boolean> {
    try {
      if (!host.saveExternalBill) return false;
      const saved = await host.saveExternalBill(acceptBill(o, new Date()));
      if (!saved) return false;
      host.kick();
      await this.reload(host);
      if (o.intent_id) await host.openBill(saved.order_id).catch(() => undefined);
      return true;
    } catch {
      return false;
    }
  }
}

export const storefrontUi = new StorefrontUi();
