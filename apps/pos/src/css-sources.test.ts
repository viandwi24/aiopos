import { describe, expect, test } from "bun:test";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

// app.css tells Tailwind not to scan some @pos/ui components, so their classes are missing from the build. This fails
// when the cashier (or a component it pulls in) uses one of them.
const POS_SRC = import.meta.dir;
const UI = resolve(POS_SRC, "../../../packages/ui");
const excluded = [...readFileSync(join(POS_SRC, "app.css"), "utf8").matchAll(/@source not "([^"]+)"/g)]
  .map((m) => resolve(POS_SRC, m[1] as string))
  .filter((p) => p.startsWith(join(UI, "src/lib/components/ui")));

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n);
    if (n === "node_modules") return [];
    return statSync(p).isDirectory()
      ? files(p)
      : /\.(svelte|ts)$/.test(n) && !/\.(test|bench)\.ts$/.test(n)
        ? [p]
        : [];
  });
}

function resolveImport(from: string, spec: string): string | null {
  const ui = /^@pos\/ui\/ui\/([\w-]+)/.exec(spec);
  if (ui) return join(UI, "src/lib/components/ui", ui[1] as string, "index.ts");
  if (spec === "@pos/ui") return join(UI, "src/lib/index.ts");
  if (spec.startsWith(".")) {
    const base = resolve(dirname(from), spec);
    for (const c of [
      base,
      `${base}.ts`,
      `${base}.svelte`,
      base.replace(/\.js$/, ".ts"),
      join(base, "index.ts"),
    ])
      if (existsSync(c) && statSync(c).isFile()) return c;
  }
  return null;
}

describe("@source not exclusions in app.css", () => {
  test("there are exclusions to guard", () => expect(excluded.length).toBeGreaterThan(5));

  test("the cashier never reaches an excluded @pos/ui component", () => {
    const seen = new Set<string>();
    const hits: string[] = [];
    const walk = (file: string, via: string) => {
      if (seen.has(file)) return;
      seen.add(file);
      const inExcluded = (f: string) => excluded.some((e) => f.startsWith(`${e}/`));
      if (inExcluded(file) && !inExcluded(via)) hits.push(`${via} -> ${file}`);
      if (!/\.(svelte|ts)$/.test(file)) return;
      for (const m of readFileSync(file, "utf8").matchAll(/(?:from|import\()\s*["']([^"']+)["']/g)) {
        const next = resolveImport(file, m[1] as string);
        if (next && existsSync(next)) walk(next, file);
        else if (next) hits.push(`${file} imports missing ${next}`);
      }
    };
    for (const f of files(POS_SRC)) walk(f, "apps/pos");
    expect(hits).toEqual([]);
  });
});
