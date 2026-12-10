// A sign-up or password reset waiting for its code: the contact typed, the masked hint the server sent back,
// and when the code was sent. Kept in sessionStorage (this tab only) so a reload of the code page keeps the
// flow, and never put in the URL: a phone number does not belong in history or logs.

const KEY = "pos.web.pending-otp";

export type PendingPurpose = "verify" | "reset";

export interface Pending {
  purpose: PendingPurpose;
  login: string;
  /** "0812****7890" from the server, or null when it sent none. */
  hint: string | null;
  /** ms since epoch of the last send, for the resend countdown. */
  sentAt: number;
  expiresInSeconds: number;
}

interface Storage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

function store(): Storage | null {
  return typeof sessionStorage === "undefined" ? null : sessionStorage;
}

function isPending(value: unknown): value is Pending {
  const v = value as Partial<Pending> | null;
  return (
    !!v &&
    (v.purpose === "verify" || v.purpose === "reset") &&
    typeof v.login === "string" &&
    v.login !== "" &&
    (v.hint === null || typeof v.hint === "string") &&
    typeof v.sentAt === "number" &&
    typeof v.expiresInSeconds === "number"
  );
}

export function readPending(purpose: PendingPurpose, storage = store()): Pending | null {
  try {
    const value = JSON.parse(storage?.getItem(KEY) ?? "null") as unknown;
    return isPending(value) && value.purpose === purpose ? value : null;
  } catch {
    return null;
  }
}

export function savePending(pending: Pending, storage = store()): void {
  storage?.setItem(KEY, JSON.stringify(pending));
}

export function clearPending(storage = store()): void {
  storage?.removeItem(KEY);
}
