// One-time setup on a new machine: git repo, dependencies, git hooks, local .env.
import { existsSync } from "node:fs";

const run = (cmd: string[]): void => {
  const r = Bun.spawnSync(cmd, { stdout: "inherit", stderr: "inherit" });
  if (r.exitCode !== 0) process.exit(r.exitCode ?? 1);
};

if (!existsSync(".git")) run(["git", "init", "-q", "-b", "main"]);
run(["bun", "install"]);
run(["git", "config", "core.hooksPath", ".githooks"]);
if (!existsSync(".env")) await Bun.write(".env", Bun.file(".env.example"));
if (!Bun.which("go")) console.warn("warn: go not found; see README.md");
if (!Bun.which("docker"))
  console.log("no docker: `bun run dev` will use Postgres 18 under .tools (no sudo needed)");
console.log("setup done. Next: bun run check");
