// "Pembayaran digital" (CORE-38) on top of the platform fake: the Piti sub-merchant flow, the QRIS route and the own-keys
// module, with the rules the screens rely on (docs/architecture/openapi.yaml, /payments/piti/* and /payments/routes):
// verification `missing`, 422 when a submit is incomplete, 422 `payment_account_not_ready` for a route to a provider
// without an active account, 409 `module_not_active`, only the last four characters of a key ever answered, a masked
// account number. A test plays Piti's reviewer with `approve()` and `sign()`.
import type { Route } from "@playwright/test";
import { ACCOUNT, BUSINESS, type Seen } from "./fake-catalog-api";
import { FakePlatformApi, TALLY } from "./fake-platform-api";

export const PITI_OWN = "payments.piti_own";
const WEBHOOK = "https://api.example.test/v1/webhooks/payments/piti";

interface Doc {
  id: string;
  kind: string;
  filename: string;
  content_type: string;
  size: number;
  created_at: string;
}

interface Own {
  exists: boolean;
  key: string | null;
  secret: string | null;
  status: "pending" | "active" | "suspended" | null;
  connection: null | {
    ok: boolean;
    message: string;
    webhook_url_set: boolean;
    webhook_matches: boolean;
    secret_verified: boolean;
    tested_at: string;
  };
}

export class FakePitiApi extends FakePlatformApi {
  /** The server has the platform key (`PITI_API_KEY`). */
  configured = true;
  registered = false;
  verificationStatus: "draft" | "submitted" | "approved" | "rejected" = "draft";
  agreementStatus: "parent_to_sign" | "to_sign" | "signed" | null = null;
  linkSentAt: string | null = null;
  reviewNote: string | null = null;
  fields: Record<string, unknown> = {};
  docs: Doc[] = [];
  payout: { bank: string; last4: string; holder: string } | null = null;
  active = false;
  own: Own = { exists: false, key: null, secret: null, status: null, connection: null };
  routePrimary: string | null = null;
  routeFallback: string | null = null;
  /** The sensitive own-keys calls answer 403 `reauth_required` until the password is entered again. */
  needReauth = false;
  /** The payout-account call answers 403 `reauth_required` until the password is entered again. */
  needPayoutReauth = false;
  /** What the connection test finds at Piti for the own key (the server's activation reasons). */
  ownProbe: { url_set: boolean; matches: boolean; secret_ok: boolean; message: string } = {
    url_set: true,
    matches: true,
    secret_ok: true,
    message: "ok",
  };
  refunds: {
    id: string;
    refund_id: string;
    order_id: string;
    order_number: string;
    intent_id: string;
    provider_code: string;
    amount: number;
    status: string;
    attempt: number;
    provider_refund_ref: string | null;
    attempts: number;
    last_error: string | null;
    created_at: string;
    updated_at: string;
  }[] = [];
  /** Every raw multipart body, to check what a file upload carried. */
  uploads: { kind: string; filename: string; size: number }[] = [];

  constructor() {
    super();
    this.keys = [TALLY, PITI_OWN];
  }

  /** The reviewer at Piti accepts the data: the agreement waits for the owner. */
  approve() {
    this.verificationStatus = "approved";
    this.agreementStatus = "to_sign";
  }

  reject(note: string) {
    this.verificationStatus = "rejected";
    this.reviewNote = note;
  }

  sign() {
    this.agreementStatus = "signed";
  }

  /** What `Refresh` does on the server: signed and approved means the account is active. */
  private sync() {
    this.active = this.verificationStatus === "approved" && this.agreementStatus === "signed";
  }

  private missing(): string[] {
    const out: string[] = [];
    if (!this.fields.owner_name || !this.fields.owner_nik) out.push("owner_nik");
    if (this.docs.length === 0) out.push("documents");
    if (!this.payout) out.push("payout_account");
    return out;
  }

