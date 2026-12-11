// The rules of "Pembayaran digital" (CORE-38), kept out of the screens so they are tested without a browser: which
// status the owner sees, the stepper, document checks, the verification body and which providers a route may name.
// No fee and no legal wording lives here (hard rule 8); the server and Piti decide what is complete.
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import type { Merchant, OwnAccount, ProviderInfo, Verification, VerificationInput } from "./api.js";

const m = messages.piti;

export type ActivationState =
  | "unavailable"
  | "none"
  | "draft"
  | "submitted"
  | "sign"
  | "finishing"
  | "active"
  | "rejected"
  | "suspended";

/** The one status shown on the card. Suspended and active win, then a rejection, then how far Piti has come. */
export function activationState(merchant: Merchant): ActivationState {
  if (!merchant.configured) return "unavailable";
  if (!merchant.registered) return "none";
  if (merchant.merchant_status === "suspended" || merchant.account_status === "suspended") return "suspended";
  if (merchant.account_status === "active") return "active";
  if (merchant.verification_status === "rejected") return "rejected";
  if (merchant.verification_status === "approved") {
    return merchant.agreement_status === "signed" ? "finishing" : "sign";
  }
  if (merchant.verification_status === "submitted") return "submitted";
  return "draft";
}

export type Tone = "success" | "warning" | "destructive" | "secondary" | "info";

export function stateTone(state: ActivationState): Tone {
  switch (state) {
    case "active":
      return "success";
    case "rejected":
    case "suspended":
      return "destructive";
    case "sign":
    case "draft":
      return "warning";
    case "submitted":
    case "finishing":
      return "info";
    default:
      return "secondary";
  }
}

export type StepKey = "register" | "data" | "documents" | "payout" | "submit" | "agreement" | "active";
export type StepStatus = "done" | "current" | "todo";
export interface StepView {
  key: StepKey;
  status: StepStatus;
}

export const STEP_ORDER: readonly StepKey[] = [
  "register",
  "data",
  "documents",
  "payout",
  "submit",
  "agreement",
  "active",
];

type Group = "data" | "documents" | "payout";

/** Which of our three form steps one of Piti's verification steps belongs to (their keys are not a closed list). */
export function stepGroup(step: { key: string; title: string }): Group {
  const text = `${step.key} ${step.title}`.toLowerCase();
  if (/doc|berkas|dokumen/.test(text)) return "documents";
  if (/payout|bank|rekening|pencairan/.test(text)) return "payout";
  return "data";
}

/** Whether every Piti step of a group is complete; with no step of that group, the fallback decides. */
function groupDone(v: Verification, group: Group, fallback: boolean): boolean {
  const mine = v.steps.filter((s) => stepGroup(s) === group);
  return mine.length === 0 ? fallback : mine.every((s) => s.complete);
}

/**
 * The stepper for a warung owner: Daftar, Data, Dokumen, Rekening, Kirim, Perjanjian, Aktif. The first step that is not
 * done is "current"; the ones after it are "todo", whatever Piti already holds.
 */
export function stepper(merchant: Merchant, verification: Verification | null): StepView[] {
  const state = activationState(merchant);
  const registered = merchant.registered;
  const sent =
    registered && merchant.verification_status !== "draft" && merchant.verification_status !== "rejected";
  const v = verification;
  const done: Record<StepKey, boolean> = {
    register: registered,
    data: registered && (sent || (v !== null && groupDone(v, "data", v.missing.length === 0))),
    documents: registered && (sent || (v !== null && groupDone(v, "documents", v.documents.length > 0))),
    payout: registered && (sent || (v !== null && groupDone(v, "payout", v.payout_account != null))),
    submit: sent,
    agreement: merchant.agreement_status === "signed" || state === "active",
    active: state === "active",
  };
  let current = true;
  return STEP_ORDER.map((key) => {
    if (done[key]) return { key, status: "done" as const };
    const status: StepStatus = current ? "current" : "todo";
    current = false;
    return { key, status };
  });
}

