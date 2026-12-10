// Docs are part of the code: broken references here mislead agents as badly as a
// broken import. This check keeps IDs, paths and agent files consistent.
import { existsSync } from "node:fs";
import { join } from "node:path";
import { type CheckResult, listFiles, read } from "./lib/repo";

const DOC_EXT = /\.(md|yaml|sql)$/;
const PATH_REF = /`((?:apps|packages|docs|db|deploy|scripts|\.github|\.claude)\/[A-Za-z0-9_./-]+)`/g;

export const AGENTS_LIMITS = { root: 200, nested: 150 };

const ids = (text: string, re: RegExp): Set<string> => new Set([...text.matchAll(re)].map((m) => m[1]));

export function checkDocs(root: string): CheckResult {
  const r: CheckResult = { name: "docs", errors: [], warnings: [] };
  const err = (file: string, message: string): void => {
    r.errors.push({ file, message });
  };
  const files = listFiles(root);
  const docs = new Map(files.filter((f) => DOC_EXT.test(f)).map((f) => [f, read(root, f)]));
  const has = (f: string): boolean => docs.has(f);
  const all = [...docs.values()].join("\n");

  // 1. Every repo path in backticks exists, written from the repo root.
  //    Paths to code that Sprint 0 creates are allowed if listed in PLANNED.
  for (const [file, text] of docs) {
    for (const [, ref] of text.matchAll(PATH_REF)) {
      const clean = ref.replace(/[.,]$/, "");
      if (/[<*{]/.test(clean) || PLANNED.some((p) => clean.startsWith(p))) continue;
      if (!existsSync(join(root, clean))) err(file, `path does not exist: ${clean}`);
    }
  }

  // 2. Feature IDs: each CORE id is specified in exactly one spec and indexed in the catalog.
  const specFiles = files.filter((f) => /^docs\/specs\/[^/]+\.md$/.test(f) && !f.endsWith("README.md"));
  const owner = new Map<string, string>();
  for (const f of specFiles) {
    const text = docs.get(f) ?? "";
    for (const id of ids(text, /^### (CORE-\d\d)/gm)) {
      if (owner.has(id)) err(f, `${id} is also specified in ${owner.get(id)}`);
      owner.set(id, f);
    }
    for (const section of ["## Tujuan", "## Invarian", "## Gotcha", "## Fitur"]) {
      if (!text.includes(section)) err(f, `spec is missing section "${section}"`);
    }
  }
  const catalog = docs.get("docs/product/feature-catalog.md") ?? "";
  for (const m of catalog.matchAll(/^\| (CORE-\d\d) \| [^|]+ \| `([^`]+)` \|/gm)) {
    if (owner.get(m[1]) !== m[2])
      err(
        "docs/product/feature-catalog.md",
        `${m[1]} indexed to ${m[2]} but specified in ${owner.get(m[1]) ?? "no spec"}`,
      );
  }
  for (const id of ids(all, /\b(CORE-\d\d)\b/g)) {
    if (!owner.has(id)) err("docs", `${id} referenced but not specified in docs/specs`);
  }

  // 3. Other ID families must be defined where they live.
  const families: [string, RegExp, string, RegExp][] = [
    ["docs/ux/screen-inventory.md", /^\| ([KAHP]-\d\d) \|/gm, "screen", /\[([KAHP]-\d\d)/g],
    ["docs/delivery/open-questions.md", /^\| (Q\d+) \|/gm, "question", /\b(Q\d+)\b/g],
    ["docs/product/PRD.md", /^\| (NFR-\d\d) \|/gm, "NFR", /\b(NFR-\d\d)\b/g],
    ["docs/delivery/risk-register.md", /^\| (R\d+) \|/gm, "risk", /\b(R\d{1,2})\b(?! ?[0-9.])/g],
  ];
  for (const [home, defRe, label, useRe] of families) {
    if (!has(home)) {
      err(home, "file missing");
      continue;
    }
    const defined = ids(docs.get(home) ?? "", defRe);
    for (const id of ids(all, useRe))
      if (!defined.has(id)) err("docs", `${label} ${id} referenced but not defined in ${home}`);
  }
  const stories = [...(docs.get("docs/delivery/backlog-mvp.md") ?? "").matchAll(/^\| (US-\d{3}) \|/gm)].map(
    (m) => m[1],
  );
  if (new Set(stories).size !== stories.length) err("docs/delivery/backlog-mvp.md", "duplicate story IDs");

  // 4. ADRs: referenced ones exist, and the index lists every file.
  const adrFiles = files.filter((f) => /^docs\/decisions\/\d{4}-/.test(f));
  const adrNums = new Set(
    adrFiles.map((f) => f.slice("docs/decisions/".length, "docs/decisions/".length + 4)),
  );
  for (const n of ids(all, /ADR-(\d{4})/g))
    if (n !== "XXXX" && !adrNums.has(n)) err("docs", `ADR-${n} referenced but missing`);
  const adrIndex = docs.get("docs/decisions/README.md") ?? "";
  for (const n of adrNums)
    if (n !== "0000" && !adrIndex.includes(`| ${n} |`))
      err("docs/decisions/README.md", `ADR ${n} not in index`);

  // 5. Sync mutation types: docs table and OpenAPI enum agree.
  const sync = docs.get("docs/architecture/offline-sync.md") ?? "";
  const docMut = new Set<string>();
  for (const m of sync.matchAll(/^\| `([a-z_]+(?:\.[a-z_]+)+)`(?:, `([a-z_]+(?:\.[a-z_]+)+)`)? \|/gm)) {
    docMut.add(m[1]);
    if (m[2]) docMut.add(m[2]);
  }
  const api = Bun.YAML.parse(docs.get("docs/architecture/openapi.yaml") ?? "") as {
    components: { schemas: { Mutation: { properties: { type: { enum: string[] } } } } };
  };
  const apiMut = new Set(api.components.schemas.Mutation.properties.type.enum);
  for (const t of apiMut)
    if (!docMut.has(t))
      err("docs/architecture/offline-sync.md", `mutation ${t} in OpenAPI but not documented`);
  for (const t of docMut)
    if (!apiMut.has(t))
      err("docs/architecture/openapi.yaml", `mutation ${t} documented but not in OpenAPI enum`);

  // 6. Permission codes used in docs exist in the auth table (events and mutations look alike; skip them).
  const perms = ids(docs.get("docs/architecture/auth-and-roles.md") ?? "", /^\| `([a-z_]+\.[a-z_.]+)` \|/gm);
  // Same shape, other meaning: event names, module hooks, and code names in the glossary.
  const codeRe = /`([a-z_]+\.[a-z_]+)`/g;
  const events = new Set([
    ...ids(docs.get("docs/architecture/events.md") ?? "", codeRe),
    ...ids(docs.get("docs/architecture/module-system.md") ?? "", /^\| `([a-z_]+\.[a-z_]+)` \|/gm),
    ...ids(docs.get("docs/product/glossary.md") ?? "", /^\| [^|]+ \| `([a-z_]+\.[a-z_]+)` \|/gm),
    // Module keys (staff.attendance looks like a staff permission): the "Kunci modul" row of every module spec.
    ...ids(all, /^\| Kunci modul \| `([a-z_]+\.[a-z_]+)` \|/gm),
  ]);
  const permLike =
    /`((?:order|payment|receivable|cash|shift|customer|catalog|stock|report|staff|device|settings|module|data|audit|tables)\.[a-z_.]+)`/g;
  for (const p of ids(all, permLike)) {
    if (!perms.has(p) && !events.has(p) && !docMut.has(p))
      err("docs", `permission-like code ${p} not in docs/architecture/auth-and-roles.md`);
  }

  // 7. Agent files stay small and CLAUDE.md only points at AGENTS.md.
  for (const f of files.filter((x) => x.endsWith("AGENTS.md"))) {
    const n = read(root, f).split("\n").length;
    const max = f === "AGENTS.md" ? AGENTS_LIMITS.root : AGENTS_LIMITS.nested;
    if (n > max) err(f, `${n} lines; agent files stay under ${max}. Move detail to docs/ and link it.`);
  }
  for (const f of files.filter((x) => x.endsWith("CLAUDE.md"))) {
    if (read(root, f).trim() !== "@AGENTS.md") err(f, 'CLAUDE.md must contain only "@AGENTS.md"');
  }
  return r;
}

/** Paths that docs may mention before Sprint 0 creates them. Remove entries as they appear. */
export const PLANNED = [
  "apps/api/internal/",
  "apps/api/cmd/worker",
  "apps/api/queries",
  "apps/api/sqlc.yaml",
  "apps/api/oapi-codegen.yaml",
  "apps/pos/src",
  "apps/pos/capacitor.config.ts",
  "apps/pos/android/app",
  "apps/web/src",
  "packages/sync/src",
  "packages/ui/src",
  "packages/ui/print",
  "packages/contracts/gen",
  "packages/contracts/money",
  "db/migrations",
  "db/seed",
  "deploy/",
  "apps/pos/e2e",
  "apps/web/e2e",
];
