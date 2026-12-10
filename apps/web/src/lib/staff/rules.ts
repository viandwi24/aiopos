import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { bpToPercent, percentToBp } from "../settings/form.js";
import type { CreateStaff, Person, Role, UpdateStaff } from "./api.js";

const v = messages.staff.validation;

export const MAX_NAME = 80;
/** Roles the screen can give. Owner is never chosen here: the contract does not allow it either. */
export const GIVABLE_ROLES = ["manager", "supervisor", "cashier"] as const;
export type GivableRole = (typeof GIVABLE_ROLES)[number];

const ORDER: Record<Role, number> = { owner: 0, manager: 1, supervisor: 2, cashier: 3 };

/** Owners first, then by role, then by name. */
export function sortPeople(people: Person[]): Person[] {
  return [...people].sort(
    (a, b) => ORDER[a.role] - ORDER[b.role] || a.display_name.localeCompare(b.display_name, "id"),
  );
}

/** Everyone above cashier has a 6-digit PIN; a cashier 4 to 6 (CORE-05, auth-and-roles.md section 3). */
export function pinLengthOk(role: Role, length: number): boolean {
  return role === "cashier" ? length >= 4 && length <= 6 : length === 6;
}

export function pinHint(role: Role): string {
  return role === "cashier" ? messages.staff.form.pinHintCashier : messages.staff.form.pinHintStrong;
}

/** The message for a PIN that cannot be sent, or undefined when it can. */
export function pinError(role: Role, pin: string): string | undefined {
  if (pin === "") return v.pinRequired;
  if (!/^[0-9]+$/.test(pin)) return v.pinDigits;
  if (!pinLengthOk(role, pin.length)) return role === "cashier" ? v.pinCashier : v.pinStrong;
  return undefined;
}

/** What a person must type again to be sure of the new PIN. */
export function pinPairError(role: Role, pin: string, again: string): { pin?: string; again?: string } {
  const bad = pinError(role, pin);
  if (bad) return { pin: bad };
  if (pin !== again) return { again: v.pinMismatch };
  return {};
}

export interface StaffForm {
  name: string;
  role: Role;
  pin: string;
  pinAgain: string;
  allOutlets: boolean;
  outletIds: string[];
  /** Manual discount limit typed as percent ("20", "12,5"); "" leaves it to the server. */
  discountLimit: string;
}

export function emptyForm(): StaffForm {
  return {
    name: "",
    role: "cashier",
    pin: "",
    pinAgain: "",
    allOutlets: true,
    outletIds: [],
    discountLimit: "",
  };
}

/** The limit as typed text: 2000 → "20", 1250 → "12,5"; "" when the server did not send one. */
export function discountText(bp: number | null): string {
  return bp === null ? "" : bpToPercent(bp);
}

/**
 * The basis points to send, or undefined when nothing should be sent: the text is unchanged from what the server
 * sent (so a role change keeps the server's rule "a new role gets its default limit"), or it was left empty.
 * Converted on the text (`percentToBp`), never with floats: "12,5" is exactly 1250.
 */
export function discountChange(before: number | null, text: string): number | undefined {
  if (text.trim() === "" || text.trim() === discountText(before)) return undefined;
  const bp = percentToBp(text);
  return bp === null || bp === before ? undefined : bp;
}

export function formOf(person: Person): StaffForm {
  return {
    name: person.display_name,
    role: person.role,
    pin: "",
    pinAgain: "",
    allOutlets: person.all_outlets,
    outletIds: [...person.outlet_ids],
    discountLimit: discountText(person.discount_limit_bp),
  };
}

/** The server wants a new PIN when someone moves from cashier to a role with a longer PIN, or has none yet. */
export function needsNewPin(before: Person, role: Role): boolean {
  if (before.status === "disabled") return false;
  if (!before.has_pin) return role !== "owner";
  return before.role === "cashier" && role !== "cashier";
}

export interface FormErrors {
  name?: string;
  pin?: string;
  pinAgain?: string;
  outlets?: string;
  discountLimit?: string;
}

/** `pin` says whether the PIN fields count: always when adding, only when needed when changing. */
export function validate(form: StaffForm, pin: boolean): FormErrors {
  const errors: FormErrors = {};
  const name = form.name.trim();
  if (name === "") errors.name = v.nameRequired;
  else if ([...name].length > MAX_NAME) errors.name = fill(v.nameTooLong, { max: MAX_NAME });
  if (pin) {
    const pair = pinPairError(form.role, form.pin, form.pinAgain);
    if (pair.pin) errors.pin = pair.pin;
    if (pair.again) errors.pinAgain = pair.again;
  }
  if (!form.allOutlets && form.outletIds.length === 0) errors.outlets = v.outletRequired;
  if (form.discountLimit.trim() !== "" && percentToBp(form.discountLimit) === null)
    errors.discountLimit = v.discountLimit;
  return errors;
}

export function hasErrors(errors: FormErrors): boolean {
  return Object.values(errors).some((e) => e !== undefined);
}

export function buildCreate(id: string, form: StaffForm): CreateStaff {
  if (form.role === "owner") throw new Error("owner cannot be added");
  return {
    id,
    display_name: form.name.trim(),
    role: form.role,
    pin: form.pin,
    all_outlets: form.allOutlets,
    ...(form.allOutlets ? {} : { outlet_ids: form.outletIds }),
    // Empty: the server uses the role's default limit. Above the giver's own limit: 403 cannot_grant.
    ...(form.discountLimit.trim() !== "" && percentToBp(form.discountLimit) !== null
      ? { discount_limit_bp: percentToBp(form.discountLimit) as number }
      : {}),
  };
}

function sameSet(a: string[], b: string[]): boolean {
  return a.length === b.length && [...a].sort().join() === [...b].sort().join();
}

/** Only what changed, so a name fix never touches the PIN or the permissions the person already has. */
export function buildUpdate(before: Person, form: StaffForm, pin: boolean): UpdateStaff {
  const body: UpdateStaff = {};
  const name = form.name.trim();
  if (name !== before.display_name) body.display_name = name;
  if (form.role !== before.role && form.role !== "owner") body.role = form.role;
  const outletsChanged =
    form.allOutlets !== before.all_outlets ||
    (!form.allOutlets && !sameSet(form.outletIds, before.outlet_ids));
  if (outletsChanged) {
    body.all_outlets = form.allOutlets;
    if (!form.allOutlets) body.outlet_ids = form.outletIds;
  }
  if (pin) body.pin = form.pin;
  // The owner's limit is always the whole amount; it is not changed from this form.
  const discount =
    before.role === "owner" ? undefined : discountChange(before.discount_limit_bp, form.discountLimit);
  if (discount !== undefined) body.discount_limit_bp = discount;
  return body;
}
