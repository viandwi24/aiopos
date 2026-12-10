import { describe, expect, test } from "bun:test";
import { loginProblemText } from "./api.js";

describe("loginProblemText", () => {
  test("a wrong login and a wrong password read the same", () => {
    const text = loginProblemText({ status: 401, code: "invalid_credentials" });
    expect(text).toContain("Nomor, email, atau password salah");
  });
  test("an unverified account is told to verify", () => {
    expect(loginProblemText({ status: 403, code: "account_not_verified" })).toContain("verifikasi");
  });
  test("a lockout says how long to wait", () => {
    expect(loginProblemText({ status: 429, code: "rate_limited", retryAfter: 45 })).toContain("45 detik");
    expect(loginProblemText({ status: 429, code: "rate_limited", retryAfter: 600 })).toContain("10 menit");
    expect(loginProblemText({ status: 429, code: "rate_limited" })).toContain("Tunggu sebentar");
  });
  test("no answer from the server is a network message", () => {
    expect(loginProblemText({ status: 0, code: "network" })).toContain("Tidak tersambung");
  });
});
