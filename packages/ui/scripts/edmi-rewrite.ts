// After `shadcn-svelte add` copies edmi-ui sources in, run this once:
//   bun packages/ui/scripts/edmi-rewrite.ts
// It turns the `$lib/...` imports (removed in SvelteKit 3) into relative imports, so the sources
// resolve the same way in apps/pos, apps/web and bun test. Procedure: packages/ui/EDMI.md.
import { readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";

const lib = new URL("../src/lib", import.meta.url).pathname;
const roots = [join(lib, "components"), join(lib, "hooks")];

function* walk(dir: string): Generator<string> {
  for (const name of readdirSync(dir)) {
    const full = join(dir, name);
    if (statSync(full).isDirectory()) yield* walk(full);
    else if (/\.(svelte|ts)$/.test(name)) yield full;
  }
}

let changed = 0;
for (const root of roots) {
  for (const file of walk(root)) {
    const src = readFileSync(file, "utf8");
    const out = src.replace(/(["'])\$lib\/([^"']+)\1/g, (_m, q: string, rest: string) => {
      let rel = relative(dirname(file), join(lib, rest));
      if (!rel.startsWith(".")) rel = `./${rel}`;
      return `${q}${rel}${q}`;
    });
    if (out !== src) {
      writeFileSync(file, out);
      changed++;
    }
  }
}
process.stdout.write(`rewrote ${changed} files\n`);
