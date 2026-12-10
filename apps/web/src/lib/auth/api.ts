import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { guard, guardEmpty, type Result } from "../api/result.js";
import { type ApiProblem, problemText } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

export type SessionInfo = Schemas["SessionInfo"];
export type Role = SessionInfo["businesses"][number]["role"];
export type OtpSent = Schemas["OtpSent"];
export type RegisterRequest = Schemas["RegisterRequest"];
export type BusinessSummary = Schemas["BusinessSummary"];
export type CreateBusinessRequest = Schemas["CreateBusinessRequest"];

/** Account calls of the admin web: sign up, verify, sign in, who am I, sign out, password reset, businesses. */
export class AuthApi {
  constructor(private readonly client: ApiClient) {}

  login(login: string, password: string): Promise<Result<null>> {
    return guardEmpty(() => this.client.POST("/auth/login", { body: { login, password } }));
  }

  /** Account, CSRF token and the businesses this session can reach. 401 means signed out. */
  session(): Promise<Result<SessionInfo>> {
    return guard(() => this.client.GET("/auth/session"));
  }

  /** The password again, for a sensitive action when the last sign-in is over 15 minutes old. */
  reauth(password: string): Promise<Result<null>> {
    return guardEmpty(() => this.client.POST("/auth/reauth", { body: { password } }));
  }

  logout(): Promise<Result<null>> {
    return guardEmpty(() => this.client.POST("/auth/logout"));
  }

  /** Makes the account and sends the first code (to the phone, or to the email when there is no phone). */
  register(body: RegisterRequest): Promise<Result<OtpSent>> {
    return guard(() => this.client.POST("/auth/register", { body }));
  }

  /** Sends the verification code again. Always 202, also for an unknown contact (no account leak). */
  requestOtp(login: string): Promise<Result<OtpSent>> {
    return guard(() => this.client.POST("/auth/otp/request", { body: { login } }));
  }

  /** A right code verifies the contact and opens the session (cookie set by the API). */
  verifyOtp(login: string, code: string): Promise<Result<null>> {
    return guardEmpty(() => this.client.POST("/auth/otp/verify", { body: { login, code } }));
  }

  forgotPassword(login: string): Promise<Result<OtpSent>> {
    return guard(() => this.client.POST("/auth/password/forgot", { body: { login } }));
  }

  /** Every session of the account ends; the person signs in again with the new password. */
  resetPassword(login: string, code: string, newPassword: string): Promise<Result<null>> {
    return guardEmpty(() =>
      this.client.POST("/auth/password/reset", { body: { login, code, new_password: newPassword } }),
    );
  }

  /** The businesses of this account with their type, plan, preset and time zone. */
  async businesses(): Promise<Result<BusinessSummary[]>> {
    const result = await guard(() => this.client.GET("/businesses"));
    if (!result.ok) return result;
    return { ok: true, data: result.data.items ?? [], etag: result.etag };
  }

  /** The id doubles as the Idempotency-Key: sending the same business again answers the same 201. */
  createBusiness(body: CreateBusinessRequest): Promise<Result<BusinessSummary>> {
    return guard(() =>
      this.client.POST("/businesses", { params: { header: { "Idempotency-Key": body.id } }, body }),
    );
  }
}

function waitText(seconds: number): string {
  const w = messages.auth.wait;
  if (seconds < 90) return fill(w.seconds, { n: Math.ceil(seconds) });
  return fill(w.minutes, { n: Math.ceil(seconds / 60) });
}

/** One Indonesian sentence for a refused sign-in. Never says which half (account or password) was wrong. */
export function loginProblemText(problem: ApiProblem): string {
  const e = messages.auth.errors;
  if (problem.code === "account_not_verified") return e.account_not_verified;
  switch (problem.status) {
    case 0:
      return e.network;
    case 401:
      return e.invalid_credentials;
    case 429:
      return problem.retryAfter ? fill(e.tooMany, { wait: waitText(problem.retryAfter) }) : e.tooManyNoWait;
    default:
      return problem.status >= 500 ? e.unknown : problemText(problem);
  }
}

/** One Indonesian sentence for a refused password prompt. */
export function reauthProblemText(problem: ApiProblem): string {
  const m = messages.reauth;
  switch (problem.status) {
    case 0:
      return m.network;
    case 401:
      return m.wrong;
    case 429:
      return m.tooMany;
    default:
      return m.unknown;
  }
}
