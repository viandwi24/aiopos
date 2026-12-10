// Claude Code PostToolUse hook: format the file that was just written, so diffs stay clean
// and the agent never spends a turn on formatting.
import { readStdinJson } from "./stdin";

const input = await readStdinJson<{ tool_input?: { file_path?: string } }>();
const file = input.tool_input?.file_path ?? "";
if (/\.go$/.test(file)) {
  Bun.spawnSync(["gofmt", "-w", file]);
} else if (/\.(ts|js|json|svelte)$/.test(file)) {
  Bun.spawnSync(["bunx", "biome", "format", "--write", file]);
}
