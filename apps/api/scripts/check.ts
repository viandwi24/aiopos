// `bun run check` for apps/api. The same steps run locally and in CI:
//   1. gofmt           no unformatted file
//   2. gen             generated code is up to date (a changed file means: commit the regeneration)
//   3. go vet
//   4. go test         unit tests, money vectors; plus integration tests when DATABASE_URL is set
// Integration tests need PostgreSQL 18 (compose.yaml). Without DATABASE_URL they are skipped with a
// loud warning locally and fail in CI (CI=true): a skipped test must never look like a green one.
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const apiDir = join(dirname(fileURLToPath(import.meta.url)), "..");

function sh(cmd: string, args: string[], opts: { capture?: boolean } = {}) {
  const r = spawnSync(cmd, args, {
    cwd: apiDir,
    stdio: opts.capture ? ["ignore", "pipe", "inherit"] : "inherit",
    encoding: "utf8",
  });
  if (r.error) {
    console.error(
      `check: cannot run ${cmd}: ${r.error.message} (install the toolchain: see apps/api/AGENTS.md)`,
    );
    process.exit(1);
  }
  return r;
}

function step(name: string, cmd: string, args: string[]) {
  console.log(`\n== ${name}`);
  const r = sh(cmd, args);
  if (r.status !== 0) {
    console.error(`FAIL ${name}`);
    process.exit(r.status ?? 1);
  }
}

/** Hash of every generated file, so gen can be proven to change nothing. */
function generatedFingerprint(): string {
  const h = createHash("sha256");
  const walk = (dir: string) => {
    for (const name of readdirSync(dir).sort()) {
      const p = join(dir, name);
      if (statSync(p).isDirectory()) walk(p);
      else if (/\.(gen|sql)\.go$|^db\.go$|^models\.go$/.test(name) || p.includes("/gen/")) {
        h.update(relative(apiDir, p)).update(readFileSync(p));
      }
    }
  };
  walk(join(apiDir, "internal"));
  return h.digest("hex");
}

const unformatted = sh("gofmt", ["-l", "."], { capture: true }).stdout.trim();
console.log("== gofmt");
if (unformatted) {
  console.error(`FAIL gofmt: run gofmt -w on:\n${unformatted}`);
  process.exit(1);
}

console.log("\n== gen (must change nothing)");
const before = generatedFingerprint();
step("gen", "bun", ["scripts/gen.ts"]);
if (generatedFingerprint() !== before) {
  console.error("FAIL gen: generated files were out of date. Review and commit what `bun run gen` changed.");
  process.exit(1);
}

step("gen script tests", "bun", ["test", "scripts"]);
step("go vet", "go", ["vet", "./..."]);

const withDb = !!process.env.DATABASE_URL;
if (!withDb) {
  const msg =
    "DATABASE_URL is not set: integration tests (migrations, RLS isolation, idempotency store) are NOT running.";
  if (process.env.CI) {
    console.error(`FAIL ${msg}`);
    process.exit(1);
  }
  console.warn(
    `\nWARNING ${msg}\n   Start PostgreSQL 18 (docker compose up -d db) and export DATABASE_URL from .env.example.`,
  );
}
step(withDb ? "go test (unit + integration)" : "go test (unit only)", "go", [
  "test",
  ...(withDb ? ["-tags=integration"] : []),
  "-count=1",
  "./...",
]);
if (withDb) {
  // NFR-05 has thin margin (about 51 s of 60 s), so the figure is printed on every run: a change
  // that eats the margin shows up in the CI log before it breaks the limit. The test above already
  // enforces the limit; this run (cached input, about a second) only reports the number.
  const r = sh(
    "go",
    [
      "test",
      "-tags=integration",
      "-count=1",
      "-v",
      "-run",
      "TestSyncSimulation500On3G",
      "./internal/syncsim/",
    ],
    { capture: true },
  );
  const lines = String(r.stdout)
    .split("\n")
    .filter((l) => l.includes("link time"));
  console.log(`\n== NFR-05 3G sync margin (limit 60s)\n${lines.join("\n") || "(figure not found)"}`);
  if (r.status !== 0) process.exit(r.status ?? 1);
}
console.log(withDb ? "\nok  api (with integration tests)" : "\nok  api (unit tests only)");
