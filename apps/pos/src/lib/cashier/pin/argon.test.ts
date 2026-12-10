import { describe, expect, test } from "bun:test";
import { argon2id } from "@noble/hashes/argon2.js";
import { checkPin } from "./argon";
import { makePhc, SERVER_PIN_PARAMS } from "./make";
import { LIMITS, parsePhc } from "./phc";

const hex = (b: Uint8Array): string => Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");

describe("argon2id library", () => {
  // RFC 9106 section 5.3: if this passes, the library computes the same function as the server's Go code.
  test("matches the RFC 9106 test vector for argon2id", () => {
    const tag = argon2id(new Uint8Array(32).fill(1), new Uint8Array(16).fill(2), {
      t: 3,
      m: 32,
      p: 4,
      dkLen: 32,
      key: new Uint8Array(8).fill(3),
      personalization: new Uint8Array(12).fill(4),
    });
    expect(hex(tag)).toBe("0d640df58d78766c08c037a34a8b53c9d01ef0452d75b65eb52520e96b01e659");
  });
});

describe("checkPin", () => {
  const phc = makePhc("4821");

  test("the server's parameters (m=8192, t=2, p=1) are read from the hash and accepted", () => {
    expect(phc).toContain("$argon2id$v=19$m=8192,t=2,p=1$");
    expect(parsePhc(phc)).not.toBeNull();
  });

  test("right PIN matches, wrong PIN does not", () => {
    expect(checkPin("4821", phc)).toBe("match");
    expect(checkPin("4822", phc)).toBe("mismatch");
    expect(checkPin("482", phc)).toBe("mismatch");
  });

  test("the cost comes from the hash: a hash made with other numbers is checked with those", () => {
    const light = makePhc("123456", { m: 64, t: 1, p: 1 });
    expect(checkPin("123456", light)).toBe("match");
    expect(checkPin("123456", makePhc("123456", { m: 256, t: 3, p: 2 }))).toBe("match");
  });

  test("two hashes of one PIN differ (random salt) and both verify", () => {
    const other = makePhc("4821", SERVER_PIN_PARAMS);
    expect(other).not.toBe(phc);
    expect(checkPin("4821", other)).toBe("match");
  });

  test("a hash the device does not accept is `invalid`, never a match", () => {
    for (const bad of [
      "",
      "plain",
      "$argon2i$v=19$m=64,t=1,p=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
      `$argon2id$v=18$m=64,t=1,p=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA`,
    ]) {
      expect(checkPin("4821", bad)).toBe("invalid");
    }
  });
});

describe("parsePhc limits (a hostile or corrupt row must not cost the tablet its memory or minutes)", () => {
  const salt = "c29tZXNhbHRzb21lc2FsdA"; // 16 bytes
  const hash = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"; // 32 bytes
  const phc = (cost: string, s = salt, h = hash) => `$argon2id$v=19$${cost}$${s}$${h}`;

  test("a normal hash parses to its numbers and bytes", () => {
    const parsed = parsePhc(phc("m=8192,t=2,p=1"));
    expect(parsed).toMatchObject({ m: 8192, t: 2, p: 1 });
    expect(parsed?.salt.length).toBe(16);
    expect(parsed?.hash.length).toBe(32);
  });

  test("memory, passes and lanes outside the limits are refused", () => {
    expect(parsePhc(phc(`m=${LIMITS.maxMemoryKiB},t=2,p=1`))).not.toBeNull();
    expect(parsePhc(phc(`m=${LIMITS.maxMemoryKiB + 1},t=2,p=1`))).toBeNull();
    expect(parsePhc(phc("m=99999999,t=1,p=1"))).toBeNull();
    expect(parsePhc(phc(`m=8192,t=${LIMITS.maxPasses + 1},p=1`))).toBeNull();
    expect(parsePhc(phc("m=8192,t=0,p=1"))).toBeNull();
    expect(parsePhc(phc("m=8192,t=2,p=0"))).toBeNull();
    expect(parsePhc(phc(`m=8192,t=2,p=${LIMITS.maxLanes + 1}`))).toBeNull();
    expect(parsePhc(phc("m=8,t=2,p=2"))).toBeNull(); // memory under 8 KiB per lane
  });

  test("odd shapes are refused instead of throwing", () => {
    expect(parsePhc(undefined)).toBeNull();
    expect(parsePhc(42)).toBeNull();
    expect(parsePhc(phc("m=8192,t=2,p=1", "!!", hash))).toBeNull();
    expect(parsePhc(phc("m=8192,t=2,p=1", "", hash))).toBeNull();
    expect(parsePhc(phc("m=8192,t=2,p=1", "AAAA", hash))).toBeNull(); // salt of 3 bytes
    expect(parsePhc(phc("m=8192,t=2,p=1", salt, "AAAA"))).toBeNull(); // hash of 3 bytes
    expect(parsePhc(`${phc("m=8192,t=2,p=1")}$extra`)).toBeNull();
    expect(parsePhc(phc("t=2,m=8192,p=1"))).toBeNull();
  });
});
