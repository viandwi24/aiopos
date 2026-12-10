// What the admin API needs from a signed-in person: the active business and the CSRF token that goes
// with the session cookie (openapi: securitySchemes.session). The cookie itself is HttpOnly and
// lives on the API host, so the browser keeps only the CSRF token, the account name and the chosen
// business, in sessionStorage (one tab). `GET /auth/session` is the truth on every page load.
import type { SessionInfo } from "../auth/api.js";
import { grants, type Permission } from "../auth/permissions.js";

const KEY = "pos.web.session";

type Access = SessionInfo["businesses"][number];

interface Stored {
  businessId: string | null;
  csrf: string | null;
}

class Session {
  userName = $state<string | null>(null);
  businesses = $state<Access[]>([]);
  businessId = $state<string | null>(null);
  csrf = $state<string | null>(null);

  constructor() {
    if (typeof sessionStorage === "undefined") return;
    try {
      const stored = JSON.parse(sessionStorage.getItem(KEY) ?? "null") as Stored | null;
      this.businessId = stored?.businessId ?? null;
      this.csrf = stored?.csrf ?? null;
    } catch {
      // A damaged value is the same as no session.
    }
  }

  /** True when the member holds one of `anyOf` in the chosen business (server list, role defaults as fallback). */
  can(...anyOf: Permission[]): boolean {
    return grants(this.business, anyOf);
  }

  get business(): Access | null {
    return this.businesses.find((b) => b.id === this.businessId) ?? null;
  }

  /** Takes what `GET /auth/session` said. Keeps the chosen business if the account still reaches it. */
  apply(info: SessionInfo): void {
    this.userName = info.user.full_name;
    this.csrf = info.csrf_token;
    this.businesses = info.businesses;
    const keep = info.businesses.some((b) => b.id === this.businessId);
    this.businessId = keep ? this.businessId : (info.businesses[0]?.id ?? null);
    this.#save();
  }

  /** Switches the active business; ignored when the account has no access to it. */
  choose(businessId: string): void {
    if (!this.businesses.some((b) => b.id === businessId)) return;
    this.businessId = businessId;
    this.#save();
  }

  clear(): void {
    this.userName = null;
    this.businesses = [];
    this.businessId = null;
    this.csrf = null;
    this.#save();
  }

  #save(): void {
    if (typeof sessionStorage === "undefined") return;
    const value: Stored = { businessId: this.businessId, csrf: this.csrf };
    sessionStorage.setItem(KEY, JSON.stringify(value));
  }
}

export const session = new Session();
export type { Session };
