// Claude Code PreToolUse hook for Edit/Write. Generated files, lockfiles, secrets and
// merged migrations are never edited by hand.
import { existsSync } from "node:fs";
import { relative } from "node:path";
import { isGenerated } from "../lib/repo";
import { readStdinJson } from "./stdin";

export function verdict(file: string, exists: boolean): string | null {
  if (/(^|\/)(bun\.lock|go\.sum)$/.test(file)) return "lockfile; change dependencies with bun add / go get";
  if (isGenerated(file)) return "generated file; change the source (SQL, openapi.yaml) and run `bun run gen`";
  if (/(^|\/)\.env(\.|$)/.test(file) && !file.endsWith(".env.example"))
    return "secrets file; edit .env.example and tell the human";
  if (/^db\/migrations\/.+\.sql$/.test(file) && exists)
    return "migrations are append-only once written; add a new migration";
  if (/^packages\/contracts\/test-vectors\/.+\.json$/.test(file) && exists) {
    return "existing money vectors never change without an ADR; add a new vector";
  }
  return null;
}

if (import.meta.main) {
  const input = await readStdinJson<{ tool_input?: { file_path?: string }; cwd?: string }>();
  const abs = input.tool_input?.file_path ?? "";
  const file = relative(input.cwd ?? process.cwd(), abs);
  const why = verdict(file, existsSync(abs));
  if (why) {
    console.error(`Blocked edit to ${file}: ${why}`);
    process.exit(2);
  }
}
