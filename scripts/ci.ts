// biome-ignore-all lint/suspicious/noUndeclaredEnvVars: a script run by bun, not a turbo task
// `bun run ci`: the same steps as .gitea/workflows/ci.yml, on your machine. Run it before every PR.
//   1. commit messages (and PR title when PR_TITLE is set) follow Conventional Commits
//   2. generated code is up to date (`bun run gen` changes nothing)
//   3. Biome
//   4. `bun run check` (repo rules, Go, TypeScript, tests; Postgres tests read DATABASE_URL)
//   5. gitleaks over the git history
// Needs: bun, go, and gitleaks (`bun run tools:gitleaks`). Base branch: CI_BASE (default origin/main).
import { existsSync } from "node:fs";
import { join } from "node:path";

const root = new URL("..", import.meta.url).pathname;
const base = process.env.CI_BASE ?? "origin/main";

type Outcome = { ok: true; note?: string } | { ok: false; why: string };

function sh(cmd: string[], input?: string): { ok: boolean; out: string } {
  const r = Bun.spawnSync(cmd, { cwd: root, stdin: input ? Buffer.from(input) : undefined });
  return { ok: r.exitCode === 0, out: r.stdout.toString() + r.stderr.toString() };
}

/** Runs a command with output streamed to the terminal. */
async function stream(cmd: string[], input?: string): Promise<boolean> {
  const p = Bun.spawn(cmd, {
    cwd: root,
    stdin: input ? Buffer.from(input) : "ignore",
    stdout: "inherit",
    stderr: "inherit",
  });
  return (await p.exited) === 0;
}

function gitleaksBin(): string | null {
  const local = join(root, ".tools", "bin", "gitleaks");
  return process.env.GITLEAKS_BIN ?? (existsSync(local) ? local : (Bun.which("gitleaks") ?? null));
}

const snapshot = (): string => `${sh(["git", "status", "--porcelain"]).out}\n${sh(["git", "diff"]).out}`;

const steps: [string, () => Promise<Outcome>][] = [
  [
    "commits",
    async () => {
      const title = process.env.PR_TITLE;
      if (title && !(await stream(["bunx", "commitlint"], title))) return { ok: false, why: "PR title" };
      if (!sh(["git", "rev-parse", "--verify", "-q", base]).ok)
        return process.env.CI
          ? { ok: false, why: `base ${base} not fetched` }
          : { ok: true, note: `skipped commit range: ${base} not found (git fetch origin main)` };
      const count = Number(sh(["git", "rev-list", "--count", `${base}..HEAD`]).out.trim());
      if (count > 0 && !(await stream(["bunx", "commitlint", "--from", base, "--to", "HEAD"])))
        return { ok: false, why: "a commit message is not a Conventional Commit" };
      return { ok: true };
    },
  ],
  [
    "gen",
    async () => {
      const before = snapshot();
      if (!(await stream(["bun", "run", "gen"]))) return { ok: false, why: "bun run gen failed" };
      return snapshot() === before
        ? { ok: true }
        : { ok: false, why: "gen changed files; commit the result" };
    },
  ],
  [
    "biome",
    async () => ((await stream(["bunx", "biome", "ci", "."])) ? { ok: true } : { ok: false, why: "biome" }),
  ],
  [
    "check",
    async () =>
      (await stream(["bun", "run", "check"])) ? { ok: true } : { ok: false, why: "bun run check" },
  ],
  [
    "gitleaks",
    async () => {
      const bin = gitleaksBin();
      if (!bin) return { ok: false, why: "gitleaks not found; run `bun run tools:gitleaks`" };
      const ok = await stream([bin, "git", "--no-banner", "--redact", "--exit-code", "1", root]);
      return ok ? { ok: true } : { ok: false, why: "possible secret in history" };
    },
  ],
];

const failed: string[] = [];
for (const [name, run] of steps) {
  console.log(`\n== ${name}`);
  const t = Date.now();
  const o = await run();
  const secs = ((Date.now() - t) / 1000).toFixed(1);
  if (o.ok) console.log(`ok   ${name} (${secs}s)${o.note ? ` ${o.note}` : ""}`);
  else {
    console.log(`FAIL ${name} (${secs}s): ${o.why}`);
    failed.push(name);
  }
}
console.log(failed.length ? `\nci FAILED: ${failed.join(", ")}` : "\nci passed");
process.exit(failed.length ? 1 : 0);
