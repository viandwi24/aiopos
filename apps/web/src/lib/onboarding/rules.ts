// Rules of the sign-up, verification, password reset and first-business forms (CORE-01, 02, 03). They mirror
// the server's checks (platform/auth/contact.go, accounts.go, core/tenancy) so a person sees the problem
// before a round trip; the server stays the judge and its 422 fields are shown the same way.
import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";

const m = messages.onboarding.validation;

export const MIN_PASSWORD = 8;
export const MAX_PASSWORD_BYTES = 256;
export const MAX_FULL_NAME = 120;
export const MAX_BUSINESS_NAME = 120;
export const MAX_OUTLET_NAME = 80;
export const MAX_ADDRESS = 300;
export const MAX_OUTLET_PHONE = 30;
/** Seconds before "Kirim ulang" is offered (docs/ux/flows.md F1: a code not in after 60 s). */
export const RESEND_AFTER_SECONDS = 60;

export type BusinessType = "fnb" | "retail" | "service" | "other";
export const BUSINESS_TYPES: readonly BusinessType[] = ["fnb", "retail", "service", "other"];

export type ContactKind = "phone" | "email";

/** Indonesian mobile number in any common shape (0812…, 62812…, +62 812-…), as the server's ParsePhone. */
export function isPhone(value: string): boolean {
  const s = value.trim();
  if (!/^\+?[0-9 ().-]+$/.test(s)) return false;
  let digits = s.replace(/[^0-9]/g, "");
  if (digits.startsWith("62")) digits = digits.slice(2);
  else if (digits.startsWith("0")) digits = digits.slice(1);
  else return false;
  return digits.length >= 9 && digits.length <= 12 && digits.startsWith("8");
}

export function isEmail(value: string): boolean {
  const s = value.trim();
  return s.length <= 254 && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s);
}

/** Which kind of contact was typed, or null when it is neither. */
export function contactKind(value: string): ContactKind | null {
  if (value.includes("@")) return isEmail(value) ? "email" : null;
  return isPhone(value) ? "phone" : null;
}

function utf8Length(value: string): number {
  return new TextEncoder().encode(value).length;
}

export function passwordError(password: string): string | undefined {
  if ([...password].length < MIN_PASSWORD) return m.passwordShort;
  if (utf8Length(password) > MAX_PASSWORD_BYTES) return m.passwordLong;
  return undefined;
}

export interface RegisterForm {
  fullName: string;
  contact: string;
  password: string;
}

export type RegisterErrors = Partial<Record<keyof RegisterForm, string>>;

export function validateRegister(form: RegisterForm): RegisterErrors {
  const errors: RegisterErrors = {};
  const name = form.fullName.trim();
  if ([...name].length < 2 || [...name].length > MAX_FULL_NAME) errors.fullName = m.fullName;
  if (form.contact.trim() === "") errors.contact = m.contactRequired;
  else if (contactKind(form.contact) === null) errors.contact = m.contactInvalid;
  const pw = passwordError(form.password);
  if (pw) errors.password = pw;
  return errors;
}

/** The register body: the contact goes in `phone` or `email` by its kind. */
export function registerBody(form: RegisterForm): {
  full_name: string;
  password: string;
  phone?: string;
  email?: string;
} {
  const contact = form.contact.trim();
  const kind = contactKind(contact);
  return {
    full_name: form.fullName.trim(),
    password: form.password,
    ...(kind === "email" ? { email: contact } : { phone: contact }),
  };
}

/** Keeps the digits of what was typed or pasted into a code box, at most six. */
export function otpDigits(value: string): string {
  return value.replace(/[^0-9]/g, "").slice(0, 6);
}

export function otpError(code: string): string | undefined {
  return /^[0-9]{6}$/.test(code) ? undefined : m.otp;
}

/** Seconds left before the code may be sent again. */
export function resendLeft(sentAt: number, now: number, after = RESEND_AFTER_SECONDS): number {
  return Math.max(0, Math.ceil((sentAt + after * 1000 - now) / 1000));
}

/** Letters A–Z of a name, accents dropped ("Kemang Raya" → "KEMANG RAYA"). */
function plainLetters(name: string): string {
  return name
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toUpperCase()
    .replace(/[^A-Z ]/g, " ");
}

/**
 * A first guess at the outlet code from its name (2 to 5 capital letters, used in offline receipt numbers):
 * initials for several words ("Kemang Raya" → "KR"), else the first letter and the next consonants
 * ("Kemang" → "KMN"). Empty when the name has fewer than two letters. The person may change it.
 */
export function suggestOutletCode(name: string): string {
  const words = plainLetters(name).split(/\s+/).filter(Boolean);
  if (words.length === 0) return "";
  if (words.length > 1) {
    const initials = words
      .map((w) => w[0])
      .join("")
      .slice(0, 5);
    if (initials.length >= 2) return initials;
  }
  const word = words.join("");
  if (word.length < 2) return "";
  const consonants = word.slice(1).replace(/[AEIOU]/g, "");
  const code = word[0] + consonants.slice(0, 2);
  return code.length >= 2 ? code : word.slice(0, 3);
}

/** Upper-cases and keeps letters only, at most five, as the person types a code. */
export function outletCodeInput(value: string): string {
  return value
    .toUpperCase()
    .replace(/[^A-Z]/g, "")
    .slice(0, 5);
}

export function outletCodeError(code: string): string | undefined {
  return /^[A-Z]{2,5}$/.test(code) ? undefined : m.outletCode;
}

/** The sign-up asks for the name and the type only; the first outlet is made by the server (CORE-01). */
export interface BusinessForm {
  name: string;
  type: BusinessType | "";
  timezone: string;
}

export type BusinessErrors = Partial<Record<keyof BusinessForm, string>>;

export function validateBusiness(form: BusinessForm): BusinessErrors {
  const errors: BusinessErrors = {};
  const name = form.name.trim();
  if (name === "" || [...name].length > MAX_BUSINESS_NAME) errors.name = m.businessName;
  if (form.type === "") errors.type = m.businessType;
  return errors;
}

/** Indonesian zones offered in the form; the device's own zone is picked when it is one of them. */
export const ZONES = ["Asia/Jakarta", "Asia/Makassar", "Asia/Jayapura"] as const;

export function guessZone(deviceZone: string | undefined): string {
  return deviceZone && (ZONES as readonly string[]).includes(deviceZone) ? deviceZone : "Asia/Jakarta";
}

/**
 * The server's 422 `errors` put under the form's own inputs. `map` turns a server field name into a form
 * key; a field the form does not have is returned in `rest` so the screen can still say it.
 */
export function serverFieldErrors<K extends string>(
  problem: ApiProblem,
  map: Record<string, K>,
): { fields: Partial<Record<K, string>>; rest: string[] } {
  const fields: Partial<Record<K, string>> = {};
  const rest: string[] = [];
  for (const f of problem.fields ?? []) {
    const key = map[f.field];
    if (key) fields[key] = f.message;
    else rest.push(f.message);
  }
  return { fields, rest };
}
