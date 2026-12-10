// biome-ignore-all lint/suspicious/noUndeclaredEnvVars: a script run by bun, not a turbo task
// Postgres 18 for local development WITHOUT Docker and WITHOUT sudo.
// Downloads the official-build binaries repackaged by zonky (Maven Central, sha1 verified) into
// .tools/pg18, keeps data in .tools/pgdata, and listens on 127.0.0.1 only (no unix socket, no service).
//   bun run db:local install | start | stop | status | reset
// Role, password and database are all `pos` (local only). Port comes from DATABASE_URL (default 5432).
import { existsSync, mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

export const PG_VERSION = "18.7.0";
const root = new URL("..", import.meta.url).pathname;
const home = join(root, ".tools", "pg18");
const data = join(root, ".tools", "pgdata");
const bin = (name: string): string => join(home, "bin", name);

const PLATFORMS: Record<string, string> = {
  "linux-x64": "linux-amd64",
  "linux-arm64": "linux-arm64v8",
  "darwin-x64": "darwin-amd64",
  "darwin-arm64": "darwin-arm64v8",
};

export function port(): number {
  const url = process.env.DATABASE_URL ?? "postgres://pos:pos@localhost:5432/pos";
  return Number(new URL(url).port || 5432);
}

function run(cmd: string[], opts: { cwd?: string; input?: string } = {}): { ok: boolean; out: string } {
  const r = Bun.spawnSync(cmd, { cwd: opts.cwd, stdin: opts.input ? Buffer.from(opts.input) : undefined });
  return { ok: r.exitCode === 0, out: r.stdout.toString() + r.stderr.toString() };
}

function must(cmd: string[], opts: { cwd?: string; input?: string } = {}): string {
  const r = run(cmd, opts);
  if (!r.ok) throw new Error(`${cmd[0]} failed:\n${r.out}`);
  return r.out;
}

async function install(): Promise<void> {
  if (existsSync(bin("postgres"))) return console.log(`postgres ${PG_VERSION} already in .tools/pg18`);
  const key = `${process.platform}-${process.arch}`;
  const platform = PLATFORMS[key];
  if (!platform) throw new Error(`unsupported platform ${key}; use Docker (compose.yaml)`);
  const base = `https://repo1.maven.org/maven2/io/zonky/test/postgres/embedded-postgres-binaries-${platform}/${PG_VERSION}`;
  const jar = `embedded-postgres-binaries-${platform}-${PG_VERSION}.jar`;
  console.log(`downloading postgres ${PG_VERSION} (${platform}), about 15 MB...`);
  const [res, sumRes] = await Promise.all([fetch(`${base}/${jar}`), fetch(`${base}/${jar}.sha1`)]);
  if (!res.ok || !sumRes.ok) throw new Error(`download failed: HTTP ${res.status}/${sumRes.status}`);
  const bytes = new Uint8Array(await res.arrayBuffer());
  const sha1 = new Bun.CryptoHasher("sha1").update(bytes).digest("hex");
  if (sha1 !== (await sumRes.text()).trim().split(/\s+/)[0])
    throw new Error("sha1 mismatch; download discarded");
  const tmp = mkdtempSync(join(tmpdir(), "pg-"));
  try {
    await Bun.write(join(tmp, "pg.jar"), bytes);
    must(["unzip", "-q", "-o", "pg.jar"], { cwd: tmp });
    const txz = new Bun.Glob("*.txz").scanSync(tmp).next().value;
    if (!txz) throw new Error("no .txz inside the jar");
    mkdirSync(home, { recursive: true });
    must(["tar", "-xJf", join(tmp, txz), "-C", home]);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
  console.log("installed to .tools/pg18");
}

const ctl = (args: string[]): { ok: boolean; out: string } => run([bin("pg_ctl"), "-D", data, ...args]);
const isRunning = (): boolean => existsSync(data) && ctl(["status"]).ok;

function init(): void {
  if (existsSync(join(data, "PG_VERSION"))) return;
  const pwfile = join(tmpdir(), `pgpw-${process.pid}`);
  Bun.write(pwfile, "pos\n");
  try {
    must([
      bin("initdb"),
      "-D",
      data,
      "-U",
      "pos",
      `--pwfile=${pwfile}`,
      "-A",
      "scram-sha-256",
      "-E",
      "UTF8",
      "--locale=C.UTF-8",
    ]);
  } finally {
    rmSync(pwfile, { force: true });
  }
  // The distribution has no psql; single-user mode runs the one statement we need.
  must([bin("postgres"), "--single", "-D", data, "postgres"], { input: "CREATE DATABASE pos OWNER pos;\n" });
}

async function start(): Promise<void> {
  await install();
  if (isRunning()) {
    console.log(`postgres already running on 127.0.0.1:${port()}`);
    return;
  }
  init();
  const opts = `-c listen_addresses=127.0.0.1 -c port=${port()} -c unix_socket_directories=`;
  must([bin("pg_ctl"), "-D", data, "-o", opts, "-l", join(data, "server.log"), "-w", "start"]);
  console.log(`postgres ${PG_VERSION} running on 127.0.0.1:${port()} (user/password/db: pos)`);
}

function stop(): void {
  if (!isRunning()) {
    console.log("postgres is not running");
    return;
  }
  must([bin("pg_ctl"), "-D", data, "-m", "fast", "-w", "stop"]);
  console.log("postgres stopped");
}

if (import.meta.main) {
  const cmd = process.argv[2];
  if (cmd === "install") await install();
  else if (cmd === "start") await start();
  else if (cmd === "stop") stop();
  else if (cmd === "status") console.log(isRunning() ? `running on 127.0.0.1:${port()}` : "stopped");
  else if (cmd === "reset") {
    stop();
    rmSync(data, { recursive: true, force: true });
    console.log("local data removed; the next start creates an empty database");
  } else {
    console.error("usage: bun run db:local install|start|stop|status|reset");
    process.exit(2);
  }
}