  private merchantView() {
    return {
      configured: this.configured,
      registered: this.registered,
      account_id: this.registered ? "aaaaaaaa-0000-4000-8000-000000000001" : null,
      account_status: !this.registered ? "none" : this.active ? "active" : "pending",
      merchant_ref: this.registered ? "mch_fake" : null,
      kind: this.registered ? "mandiri" : null,
      merchant_status: this.registered ? (this.active ? "live" : "sandbox") : null,
      verification_status: this.registered ? this.verificationStatus : null,
      agreement_status: this.registered ? this.agreementStatus : null,
      nmid: this.active ? "ID1234567890" : null,
      mode: this.registered ? "test" : null,
      last_synced_at: this.registered ? "2026-12-11T03:00:00Z" : null,
    };
  }

  private verificationView() {
    const missing = this.missing();
    const has = (k: string) => !missing.includes(k);
    return {
      status: this.verificationStatus,
      business_type: (this.fields.business_type as string | undefined) ?? null,
      missing,
      steps: [
        {
          key: "owner",
          title: "Data pemilik",
          complete: has("owner_nik"),
          missing: has("owner_nik") ? [] : ["owner_nik"],
        },
        {
          key: "documents",
          title: "Dokumen",
          complete: has("documents"),
          missing: has("documents") ? [] : ["ktp"],
        },
        {
          key: "payout",
          title: "Rekening pencairan",
          complete: has("payout_account"),
          missing: has("payout_account") ? [] : ["bank"],
        },
      ],
      documents: this.docs,
      payout_account: this.payout
        ? {
            bank: this.payout.bank,
            bank_name: this.payout.bank.toUpperCase(),
            account_number: `******${this.payout.last4}`,
            holder_name: this.payout.holder,
            status: "pending",
          }
        : null,
      submitted_at: this.verificationStatus === "draft" ? null : "2026-12-11T02:00:00Z",
      reviewed_at: null,
      review_note: this.reviewNote,
      review_items: [],
    };
  }

  private ownView() {
    const o = this.own;
    return {
      enabled: true,
      exists: o.exists,
      account_id: o.exists ? "bbbbbbbb-0000-4000-8000-000000000002" : null,
      status: o.status,
      key_configured: o.key !== null,
      api_key_last4: o.key ? o.key.slice(-4) : null,
      mode: o.key ? (o.key.startsWith("lbp_live_") ? "live" : "test") : null,
      secret_set: o.secret !== null,
      webhook_url: o.exists ? `${WEBHOOK}/bbbbbbbb-0000-4000-8000-000000000002` : null,
      ...(o.connection ? { connection: o.connection } : {}),
    };
  }

  private ready(code: string): boolean {
    if (code === "piti") return this.active;
    if (code === "piti_own") return this.own.status === "active";
    return true;
  }

  private effective(): string {
    return this.routePrimary ?? "mock";
  }

  private routesView() {
    const info = (code: string, bound: boolean) => ({
      code,
      qris: true,
      cancel: false,
      settlement: false,
      default: code === "mock",
      account_bound: bound,
      account_ready: this.ready(code),
    });
    return {
      providers: [info("mock", false), info("piti", true), info("piti_own", true)],
      default_provider: "mock",
      routes: [
        {
          method_code: "qris",
          method_name: "QRIS",
          method_enabled: true,
          primary: this.routePrimary,
          fallback: this.routeFallback,
          fallback_on: "failure",
          effective: this.effective(),
        },
      ],
    };
  }

