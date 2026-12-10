import { afterAll, describe, expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { checkBoundaries, goImports, goViolation, tsViolation } from "./check-boundaries";
import { checkSize } from "./check-size";

const roots: string[] = [];
function fixture(files: Record<string, string>): string {
  const root = mkdtempSync(join(tmpdir(), "pos-check-"));
  roots.push(root);
  for (const [path, body] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), body);
  }
  return root;
}
afterAll(() => {
  for (const r of roots) rmSync(r, { recursive: true, force: true });
});

describe("check-size", () => {
  const lines = (n: number): string => "x\n".repeat(n);
  test("warns, fails, and skips generated files", () => {
    const r = checkSize(
      fixture({
        "apps/api/internal/core/a/ok.go": lines(100),
        "apps/api/internal/core/a/big.go": lines(500),
        "apps/api/internal/core/a/huge.go": lines(900),
        "apps/api/internal/core/a/store/q.go": lines(5000),
        "apps/api/internal/core/a/huge_test.go": lines(900),
      }),
    );
    expect(r.errors.map((e) => e.file)).toEqual(["apps/api/internal/core/a/huge.go"]);
    expect(r.warnings.map((w) => w.file).sort()).toEqual([
      "apps/api/internal/core/a/big.go",
      "apps/api/internal/core/a/huge_test.go",
    ]);
  });
});

describe("Go boundaries", () => {
  const cases: [string, string, boolean][] = [
    ["apps/api/internal/core/sales/x.go", "pos/api/internal/core/payments/api", true],
    ["apps/api/internal/core/sales/x.go", "pos/api/internal/core/payments/store", false],
    ["apps/api/internal/core/sales/x.go", "pos/api/internal/core/sales/money", true],
    ["apps/api/internal/core/sales/x.go", "pos/api/internal/modules/kds/api", false],
    ["apps/api/internal/platform/db/x.go", "pos/api/internal/core/sales/api", false],
    ["apps/api/internal/modules/kds/x.go", "pos/api/internal/modules/loyalty/api", false],
    ["apps/api/internal/modules/kds/x.go", "pos/api/internal/core/sales/api", true],
    ["apps/api/internal/http/sales.go", "pos/api/internal/core/sales/store", false],
    ["apps/api/internal/http/sales.go", "pos/api/internal/platform/httpx", true],
    ["apps/api/internal/core/sales/x.go", "net/http", true],
    // tenant.Tx is the only door to the database for business code
    ["apps/api/internal/core/sales/x.go", "github.com/jackc/pgx/v5/pgxpool", false],
    ["apps/api/internal/core/sales/x.go", "database/sql", false],
    ["apps/api/internal/core/sales/x.go", "pos/api/internal/platform/db", false],
    ["apps/api/internal/modules/kds/x.go", "github.com/jackc/pgx/v5/pgxpool", false],
    ["apps/api/internal/http/sales.go", "pos/api/internal/platform/db", false],
    ["apps/api/internal/core/sales/x.go", "github.com/jackc/pgx/v5", true],
    ["apps/api/internal/core/sales/x.go", "pos/api/internal/platform/tenant", true],
    ["apps/api/internal/core/sales/x.go", "pos/api/internal/platform/money", true],
    ["apps/api/internal/core/sales/x_test.go", "github.com/jackc/pgx/v5/pgxpool", true],
    ["apps/api/cmd/api/main.go", "pos/api/internal/platform/db", true],
    ["apps/api/internal/platform/tenant/x.go", "github.com/jackc/pgx/v5", true],
  ];
  for (const [from, imp, ok] of cases) {
    test(`${from} -> ${imp} is ${ok ? "allowed" : "blocked"}`, () => {
      expect(goViolation(from, imp) === null).toBe(ok);
    });
  }
  test("parses grouped and single imports", () => {
    const src = 'package x\n\nimport "fmt"\n\nimport (\n\t"os"\n\tq "pos/api/internal/core/a/store"\n)\n';
    expect(goImports(src).sort()).toEqual(["fmt", "os", "pos/api/internal/core/a/store"]);
  });
});

describe("TS boundaries", () => {
  test("apps do not import each other", () => {
    expect(tsViolation("apps/pos/src/a.ts", "../../../apps/web/src/b")).not.toBeNull();
  });
  test("contracts stays dependency-free", () => {
    expect(tsViolation("packages/contracts/src/a.ts", "@pos/sync")).not.toBeNull();
    expect(tsViolation("packages/contracts/src/a.ts", "./money/money")).toBeNull();
  });
  test("cashier UI may not call fetch outside lib/api", () => {
    const root = fixture({
      "apps/pos/src/routes/pay/+page.svelte": "<script>fetch('/v1/orders')</script>",
      "apps/pos/src/lib/api/client.ts": "export const go = () => fetch('/v1');",
    });
    const r = checkBoundaries(root);
    expect(r.errors.map((e) => e.file)).toEqual(["apps/pos/src/routes/pay/+page.svelte"]);
  });
});
