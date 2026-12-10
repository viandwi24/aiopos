// Claude Code Stop hook: an agent is not done until the checks pass.
// On failure, exit 2 sends the output back to the agent to fix. stop_hook_active
// prevents a loop when the agent already tried once and still cannot fix it.
import { readStdinJson } from "./stdin";

const input = await readStdinJson<{ stop_hook_active?: boolean }>();
if (input.stop_hook_active) process.exit(0);

const run = Bun.spawnSync(["bun", "run", "check:changed"], { stdout: "pipe", stderr: "pipe" });
if (run.exitCode !== 0) {
  const out = `${run.stdout.toString()}\n${run.stderr.toString()}`.trim().split("\n").slice(-60).join("\n");
  console.error(`bun run check:changed failed. Fix before finishing:\n${out}`);
  process.exit(2);
}
