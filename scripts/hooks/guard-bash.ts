// Claude Code PreToolUse hook for Bash. Blocks commands that destroy work or skip checks.
// Exit code 2 blocks the call and shows stderr to the agent.
import { readStdinJson } from "./stdin";

export const BLOCKED: [RegExp, string][] = [
  [
    /git\s+push\b[^\n]*(--force\b|-f\b)(?!-with-lease)/,
    "force push rewrites shared history; use --force-with-lease on your own branch, or ask",
  ],
  [
    /git\s+push\b[^\n]*\b(origin\s+)?main\b/,
    "never push to main; open a PR (docs/engineering/git-workflow.md)",
  ],
  [/git\s+reset\s+--hard/, "git reset --hard throws away work; use git stash"],
  [/git\s+(commit|push)\b[^\n]*--no-verify/, "--no-verify skips the checks; fix the failure instead"],
  [/git\s+clean\s+-[a-z]*f/, "git clean -f deletes untracked files"],
  [/rm\s+-[a-z]*r[a-z]*f?\s+(\/|~|\.\s*$|\*|\.\.)/, "recursive delete of a broad path"],
  [/\bDROP\s+(TABLE|SCHEMA|DATABASE)\b/i, "destructive SQL; write a migration instead"],
  [
    /(npm|pnpm|yarn)\s+(i|install|add|run)\b|\bnpx\s/,
    "this repo uses Bun: bun install / bun add / bun run / bunx",
  ],
];

export function verdict(command: string): string | null {
  for (const [re, why] of BLOCKED) if (re.test(command)) return why;
  return null;
}

if (import.meta.main) {
  const input = await readStdinJson<{ tool_input?: { command?: string } }>();
  const why = verdict(input.tool_input?.command ?? "");
  if (why) {
    console.error(`Blocked: ${why}`);
    process.exit(2);
  }
}