/** Piti takes the submit only when nothing is missing; a draft or a rejected one may be sent. */
export function canSubmit(merchant: Merchant, verification: Verification | null): boolean {
  if (!merchant.registered || verification === null) return false;
  if (merchant.verification_status !== "draft" && merchant.verification_status !== "rejected") return false;
  return verification.missing.length === 0;
}

/** The agreement link can be asked for once Piti approved the data and the agreement is not signed. */
export function canRequestAgreement(merchant: Merchant): boolean {
  return merchant.verification_status === "approved" && merchant.agreement_status === "to_sign";
}

export const MAX_DOC_BYTES = 5 * 1024 * 1024;
export const MAX_AKTA_BYTES = 15 * 1024 * 1024;
const DOC_TYPES = new Set(["application/pdf", "image/jpeg", "image/png"]);
const DOC_EXT = /\.(pdf|jpe?g|png)$/i;

export function maxDocMb(kind: string): number {
  return (kind === "akta" ? MAX_AKTA_BYTES : MAX_DOC_BYTES) / (1024 * 1024);
}

/** The same limits as the server (PDF, JPEG, PNG; 5 MB, `akta` 15 MB). The server reads the type from the content. */
export function documentError(
  kind: string,
  file: { name: string; type: string; size: number } | null,
): string | null {
  if (file === null) return m.documents.pick;
  if (file.size === 0) return m.documents.empty;
  const type = file.type === "" ? DOC_EXT.test(file.name) : DOC_TYPES.has(file.type);
  if (!type) return m.documents.badType;
  if (file.size > (kind === "akta" ? MAX_AKTA_BYTES : MAX_DOC_BYTES))
    return fill(m.documents.tooBig, { size: maxDocMb(kind) });
  return null;
}

/** Account numbers never show whole: the last four digits, the rest as dots. Piti already masks its own copy. */
export function maskAccount(number: string): string {
  const clean = number.replace(/\s+/g, "");
  if (clean.includes("*") || clean.includes("•")) return clean;
  if (clean.length <= 4) return "•".repeat(clean.length);
  return `${"•".repeat(clean.length - 4)}${clean.slice(-4)}`;
}

export type VerificationForm = Partial<Record<keyof typeof m.data.fields, string>>;

const STRING_FIELDS = [
  "legal_form",
  "legal_name",
  "owner_name",
  "owner_nik",
  "birth_date",
  "birth_place",
  "occupation",
  "id_address",
  "description",
  "qris_name",
  "npwp",
  "nib",
  "monthly_volume",
  "annual_revenue",
  "phone",
  "address",
  "city",
  "province",
  "postal_code",
  "contact_business_email",
  "contact_business_phone",
] as const;

/**
 * Turns the form into the PATCH body: only filled fields go, trimmed; the shape checks are the server's (NIK 16 digits,
 * date `YYYY-MM-DD`, choices) so a mistake shows before the request, not as a refusal. `errors` maps a field to a sentence.
 */
export function verificationBody(form: VerificationForm): {
  body: VerificationInput;
  errors: Partial<Record<string, string>>;
} {
  const body: Record<string, unknown> = { methods: ["qris"] };
  const errors: Record<string, string> = {};
  let filled = 0;
  for (const key of STRING_FIELDS) {
    const value = (form[key] ?? "").trim();
    if (value === "") continue;
    body[key] = key === "owner_nik" ? value.replace(/\s+/g, "") : value;
    filled += 1;
  }
  const type = form.business_type;
  if (type === "individual" || type === "company") {
    body.business_type = type;
    filled += 1;
  }
  const gender = form.gender;
  if (gender === "male" || gender === "female") {
    body.gender = gender;
    filled += 1;
  }
  if (typeof body.owner_nik === "string" && !/^\d{16}$/.test(body.owner_nik))
    errors.owner_nik = m.data.nikInvalid;
  if (typeof body.birth_date === "string" && !/^\d{4}-\d{2}-\d{2}$/.test(body.birth_date))
    errors.birth_date = m.data.dateInvalid;
  if (typeof body.postal_code === "string" && !/^\d{5}$/.test(body.postal_code))
    errors.postal_code = m.data.postalInvalid;
  if (typeof body.contact_business_email === "string" && !/^\S+@\S+\.\S+$/.test(body.contact_business_email))
    errors.contact_business_email = m.data.emailInvalid;
  if (filled === 0) errors._form = m.data.nothing;
  // `methods` alone is not an edit.
  if (filled === 0) delete body.methods;
  return { body: body as VerificationInput, errors };
}

