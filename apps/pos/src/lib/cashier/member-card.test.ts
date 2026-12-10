import { describe, expect, test } from "bun:test";
import { createHash } from "node:crypto";
import { type Customer, readCustomer } from "./customers";
import { findByMemberHash, MEMBER_PREFIX, memberHash, memberToken } from "./member-card";

const TOKEN = "q3pZk8VnR1sYt0aLmN2xWg"; // 22 URL-safe characters, like the server's 128-bit token

describe("member card QR", () => {
  test("only member: codes with a token-shaped body are cards", () => {
    expect(memberToken(`${MEMBER_PREFIX}${TOKEN}`)).toBe(TOKEN);
    expect(memberToken(` ${MEMBER_PREFIX}${TOKEN}\n`)).toBe(TOKEN);
    expect(memberToken("8999999031819")).toBeNull(); // a product barcode
    expect(memberToken(`${MEMBER_PREFIX}081234567890`)).toBeNull(); // a phone number is never a token
    expect(memberToken(`${MEMBER_PREFIX}short`)).toBeNull();
    expect(memberToken(`${MEMBER_PREFIX}${TOKEN}!`)).toBeNull();
  });

  test("the hash is the lowercase SHA-256 hex the server stores", async () => {
    expect(await memberHash(TOKEN)).toBe(createHash("sha256").update(TOKEN).digest("hex"));
  });

  test("a scan finds the customer by hash; a replaced card finds nobody", async () => {
    const hash = await memberHash(TOKEN);
    const customers: Customer[] = [
      { id: "a", name: "Bu Sari", phone: null, note: null, receivable_limit: null, member_hash: hash },
      { id: "b", name: "Pak Joko", phone: null, note: null, receivable_limit: null },
    ];
    expect(findByMemberHash(customers, hash)?.id).toBe("a");
    expect(findByMemberHash(customers, await memberHash("another-token-0123456789"))).toBeNull();
    expect(findByMemberHash([], hash)).toBeNull();
  });

  test("the synced row keeps the hash and drops an empty one", () => {
    const base = {
      id: "c1",
      name: "Bu Sari",
      phone: null,
      note: null,
      receivable_limit: null,
      archived_at: null,
      updated_at: null,
      local: false,
    };
    expect(readCustomer({ ...base, member_hash: "ab".repeat(32) })?.member_hash).toBe("ab".repeat(32));
    expect(readCustomer({ ...base, member_hash: null })?.member_hash).toBeUndefined();
  });
});