  override async handle(route: Route): Promise<void> {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.replace(/^\/v1/, "");
    const mine =
      request.method() !== "OPTIONS" &&
      (path.startsWith("/payments/piti") ||
        path.startsWith("/payments/routes") ||
        path.startsWith("/payments/provider-refunds") ||
        path === "/auth/reauth");
    if (!mine) return super.handle(route);

    const contentType = request.headers()["content-type"] ?? "";
    const raw = request.postData() ?? "";
    const body = raw && contentType.includes("json") ? JSON.parse(raw) : undefined;
    const seen: Seen = { method: request.method(), path, body, headers: request.headers() };
    this.seen.push(seen);
    if (!this.signedIn) return this.problem(route, 401, "unauthenticated");
    const method = request.method();
    if (method !== "GET" && seen.headers["x-csrf-token"] !== "csrf-test")
      return this.problem(route, 403, "csrf");

    if (path === "/auth/reauth") {
      if (body?.password !== ACCOUNT.password) return this.problem(route, 401, "invalid_credentials");
      this.needReauth = false;
      this.needPayoutReauth = false;
      return route.fulfill({ status: 204, headers: this.cors(request.headers().origin) });
    }
    const business = seen.headers["x-business-id"] ?? BUSINESS;
    const role = this.businesses.find((b) => b.id === business)?.role;
    // The server's policy: every one of these needs settings.manage, which only the owner holds.
    if (role !== "owner") return this.problem(route, 403, "forbidden");

    if (path === "/payments/provider-refunds" && method === "GET") {
      const status = url.searchParams.get("status");
      const data = this.refunds.filter((r) => !status || r.status === status);
      return this.reply(route, 200, {
        data,
        needs_attention: this.refunds.filter((r) => r.status === "needs_attention").length,
      });
    }
    const retry = /^\/payments\/provider-refunds\/([^/]+)\/retry$/.exec(path);
    if (retry && method === "POST") {
      const row = this.refunds.find((r) => r.id === retry[1]);
      if (!row) return this.problem(route, 404, "provider_refund_not_found");
      if (row.status !== "needs_attention") return this.problem(route, 409, "provider_refund_not_retryable");
      row.status = "queued";
      row.last_error = null;
      return this.reply(route, 200, row);
    }
    if (path === "/payments/routes" && method === "GET") return this.reply(route, 200, this.routesView());
    if (path === "/payments/routes/qris" && method === "PUT") {
      const wanted = (body?.primary as string | null) ?? null;
      if (wanted && !this.ready(wanted))
        return this.problem(
          route,
          422,
          "payment_account_not_ready",
          "QRIS Piti belum aktif untuk usaha ini.",
        );
      this.routePrimary = wanted;
      this.routeFallback = wanted ? ((body?.fallback as string | null) ?? null) : null;
      return this.reply(route, 200, this.routesView().routes[0]);
    }
    if (path.startsWith("/payments/piti/own")) return this.ownRoute(route, path, method, body, business);
    return this.merchantRoute(route, path, method, body, raw);
  }

  private cors(origin: string | undefined) {
    return { "access-control-allow-origin": origin ?? "*", "access-control-allow-credentials": "true" };
  }

