// Import boundaries, enforced instead of remembered.
// Table of rules: docs/engineering/repo-structure.md section 2.
import { posix } from "node:path";
import { type CheckResult, type Finding, isTest, listFiles, read } from "./lib/repo";

const GO_MODULE = "pos/api/";

/** Go import paths in a file, as written. */
export function goImports(src: string): string[] {
  const out: string[] = [];
  for (const block of src.matchAll(/^import\s*\(([\s\S]*?)\)/gm)) {
    for (const m of block[1].matchAll(/"([^"]+)"/g)) out.push(m[1]);
  }
  for (const m of src.matchAll(/^import\s+(?:\w+\s+)?"([^"]+)"/gm)) out.push(m[1]);
  return out;
}

/** TS/Svelte import specifiers in a file. */
export function tsImports(src: string): string[] {
  const out: string[] = [];
  for (const m of src.matchAll(/(?:import|export)[^'"]*?from\s*["']([^"']+)["']/g)) out.push(m[1]);
  for (const m of src.matchAll(/import\s*\(\s*["']([^"']+)["']\s*\)/g)) out.push(m[1]);
  for (const m of src.matchAll(/^import\s*["']([^"']+)["']/gm)) out.push(m[1]);
  return out;
}

/** "internal/core/sales/money/x.go" -> {layer:"core", unit:"sales", rest:"money"} */
function goPlace(path: string): { layer: string; unit: string; rest: string } | null {
  const m = path.match(/internal\/(platform|core|modules|http)(?:\/([^/]+))?(?:\/(.*))?/);
  if (!m) return null;
  return { layer: m[1], unit: m[2] ?? "", rest: m[3] ?? "" };
}

/**
 * Business code reaches Postgres only through tenant.Tx, which sets the business for row level
 * security. Holding a pool (or database/sql) would let a query run with no business set.
 * Tests are exempt: they open pools through dbtest.
 */
const POOL_IMPORTS = new Set([
  "github.com/jackc/pgx/v5/pgxpool",
  "database/sql",
  `${GO_MODULE}internal/platform/db`,
]);

export function goViolation(fromFile: string, imp: string): string | null {
  const layer = goPlace(fromFile)?.layer;
  if (
    POOL_IMPORTS.has(imp) &&
    (layer === "core" || layer === "modules" || layer === "http") &&
    !isTest(fromFile)
  ) {
    return "business code must not hold a database pool; use tenant.Tx (docs/architecture/multitenancy.md section 2)";
  }
  if (!imp.startsWith(GO_MODULE)) return null;
  const from = goPlace(fromFile);
  const to = goPlace(imp.slice(GO_MODULE.length));
  if (!from || !to) return null;
  const toPublic = to.rest === "api" || to.rest.startsWith("api/");

  if (from.layer === "platform" && to.layer !== "platform") {
    return "platform/* must not import business code (core, modules, http)";
  }
  if (from.layer === "core") {
    if (to.layer === "modules" || to.layer === "http") return "core must not import modules or http";
    if (to.layer === "core" && to.unit !== from.unit && !toPublic) {
      return `core/${from.unit} may only use core/${to.unit}/api, not its internals`;
    }
  }
  if (from.layer === "modules") {
    if (to.layer === "http") return "modules must not import http";
    if (to.layer === "modules" && to.unit !== from.unit) return "modules must not import other modules";
    if (to.layer === "core" && !toPublic) return `modules may only use core/${to.unit}/api`;
  }
  if (from.layer === "http") {
    if ((to.layer === "core" || to.layer === "modules") && !toPublic) {
      return `http may only use ${to.layer}/${to.unit}/api; keep handlers thin`;
    }
  }
  return null;
}

const APP_OF = (file: string): string | null => file.match(/^apps\/([^/]+)\//)?.[1] ?? null;

export function tsViolation(fromFile: string, imp: string): string | null {
  const fromApp = APP_OF(fromFile);
  if (fromFile.startsWith("packages/")) {
    if (imp.includes("/apps/") || imp.startsWith("apps/")) return "packages must not import apps";
    if (fromFile.startsWith("packages/contracts/") && imp.startsWith("@pos/") && imp !== "@pos/config") {
      return "packages/contracts must stay dependency-free (it is shared by every client)";
    }
  }
  if (fromApp && /(^|\/)apps\/(pos|web|api)\//.test(imp)) {
    const target = imp.match(/apps\/(pos|web|api)\//)?.[1];
    if (target !== fromApp)
      return `apps/${fromApp} must not import apps/${target}; move shared code to packages/`;
  }
  if (fromApp && imp.startsWith("../")) {
    const target = posix.normalize(posix.join(posix.dirname(fromFile), imp));
    if (!target.startsWith(`apps/${fromApp}/`))
      return "relative import climbs out of the app; use a workspace package (@pos/...)";
  }
  return null;
}

/** Cashier UI never talks to the network directly: all writes go through the outbox. */
export function fetchViolation(file: string, src: string): string | null {
  if (!file.startsWith("apps/pos/src/") || isTest(file)) return null;
  if (file.startsWith("apps/pos/src/lib/api/")) return null;
  return /\bfetch\s*\(/.test(src)
    ? "apps/pos must not call fetch directly; use packages/sync (docs/architecture/offline-sync.md)"
    : null;
}

export function checkBoundaries(root: string): CheckResult {
  const result: CheckResult = { name: "boundaries", errors: [], warnings: [] };
  const add = (file: string, message: string | null): void => {
    if (message) result.errors.push({ file, message } satisfies Finding);
  };
  for (const file of listFiles(root)) {
    if (file.startsWith("apps/api/") && file.endsWith(".go")) {
      const src = read(root, file);
      for (const imp of goImports(src))
        add(file, goViolation(file, imp) && `${imp}: ${goViolation(file, imp)}`);
    } else if (/\.(ts|svelte)$/.test(file) && (file.startsWith("apps/") || file.startsWith("packages/"))) {
      const src = read(root, file);
      for (const imp of tsImports(src))
        add(file, tsViolation(file, imp) && `${imp}: ${tsViolation(file, imp)}`);
      add(file, fetchViolation(file, src));
    }
  }
  return result;
}