/** Why a payout form cannot be sent; null when fine. */
export function payoutError(bank: string, number: string, holder: string): string | null {
  const digits = number.replace(/[\s-]/g, "");
  if (bank.trim() === "" || !/^\d{5,}$/.test(digits) || holder.trim().length < 2) return m.payout.invalid;
  return null;
}

export function cleanBank(bank: string): string {
  return bank.trim().toLowerCase();
}

export function cleanNumber(number: string): string {
  return number.replace(/[\s-]/g, "");
}

export interface ProviderOption {
  code: string;
  label: string;
  disabled: boolean;
  /** Why it cannot be chosen; null when it can. */
  reason: string | null;
}

const NAMES: Record<string, string> = { piti: m.provider.piti, piti_own: m.provider.piti_own };
const REASONS: Record<string, string> = m.provider.reason;

/** Name of a provider code in plain words; a code the app does not know shows as it is. */
export function providerName(code: string): string {
  return NAMES[code] ?? code;
}

/** A QRIS provider as a route option: one the business has no active account for is shown, disabled, with the reason. */
export function providerOption(p: ProviderInfo, chosen = false): ProviderOption {
  const blocked = p.account_bound === true && p.account_ready !== true && !chosen;
  return {
    code: p.code,
    label: blocked ? `${providerName(p.code)} (${m.provider.notReady})` : providerName(p.code),
    disabled: blocked,
    reason: blocked ? (REASONS[p.code] ?? m.provider.reason.other) : null,
  };
}

export function qrisOptions(providers: ProviderInfo[], currentPrimary: string | null): ProviderOption[] {
  return providers.filter((p) => p.qris).map((p) => providerOption(p, p.code === currentPrimary));
}

/** Whether a key looks like one of ours to send; the server checks the rest and tests the connection. */
export function keysError(apiKey: string, secret: string): string | null {
  if (!/^lbp_(test|live)_\S+$/.test(apiKey.trim())) return m.own.keys.invalidKey;
  if (secret.trim() !== "" && !/^whsec_\S+$/.test(secret.trim())) return m.own.keys.invalidSecret;
  return null;
}

/** "Kunci tersimpan" line: only the last four characters ever come from the server. */
export function ownSummary(own: OwnAccount): { stored: boolean; last4: string | null } {
  return { stored: own.key_configured, last4: own.api_key_last4 ?? null };
}

/** Whether the module `payments.piti_own` is on (trial or active). */
export function moduleOn(
  items: readonly { key: string; status: string }[],
  key = "payments.piti_own",
): boolean {
  return items.some((i) => i.key === key && i.status !== "disabled");
}

/** Providers that need an account of this business and have no active one: shown as "belum siap" on the route card. */
export function notReadyProviders(providers: readonly ProviderInfo[]): ProviderInfo[] {
  return providers.filter((p) => p.qris && p.account_bound === true && p.account_ready !== true);
}

/** The route's primary points at a provider that is not ready (the server refuses new routes like it; an old one may stay). */
export function primaryNotReady(providers: readonly ProviderInfo[], primary: string | null): boolean {
  return primary !== null && notReadyProviders(providers).some((p) => p.code === primary);
}