  private async merchantRoute(
    route: Route,
    path: string,
    method: string,
    body: Record<string, unknown> | undefined,
    raw: string,
  ) {
    if (path === "/payments/piti/merchant" && method === "GET")
      return this.reply(route, 200, this.merchantView());
    if (path === "/payments/piti/merchant" && method === "POST") {
      if (!this.configured) return this.problem(route, 503, "piti_not_available");
      const fresh = !this.registered;
      this.registered = true;
      return this.reply(route, fresh ? 201 : 200, this.merchantView());
    }
    if (!this.registered) return this.problem(route, 404, "piti_merchant_not_found");
    if (path === "/payments/piti/merchant/refresh") {
      this.sync();
      return this.reply(route, 200, this.merchantView());
    }
    if (path === "/payments/piti/merchant/verification" && method === "GET")
      return this.reply(route, 200, this.verificationView());
    if (path === "/payments/piti/merchant/verification" && method === "PATCH") {
      const nik = body?.owner_nik;
      if (typeof nik === "string" && !/^\d{16}$/.test(nik))
        return this.problem(route, 422, "validation", "owner_nik harus 16 angka");
      Object.assign(this.fields, body);
      return this.reply(route, 200, this.verificationView());
    }
    if (path === "/payments/piti/merchant/documents") {
      const kind = /name="kind"\r\n\r\n([^\r]*)/.exec(raw)?.[1] ?? "";
      const filename = /filename="([^"]*)"/.exec(raw)?.[1] ?? "";
      const size = raw.length;
      this.uploads.push({ kind, filename, size });
      this.docs.push({
        id: `doc${this.docs.length + 1}`,
        kind,
        filename,
        content_type: "image/png",
        size,
        created_at: "2026-12-11T01:00:00Z",
      });
      return this.reply(route, 200, this.verificationView());
    }
    if (path === "/payments/piti/merchant/payout-account") {
      if (this.needPayoutReauth) return this.problem(route, 403, "reauth_required");
      const number = String(body?.account_number ?? "");
      this.payout = { bank: String(body?.bank), last4: number.slice(-4), holder: String(body?.holder_name) };
      return this.reply(route, 200, this.verificationView());
    }
    if (path === "/payments/piti/merchant/submit") {
      if (this.missing().length > 0) return this.problem(route, 422, "piti_rejected", "Data belum lengkap.");
      this.verificationStatus = "submitted";
      return this.reply(route, 200, this.verificationView());
    }
    if (path === "/payments/piti/merchant/agreement-link") {
      if (this.agreementStatus !== "to_sign")
        return this.problem(route, 422, "piti_rejected", "Belum ada perjanjian untuk ditandatangani.");
      this.linkSentAt = "2026-12-11T04:00:00Z";
      return this.reply(route, 200, {
        status: "to_sign",
        number: null,
        link_sent_at: this.linkSentAt,
        link_expires_at: "2027-01-10T04:00:00Z",
      });
    }
    return this.problem(route, 404, "not_found");
  }

  private async ownRoute(
    route: Route,
    path: string,
    method: string,
    body: Record<string, unknown> | undefined,
    business: string,
  ) {
    const on = this.modulesOf(business).get(PITI_OWN)?.status;
    if (!on || on === "disabled") return this.problem(route, 409, "module_not_active");
    const o = this.own;
    if (path === "/payments/piti/own" && method === "GET") return this.reply(route, 200, this.ownView());
    if (path === "/payments/piti/own" && method === "POST") {
      o.exists = true;
      o.status ??= "pending";
      return this.reply(route, 200, this.ownView());
    }
    if (this.needReauth && (method === "PUT" || method === "DELETE"))
      return this.problem(route, 403, "reauth_required");
    if (path === "/payments/piti/own" && method === "DELETE") {
      o.key = null;
      o.secret = null;
      o.status = "suspended";
      o.connection = null;
      return this.reply(route, 200, this.ownView());
    }
    if (path === "/payments/piti/own/keys" && method === "PUT") {
      const key = String(body?.api_key ?? "");
      if (!/^lbp_(test|live)_/.test(key)) return this.problem(route, 422, "piti_keys_invalid");
      o.exists = true;
      o.key = key;
      if (typeof body?.webhook_secret === "string") o.secret = body.webhook_secret;
      return this.reply(route, 200, this.tested());
    }
    if (path === "/payments/piti/own/test" && method === "POST") {
      if (o.key === null) return this.problem(route, 422, "piti_keys_invalid");
      return this.reply(route, 200, this.tested());
    }
    return this.problem(route, 404, "not_found");
  }

  /** The connection test: a key ending in `bad` is refused by Piti. */
  private tested() {
    const o = this.own;
    const ok = o.key !== null && !o.key.endsWith("bad");
    const p = this.ownProbe;
    const all = ok && o.secret !== null && p.url_set && p.matches && p.secret_ok;
    o.connection = {
      ok,
      message: !ok ? "Kunci ditolak Piti" : all ? "ok" : p.message,
      webhook_url_set: p.url_set,
      webhook_matches: p.matches,
      secret_verified: p.secret_ok,
      tested_at: "2026-12-11T05:00:00Z",
    };
    o.status = all ? "active" : "pending";
    return this.ownView();
  }
}
