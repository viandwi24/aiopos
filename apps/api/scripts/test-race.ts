// `bun run test:race` for apps/api: the Go race detector over unit and integration tests.
//   - -race needs cgo and a C compiler. The compiler comes from the environment: CC if set, else
//     gcc or cc on PATH. Go reads CC as ONE word, so for zig use a wrapper script, not "zig cc"
//     (see apps/api/AGENTS.md). Compiler binaries and wrappers stay outside the repo.
//   - Integration tests need DATABASE_URL (PostgreSQL 18). A skipped test must never look green,
//     so a missing URL fails here instead of silently running unit tests only.
//   - RACE_COUNT sets -count (default 1; 3 runs every test three times). Extra arguments go to
//     `go test` after the package pattern, for example: bun run test:race -- -run Shift
import { spawnSync } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const apiDir = join(dirname(fileURLToPath(import.meta.url)), "..");

/** Arguments for `go test`: race detector, integration tag, no test cache, then user extras. */
export function raceArgs(count: string | undefined, extra: string[]): string[] {
  const n = count && /^[1-9][0-9]*$/.test(count) ? count : "1";
  return ["test", "-race", "-tags=integration", `-count=${n}`, "-timeout", "25m", ...extra, "./..."];
}

/** The C compiler word to use: CC from the environment, else the first of gcc and cc found. */
export function pickCompiler(cc: string | undefined, found: (name: string) => boolean): string | undefined {
  if (cc?.trim()) return cc.trim();
  return ["gcc", "cc"].find(found);
}

function onPath(name: string): boolean {
  return spawnSync("sh", ["-c", `command -v ${name}`], { stdio: "ignore" }).status === 0;
}

if (import.meta.main) {
  const cc = pickCompiler(process.env.CC, onPath);
  if (!cc) {
    console.error(
      "test:race: no C compiler. Set CC to a compiler or wrapper script, or install gcc (see apps/api/AGENTS.md).",
    );
    process.exit(1);
  }
  if (!process.env.DATABASE_URL) {
    console.error(
      "test:race: DATABASE_URL is not set; integration tests would be skipped (see apps/api/AGENTS.md).",
    );
    process.exit(1);
  }
  const extra = process.argv.slice(2).filter((a) => a !== "--");
  const r = spawnSync("go", raceArgs(process.env.RACE_COUNT, extra), {
    cwd: apiDir,
    stdio: "inherit",
    env: { ...process.env, CGO_ENABLED: "1", CC: cc },
  });
  if (r.error) {
    console.error(`test:race: cannot run go: ${r.error.message}`);
    process.exit(1);
  }
  process.exit(r.status ?? 1);
}
