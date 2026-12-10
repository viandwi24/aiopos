// File size budget. A file an agent cannot read in one go is a file it edits blind.
// Source: warn above 400 lines, fail above 800. Tests: warn 800, fail 1200.
// Generated files are skipped. Rationale: docs/decisions/0013-repo-playbook-adoption.md.
import { type CheckResult, isGenerated, isTest, listFiles, read } from "./lib/repo";

const SOURCE = /\.(go|ts|svelte|kt|sql)$/;

export const LIMITS = {
  source: { warn: 400, fail: 800 },
  test: { warn: 800, fail: 1200 },
};

/** Files allowed to exceed the budget, with a reason. Keep this list short. */
export const EXCEPTIONS: Record<string, string> = {
  "docs/architecture/schema.sql":
    "Design reference for the whole schema; real migrations live in db/migrations.",
};

export function checkSize(root: string): CheckResult {
  const result: CheckResult = { name: "size", errors: [], warnings: [] };
  for (const file of listFiles(root)) {
    if (!SOURCE.test(file) || isGenerated(file) || EXCEPTIONS[file]) continue;
    const lines = read(root, file).split("\n").length;
    const limit = isTest(file) ? LIMITS.test : LIMITS.source;
    if (lines > limit.fail) {
      result.errors.push({ file, message: `${lines} lines (limit ${limit.fail}); split by responsibility` });
    } else if (lines > limit.warn) {
      result.warnings.push({ file, message: `${lines} lines (warn at ${limit.warn})` });
    }
  }
  return result;
}
