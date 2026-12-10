import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type AccountProfile = Schemas["AccountProfile"];
export type OtpSent = Schemas["OtpSent"];
export type ContactKind = "phone" | "email";

/** The signed-in account's own changes (PAR-19): name, password, a new phone or email, ending other sessions. */
export class AccountApi {
  constructor(private readonly client: ApiClient) {}

  profile(): Promise<Result<AccountProfile>> {
    return guard(() => this.client.GET("/auth/profile"));
  }

  updateName(fullName: string): Promise<Result<AccountProfile>> {
    return guard(() => this.client.PATCH("/auth/profile", { body: { full_name: fullName } }));
  }

  /** Wrong current password is a 422 on `current_password`; it counts in the login limit (429). */
  changePassword(current: string, next: string): Promise<Result<{ revoked: number }>> {
    return guard(() =>
      this.client.POST("/auth/password/change", { body: { current_password: current, new_password: next } }),
    );
  }

  /** Needs a recent password entry (403 `reauth_required`). Sends the code to the NEW contact. */
  requestContact(kind: ContactKind, value: string): Promise<Result<OtpSent>> {
    return guard(() => this.client.POST("/auth/contact/request", { body: { kind, value } }));
  }

  verifyContact(kind: ContactKind, value: string, code: string): Promise<Result<AccountProfile>> {
    return guard(() => this.client.POST("/auth/contact/verify", { body: { kind, value, code } }));
  }

  revokeOthers(): Promise<Result<{ revoked: number }>> {
    return guard(() => this.client.POST("/auth/sessions/revoke-others"));
  }
}

/** The answer a person can read, from the problem the server sent. */
export function accountProblemText(p: ApiProblem): string {
  const e = messages.account.errors;
  if (p.status === 0) return e.network;
  if (p.code === "rate_limited") return e.rateLimited;
  if (p.code === "contact_taken") return e.contactTaken;
  if (p.code === "otp_invalid") return e.otpInvalid;
  if (p.code === "reauth_required") return e.reauth;
  if (p.status === 401) return e.unauthenticated;
  if (p.status === 422) return p.fields?.[0]?.message ?? e.validation;
  return e.unknown;
}
