// The staff.commission module on the cashier (docs/specs/modules/staff-commission.md "Staf per baris"). It has no
// synced entity of its own: the choices come from the staff the device already holds (`staff` table), and the only
// thing it writes is one mutation after `order.complete`. Pure: no storage, no screen.

export const COMMISSION_KEY = "staff.commission";
/** Mutation type of the module (offline-sync.md). */
export const LINES_MUTATION = "staff.commission.lines" as const;
