// biome-ignore-all lint/suspicious/noUndeclaredEnvVars: a script run by bun, not a turbo task
// `bun run dev`: make sure Postgres is up, then start api, web and pos (whatever has a dev script).
// Database source, first that applies: already listening on DATABASE_URL, Docker compose (db),
// Postgres 18 installed under .tools (no Docker, no sudo; see scripts/pg-local.ts).
import { connect } from "node:net";

const url = new URL(process.env.DATABASE_URL ?? "postgres://pos:pos@localhost:5432/pos");

const listening = (): Promise<boolean> =>
  new Promise((resolve) => {
    const s = connect({ host: url.hostname, port: Number(url.port || 5432) });
    s.setTimeout(1000);
    s.once("connect", () => {
      s.destroy();
      resolve(true);
    });
    s.once("timeout", () => {
      s.destroy();
      resolve(false);
    });
    s.once("error", () => resolve(false));
  });

async function exited(cmd: string[]): Promise<number> {
  return await Bun.spawn(cmd, { stdout: "inherit", stderr: "inherit", env: process.env }).exited;
}

const dockerOk = (): boolean =>
  Boolean(Bun.which("docker")) && Bun.spawnSync(["docker", "info"]).exitCode === 0;

if (await listening()) {
  console.log(`db: already listening on ${url.hostname}:${url.port || 5432}`);
} else if (dockerOk()) {
  console.log("db: starting with docker compose");
  if ((await exited(["docker", "compose", "up", "-d", "--wait", "db"])) !== 0) process.exit(1);
} else {
  console.log("db: no Docker; using Postgres 18 under .tools (bun run db:local)");
  if ((await exited(["bun", "scripts/pg-local.ts", "start"])) !== 0) process.exit(1);
}

// Local defaults so a bare `bun run dev` works: the API must allow the two dev origins (CORS),
// and the apps must know where the API is. Non-empty values already in the environment (or .env) win.
process.env.CORS_ALLOWED_ORIGINS ||= "http://localhost:5173,http://localhost:5174";
process.env.PUBLIC_API_URL ||= "http://localhost:8080";

// Loose env mode: turbo would otherwise hide DATABASE_URL and friends from the tasks.
process.exit(await exited(["bunx", "turbo", "run", "dev", "--env-mode=loose"]));
