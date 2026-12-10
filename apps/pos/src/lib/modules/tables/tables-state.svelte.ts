// The one shared state of the tables module on the cashier: the floor (pulled tables with the outbox over them), the
// table chosen for carts that are not saved yet, and the picker dialog. Three slot components use it, so it lives in
// one place. No network: reads come from the local store, writes go to the outbox (apps/pos/AGENTS.md).

import type { ModuleHost } from "../../cashier/module-host.svelte";
import type { Cart } from "../../cashier/types";
import { type Drafts, readDrafts, withDraft, writeDrafts } from "./drafts";
import { type FloorTable, overlay, pendingSets, tableLabel, tablesOfBill } from "./floor";
import { SET_TABLES, TABLES_TABLE, type TableRow } from "./rows";

export type PickerMode = "pick" | "join" | "browse";

class TablesUi {
  tables = $state.raw<FloorTable[]>([]);
  drafts = $state.raw<Drafts>({});
  /** The picker dialog: closed (null) or in a mode, for the cart it was opened on. */
  mode = $state<PickerMode | null>(null);
  target = $state.raw<Cart | null>(null);

  open(mode: PickerMode, cart: Cart | null): void {
    this.target = cart;
    this.mode = mode;
  }

  closePicker(): void {
    this.mode = null;
  }

  /** Read the floor again: pulled tables, waiting mutations, the open bills this device shows. */
  async reload(host: ModuleHost): Promise<void> {
    const [rows, outbox, drafts] = await Promise.all([
      host.store.list<TableRow>(TABLES_TABLE),
      host.store.pendingMutations(1000),
      readDrafts(host.store),
    ]);
    const open = new Set(host.state().bills.map((b) => b.id));
    this.tables = overlay(rows, pendingSets(outbox), open);
    this.drafts = drafts;
  }

  /** The tables of a cart: the bill's own, or the draft choice of a cart not saved yet. */
  tablesOf(cart: Cart): FloorTable[] {
    if (cart.open) return tablesOfBill(this.tables, cart.id);
    const ids = this.drafts[cart.id] ?? [];
    return ids.flatMap((id) => this.tables.filter((t) => t.id === id));
  }

  /** The label "Simpan" uses for a cart that has tables, so nothing is typed; null without tables. */
  labelFor(cartId: string): string | null {
    const names = (this.drafts[cartId] ?? []).flatMap((id) =>
      this.tables.filter((t) => t.id === id).map((t) => t.name),
    );
    return names.length > 0 ? tableLabel(names) : null;
  }

  /**
   * Set the tables of a cart (the first is where the guests sit). An open bill gets the mutation at once, in the
   * outbox behind its `order.save_open`; a cart not saved yet keeps the choice on the device until it is saved.
   */
  async choose(host: ModuleHost, cart: Cart, ids: string[]): Promise<boolean> {
    try {
      if (cart.open) {
        const session = await host.session();
        if (!session) return false;
        await host.store.write({
          mutations: [
            {
              type: SET_TABLES,
              actor_id: session.membership_id,
              payload: { order_id: cart.id, table_ids: ids },
            },
          ],
        });
        host.kick();
      } else {
        const next = withDraft(await readDrafts(host.store), cart.id, ids);
        await writeDrafts(host.store, next);
      }
      await this.reload(host);
      return true;
    } catch {
      return false;
    }
  }

  /** The cart was saved as an open bill: send the tables chosen for it, right behind `order.save_open`. */
  async saved(host: ModuleHost, cartId: string): Promise<void> {
    const drafts = await readDrafts(host.store);
    const ids = drafts[cartId];
    if (!ids || ids.length === 0) return;
    const session = await host.session();
    if (!session) return;
    await host.store.write({
      mutations: [
        { type: SET_TABLES, actor_id: session.membership_id, payload: { order_id: cartId, table_ids: ids } },
      ],
    });
    await writeDrafts(host.store, withDraft(drafts, cartId, []));
    host.kick();
    await this.reload(host);
  }
}

export const tablesUi = new TablesUi();
