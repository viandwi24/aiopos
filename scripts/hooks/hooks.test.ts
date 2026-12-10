import { describe, expect, test } from "bun:test";
import { verdict as bash } from "./guard-bash";
import { verdict as edit } from "./guard-edit";

describe("guard-bash", () => {
  const blocked = [
    "git push --force origin feat/x",
    "git push -f",
    "git push origin main",
    "git reset --hard HEAD~1",
    "git commit -m x --no-verify",
    "rm -rf /",
    "rm -rf ..",
    "psql -c 'DROP TABLE orders'",
    "npm install lodash",
    "npx prettier .",
  ];
  const allowed = [
    "git push --force-with-lease origin feat/CORE-24-refund",
    "git push -u origin feat/CORE-24-refund",
    "bun add zod",
    "rm -rf apps/web/.svelte-kit/output",
    "go test ./...",
  ];
  for (const c of blocked) test(`blocks: ${c}`, () => expect(bash(c)).not.toBeNull());
  for (const c of allowed) test(`allows: ${c}`, () => expect(bash(c)).toBeNull());
});

describe("guard-edit", () => {
  test("blocks generated, lockfiles, env, merged migrations, existing vectors", () => {
    expect(edit("packages/contracts/gen/api.ts", true)).not.toBeNull();
    expect(edit("apps/api/internal/core/sales/store/orders.sql.go", true)).not.toBeNull();
    expect(edit("bun.lock", true)).not.toBeNull();
    expect(edit(".env", true)).not.toBeNull();
    expect(edit("db/migrations/0003_orders.sql", true)).not.toBeNull();
    expect(edit("packages/contracts/test-vectors/money/v1.json", true)).not.toBeNull();
  });
  test("allows new migrations, new vectors and normal code", () => {
    expect(edit("db/migrations/0009_receivables.sql", false)).toBeNull();
    expect(edit("packages/contracts/test-vectors/money/v6.json", false)).toBeNull();
    expect(edit(".env.example", true)).toBeNull();
    expect(edit("apps/api/internal/core/sales/service.go", true)).toBeNull();
  });
});
