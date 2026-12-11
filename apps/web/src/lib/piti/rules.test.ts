import { describe, expect, test } from "bun:test";
import type { Merchant, ProviderInfo, Verification } from "./api.js";
import {
  activationState,
  canRequestAgreement,
  canSubmit,
  documentError,
  keysError,
  maskAccount,
  moduleOn,
  payoutError,
  providerOption,
  qrisOptions,
  stepGroup,
  stepper,
  verificationBody,
} from "./rules.js";

const base: Merchant = {
  configured: true,
  registered: true,
  account_status: "pending",
  verification_status: "draft",
};
const merchant = (extra: Partial<Merchant>): Merchant => ({ ...base, ...extra });
const verification = (extra: Partial<Verification> = {}): Verification => ({
  status: "draft",
  missing: [],
  steps: [],
  documents: [],
  review_items: [],
  ...extra,
});

describe("CORE-38 activation status", () => {
  test("each state of the card", () => {
    expect(activationState({ configured: false, registered: false, account_status: "none" })).toBe(
      "unavailable",
    );
    expect(activationState({ configured: true, registered: false, account_status: "none" })).toBe("none");
    expect(activationState(merchant({}))).toBe("draft");
    expect(activationState(merchant({ verification_status: "submitted" }))).toBe("submitted");
    expect(activationState(merchant({ verification_status: "approved", agreement_status: "to_sign" }))).toBe(
      "sign",
    );
    expect(
      activationState(merchant({ verification_status: "approved", agreement_status: "parent_to_sign" })),
    ).toBe("sign");
    expect(activationState(merchant({ verification_status: "approved", agreement_status: "signed" }))).toBe(
      "finishing",
    );
    expect(activationState(merchant({ verification_status: "rejected" }))).toBe("rejected");
    expect(
      activationState(
        merchant({ verification_status: "approved", agreement_status: "signed", account_status: "active" }),
      ),
    ).toBe("active");
  });
  test("suspended wins over active, active wins over a stale rejection", () => {
    expect(activationState(merchant({ account_status: "active", merchant_status: "suspended" }))).toBe(
      "suspended",
    );
    expect(activationState(merchant({ account_status: "suspended" }))).toBe("suspended");
    expect(activationState(merchant({ account_status: "active", verification_status: "rejected" }))).toBe(
      "active",
    );
  });
});

describe("CORE-38 stepper", () => {
  const keys = (m: Merchant, v: Verification | null) => stepper(m, v).map((s) => `${s.key}:${s.status}`);
  test("not registered: Daftar is the current step", () => {
    expect(keys({ configured: true, registered: false, account_status: "none" }, null)[0]).toBe(
      "register:current",
    );
  });
  test("a fresh draft asks for data first", () => {
    const k = keys(
      merchant({}),
      verification({
        missing: ["owner_nik"],
        steps: [{ key: "owner", title: "Pemilik", complete: false, missing: ["owner_nik"] }],
      }),
    );
    expect(k).toEqual([
      "register:done",
      "data:current",
      "documents:todo",
      "payout:todo",
      "submit:todo",
      "agreement:todo",
      "active:todo",
    ]);
  });
  test("steps follow Piti's own steps by group", () => {
    const v = verification({
      steps: [
        { key: "business", title: "Data usaha", complete: true, missing: [] },
        { key: "documents", title: "Dokumen", complete: false, missing: ["ktp"] },
        { key: "payout", title: "Rekening pencairan", complete: false, missing: ["bank"] },
      ],
      missing: ["ktp", "bank"],
    });
    expect(keys(merchant({}), v).slice(1, 4)).toEqual(["data:done", "documents:current", "payout:todo"]);
  });
  test("complete draft: Kirim is current", () => {
    const v = verification({
      documents: [
        {
          id: "d1",
          kind: "ktp",
          filename: "ktp.png",
          content_type: "image/png",
          size: 10,
          created_at: "2026-12-11T00:00:00Z",
        },
      ],
      payout_account: {
        bank: "bca",
        bank_name: "BCA",
        account_number: "******1234",
        holder_name: "Sari",
        status: "pending",
      },
    });
    expect(keys(merchant({}), v).slice(0, 5)).toEqual([
      "register:done",
      "data:done",
      "documents:done",
      "payout:done",
      "submit:current",
    ]);
    expect(canSubmit(merchant({}), v)).toBe(true);
  });
  test("submitted, approved and active move the marker to the right", () => {
    expect(keys(merchant({ verification_status: "submitted" }), null).slice(4, 6)).toEqual([
      "submit:done",
      "agreement:current",
    ]);
    expect(keys(merchant({ verification_status: "approved", agreement_status: "signed" }), null)[6]).toBe(
      "active:current",
    );
    const all = keys(
      merchant({ verification_status: "approved", agreement_status: "signed", account_status: "active" }),
      null,
    );
    expect(all.every((k) => k.endsWith(":done"))).toBe(true);
  });
  test("a rejection goes back to editing, not to waiting", () => {
    const k = keys(merchant({ verification_status: "rejected" }), verification({ missing: ["owner_nik"] }));
    expect(k[1]).toBe("data:current");
  });
});

describe("CORE-38 submit and agreement gates", () => {
  test("submit waits for nothing missing, and only for a draft or a rejected one", () => {
    expect(canSubmit(merchant({}), verification({ missing: ["ktp"] }))).toBe(false);
    expect(canSubmit(merchant({}), null)).toBe(false);
    expect(canSubmit(merchant({ verification_status: "submitted" }), verification())).toBe(false);
    expect(canSubmit(merchant({ verification_status: "rejected" }), verification())).toBe(true);
  });
  test("the agreement link only after approval", () => {
    expect(
      canRequestAgreement(merchant({ verification_status: "submitted", agreement_status: "to_sign" })),
    ).toBe(false);
    expect(
      canRequestAgreement(merchant({ verification_status: "approved", agreement_status: "to_sign" })),
    ).toBe(true);
    expect(
      canRequestAgreement(merchant({ verification_status: "approved", agreement_status: "signed" })),
    ).toBe(false);
  });
  test("step groups", () => {
    expect(stepGroup({ key: "documents", title: "Dokumen" })).toBe("documents");
    expect(stepGroup({ key: "payout_account", title: "Rekening" })).toBe("payout");
    expect(stepGroup({ key: "owner", title: "Pemilik" })).toBe("data");
  });
});

