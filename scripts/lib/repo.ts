// Shared helpers for the repo checks in scripts/. Each check is a pure function
// over a root folder so it can be tested against a fixture tree.
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative, sep } from "node:path";

export interface Finding {
  file: string;
  message: string;
}

export interface CheckResult {
  name: string;
  errors: Finding[];
  warnings: Finding[];
}

const SKIP_DIRS = new Set([
  ".git",
  "node_modules",
  "dist",
  "build",
  ".svelte-kit",
  ".turbo",
  ".tools",
  "coverage",
  "playwright-report",
]);

/** All files under root as repo-relative paths with forward slashes, skipping build output. */
export function listFiles(root: string): string[] {
  const out: string[] = [];
  const walk = (dir: string): void => {
    for (const name of readdirSync(dir)) {
      if (SKIP_DIRS.has(name)) continue;
      const full = join(dir, name);
      const st = statSync(full);
      if (st.isDirectory()) walk(full);
      else if (st.isFile()) out.push(relative(root, full).split(sep).join("/")); // skip devices and sockets
    }
  };
  walk(root);
  return out.sort();
}

export function read(root: string, file: string): string {
  return readFileSync(join(root, file), "utf8");
}

/** Generated code is never hand-edited and never size-checked. */
export function isGenerated(file: string): boolean {
  return (
    /(^|\/)gen\//.test(file) ||
    /\.gen\.(ts|go)$/.test(file) ||
    /_gen\.go$/.test(file) ||
    /(^|\/)store\/[^/]+\.go$/.test(file) ||
    file.endsWith("bun.lock") ||
    file.endsWith("go.sum")
  );
}

export function isTest(file: string): boolean {
  return /_test\.go$/.test(file) || /\.(test|spec)\.ts$/.test(file) || /(^|\/)e2e\//.test(file);
}
