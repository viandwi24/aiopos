// Extension points of the sale screen for the features of the next waves (docs/plans/active/mvp-completion.md).
// Nothing here carries a business rule; each point is either
//   - a module slot from @pos/ui/modules (rendered with <Slot>, empty while no module is on), or
//   - a typed prop of a core component, empty by default, so an unbuilt feature leaves no button behind
//     (docs/ux/ux-principles.md section 2).
//
// Where each one lives:
//   cart-panel.svelte      `actions` (CartAction[]): secondary order buttons next to "Kosongkan"
//                            planned: open bills "Simpan tagihan" (CORE-14), split bill (CORE-15), void order (CORE-23)
//                          `adjustments` snippet: rows between the lines and the totals
//                            planned: order discount (CORE-12), customer / kasbon (CORE-20, 30)
//                          <Slot cashier.order_header> (props: cart) and <Slot cashier.order_actions> (props: cart)
//   cart-line.svelte       `lineActions` snippet and <Slot cashier.line_actions> (props: line)
//                            planned: option groups / modifiers (CORE-09), line discount (CORE-12), void item (CORE-23)
//   payment-dialog.svelte  `methods` (PaymentMethodOption[]): the method row shows only when there is more than one
//                            planned: QRIS (CORE-17), manual transfer/card (CORE-18), mixed (CORE-19), kasbon (CORE-20)
//                          <Slot cashier.payment_panel> (props: total) and <Slot cashier.after_payment> (props: sale)
//   cashier-menu.svelte    `items` (MenuItem[]): more entries in the "Menu" sheet
//                            planned: history and refunds (CORE-24, 34), open bills list (K-10), sync details (K-20)
//                          <Slot cashier.nav>

/** How an order is paid. Only cash exists today; the others arrive with their server rules. */
export type PaymentMethodKind = "cash" | "qris" | "manual" | "mixed" | "kasbon";

export interface PaymentMethodOption {
  kind: PaymentMethodKind;
  label: string;
  /** False with a reason: shown but not tappable (e.g. QRIS while offline, ux-principles section 4). */
  available: boolean;
  reason?: string;
}

/** A secondary order button in the cart footer. */
export interface CartAction {
  id: string;
  label: string;
  onselect: () => void;
  disabled?: boolean;
}

/** One more entry of the "Menu" sheet. */
export interface MenuItem {
  id: string;
  label: string;
  onselect: () => void;
}