describe("CORE-38 document checks", () => {
  const file = (over: Partial<{ name: string; type: string; size: number }> = {}) => ({
    name: "ktp.png",
    type: "image/png",
    size: 1000,
    ...over,
  });
  test("type and size", () => {
    expect(documentError("ktp", file())).toBeNull();
    expect(documentError("ktp", null)).toContain("Pilih berkas");
    expect(documentError("ktp", file({ size: 0 }))).toContain("kosong");
    expect(documentError("ktp", file({ type: "image/gif", name: "a.gif" }))).toContain("PDF, JPEG, atau PNG");
    expect(documentError("ktp", file({ size: 5 * 1024 * 1024 + 1 }))).toContain("5 MB");
    expect(documentError("ktp", file({ size: 5 * 1024 * 1024 }))).toBeNull();
  });
  test("akta may be 15 MB", () => {
    expect(documentError("akta", file({ type: "application/pdf", size: 15 * 1024 * 1024 }))).toBeNull();
    expect(documentError("akta", file({ type: "application/pdf", size: 15 * 1024 * 1024 + 1 }))).toContain(
      "15 MB",
    );
  });
  test("a file without a type is judged by its name", () => {
    expect(documentError("ktp", file({ type: "", name: "ktp.JPG" }))).toBeNull();
    expect(documentError("ktp", file({ type: "", name: "ktp.exe" }))).not.toBeNull();
  });
});

describe("CORE-38 account number mask and payout form", () => {
  test("only the last four digits show", () => {
    expect(maskAccount("1234567890")).toBe("••••••7890");
    expect(maskAccount("123")).toBe("•••");
    expect(maskAccount("******7890")).toBe("******7890");
  });
  test("payout needs bank, digits and a holder", () => {
    expect(payoutError("bca", "1234567890", "Sari Wulandari")).toBeNull();
    expect(payoutError("", "1234567890", "Sari")).not.toBeNull();
    expect(payoutError("bca", "12ab", "Sari")).not.toBeNull();
    expect(payoutError("bca", "1234567890", " ")).not.toBeNull();
  });
});

describe("CORE-38 verification body", () => {
  test("only filled fields go, trimmed, with qris as the method", () => {
    const { body, errors } = verificationBody({
      owner_name: "  Sari  ",
      owner_nik: "3171 0000 0000 0001",
      business_type: "individual",
      city: "",
    });
    expect(errors).toEqual({});
    expect(body).toEqual({
      owner_name: "Sari",
      owner_nik: "3171000000000001",
      business_type: "individual",
      methods: ["qris"],
    });
  });
  test("shape mistakes are named per field", () => {
    const { errors } = verificationBody({
      owner_nik: "123",
      birth_date: "17/05/1990",
      postal_code: "12",
      contact_business_email: "x",
    });
    expect(Object.keys(errors).sort()).toEqual([
      "birth_date",
      "contact_business_email",
      "owner_nik",
      "postal_code",
    ]);
  });
  test("an empty form is not a request", () => {
    expect(verificationBody({}).errors._form).toBeDefined();
  });
});

describe("CORE-38 routing options", () => {
  const info = (over: Partial<ProviderInfo>): ProviderInfo => ({
    code: "x",
    qris: true,
    cancel: false,
    settlement: false,
    default: false,
    ...over,
  });
  test("a provider without an active account is disabled with a reason", () => {
    const o = providerOption(info({ code: "piti", account_bound: true, account_ready: false }));
    expect(o.disabled).toBe(true);
    expect(o.reason).toContain("Aktif");
    expect(o.label).toContain("belum siap");
  });
  test("ready, unbound and unknown providers stay selectable", () => {
    expect(providerOption(info({ code: "piti", account_bound: true, account_ready: true })).disabled).toBe(
      false,
    );
    expect(providerOption(info({ code: "mock" })).disabled).toBe(false);
    expect(providerOption(info({ code: "mock" })).label).toBe("mock");
  });
  test("a route already pointing at a not-ready provider keeps it visible and selectable", () => {
    expect(
      providerOption(info({ code: "piti_own", account_bound: true, account_ready: false }), true).disabled,
    ).toBe(false);
  });
  test("only QRIS providers are offered", () => {
    expect(
      qrisOptions([info({ code: "a" }), info({ code: "b", qris: false })], null).map((o) => o.code),
    ).toEqual(["a"]);
  });
});

describe("CORE-38 own keys", () => {
  test("shape checks before sending", () => {
    expect(keysError("lbp_test_abc", "whsec_x")).toBeNull();
    expect(keysError("lbp_live_abc", "")).toBeNull();
    expect(keysError("sk_123", "")).not.toBeNull();
    expect(keysError("lbp_test_abc", "bad")).not.toBeNull();
  });
  test("the module is on for trial or active, off for disabled or missing", () => {
    expect(moduleOn([{ key: "payments.piti_own", status: "active" }])).toBe(true);
    expect(moduleOn([{ key: "payments.piti_own", status: "trial" }])).toBe(true);
    expect(moduleOn([{ key: "payments.piti_own", status: "disabled" }])).toBe(false);
    expect(moduleOn([])).toBe(false);
  });
});
