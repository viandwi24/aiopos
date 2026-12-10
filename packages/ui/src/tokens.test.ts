import { describe, expect, test } from "bun:test";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

const dir = import.meta.dir;
const css = readFileSync(join(dir, "tokens.css"), "utf8");

/** Variables declared in the first `:root { ... }` block, hex values only. */
function rootTokens(): Record<string, string> {
  const block = css.match(/:root\s*\{([\s\S]*?)\n\}/)?.[1] ?? "";
  const out: Record<string, string> = {};
  for (const m of block.matchAll(/--([a-z0-9-]+):\s*(#[0-9a-fA-F]{6})\b/g)) out[m[1]] = m[2].toLowerCase();
  return out;
}

function luminance(hex: string): number {
  const channel = (i: number): number => {
    const c = Number.parseInt(hex.slice(1 + i * 2, 3 + i * 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(0) + 0.7152 * channel(1) + 0.0722 * channel(2);
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const t = rootTokens();

describe("tokens: DESIGN.md values", () => {
  test("orange action colour and surfaces match DESIGN.md section 2", () => {
    expect(t.primary).toBe("#ce4508");
    expect(t.background).toBe("#f5f4f0");
    expect(t.card).toBe("#ffffff");
    expect(t.foreground).toBe("#20201e");
    expect(t.border).toBe("#e4e2da");
    expect(t.sidebar).toBe("#1c1714");
    expect(t.logo).toBe("#f2701e");
  });

  test("the neutral hover surface is not the orange (name clash guard)", () => {
    expect(t.accent).not.toBe(t.primary);
    expect(t.accent).not.toBe(t.brand);
    expect(t["brand-text"]).toBe(t["primary-strong"]);
  });
});

describe("tokens: text contrast (WCAG AA, 4.5:1)", () => {
  const pairs: [string, string, string][] = [
    ["foreground", "background", "text on page"],
    ["foreground", "card", "text on panel"],
    ["foreground-2", "card", "text-2 on panel"],
    ["muted-foreground", "card", "text-3 on panel"],
    ["muted-foreground", "background", "text-3 on page"],
    ["primary-foreground", "primary", "label on primary button"],
    ["brand-text", "card", "orange text on white"],
    ["brand-soft-text", "brand-soft", "text in info banner"],
    ["destructive-foreground", "destructive", "label on destructive button"],
    ["destructive-text", "destructive-soft", "danger badge"],
    ["success-text", "success-soft", "success badge"],
    ["info-text", "info-soft", "info badge"],
    ["warning-text", "card", "low stock text"],
    ["sidebar-foreground", "sidebar", "sidebar item"],
    ["nav-text-2", "sidebar", "sidebar second text"],
    ["nav-label", "sidebar", "sidebar group title"],
    ["foreground", "surface-sunken", "text on table head"],
    ["muted-foreground", "surface-sunken", "text-3 on table head"],
    ["muted-foreground", "secondary", "text-3 on track (segmented)"],
    ["foreground-2", "background", "neutral status text"],
    ["brand-text", "brand-soft", "accent status text"],
    ["primary-foreground", "primary-hover", "label on hovered primary"],
    ["warning-text", "warning-soft", "warning badge"],
    ["foreground", "warning", "text on warning fill"],
    ["foreground", "accent", "text on neutral hover"],
  ];
  for (const [fg, bg, what] of pairs) {
    test(`${what}: ${fg} on ${bg}`, () => {
      expect(t[fg], `missing --${fg}`).toBeDefined();
      expect(t[bg], `missing --${bg}`).toBeDefined();
      expect(contrast(t[fg], t[bg])).toBeGreaterThanOrEqual(4.5);
    });
  }
});

describe("tokens: status fills carry white labels (4.5:1)", () => {
  for (const fill of ["success", "info", "destructive", "primary"]) {
    test(`white on --${fill}`, () => {
      expect(contrast("#ffffff", t[fill])).toBeGreaterThanOrEqual(4.5);
    });
  }
});

describe("tokens: focus ring is visible (WCAG 1.4.11, 3:1)", () => {
  for (const [ring, bg] of [
    ["ring", "background"],
    ["ring", "card"],
    ["ring", "muted"],
    ["sidebar-ring", "sidebar"],
  ]) {
    test(`--${ring} on --${bg}`, () => {
      expect(contrast(t[ring], t[bg])).toBeGreaterThanOrEqual(3);
    });
  }

  test("input focus ring is 2 px of --ring (1 px border + 1 px shadow)", () => {
    expect(css).toMatch(/--shadow-ring:\s*0 0 0 1px var\(--ring\)/);
  });
});

/** Rows of the DESIGN.md section 2.8 tables: design name, hex, CSS variables. */
function designTable(): { name: string; hex: string; vars: string[] }[] {
  const md = readFileSync(join(dir, "../../../DESIGN.md"), "utf8");
  const start = md.indexOf("### 2.8");
  const section = md.slice(start, md.indexOf("\n---\n", start));
  const rows: { name: string; hex: string; vars: string[] }[] = [];
  for (const line of section.split("\n")) {
    const m = line.match(/^\| `([a-z][a-z0-9-]*)` \| `(#[0-9A-Fa-f]{6})` \| ([^|]+)\|/);
    if (m)
      rows.push({
        name: m[1],
        hex: m[2].toLowerCase(),
        vars: [...m[3].matchAll(/`--([a-z0-9-]+)`/g)].map((v) => v[1]),
      });
    const extra = line.match(/^\| `--([a-z0-9-]+)` \| `(#[0-9A-Fa-f]{6})` \|/);
    if (extra) rows.push({ name: extra[1], hex: extra[2].toLowerCase(), vars: [extra[1]] });
  }
  return rows;
}

describe("tokens: DESIGN.md section 2.8 is the same as tokens.css (ADR-0018)", () => {
  const rows = designTable();

  test("the table is found and covers the design tokens", () => {
    expect(rows.length).toBeGreaterThanOrEqual(40);
  });

  for (const row of rows) {
    test(`${row.name} ${row.hex}`, () => {
      expect(row.vars.length, `no variable for ${row.name}`).toBeGreaterThan(0);
      for (const v of row.vars) expect(t[v], `--${v} for ${row.name}`).toBe(row.hex);
    });
  }
});

describe("tokens: no outside assets", () => {
  test("no remote URL in tokens.css", () => {
    expect(css).not.toMatch(/https?:\/\//);
    expect(css).not.toMatch(/googleapis|gstatic|@import\s+url/);
  });

  test("every font file named in tokens.css exists", () => {
    const files = [...css.matchAll(/url\("\.\/(fonts\/[^"]+)"\)/g)].map((m) => m[1]);
    expect(files.length).toBe(3);
    for (const f of files) expect(existsSync(join(dir, f)), f).toBe(true);
  });
});
