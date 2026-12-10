import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { FILL_ICONS, iconName, rewriteIcon } from "./phosphor-weights";

// Everything the till bundles: apps/pos/src and the @pos/ui sources.
const ROOTS = [
  import.meta.dir,
  join(import.meta.dir, "../../../packages/ui/src"),
  join(import.meta.dir, "../../../packages/ui/print"),
];

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n);
    if (n === "node_modules") return [];
    return statSync(p).isDirectory()
      ? files(p)
      : /\.(svelte|ts)$/.test(n) && !/\.test\.ts$/.test(n)
        ? [p]
        : [];
  });
}
const sources = ROOTS.flatMap(files).map((f) => ({ f, text: readFileSync(f, "utf8") }));

describe("phosphor weights stay in step with the build rewrite", () => {
  const used = new Set<string>();
  for (const { f, text } of sources) {
    for (const m of text.matchAll(/<(\w+)Icon\b[^>]*?\bweight=(\{?)(?:"(\w+)")?/g)) {
      test(`${f}: ${m[1]} uses a literal weight`, () => {
        expect(m[2], "dynamic weight={...} is dropped by the build").toBe("");
        expect(m[3], 'only weight="fill" is kept besides regular').toBe("fill");
        expect(FILL_ICONS).toContain(m[1] as string);
      });
      if (m[3] === "fill") used.add(m[1] as string);
    }
  }

  test("FILL_ICONS has no unused entry", () => {
    expect([...FILL_ICONS].sort()).toEqual([...used].sort());
  });

  test("nothing sets an icon context (the build drops it)", () => {
    expect(
      sources
        .filter((s) => !s.f.endsWith("phosphor-weights.ts") && /setIconContext|IconContext/.test(s.text))
        .map((s) => s.f),
    ).toEqual([]);
  });

  test("a changed phosphor source format fails the build instead of shipping every weight", () => {
    expect(() => rewriteIcon("<svg></svg>", "Foo")).toThrow(/changed format/);
    const ok = `<!-- GENERATED FILE -->{#if weight === "bold"}<path d="b"/>{:else if weight === "fill"}<path d="f"/>{:else if weight === "regular"}<path d="r"/>{:else}x{/if}`;
    expect(rewriteIcon(ok, "Foo")).toContain('<path d="r"/>');
    expect(rewriteIcon(ok, "Foo")).not.toContain('d="f"');
    expect(rewriteIcon(ok, "CheckCircle")).toContain('d="f"');
    expect(iconName("/x/phosphor-svelte/lib/IconContext.svelte", "no header")).toBeNull();
  });
});
