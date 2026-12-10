// Runs every repo-level check. Part of `bun run check`; CI runs the same command.
import { checkBoundaries } from "./check-boundaries";
import { checkDocs } from "./check-docs";
import { checkSize } from "./check-size";
import { checkWorkflows } from "./check-workflows";
import type { CheckResult } from "./lib/repo";

const root = new URL("..", import.meta.url).pathname;
const results: CheckResult[] = [
  checkSize(root),
  checkBoundaries(root),
  checkDocs(root),
  checkWorkflows(root),
];

let failed = false;
for (const r of results) {
  for (const w of r.warnings) console.log(`warn  [${r.name}] ${w.file}: ${w.message}`);
  for (const e of r.errors) console.log(`error [${r.name}] ${e.file}: ${e.message}`);
  if (r.errors.length) failed = true;
  console.log(
    `${r.errors.length ? "FAIL" : "ok  "}  ${r.name} (${r.errors.length} errors, ${r.warnings.length} warnings)`,
  );
}
process.exit(failed ? 1 : 0);
