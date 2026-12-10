import { session } from "../api/session.svelte.js";

/**
 * Whether this person gets the write buttons of the stock screens: `stock.adjust` in the effective permissions of
 * `GET /auth/session` (role + added - removed), so an owner taking it from one person hides the buttons at once.
 * Hiding a button is not a permission check: the server refuses every write without it.
 */
export class StockAccess {
  get canWrite(): boolean {
    return session.can("stock.adjust");
  }

  /** Create, send, receive and cancel transfers between outlets (PKG-01): `stock.transfer`. */
  get canTransfer(): boolean {
    return session.can("stock.transfer");
  }
}
