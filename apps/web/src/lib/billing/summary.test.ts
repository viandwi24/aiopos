import { describe, expect, test } from "bun:test";
import type { BillingModule, BillingNotice, BillingOverview } from "./api.js";
import {
  billingProblemText,
  daysLeftText,
  moduleActionLabel,
  moduleLine,
  modulePriceText,
  noticeText,
  planPriceText,
  usageRows,
} from "./summary.js";

function overview(over: Partial<BillingOverview> = {}): BillingOverview {
  return {
    plan: {
      key: "free",
      name: "Gratis",
      state: "free",
      trial_ends_at: null,
      trial_days_left: 0,
      paid_until: null,
      outlets_billed: 1,
      price_per_outlet: null,
      trial_days: 14,
      can_trial: true,
      can_checkout: true,
    },
    limits: { max_outlets: 1, max_users: 2, max_devices_per_outlet: 2, report_months: 12 },
    usage: { outlets: 1, users: 3, max_devices_per_outlet: 1 },
    modules: [],
    notices: [],
    invoices: [],
    provider: "mock",
    simulator: true,
    enforced: true,
    unmatched_payments: [],
    ...over,
  };
}

const tables = (over: Partial<BillingModule> = {}): BillingModule => ({
  key: "fnb.tables",
  name: "Meja",
  status: "disabled",
  trial_ends_at: null,
  trial_days_left: 0,
  paid_until: null,
  price: null,
  trial_days: 14,
  action: "trial",
  ...over,
});

describe("prices are the server's, never invented", () => {
  test("an unset price says so and shows no rupiah", () => {
    expect(planPriceText(null)).toBe("Harga belum ditetapkan");
    expect(modulePriceText(null)).toBe("Harga belum ditetapkan");
    expect(planPriceText(null)).not.toContain("Rp");
  });
  test("a set price is formatted from the number given", () => {
    expect(planPriceText(1000)).toContain("1.000");
    expect(modulePriceText(700)).toContain("700");
  });
});

describe("usage against the limits", () => {
  test("shows used of limit, a bar, and flags what is over", () => {
    const rows = usageRows(overview());
    const users = rows.find((r) => r.id === "users");
    expect(users).toMatchObject({ text: "3 dari 2", percent: 100, over: true });
    expect(rows.find((r) => r.id === "outlets")).toMatchObject({
      text: "1 dari 1",
      percent: 100,
      over: false,
    });
    expect(rows.find((r) => r.id === "devices")).toMatchObject({ percent: 50, over: false });
    expect(rows.find((r) => r.id === "reports")?.text).toBe("12 bulan");
  });
  test("no limit means no bar", () => {
    const rows = usageRows(
      overview({
        limits: { max_outlets: null, max_users: null, max_devices_per_outlet: null, report_months: null },
      }),
    );
    for (const r of rows) {
      expect(r.percent).toBeNull();
      expect(r.over).toBe(false);
      expect(r.text).toContain("Tanpa batas");
    }
  });
});

describe("trial wording", () => {
  const plan: BillingNotice = {
    kind: "plan_trial_ending",
    subject: "grow",
    name: "Tumbuh",
    ends_at: "2026-12-12T03:00:00Z",
    days_left: 3,
  };
  test("the banner line names what ends and when", () => {
    expect(noticeText(plan)).toBe("Masa coba paket Tumbuh berakhir dalam 3 hari.");
    expect(noticeText({ ...plan, kind: "module_trial_ending", name: "Meja", days_left: 0 })).toBe(
      "Masa coba modul Meja berakhir hari ini.",
    );
  });
  test("days left", () => {
    expect(daysLeftText(5)).toBe("5 hari lagi");
    expect(daysLeftText(0)).toBe("Berakhir hari ini");
  });
});

describe("module buttons follow the server's action", () => {
  test("activate, renew, and nothing for a trial or an action-less module", () => {
    expect(moduleActionLabel(tables())).toBeNull(); // a trial is started on the Modul page
    expect(moduleActionLabel(tables({ action: "checkout" }))).toBe("Aktifkan");
    expect(moduleActionLabel(tables({ action: "checkout", status: "active" }))).toBe("Perpanjang");
    expect(moduleActionLabel(tables({ action: "none", status: "active" }))).toBeNull();
  });
  test("the line under a module", () => {
    expect(moduleLine(tables())).toBeNull();
    expect(moduleLine(tables({ status: "trial", trial_ends_at: "2026-12-20T03:00:00Z" }))).toContain(
      "Masa coba sampai",
    );
    expect(moduleLine(tables({ status: "active" }))).toBe("Tanpa tagihan");
    expect(moduleLine(tables({ status: "active", paid_until: "2027-01-08T03:00:00Z" }))).toContain(
      "Dibayar sampai",
    );
  });
});

describe("refusals", () => {
  test("known codes have their own sentence", () => {
    expect(billingProblemText({ status: 409, code: "price_not_set" })).toContain("Harga belum ditetapkan");
    expect(billingProblemText({ status: 409, code: "trial_already_used" })).toContain("sekali");
    expect(billingProblemText({ status: 403, code: "forbidden" })).toContain("pemilik");
  });
});
