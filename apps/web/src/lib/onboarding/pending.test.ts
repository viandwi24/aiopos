import { describe, expect, test } from "bun:test";
import { clearPending, readPending, savePending } from "./pending.js";

function memory() {
  const data = new Map<string, string>();
  return {
    getItem: (k: string) => data.get(k) ?? null,
    setItem: (k: string, v: string) => void data.set(k, v),
    removeItem: (k: string) => void data.delete(k),
  };
}

describe("pending code", () => {
  const pending = {
    purpose: "verify" as const,
    login: "081234567890",
    hint: "0812****7890",
    sentAt: 1,
    expiresInSeconds: 600,
  };

  test("is read back for its own purpose only", () => {
    const s = memory();
    savePending(pending, s);
    expect(readPending("verify", s)).toEqual(pending);
    expect(readPending("reset", s)).toBeNull();
    clearPending(s);
    expect(readPending("verify", s)).toBeNull();
  });

  test("a damaged value is no pending code", () => {
    const s = memory();
    s.setItem("pos.web.pending-otp", "{not json");
    expect(readPending("verify", s)).toBeNull();
    s.setItem("pos.web.pending-otp", JSON.stringify({ ...pending, login: "" }));
    expect(readPending("verify", s)).toBeNull();
  });
});
