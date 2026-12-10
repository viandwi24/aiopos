// Staff on this device: the rows sync puts in the local `staff` table (entity `staff`, docs/architecture/offline-sync.md
// section 2). The server sends only people who are active, have a PIN and may work at this outlet; when one
// stops being that, the row arrives as `archive`. The local store cannot delete, so it is marked and its hash blanked.

export const STAFF_TABLE = "staff";

export interface StaffRow {
  /** `memberships.id`; becomes `created_by` of what this person sells. */
  id: string;
  display_name: string;
  role: string;
  /** PHC argon2id string. Empty once the person is archived: their PIN is refused. */
  pin_hash: string;
  /** Digits of the PIN (4 to 6), so the screen knows when to check. */
  pin_length: number;
  pin_updated_at?: string | null;
  permissions: string[];
  discount_limit_bp: number;
  archived_at?: string | null;
  [column: string]: unknown;
}

/** A person the PIN screen can offer. Never carries the hash. */
export interface StaffChoice {
  id: string;
  display_name: string;
  role: string;
  pin_length: number;
  /** Device time (ms) until which this person is locked out here, or null. */
  locked_until: number | null;
}

/** Rows that may log in, by name. */
export function activeStaff<T extends Pick<StaffRow, "display_name" | "pin_hash" | "archived_at">>(
  rows: ReadonlyArray<T>,
): T[] {
  return rows
    .filter((r) => !r.archived_at && r.pin_hash !== "")
    .sort((a, b) => a.display_name.localeCompare(b.display_name, "id"));
}
